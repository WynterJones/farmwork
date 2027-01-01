package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// JunkTier decides who may remove a finding: "safe" files are machine leftovers that
// `farmwork clean --apply` may move by itself, "review" files must be named one by one.
type JunkTier string

const (
	JunkTierSafe   JunkTier = "safe"
	JunkTierReview JunkTier = "review"
)

const (
	junkMinAgeDays     = 7
	junkNoteMinAgeDays = 30
	junkAuditListLimit = 20
	junkMaxRefFileSize = 2 * 1024 * 1024
	junkKindWorktree   = "worktree"
)

type JunkFinding struct {
	File    string   `json:"file"`
	Kind    string   `json:"kind"`
	Tier    JunkTier `json:"tier"`
	Bytes   int64    `json:"bytes"`
	AgeDays int      `json:"ageDays"`
	Reason  string   `json:"reason"`
	// Mentions lists the docs that link here, which need fixing if the file goes.
	Mentions []string `json:"mentions,omitempty"`
}

type JunkScanResult struct {
	Clean       bool          `json:"clean"`
	SafeCount   int           `json:"safeCount"`
	ReviewCount int           `json:"reviewCount"`
	TotalBytes  int64         `json:"totalBytes"`
	Findings    []JunkFinding `json:"findings"`
	Truncated   bool          `json:"truncated,omitempty"`
}

type compostManifest struct {
	Project string   `json:"project"`
	Date    string   `json:"date"`
	Files   []string `json:"files"`
}

type CleanResult struct {
	ID          string   `json:"id,omitempty"`
	Moved       []string `json:"moved"`
	CompostPath string   `json:"compostPath,omitempty"`
	NeedsReview int      `json:"needsReview"`
	Bytes       int64    `json:"bytes"`
}

type RestoreResult struct {
	ID       string   `json:"id"`
	Restored []string `json:"restored"`
	Skipped  []string `json:"skipped"`
}

var (
	osLeftoverRe   = regexp.MustCompile(`(?i)^(\.DS_Store|Thumbs\.db|desktop\.ini|\..+\.sw[op]|(npm|yarn|pnpm|lerna)-(debug|error)\.log(\.\d+)?)$`)
	mergeLeftRe    = regexp.MustCompile(`(?i)^(.+)\.(orig|rej)$`)
	editorBackupRe = regexp.MustCompile(`^(.+)~$`)
	backupExtRe    = regexp.MustCompile(`(?i)^(.+)\.(bak|backup|old)$`)
	copyNameRe     = regexp.MustCompile(`(?i)^(.+?)(?:[ _-]copy(?:[ _-]?\d+)?|[ _-](?:old|backup|bak)| \(\d+\))(\.[a-z0-9]+)$`)
	finderCopyRe   = regexp.MustCompile(`(?i)( copy( \d+)?| \(\d+\))\.[a-z0-9]+$`)
	logOrTempRe    = regexp.MustCompile(`(?i)(^nohup\.out$|\.(log|tmp|temp)$)`)
	imageExtRe     = regexp.MustCompile(`(?i)\.(png|jpe?g|webp|gif)$`)
	screenshotRe   = regexp.MustCompile(`(?i)(screen[ _-]?shot|screen[ _-]?cap|cleanshot|^verify[ _-]|^(before|after|desktop|mobile)([ _-]|\.))`)
	agentNoteRe    = regexp.MustCompile(`(?i)(^|[ _-])(summary|notes?|hand-?off|progress|fix(es)?|status|report|implementation|migration|refactor(ing)?|findings|scratch|temp|wip|todo|complete|results|20\d\d-\d\d-\d\d)([ _-]|\.)`)
	// Shipped artwork, listings and test data are often named like junk and loaded by folder.
	junkKeepDirRe = regexp.MustCompile(`(?i)(^|/)(public|static|assets?|art|brand|media|([^/]*[-_])?store([-_][^/]*)?|fixtures?|testdata|__snapshots__|__image_snapshots__|[^/]*-snapshots|migrations?|archive|_AUDIT|_PLANS)/`)
)

type junkCandidate struct {
	finding JunkFinding
	minAge  int
	needRef bool
	// trackedRefs counts only mentions in committed files, so a folder of never-committed
	// files that name each other does not keep itself alive.
	trackedRefs bool
}

func classifyJunk(rel string, size int64, exists map[string]bool) (junkCandidate, bool) {
	base := path.Base(rel)
	dir := path.Dir(rel)
	hasSibling := func(name string) bool { return exists[path.Join(dir, name)] }
	make := func(kind string, tier JunkTier, minAge int, needRef bool, reason string) (junkCandidate, bool) {
		return junkCandidate{
			finding: JunkFinding{File: rel, Kind: kind, Tier: tier, Bytes: size, Reason: reason},
			minAge:  minAge, needRef: needRef,
		}, true
	}

	if osLeftoverRe.MatchString(base) {
		return make("system-file", JunkTierSafe, 0, false, "Left behind by the system, an editor or a package manager")
	}
	if junkKeepDirRe.MatchString(rel) {
		return junkCandidate{}, false
	}
	for _, re := range []*regexp.Regexp{mergeLeftRe, editorBackupRe} {
		if m := re.FindStringSubmatch(base); m != nil && hasSibling(m[1]) {
			return make("merge-leftover", JunkTierSafe, junkMinAgeDays, true, "Merge or editor leftover of `"+m[1]+"`")
		}
	}
	if m := backupExtRe.FindStringSubmatch(base); m != nil {
		return make("backup-copy", JunkTierReview, junkMinAgeDays, true, "Backup copy that nothing mentions")
	}
	// Code is often loaded without its filename appearing anywhere (Rails `home_copy.rb`),
	// so for source files only the names Finder and Explorer give duplicates count.
	isCopy := !sourceCodeExtRe.MatchString(base) || finderCopyRe.MatchString(base)
	if m := copyNameRe.FindStringSubmatch(base); m != nil && isCopy && hasSibling(m[1]+m[2]) {
		return make("backup-copy", JunkTierReview, junkMinAgeDays, true, "Copy of `"+m[1]+m[2]+"` that nothing mentions")
	}
	if logOrTempRe.MatchString(base) {
		return make("log-or-temp", JunkTierReview, junkMinAgeDays, true, "Log or temp file that nothing mentions")
	}
	if imageExtRe.MatchString(base) && screenshotRe.MatchString(base) {
		return make("screenshot", JunkTierReview, junkMinAgeDays, true, "Screenshot that nothing mentions")
	}
	if strings.EqualFold(path.Ext(base), ".md") {
		if size == 0 {
			return make("empty-doc", JunkTierReview, junkMinAgeDays, true, "Empty Markdown file")
		}
		if (dir == "." || dir == "docs") && agentNoteRe.MatchString(base) {
			return make("stale-note", JunkTierReview, junkNoteMinAgeDays, true, "Old working note that nothing mentions")
		}
	}
	return junkCandidate{}, false
}

func gitOutput(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return out, nil
}

func gitFileSet(dir string, args ...string) (map[string]bool, error) {
	out, err := gitOutput(dir, args...)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			set[string(p)] = true
		}
	}
	return set, nil
}

func insideAny(rel string, folders map[string]bool) bool {
	for d := path.Dir(rel); d != "."; d = path.Dir(d) {
		if folders[d] {
			return true
		}
	}
	return false
}

func matchesKeep(rel string, keep []string) bool {
	for _, k := range keep {
		k = strings.TrimPrefix(strings.TrimSpace(k), "./")
		if k == "" {
			continue
		}
		if prefix := strings.TrimSuffix(strings.TrimSuffix(k, "**"), "/"); prefix != "" && strings.HasPrefix(rel, prefix+"/") {
			return true
		}
		if ok, _ := path.Match(k, rel); ok || k == rel {
			return true
		}
		if ok, _ := path.Match(k, path.Base(rel)); ok && !strings.Contains(k, "/") {
			return true
		}
	}
	return false
}

// nameIndex finds many filenames in one pass over a file: it stops at each dot and
// compares only the names that share the characters on either side of it.
type nameIndex struct {
	byDot map[[2]byte][]indexedName
	plain []indexedName
}

type indexedName struct {
	text []byte
	dot  int
	cand int
}

func (x *nameIndex) add(name string, cand int) {
	n := indexedName{text: []byte(name), dot: strings.LastIndexByte(name, '.'), cand: cand}
	if n.dot < 1 || n.dot == len(name)-1 {
		x.plain = append(x.plain, n)
		return
	}
	key := [2]byte{name[n.dot-1], name[n.dot+1]}
	x.byDot[key] = append(x.byDot[key], n)
}

func (x *nameIndex) match(raw []byte, hit func(cand int)) {
	for _, n := range x.plain {
		if bytes.Contains(raw, n.text) {
			hit(n.cand)
		}
	}
	for i := 1; i < len(raw)-1; i++ {
		next := bytes.IndexByte(raw[i:], '.')
		if next < 0 {
			return
		}
		i += next
		if i+1 >= len(raw) {
			return
		}
		for _, n := range x.byDot[[2]byte{raw[i-1], raw[i+1]}] {
			if i >= n.dot && bytes.HasPrefix(raw[i-n.dot:], n.text) {
				hit(n.cand)
			}
		}
	}
}

func readTextFile(dir, rel string) ([]byte, bool) {
	if skipContentExtRe.MatchString(rel) {
		return nil, false
	}
	full := filepath.Join(dir, rel)
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > junkMaxRefFileSize {
		return nil, false
	}
	raw, err := os.ReadFile(full)
	return raw, err == nil && bytes.IndexByte(raw, 0) < 0
}

// dropReferenced removes candidates whose filename appears in any other text file.
func dropReferenced(dir string, files []string, tracked map[string]bool, cands []junkCandidate) []junkCandidate {
	index := nameIndex{byDot: map[[2]byte][]indexedName{}}
	pending := 0
	for i, c := range cands {
		if !c.needRef {
			continue
		}
		pending++
		base := path.Base(c.finding.File)
		if c.finding.Kind == "agent-leftover" {
			index.add(c.finding.File, i)
			if !strings.Contains(base, ".") {
				continue
			}
		}
		index.add(base, i)
		if strings.Contains(base, " ") {
			index.add(strings.ReplaceAll(base, " ", "%20"), i)
		}
	}
	referenced := map[int]bool{}
	for _, rel := range files {
		if len(referenced) == pending {
			break
		}
		// Farmwork's own report lists junk by name, which must not count as a use.
		if rel == "_AUDIT/FARMHOUSE.md" {
			continue
		}
		raw, ok := readTextFile(dir, rel)
		if !ok {
			continue
		}
		index.match(raw, func(i int) {
			if cands[i].finding.File != rel && (tracked[rel] || !cands[i].trackedRefs) {
				referenced[i] = true
			}
		})
	}
	out := cands[:0:0]
	for i, c := range cands {
		if !referenced[i] {
			out = append(out, c)
		}
	}
	return out
}

// lastCommitTimes looks every file up in one git call, since one call per file takes
// minutes in a repo with a long history.
func lastCommitTimes(dir string, files []string) (map[string]time.Time, error) {
	times := map[string]time.Time{}
	if len(files) == 0 {
		return times, nil
	}
	args := append([]string{"--literal-pathspecs", "log", "-z", "--format=%x01%ct", "--name-only", "--no-renames", "--relative", "--"}, files...)
	out, err := gitOutput(dir, args...)
	if err != nil {
		return nil, err
	}
	var at time.Time
	for _, part := range strings.Split(string(out), "\x00") {
		part = strings.TrimLeft(part, "\n")
		if stamp, ok := strings.CutPrefix(part, "\x01"); ok {
			sec, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("unexpected git log output: %w", err)
			}
			at = time.Unix(sec, 0)
		} else if _, seen := times[part]; part != "" && !seen {
			times[part] = at
		}
	}
	return times, nil
}

// ScanJunk lists likely junk without touching anything. A name match is never enough:
// review files must also be unmentioned, old enough, and free of uncommitted edits.
func ScanJunk(cwd string) (JunkScanResult, error) {
	dir := ResolveProjectPath(cwd)
	res := JunkScanResult{Findings: []JunkFinding{}}
	var keep []string
	if m := ReadManifest(dir); m != nil {
		keep = m.Clean.Keep
	}

	tracked, editing := map[string]bool{}, map[string]bool{}
	if PathExists(filepath.Join(dir, ".git")) {
		var err error
		if tracked, err = gitFileSet(dir, "ls-files", "-z"); err != nil {
			return res, err
		}
		modified, err := gitFileSet(dir, "ls-files", "-z", "-m")
		if err != nil {
			return res, err
		}
		staged, err := gitFileSet(dir, "diff", "--cached", "--name-only", "--relative", "-z")
		if err != nil {
			return res, err
		}
		for _, set := range []map[string]bool{modified, staged} {
			for f := range set {
				editing[f] = true
			}
		}
	}

	files := ListTrackedFiles(dir)
	exists := make(map[string]bool, len(files))
	for _, f := range files {
		exists[f] = true
	}
	cands := []junkCandidate{}
	mods := map[string]time.Time{}
	for _, rel := range files {
		_, hit := classifyJunk(rel, 1, exists)
		neverCommitted := len(tracked) > 0 && !tracked[rel] && !strings.HasPrefix(rel, agentScratchDir+"/") &&
			!strings.HasPrefix(path.Base(rel), ".") && !junkKeepDirRe.MatchString(rel)
		if !hit && !neverCommitted && !strings.EqualFold(path.Ext(rel), ".md") {
			continue
		}
		if editing[rel] || matchesKeep(rel, keep) {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, rel))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if c, ok := classifyJunk(rel, info.Size(), exists); ok {
			cands = append(cands, c)
			mods[rel] = info.ModTime()
		} else if neverCommitted {
			cands = append(cands, junkCandidate{
				finding: JunkFinding{File: rel, Kind: "never-committed", Tier: JunkTierReview, Bytes: info.Size(), Reason: "Never committed, and no committed file mentions it"},
				minAge:  junkNoteMinAgeDays, needRef: true, trackedRefs: true,
			})
			mods[rel] = info.ModTime()
		}
	}
	leftovers, newest := scanAgentLeftovers(dir, tracked, keep)
	cands = append(cands, leftovers...)
	for rel, at := range newest {
		mods[rel] = at
	}

	cands = dropReferenced(dir, files, tracked, cands)
	committed := []string{}
	for _, c := range cands {
		if tracked[c.finding.File] {
			committed = append(committed, c.finding.File)
		}
	}
	commitTimes, err := lastCommitTimes(dir, committed)
	if err != nil {
		return res, err
	}
	docs, err := scanPlanningDocs(dir, files, tracked, editing, keep)
	if err != nil {
		return res, err
	}
	planned := map[string]bool{}
	for _, f := range docs {
		planned[f.File] = true
	}
	res.Findings = append(res.Findings, docs...)
	for _, c := range cands {
		f := c.finding
		last, ok := commitTimes[f.File]
		if !ok {
			last = mods[f.File]
		}
		f.AgeDays = daysSince(last)
		if f.AgeDays < c.minAge || planned[f.File] || insideAny(f.File, planned) {
			continue
		}
		res.Findings = append(res.Findings, f)
	}
	for _, f := range res.Findings {
		if f.Tier == JunkTierSafe {
			res.SafeCount++
		} else {
			res.ReviewCount++
		}
		res.TotalBytes += f.Bytes
	}
	sort.SliceStable(res.Findings, func(i, j int) bool {
		a, b := res.Findings[i], res.Findings[j]
		if a.Tier != b.Tier {
			return a.Tier == JunkTierSafe
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.File < b.File
	})
	res.Clean = len(res.Findings) == 0
	return res, nil
}

// Brief caps the file list so audits of messy repos stay cheap to read.
func (r JunkScanResult) Brief() JunkScanResult {
	if len(r.Findings) > junkAuditListLimit {
		r.Findings = r.Findings[:junkAuditListLimit]
		r.Truncated = true
	}
	return r
}

func (r JunkScanResult) Summary() string {
	if r.Clean {
		return "Clean"
	}
	return fmt.Sprintf("%d safe to clear · %d to review (%s, run `farmwork clean`)", r.SafeCount, r.ReviewCount, FormatBytes(r.TotalBytes))
}

func FormatBytes(n int64) string {
	switch {
	case n >= 1024*1024*1024:
		return fmt.Sprintf("%.1f GB", float64(n)/(1024*1024*1024))
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func compostRoot(dir string) (string, error) {
	home := strings.TrimSpace(os.Getenv("FARMWORK_HOME"))
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(userHome, ".farmwork")
	}
	dir = CanonicalPathWithMissing(dir)
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(home, "compost", fmt.Sprintf("%s-%x", filepath.Base(dir), sum[:4])), nil
}

func moveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if os.Rename(src, dst) == nil {
		return nil
	}
	// Rename fails across drives, so copy fully before removing the source.
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder that can't be moved to %s in one step, so it was left alone", src, filepath.Dir(dst))
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// CleanJunk moves junk out of the repo into ~/.farmwork/compost, where RestoreJunk can
// bring it back. With no paths it moves only safe files; review files must be named.
func CleanJunk(cwd string, paths []string) (CleanResult, error) {
	dir := ResolveProjectPath(cwd)
	res := CleanResult{Moved: []string{}}
	if _, err := AssertWritableV3(dir); err != nil {
		return res, err
	}
	scan, err := ScanJunk(dir)
	if err != nil {
		return res, err
	}
	found := map[string]JunkFinding{}
	for _, f := range scan.Findings {
		found[f.File] = f
	}

	picked := []JunkFinding{}
	if len(paths) == 0 {
		for _, f := range scan.Findings {
			if f.Tier == JunkTierSafe {
				picked = append(picked, f)
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range paths {
		rel := path.Clean(filepath.ToSlash(p))
		f, ok := found[rel]
		if !ok {
			return res, fmt.Errorf("%q is not in the junk list, so nothing was moved. Run `farmwork clean` to see the list", p)
		}
		if f.Kind == junkKindWorktree {
			return res, fmt.Errorf("%q is a git worktree, so nothing was moved. Check its branch, then run `git worktree remove %s`", p, rel)
		}
		if !seen[rel] {
			seen[rel] = true
			picked = append(picked, f)
		}
	}
	res.NeedsReview = scan.ReviewCount
	for _, f := range picked {
		if f.Tier == JunkTierReview {
			res.NeedsReview--
		}
	}
	if len(picked) == 0 {
		return res, nil
	}

	root, err := compostRoot(dir)
	if err != nil {
		return res, err
	}
	res.ID = time.Now().UTC().Format("20060102-150405.000000")
	res.CompostPath = filepath.Join(root, res.ID)
	manifest := compostManifest{Project: CanonicalPathWithMissing(dir), Date: TodayISO()}
	for _, f := range picked {
		manifest.Files = append(manifest.Files, f.File)
	}
	// The manifest goes first so an interrupted move can still be restored.
	if err := WriteJSONFile(filepath.Join(res.CompostPath, "manifest.json"), manifest); err != nil {
		return res, err
	}
	for _, f := range picked {
		if err := moveFile(filepath.Join(dir, f.File), filepath.Join(res.CompostPath, "files", f.File)); err != nil {
			return res, fmt.Errorf("stopped at %s after moving %d: %w", f.File, len(res.Moved), err)
		}
		res.Moved = append(res.Moved, f.File)
		res.Bytes += f.Bytes
	}
	return res, nil
}

// RestoreJunk puts a cleanup back (the latest when id is empty) and never overwrites.
func RestoreJunk(cwd, id string) (RestoreResult, error) {
	dir := ResolveProjectPath(cwd)
	res := RestoreResult{Restored: []string{}, Skipped: []string{}}
	root, err := compostRoot(dir)
	if err != nil {
		return res, err
	}
	if id == "" {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if e.IsDir() && e.Name() > id {
				id = e.Name()
			}
		}
		if id == "" {
			return res, fmt.Errorf("no cleanup to restore for this project")
		}
	}
	if id != filepath.Base(id) || strings.HasPrefix(id, "..") || id == "." {
		return res, fmt.Errorf("invalid cleanup id %q", id)
	}
	res.ID = id
	batch := filepath.Join(root, id)
	raw, err := os.ReadFile(filepath.Join(batch, "manifest.json"))
	if err != nil {
		return res, fmt.Errorf("cleanup %q not found", id)
	}
	var manifest compostManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return res, err
	}
	for _, rel := range manifest.Files {
		src, dst := filepath.Join(batch, "files", rel), filepath.Join(dir, rel)
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		if _, err := os.Lstat(dst); err == nil || !IsWithinRoot(dir, dst) {
			res.Skipped = append(res.Skipped, rel)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return res, err
		}
		if err := moveFile(src, dst); err != nil {
			return res, err
		}
		res.Restored = append(res.Restored, rel)
	}
	if len(res.Skipped) == 0 {
		return res, os.RemoveAll(batch)
	}
	return res, nil
}
