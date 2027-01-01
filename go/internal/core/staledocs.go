package core

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	junkKindPlanningDoc = "stale-doc"
	maxShownMentions    = 3
)

var (
	planningDocRe    = regexp.MustCompile(`(?i)(^|[ _-])(prds?|hand-?offs?|kick-?off|roadmap|proposal|brief|plan|phase[ _-]?\d+)([ _-]|\.)`)
	handoffFolderRe  = regexp.MustCompile(`(?i)(^|[ _-])(prds?|hand-?offs?)([ _-]|$)`)
	prdFolderRe      = regexp.MustCompile(`(?i)(^|[ _-])prds?([ _-]|$)`)
	docsSiteConfigRe = regexp.MustCompile(`(?i)(sidebar|docusaurus|mkdocs|vitepress|(^|/)_meta\.|(^|/)(mint|docs)\.json$)`)
	genericDocRe     = regexp.MustCompile(`(?i)^(readme|index)\.`)
	docsFolderRe     = regexp.MustCompile(`(?i)^docs?$`)
	proseExtRe       = regexp.MustCompile(`(?i)\.(md|mdx|markdown|txt|rst|adoc)$`)
	installedDirRe   = regexp.MustCompile(`(^|/)(node_modules|vendor)/`)
	ignoreFileRe     = regexp.MustCompile(`^\.[a-z]*ignore$`)
	markdownExtRe    = regexp.MustCompile(`(?i)\.(md|mdx|markdown)$`)
	planningReasonOf = map[bool]string{
		false: "Old planning doc with no real edits lately",
		true:  "Old handoff folder with no real edits lately",
	}
)

// planningUnit is a PRD, handoff or similar that is judged, listed and moved as one thing:
// a single document, or one folder of a handoff with everything in it.
type planningUnit struct {
	rel    string
	parent string // the handoff folder this is a subfolder of, if any
	folder bool
	files  []string
}

// handoffRoot returns the handoff folder a file sits in. Only the top level and docs/ count,
// because deeper folders with such names are usually product features.
func handoffRoot(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) > 1 && handoffFolderRe.MatchString(parts[0]) {
		return parts[0]
	}
	if len(parts) > 2 && docsFolderRe.MatchString(parts[0]) && handoffFolderRe.MatchString(parts[1]) {
		return parts[0] + "/" + parts[1]
	}
	return ""
}

func isPlanningDoc(rel string) bool {
	if !markdownExtRe.MatchString(rel) || !planningDocRe.MatchString(path.Base(rel)) {
		return false
	}
	top, _, nested := strings.Cut(rel, "/")
	return !nested || docsFolderRe.MatchString(top)
}

// planningUnits groups files into units. A handoff folder is split by subfolder, since one
// handoff is often finished while the next is still in use.
func planningUnits(files []string) []planningUnit {
	byRoot := map[string][]string{}
	units := []planningUnit{}
	for _, rel := range files {
		if root := handoffRoot(rel); root != "" {
			byRoot[root] = append(byRoot[root], rel)
		} else if isPlanningDoc(rel) {
			units = append(units, planningUnit{rel: rel, files: []string{rel}})
		}
	}
	for root, members := range byRoot {
		subs, loose, hasDocs := map[string][]string{}, []string{}, false
		for _, rel := range members {
			hasDocs = hasDocs || markdownExtRe.MatchString(rel)
			if sub, _, nested := strings.Cut(strings.TrimPrefix(rel, root+"/"), "/"); nested {
				subs[sub] = append(subs[sub], rel)
			} else {
				loose = append(loose, rel)
			}
		}
		if !hasDocs {
			continue
		}
		// Files in a prds/ folder are separate documents, while a flat handoff is one thing.
		if len(subs) == 0 && !prdFolderRe.MatchString(path.Base(root)) {
			units = append(units, planningUnit{rel: root, folder: true, files: members})
			continue
		}
		for sub, inside := range subs {
			units = append(units, planningUnit{rel: root + "/" + sub, parent: root, folder: true, files: inside})
		}
		for _, rel := range loose {
			if markdownExtRe.MatchString(rel) {
				units = append(units, planningUnit{rel: rel, parent: root, files: []string{rel}})
			}
		}
	}
	return units
}

// scanPlanningDocs finds committed planning docs and handoff folders that have gone quiet.
// Other docs nearly always link to these, so a link is reported instead of hiding them.
// A mention in code, scripts or config still means the thing is in use.
func scanPlanningDocs(dir string, files []string, tracked, editing map[string]bool, keep []string) ([]JunkFinding, error) {
	units := []planningUnit{}
	for _, u := range planningUnits(files) {
		usable := !junkKeepDirRe.MatchString(u.rel+"/") && !matchesKeep(u.rel, keep)
		if !usable {
			continue
		}
		onDisk, ok := regularFiles(dir, u.rel)
		for _, rel := range onDisk {
			// Uncommitted work has no copy in git, so it keeps the whole unit off the list.
			// Checked on disk, because ignored files such as .env would move along unseen.
			if matchesKeep(rel, keep) || editing[rel] || !tracked[rel] && !osLeftoverRe.MatchString(path.Base(rel)) {
				ok = false
				break
			}
		}
		if ok && len(onDisk) > 0 {
			u.files = onDisk
			units = append(units, u)
		}
	}
	edited, err := lastRealEdits(dir, units)
	if err != nil {
		return nil, err
	}
	old := units[:0:0]
	for _, u := range units {
		if at, ok := edited[u.rel]; ok && daysSince(at) >= junkNoteMinAgeDays {
			old = append(old, u)
		}
	}
	mentions, inUse := planningMentions(dir, tracked, old)

	findings := []JunkFinding{}
	for _, u := range old {
		if inUse[u.rel] {
			continue
		}
		size, _, complete := measureTree(filepath.Join(dir, u.rel))
		if !complete {
			continue
		}
		f := JunkFinding{
			File: u.rel, Kind: junkKindPlanningDoc, Tier: JunkTierReview, Bytes: size,
			AgeDays: daysSince(edited[u.rel]), Reason: planningReasonOf[u.folder], Mentions: mentions[u.rel],
		}
		if n := len(f.Mentions); n > 0 {
			shown := "`" + strings.Join(f.Mentions[:min(n, maxShownMentions)], "`, `") + "`"
			if n > maxShownMentions {
				shown += fmt.Sprintf(" and %d more", n-maxShownMentions)
			}
			f.Reason += " (still mentioned in " + shown + ")"
		}
		findings = append(findings, f)
	}
	return findings, nil
}

func daysSince(at time.Time) int { return max(0, int(time.Since(at).Hours()/24)) }

// regularFiles lists everything in a unit, and refuses units that hold a symlink: those
// point at something elsewhere, so they aren't old copies of anything.
func regularFiles(dir, rel string) ([]string, bool) {
	found := []string{}
	err := filepath.WalkDir(filepath.Join(dir, rel), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fs.ErrInvalid
		}
		inside, err := filepath.Rel(dir, p)
		found = append(found, filepath.ToSlash(inside))
		return err
	})
	return found, err == nil
}

// lastRealEdits dates each file by when a tenth of its lines had changed, counting back
// from today, and each unit by its newest file. A repo-wide link fix would otherwise make a
// long-dead PRD look new.
func lastRealEdits(dir string, units []planningUnit) (map[string]time.Time, error) {
	edited := map[string]time.Time{}
	if len(units) == 0 {
		return edited, nil
	}
	unitOf, need, changed, done := map[string]string{}, map[string]int{}, map[string]int{}, map[string]bool{}
	args := []string{"--literal-pathspecs", "log", "-z", "--format=%x01%ct", "--numstat", "--no-renames", "--relative", "--"}
	for _, u := range units {
		unitOf[u.rel] = u.rel
		for _, rel := range u.files {
			if raw, err := os.ReadFile(filepath.Join(dir, rel)); err == nil {
				need[rel] = max(1, (bytes.Count(raw, []byte("\n"))+9)/10)
			}
		}
		args = append(args, u.rel)
	}
	out, err := gitOutput(dir, args...)
	if err != nil {
		return nil, err
	}
	var at time.Time
	for _, part := range strings.Split(string(out), "\x00") {
		part = strings.TrimLeft(part, "\n")
		if stamp, ok := strings.CutPrefix(part, "\x01"); ok {
			// The first numstat row can follow the date in the same NUL-separated part.
			stamp, rest, _ := strings.Cut(stamp, "\n")
			sec, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("unexpected git log output: %w", err)
			}
			at, part = time.Unix(sec, 0), strings.TrimLeft(rest, "\n")
		}
		cols := strings.SplitN(part, "\t", 3)
		if len(cols) != 3 || done[cols[2]] {
			continue
		}
		rel, unit := cols[2], ""
		for d := rel; d != "." && unit == ""; d = path.Dir(d) {
			unit = unitOf[d]
		}
		added, errA := strconv.Atoi(cols[0])
		removed, errR := strconv.Atoi(cols[1])
		changed[rel] += max(added, removed)
		// Binary files show "-" and deleted files have no size, so any change to them counts.
		if binary := errA != nil || errR != nil; binary || changed[rel] >= need[rel] {
			done[rel] = true
			if at.After(edited[unit]) {
				edited[unit] = at
			}
		}
	}
	return edited, nil
}

// planningMentions returns which docs mention each unit, and which units code relies on.
func planningMentions(dir string, tracked map[string]bool, units []planningUnit) (map[string][]string, map[string]bool) {
	mentions, inUse := map[string][]string{}, map[string]bool{}
	if len(units) == 0 {
		return mentions, inUse
	}
	// Any mention contains the first word of the unit's name, so one pass over a file's
	// words picks the few units worth a closer look.
	byWord, always := map[string][]int{}, []int{}
	underRoot := map[string][]string{}
	for i, u := range units {
		if word := firstWord(path.Base(u.rel)); word == "" {
			always = append(always, i)
		} else {
			byWord[word] = append(byWord[word], i)
		}
		if u.folder || u.parent != "" {
			underRoot[u.root()] = append(underRoot[u.root()], u.rel)
		}
	}
	for rel := range tracked {
		if rel == "_AUDIT/FARMHOUSE.md" || ignoreFileRe.MatchString(path.Base(rel)) || installedDirRe.MatchString(rel) {
			continue
		}
		if target, err := os.Readlink(filepath.Join(dir, rel)); err == nil {
			target = path.Join(path.Dir(rel), filepath.ToSlash(target))
			for _, u := range units {
				if target == u.rel || strings.HasPrefix(target, u.rel+"/") {
					inUse[u.rel] = true
				}
			}
			continue
		}
		raw, ok := readTextFile(dir, rel)
		if !ok {
			continue
		}
		maybe := map[int]bool{}
		for _, i := range always {
			maybe[i] = true
		}
		for start, i := -1, 0; i <= len(raw); i++ {
			if i < len(raw) && isNameByte(raw[i]) {
				if start < 0 {
					start = i
				}
			} else if start >= 0 {
				for _, u := range byWord[string(raw[start:i])] {
					maybe[u] = true
				}
				start = -1
			}
		}
		prose := proseExtRe.MatchString(rel)
		if !prose {
			for root, rels := range underRoot {
				if !mentionsWholeFolder(raw, root) {
					continue
				}
				for _, unit := range rels {
					if !strings.HasPrefix(rel, unit+"/") {
						inUse[unit] = true
					}
				}
			}
		}
		for i := range maybe {
			u := units[i]
			if rel == u.rel || u.folder && strings.HasPrefix(rel, u.rel+"/") || !u.mentionedIn(rel, raw, prose) {
				continue
			}
			if prose {
				mentions[u.rel] = append(mentions[u.rel], rel)
			} else {
				inUse[u.rel] = true
			}
		}
	}
	for _, m := range mentions {
		sort.Strings(m)
	}
	return mentions, inUse
}

func (u planningUnit) root() string {
	if u.parent != "" {
		return u.parent
	}
	return u.rel
}

func (u planningUnit) mentionedIn(rel string, raw []byte, prose bool) bool {
	base := path.Base(u.rel)
	if mentionsPath(raw, u.rel, anyUse) {
		return true
	}
	if near, err := filepath.Rel(path.Dir(rel), u.rel); err == nil {
		// A bare folder name in prose is often just a word, so there it needs a slash.
		use := anyUse
		if near = filepath.ToSlash(near); prose && u.folder && !strings.Contains(near, "/") {
			use = onlyInside
		}
		if mentionsPath(raw, near, use) {
			return true
		}
	}
	if !u.folder && !genericDocRe.MatchString(base) &&
		(mentionsPath(raw, base, anyUse) || mentionsPath(raw, strings.ReplaceAll(base, " ", "%20"), anyUse)) {
		return true
	}
	if prose {
		return false
	}
	// Docs sites list pages without the extension.
	if !u.folder && docsSiteConfigRe.MatchString(rel) && mentionsPath(raw, strings.TrimSuffix(base, path.Ext(base)), anyUse) {
		return true
	}
	return false
}

// mentionsWholeFolder reports code that names a handoff folder itself, since it may walk
// into every subfolder.
func mentionsWholeFolder(raw []byte, root string) bool {
	top, name, nested := strings.Cut(root, "/")
	return mentionsPath(raw, root, onlyItself) || nested && quoted(raw, top) && quoted(raw, name)
}

func quoted(raw []byte, name string) bool {
	return bytes.Contains(raw, []byte("'"+name+"'")) || bytes.Contains(raw, []byte(`"`+name+`"`))
}

func firstWord(name string) string {
	start := strings.IndexFunc(name, func(r rune) bool { return r < 128 && isNameByte(byte(r)) })
	if start < 0 {
		return ""
	}
	end := start
	for end < len(name) && isNameByte(name[end]) {
		end++
	}
	return name[start:end]
}

type pathUse int

const (
	anyUse     pathUse = iota
	onlyItself         // not followed by the name of something inside it
	onlyInside         // followed by a slash
)

// mentionsPath looks for a whole path, so `phase1` does not match `phase10` or `old-phase1`.
func mentionsPath(raw []byte, name string, use pathUse) bool {
	for from := 0; ; {
		i := bytes.Index(raw[from:], []byte(name))
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(name)
		from = start + 1
		if start > 0 && isNameByte(raw[start-1]) || end < len(raw) && isNameByte(raw[end]) {
			continue
		}
		slash := end < len(raw) && raw[end] == '/'
		if use == onlyInside && !slash || use == onlyItself && slash && end+1 < len(raw) && isNameByte(raw[end+1]) {
			continue
		}
		return true
	}
}

func isNameByte(b byte) bool {
	return b == '_' || b == '-' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
