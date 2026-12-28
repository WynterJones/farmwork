package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

/* ============================================================================
   Justfile Command Runner Integration (https://just.systems)
   ============================================================================ */

var (
	justfileNames = []string{"justfile", "Justfile", ".justfile", ".Justfile"}
	justKeywords  = map[string]bool{
		"set": true, "alias": true, "export": true, "import": true, "mod": true, "unexport": true,
	}
	justSepRe        = regexp.MustCompile(`^[-=─═]{3,}`)
	justAttrRe       = regexp.MustCompile(`^\[([^\]]+)\]$`)
	justAssignRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*\s*:=`)
	justRecipeRe     = regexp.MustCompile(`^(@?)([A-Za-z_][A-Za-z0-9_-]*)([^:=]*):(.*)$`)
	justDocAttrRe    = regexp.MustCompile(`(?i)^doc\(["'](.+)["']\)$`)
	justPrivateRe    = regexp.MustCompile(`(?i)^private\b`)
	justDefaultRe    = regexp.MustCompile(`(?i)^default\b`)
	validJustNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	cleanPrefixRe    = regexp.MustCompile(`[^a-z0-9]`)
	safePrefixRe     = regexp.MustCompile(`[^a-z0-9-]`)
	nonAlnumTrimLead = regexp.MustCompile(`^#+\s*`)
)

type FoundJustfile struct {
	File     string
	FullPath string
}

type JustRecipe struct {
	Name        string   `json:"name"`
	Params      []string `json:"params"`
	Deps        []string `json:"deps"`
	Description string   `json:"description"`
	IsDefault   bool     `json:"isDefault"`
	IsPrivate   bool     `json:"isPrivate"`
	Line        int      `json:"line"`
}

type JustfileInfo struct {
	Installed       bool         `json:"installed"`
	Exists          bool         `json:"exists"`
	File            *string      `json:"file"`
	Path            *string      `json:"path"`
	Recipes         []JustRecipe `json:"recipes"`
	AllRecipesCount int          `json:"allRecipesCount"`
}

type InitJustfileResult struct {
	Created bool         `json:"created"`
	Skipped bool         `json:"skipped"`
	File    string       `json:"file"`
	Path    string       `json:"path,omitempty"`
	Recipes []JustRecipe `json:"recipes"`
}

type RunJustResult struct {
	Recipe     string `json:"recipe"`
	Command    string `json:"command"`
	Passed     bool   `json:"passed"`
	TimedOut   bool   `json:"timedOut,omitempty"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	Output     string `json:"output"`
}

func FindJustfile(cwd string) *FoundJustfile {
	dir := ResolveProjectPath(cwd)
	for _, name := range justfileNames {
		full := filepath.Join(dir, name)
		if IsFile(full) {
			return &FoundJustfile{File: name, FullPath: full}
		}
	}
	return nil
}

func ParseJustfileContent(content string) []JustRecipe {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	recipes := []JustRecipe{}
	pendingComment := ""
	pendingAttrs := []string{}

	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			pendingComment = ""
			pendingAttrs = nil
			continue
		}
		if strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			text := strings.TrimSpace(nonAlnumTrimLead.ReplaceAllString(trimmed, ""))
			if text != "" && !justSepRe.MatchString(text) {
				pendingComment = text
			}
			continue
		}
		if m := justAttrRe.FindStringSubmatch(trimmed); len(m) == 2 {
			pendingAttrs = append(pendingAttrs, strings.TrimSpace(m[1]))
			continue
		}
		if justAssignRe.MatchString(trimmed) {
			pendingComment = ""
			pendingAttrs = nil
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) > 0 && justKeywords[fields[0]] {
			pendingComment = ""
			pendingAttrs = nil
			continue
		}
		if m := justRecipeRe.FindStringSubmatch(trimmed); len(m) == 5 {
			rawDeps := m[4]
			if !strings.HasPrefix(rawDeps, "=") {
				name := m[2]
				rawParams := strings.TrimSpace(m[3])
				depsStr := strings.TrimSpace(rawDeps)
				isPrivate := strings.HasPrefix(name, "_")
				isDefault := false
				docAttr := ""
				for _, a := range pendingAttrs {
					if justPrivateRe.MatchString(a) {
						isPrivate = true
					}
					if justDefaultRe.MatchString(a) {
						isDefault = true
					}
					if dm := justDocAttrRe.FindStringSubmatch(a); len(dm) == 2 {
						docAttr = dm[1]
					}
				}
				desc := pendingComment
				if docAttr != "" {
					desc = docAttr
				}
				params := []string{}
				if rawParams != "" {
					params = strings.Fields(rawParams)
				}
				deps := []string{}
				if depsStr != "" {
					deps = strings.Fields(depsStr)
				}
				recipes = append(recipes, JustRecipe{
					Name:        name,
					Params:      params,
					Deps:        deps,
					Description: desc,
					IsDefault:   isDefault || (len(recipes) == 0 && !isPrivate),
					IsPrivate:   isPrivate,
					Line:        i + 1,
				})
			}
		}
		pendingComment = ""
		pendingAttrs = nil
	}
	return recipes
}

func DetectJustfile(cwd string) JustfileInfo {
	dir := ResolveProjectPath(cwd)
	found := FindJustfile(dir)
	installed := IsJustAvailable()
	if found == nil {
		return JustfileInfo{Installed: installed, Exists: false, Recipes: []JustRecipe{}}
	}
	raw, err := os.ReadFile(found.FullPath)
	if err != nil {
		return JustfileInfo{Installed: installed, Exists: false, Recipes: []JustRecipe{}}
	}
	all := ParseJustfileContent(string(raw))
	pub := make([]JustRecipe, 0, len(all))
	for _, r := range all {
		if !r.IsPrivate {
			pub = append(pub, r)
		}
	}
	f := found.File
	p := found.FullPath
	return JustfileInfo{
		Installed:       installed,
		Exists:          true,
		File:            &f,
		Path:            &p,
		Recipes:         pub,
		AllRecipesCount: len(all),
	}
}

func detectDevCommand(dir string, proj DetectedProject) string {
	if proj.Stack == "rails" {
		if PathExists(filepath.Join(dir, "bin", "dev")) {
			return "bin/dev"
		}
		return "bin/rails server"
	}
	pkgPath := filepath.Join(dir, "package.json")
	if raw, err := os.ReadFile(pkgPath); err == nil {
		var pkg packageJSON
		if json.Unmarshal(raw, &pkg) == nil {
			pm := DerefStr(proj.PackageManager)
			if pm == "" {
				pm = "npm"
			}
			if pkg.Scripts["dev"] != "" {
				return pm + " run dev"
			}
			if pkg.Scripts["start"] != "" {
				return pm + " run start"
			}
		}
	}
	if proj.Stack == "rust" {
		return "cargo run"
	}
	if proj.Stack == "go" {
		return "go run ."
	}
	return ""
}

func BuildStarterJustfile(cwd string, proj *DetectedProject) string {
	dir := ResolveProjectPath(cwd)
	var p DetectedProject
	if proj != nil {
		p = *proj
	} else {
		p = DetectProject(dir, false)
	}
	devCmd := detectDevCommand(dir, p)
	lines := []string{
		fmt.Sprintf("# %s — Maintained Justfile (https://just.systems)", p.ProjectName),
		"# Keep these recipes accurate whenever scripts or workflows evolve.",
		"",
		`set shell := ["bash", "-cu"]`,
		"set dotenv-load",
		"",
		"# Show all available recipes",
		"[default]",
		"help:",
		"    @just --list --unsorted",
		"",
	}
	if devCmd != "" {
		lines = append(lines, "# Start local development server", "dev:", "    "+devCmd, "")
	}
	if p.Commands.Lint != nil && *p.Commands.Lint != "" {
		lines = append(lines, "# Run linter / static checks", "lint:", "    "+*p.Commands.Lint, "")
	}
	if p.Commands.Test != nil && *p.Commands.Test != "" {
		lines = append(lines, "# Run automated test suite", "test:", "    "+*p.Commands.Test, "")
	}
	if p.Commands.Build != nil && *p.Commands.Build != "" {
		lines = append(lines, "# Build the project", "build:", "    "+*p.Commands.Build, "")
	}
	lines = append(lines,
		"# Run full quality & security verification gates",
		"check:",
		"    farmwork gates",
		"",
		"# Run deterministic secrets & dependency security scan",
		"security:",
		"    farmwork security",
		"",
		"# Refresh _AUDIT/FARMHOUSE.md and tend the Idea Garden",
		"audit:",
		"    farmwork audit",
		"",
		"# Show project health score & status",
		"status:",
		"    farmwork status",
		"",
		"# Open the Local Farm Viewer in your browser",
		"view:",
		"    farmwork view",
		"",
		"# Show unblocked Beads issues ready to work on",
		"ready:",
		"    bd ready",
		"",
		"# List open Beads issues",
		"issues:",
		"    bd list --status open",
		"",
		"# Snapshot Beads to .bleeds/backup/ (bd 0.60 saves every write to Dolt)",
		"sync:",
		"    bd backup",
		"",
	)
	return strings.Join(lines, "\n")
}

func InitJustfile(cwd string, force bool) (InitJustfileResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return InitJustfileResult{}, err
	}
	existing := FindJustfile(dir)
	if existing != nil && !force {
		info := DetectJustfile(dir)
		return InitJustfileResult{Created: false, Skipped: true, File: existing.File, Recipes: info.Recipes}, nil
	}
	fileName := "justfile"
	if existing != nil {
		fileName = existing.File
	}
	target := filepath.Join(dir, fileName)
	content := BuildStarterJustfile(dir, nil)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return InitJustfileResult{}, err
	}
	info := DetectJustfile(dir)
	return InitJustfileResult{Created: true, Skipped: false, File: fileName, Path: target, Recipes: info.Recipes}, nil
}

func RunJustRecipe(cwd, recipe string, args []string, timeoutMs int) (RunJustResult, error) {
	dir := ResolveProjectPath(cwd)
	clean := strings.TrimSpace(recipe)
	if strings.HasPrefix(clean, "_") {
		return RunJustResult{}, fmt.Errorf(`Private just recipe "%s" cannot be invoked.`, clean)
	}
	if !validJustNameRe.MatchString(clean) {
		return RunJustResult{}, fmt.Errorf(`Invalid just recipe name: "%s"`, recipe)
	}
	if !IsJustAvailable() {
		return RunJustResult{}, fmt.Errorf("`just` is not installed. Install from https://just.systems/man/en/")
	}
	info := DetectJustfile(dir)
	if !info.Exists {
		return RunJustResult{}, fmt.Errorf("No justfile found in this repository. Run `farmwork just --init` first.")
	}
	var matched *JustRecipe
	for i := range info.Recipes {
		if info.Recipes[i].Name == clean {
			matched = &info.Recipes[i]
			break
		}
	}
	if matched == nil {
		return RunJustResult{}, fmt.Errorf(`Recipe "%s" not found in %s.`, clean, DerefStr(info.File))
	}

	// Enforce declared parameter arity so extra args cannot smuggle another recipe
	hasVariadic := false
	for _, p := range matched.Params {
		if strings.HasPrefix(p, "*") || strings.HasPrefix(p, "+") {
			hasVariadic = true
			break
		}
	}
	if !hasVariadic && len(args) > len(matched.Params) {
		return RunJustResult{}, fmt.Errorf(`Recipe "%s" accepts at most %d argument(s), got %d.`, clean, len(matched.Params), len(args))
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return RunJustResult{}, fmt.Errorf(`Invalid argument "%s" for just recipe "%s" (option flags are not allowed).`, a, clean)
		}
	}

	if timeoutMs <= 0 {
		timeoutMs = 120000
	}
	// --one forbids invoking multiple recipes; -- stops option parsing before the recipe name
	cmdArgs := append([]string{"--one", "--", clean}, args...)
	displayArgs := append([]string{clean}, args...)
	exitCode, timedOut, combined, dur := RunProcessWithTimeout(dir, nil, timeoutMs, "just", cmdArgs...)
	outTail := tailLines(combined, 50)
	if timedOut {
		msg := fmt.Sprintf("[TIMED OUT after %dms]", timeoutMs)
		if outTail != "" {
			outTail = msg + "\n" + outTail
		} else {
			outTail = msg
		}
	}
	return RunJustResult{
		Recipe:     clean,
		Command:    "just " + strings.Join(displayArgs, " "),
		Passed:     !timedOut && exitCode == 0,
		TimedOut:   timedOut,
		ExitCode:   exitCode,
		DurationMs: dur,
		Output:     outTail,
	}, nil
}
