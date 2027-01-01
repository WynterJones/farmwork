package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const Version = "3.5.0-go"

var IgnoredDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	".bleeds":      true,
	".beads":       true,
	".blood":       true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".next":        true,
	".nuxt":        true,
	".svelte-kit":  true,
	"tmp":          true,
	"log":          true,
	"coverage":     true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	".cache":       true,
	"storage":      true,
}

var TestFilePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\.test\.[cm]?[jt]sx?$`),
	regexp.MustCompile(`(?i)\.spec\.[cm]?[jt]sx?$`),
	regexp.MustCompile(`(?i)_test\.rb$`),
	regexp.MustCompile(`(?i)_spec\.rb$`),
	regexp.MustCompile(`(?i)_test\.go$`),
	regexp.MustCompile(`(?i)(?:^|_)tests?\.blood$`),
	regexp.MustCompile(`(?i)^test_.*\.py$`),
	regexp.MustCompile(`(?i)_test\.py$`),
	regexp.MustCompile(`(?i)_test\.rs$`),
}

var legacyV1AuditFiles = []string{"KNIP.md", "TESTS.md"}

type PillarMeta struct {
	Key         string `json:"key"`
	File        string `json:"file"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

var PillarAuditOrder = []string{"security", "performance", "accessibility", "code-quality"}

var PillarAudits = map[string]PillarMeta{
	"security": {
		Key:         "security",
		File:        "SECURITY.md",
		Title:       "Security Audit",
		Description: "OWASP posture, secrets hygiene, and dependency vulnerabilities",
	},
	"performance": {
		Key:         "performance",
		File:        "PERFORMANCE.md",
		Title:       "Performance Audit",
		Description: "Speed, bundle size, queries, rendering, and runtime efficiency",
	},
	"accessibility": {
		Key:         "accessibility",
		File:        "ACCESSIBILITY.md",
		Title:       "Accessibility Audit",
		Description: "WCAG 2.1 AA semantics, keyboard navigation, and contrast",
	},
	"code-quality": {
		Key:         "code-quality",
		File:        "CODE_QUALITY.md",
		Title:       "Code Quality Audit",
		Description: "Modularity, state machines (explicit & implicit), error handling, and dead code",
	},
}

type InstallInfo struct {
	Generation  string   `json:"generation"`
	Version     *string  `json:"version"`
	IsLegacy    bool     `json:"isLegacy"`
	LegacyFiles []string `json:"legacyFiles"`
}

type LegacyFarmworkError struct {
	Dir         string
	Code        string
	Generation  string
	LegacyFiles []string
}

func (e *LegacyFarmworkError) Error() string {
	return fmt.Sprintf(
		`Legacy Farmwork (%s) detected in "%s". Farmwork v3 does not auto-update past projects. Run `+"`farmwork init --reinstall`"+` inside that repo if you want to reinstall v3.`,
		e.Generation, e.Dir,
	)
}

func IsLegacyError(err error) (*LegacyFarmworkError, bool) {
	var lerr *LegacyFarmworkError
	if errors.As(err, &lerr) {
		return lerr, true
	}
	return nil, false
}

func Plural(n int, singular string, pluralWord ...string) string {
	p := singular + "s"
	if len(pluralWord) > 0 && pluralWord[0] != "" {
		p = pluralWord[0]
	}
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, p)
}

const FarmworkStandardsMD = `# Farmwork v3 Agent Standards

> Living operational contract for any AI coding agent (Claude Code, Gemini CLI, Codex, Cursor, Antigravity) keeping small, fast projects clean and out of Trash Mountain.

## Core Principles
1. **Checklists = Humans & Big Picture (` + "`_AUDIT/CHECKLIST.md`" + `)** — Keep checklists concise (<=30 items) so a person can scan project health, **big plans**, and **future plans** at a glance. When the user says "big plan" or mentions a future plan, add one concise item under ` + "`## Big Plans & Future Roadmap`" + ` and link its Bleeds epic (` + "`beads: <id>`" + `) when work begins. NEVER dump granular tasks or let checklists grow into 100–200+ items.
2. **Bleeds = Agents & Granular Execution (` + "`.bleeds/`" + `)** — Agents break big plans into granular tasks, subtasks, and dependencies inside Bleeds (` + "`bleeds`" + ` / ` + "`bd`" + ` or ` + "`farmwork_bleeds`" + `: ` + "`ready`" + ` → ` + "`claim`" + ` → ` + "`close`" + ` → ` + "`backup`" + `). Graduate plan steps via ` + "`farmwork_plan`" + ` (` + "`action: \"to-beads\"`" + `), which creates the epic + child tasks and links the epic back to the checklist (closing that epic checks the item off).
3. **Plan Before Non-Trivial Code** — Save high-level specs to ` + "`_PLANS/<FEATURE_NAME>.md`" + ` via ` + "`farmwork_plan`" + ` (` + "`action: \"create\"`" + `) and confirm before large edits.
4. **Use & Maintain the ` + "`justfile`" + `** — Prefer ` + "`just`" + ` recipes (` + "`just --list`" + `, ` + "`just check`" + `, ` + "`just test`" + `, ` + "`just dev`" + `). Update ` + "`justfile`" + ` in the same change whenever scripts evolve.
5. **Make Invalid States Unrepresentable** — Audit explicit and implicit state machines (boolean flag clusters like ` + "`isLoading`" + `/` + "`isError`" + `, loose status strings mutated across files). Refactor using **native language constructs first** (TS discriminated unions, Rails enums + guarded methods, Rust/Python/Go enums) — don't add a state-machine library unless genuinely needed.
6. **Keep Modules Small & Honest** — Split files before they turn into monoliths (>700 lines), remove dead code and debug noise, and preserve comments that explain *why* a non-obvious decision exists.
7. **Verify Gates Before Shipping** — Run ` + "`farmwork_gates`" + ` (lint, test, build, security) on the current commit before claiming work is done.
8. **Keep ` + "`AGENTS.md`" + ` Lean & Capture Tangents** — Keep repo instructions concise (<180 lines) and plant out-of-scope ideas in ` + "`_AUDIT/GARDEN.md`" + ` (` + "`farmwork_garden`" + `) instead of expanding the current diff.
9. **Leave No Junk Behind** — Keep screenshots, one-off notes, logs, and backup copies out of the repo. Run ` + "`farmwork_clean`" + ` (` + "`action: \"list\"`" + `), open each review file before judging it, and only move the ones the user agrees to. Everything moved can be restored.

## Agent Orchestration Contracts (Single-Thread by Default)
1. **Default to 1 Thread:** Keep small bug fixes, tight edits, and sequential/coupled tasks in a single thread. Parallelizing coupled steps or editing overlapping files degrades accuracy.
2. **Builder + Verifier (Pattern 1):** For non-trivial changes, separate writing from review — invoke a fresh, read-only verifier subagent (` + "`verify`" + ` / ` + "`ship`" + ` prompts) to check ` + "`git diff`" + ` against ` + "`_PLANS/<SLUG>.md`" + ` alongside ` + "`farmwork_gates`" + `.
3. **Split Work into Lanes (Pattern 2):** When a plan spans truly independent folders/modules, declare disjoint ` + "`lanes`" + ` (` + "`name`" + `, ` + "`paths`" + `, ` + "`steps`" + `) in ` + "`farmwork_plan`" + `, check ` + "`farmwork_bleeds`" + ` (` + "`action: \"ready\"`" + `) for ` + "`parallelSafeGroups`" + ` before fanning out, and run an integration pass + ` + "`farmwork_gates`" + ` after merge.
4. **Team of Reviewers (Pattern 5):** For large changes or deep audits, run 4 parallel read-only single-lens reviewers (` + "`security`" + `, ` + "`performance`" + `, ` + "`accessibility`" + `, ` + "`code-quality`" + `) via ` + "`inspect`" + ` so each saves its own ` + "`_AUDIT/<PILLAR>.md`" + `.
`

func TodayISO() string {
	return time.Now().UTC().Format("2006-01-02")
}

var nonAlnumUpperRe = regexp.MustCompile(`[^A-Z0-9]+`)

func SlugifyPlan(title string) string {
	s := strings.TrimSpace(title)
	if s == "" {
		s = "UNTITLED"
	}
	s = strings.ToUpper(s)
	s = nonAlnumUpperRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return "UNTITLED"
	}
	return s
}

func DaysBetween(dateStr string, refTime ...time.Time) int {
	if strings.TrimSpace(dateStr) == "" {
		return 0
	}
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(dateStr))
	if err != nil {
		return 0
	}
	ref := time.Now().UTC()
	if len(refTime) > 0 {
		ref = refTime[0].UTC()
	}
	refUTC := time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, time.UTC)
	diff := int(refUTC.Sub(parsed.UTC()).Hours() / 24)
	if diff < 0 {
		return 0
	}
	return diff
}

func ResolveProjectPath(projectPath string) string {
	if strings.TrimSpace(projectPath) == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "."
		}
		return wd
	}
	abs, err := filepath.Abs(projectPath)
	if err != nil {
		return projectPath
	}
	return abs
}

func PathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func IsFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func IsFarmworkProject(cwd string) bool {
	return PathExists(filepath.Join(cwd, ".farmwork.json")) ||
		PathExists(filepath.Join(cwd, "_AUDIT", "FARMHOUSE.md"))
}

type Commands struct {
	Test  *string `json:"test"`
	Build *string `json:"build"`
	Lint  *string `json:"lint"`
}

type Limits struct {
	MaxChecklistItems int `json:"maxChecklistItems,omitempty"`
	MaxFileLines      int `json:"maxFileLines,omitempty"`
}

type CleanConfig struct {
	Keep []string `json:"keep,omitempty"`
}

type GateSummary struct {
	Date          string            `json:"date"`
	CommitSha     *string           `json:"commitSha"`
	AllPassed     bool              `json:"allPassed"`
	AnyTimedOut   bool              `json:"anyTimedOut"`
	TimedOutGates []string          `json:"timedOutGates"`
	RanCount      int               `json:"ranCount"`
	PassedCount   int               `json:"passedCount"`
	Gates         map[string]string `json:"gates"`
	CommitsSince  *int              `json:"commitsSince,omitempty"`
	Stale         *bool             `json:"stale,omitempty"`
}

type Manifest struct {
	Version        string         `json:"version"`
	Name           string         `json:"name,omitempty"`
	ProjectName    string         `json:"projectName,omitempty"`
	Stack          string         `json:"stack,omitempty"`
	PackageManager *string        `json:"packageManager"`
	Commands       *Commands      `json:"commands,omitempty"`
	Limits         Limits         `json:"limits,omitempty"`
	Clean          CleanConfig    `json:"clean,omitempty"`
	LastGates      *GateSummary   `json:"lastGates,omitempty"`
	GateTimeoutMs  *float64       `json:"gateTimeoutMs,omitempty"`
	GateTimeoutSec *float64       `json:"gateTimeoutSec,omitempty"`
	GateTimeouts   map[string]any `json:"gateTimeouts,omitempty"`
}

func ReadManifest(cwd string) *Manifest {
	manifestPath := filepath.Join(cwd, ".farmwork.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	return &m
}

func ReadManifestRaw(cwd string) map[string]any {
	manifestPath := filepath.Join(cwd, ".farmwork.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	return m
}

func WriteJSONFile(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

func StrPtr(s string) *string {
	return &s
}

func DerefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func BoolPtr(b bool) *bool {
	return &b
}

func IntPtr(n int) *int {
	return &n
}

func isV3Version(v string) bool {
	return strings.HasPrefix(v, "3.")
}

func DetectFarmworkInstall(cwd string) InstallInfo {
	dir := ResolveProjectPath(cwd)
	manifest := ReadManifest(dir)
	legacyFiles := []string{}

	if PathExists(filepath.Join(dir, "_OFFICE")) {
		legacyFiles = append(legacyFiles, "_OFFICE/")
	}
	if PathExists(filepath.Join(dir, "_RESEARCH")) {
		legacyFiles = append(legacyFiles, "_RESEARCH/")
	}
	if PathExists(filepath.Join(dir, ".claude", "agents", "the-farmer.md")) {
		legacyFiles = append(legacyFiles, ".claude/agents/")
	}
	if PathExists(filepath.Join(dir, ".claude", "commands", "audit.md")) {
		legacyFiles = append(legacyFiles, ".claude/commands/")
	}
	for _, f := range legacyV1AuditFiles {
		if PathExists(filepath.Join(dir, "_AUDIT", f)) {
			legacyFiles = append(legacyFiles, "_AUDIT/"+f)
		}
	}

	if manifest != nil && isV3Version(manifest.Version) {
		v := manifest.Version
		return InstallInfo{Generation: "v3", Version: &v, IsLegacy: false, LegacyFiles: legacyFiles}
	}

	if manifest != nil {
		v := manifest.Version
		if v == "" {
			v = "1.x"
		}
		files := append([]string{".farmwork.json (legacy)"}, legacyFiles...)
		return InstallInfo{Generation: "v1", Version: &v, IsLegacy: true, LegacyFiles: files}
	}

	hasFarmhouse := PathExists(filepath.Join(dir, "_AUDIT", "FARMHOUSE.md"))
	hasLegacyClaude := PathExists(filepath.Join(dir, ".claude", "commands", "audit.md")) ||
		PathExists(filepath.Join(dir, ".claude", "agents", "the-farmer.md"))
	hasV1Dirs := PathExists(filepath.Join(dir, "_OFFICE")) || PathExists(filepath.Join(dir, "_RESEARCH"))

	if hasFarmhouse || hasLegacyClaude || hasV1Dirs {
		hasAuditLegacy := false
		for _, f := range legacyFiles {
			if strings.HasPrefix(f, "_AUDIT/") {
				hasAuditLegacy = true
				break
			}
		}
		gen := "v2"
		if hasV1Dirs || hasAuditLegacy {
			gen = "v1"
		}
		return InstallInfo{Generation: gen, Version: StrPtr(gen), IsLegacy: true, LegacyFiles: legacyFiles}
	}

	return InstallInfo{Generation: "none", Version: nil, IsLegacy: false, LegacyFiles: []string{}}
}

func AssertWritableV3(cwd string) (InstallInfo, error) {
	dir := ResolveProjectPath(cwd)
	install := DetectFarmworkInstall(dir)
	if install.IsLegacy {
		return install, &LegacyFarmworkError{
			Dir:         dir,
			Code:        "LEGACY_FARMWORK",
			Generation:  install.Generation,
			LegacyFiles: install.LegacyFiles,
		}
	}
	return install, nil
}

func IsGlobalFarmworkV3Available() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "farmwork", "--version").Output()
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(string(out)), "3.")
}

func IsJustAvailable() bool {
	_, err := exec.LookPath("just")
	return err == nil
}

func ResolveBbeadsBinary() (string, bool) {
	if envBin := strings.TrimSpace(os.Getenv("BLEEDS_BIN")); envBin != "" {
		if IsFile(envBin) {
			return envBin, true
		}
	}
	if envBin := strings.TrimSpace(os.Getenv("BBEADS_BIN")); envBin != "" {
		if IsFile(envBin) {
			return envBin, true
		}
	}
	if p, err := exec.LookPath("bleeds"); err == nil {
		return p, true
	}
	if p, err := exec.LookPath("bbeads"); err == nil {
		return p, true
	}
	return "", false
}

func IsBbeadsAvailable() bool {
	_, ok := ResolveBbeadsBinary()
	return ok
}

func IsBdAvailable() bool {
	_, err := exec.LookPath("bd")
	return err == nil
}

func IsBeadsAvailable() bool {
	return IsBbeadsAvailable() || IsBdAvailable()
}

func ListTrackedFiles(cwd string) []string {
	dir := ResolveProjectPath(cwd)
	if PathExists(filepath.Join(dir, ".git")) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err == nil && len(out) > 0 {
			entries := bytes.Split(out, []byte{0})
			files := make([]string, 0, len(entries))
			for _, raw := range entries {
				rel := string(raw)
				if rel == "" {
					continue
				}
				ignored := false
				for _, part := range strings.Split(rel, "/") {
					if IgnoredDirs[part] {
						ignored = true
						break
					}
				}
				if !ignored {
					files = append(files, rel)
				}
			}
			if len(files) > 0 {
				return files
			}
		}
	}

	files := []string{}
	var walk func(current, relBase string, depth int)
	walk = func(current, relBase string, depth int) {
		if depth > 6 || len(files) > 1500 {
			return
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if IgnoredDirs[entry.Name()] {
				continue
			}
			rel := entry.Name()
			if relBase != "" {
				rel = relBase + "/" + entry.Name()
			}
			full := filepath.Join(current, entry.Name())
			if entry.IsDir() {
				walk(full, rel, depth+1)
			} else if entry.Type().IsRegular() {
				files = append(files, rel)
			}
		}
	}
	walk(dir, "", 0)
	return files
}

var ErrSymlinkEscape = errors.New("symlink escapes repository root")

// CanonicalPathWithMissing resolves symlinks on the deepest existing ancestor of p,
// then joins the remaining clean non-existent trailing path segments.
func CanonicalPathWithMissing(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if realP, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realP)
	}
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		base := filepath.Base(cur)
		if parent == cur {
			break
		}
		tail = append(tail, base)
		cur = parent
		if realAnc, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, realAnc)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...))
		}
	}
	return filepath.Clean(abs)
}

func IsWithinRoot(rootDir, targetPath string) bool {
	root := CanonicalPathWithMissing(rootDir)
	target := CanonicalPathWithMissing(targetPath)
	return target == root || strings.HasPrefix(target, root+string(filepath.Separator))
}

func ReadFileContained(rootDir, fullPath string) ([]byte, error) {
	if !IsWithinRoot(rootDir, fullPath) {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkEscape, fullPath)
	}
	return os.ReadFile(fullPath)
}

type boundedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.max <= 0 {
		return b.buf.Write(p)
	}
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

// RunProcessWithTimeout spawns a child in its own process group (Setpgid: true),
// kills the ENTIRE process group with SIGKILL on timeout, and bounds pipe wait/size
// so orphaned grandchildren can never hang the caller.
func RunProcessWithTimeout(dir string, env []string, timeoutMs int, name string, args ...string) (int, bool, string, int64) {
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	start := time.Now()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 250 * time.Millisecond

	out := &boundedBuffer{max: 4 * 1024 * 1024}
	cmd.Stdout = out
	cmd.Stderr = out

	if err := cmd.Start(); err != nil {
		return 1, false, err.Error(), time.Since(start).Milliseconds()
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var runErr error
	timedOut := false
	select {
	case runErr = <-done:
	case <-ctx.Done():
		timedOut = true
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		select {
		case runErr = <-done:
		case <-time.After(500 * time.Millisecond):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			runErr = ctx.Err()
		}
	}

	dur := time.Since(start).Milliseconds()
	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	return exitCode, timedOut, strings.TrimSpace(out.buf.String()), dur
}
