package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type InitOptions struct {
	Force           bool
	Reinstall       bool
	ProjectName     string
	IncludeMcp      *bool
	IncludeJustfile *bool
	IncludeBeads    *bool
	UseNpx          bool
}

type InitResult struct {
	Blocked         bool          `json:"blocked"`
	Reason          string        `json:"reason,omitempty"`
	Generation      string        `json:"generation,omitempty"`
	Version         *string       `json:"version,omitempty"`
	Message         string        `json:"message,omitempty"`
	ReinstalledFrom *string       `json:"reinstalledFrom"`
	LegacyFiles     []string      `json:"legacyFiles"`
	ProjectName     string        `json:"projectName,omitempty"`
	Stack           string        `json:"stack,omitempty"`
	Commands        *Commands     `json:"commands,omitempty"`
	Created         []string      `json:"created,omitempty"`
	Skipped         []string      `json:"skipped,omitempty"`
	BeadsNote       *string       `json:"beadsNote"`
	Health          *HealthReport `json:"health,omitempty"`
}

type FarmDoc struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updatedAt"`
	Content   string `json:"content"`
}

type ScanFarmsResult struct {
	Root  string         `json:"root"`
	Farms []HealthReport `json:"farms"`
}

func buildStarterChecklist(name, stack string) string {
	stackSection := ""
	switch stack {
	case "mcp-node", "mcp-python":
		stackSection = `
## MCP Server Standards
- [ ] Zero stdout pollution on stdio transport (logs go to stderr only)
- [ ] All tool input schemas validated with strict types and clear descriptions
- [ ] Tool failures return structured ` + "`isError`" + ` responses without crashing the server
`
	case "vite-react", "next", "react", "vite", "static-web", "html":
		stackSection = `
## Frontend & UX
- [ ] Client environment variables properly scoped (no secrets exposed to browser bundle)
- [ ] Responsive layout & keyboard accessibility verified
- [ ] Error boundary, loading, and empty states handled cleanly
- [ ] Self-hosted Plausible analytics (` + "`stats.wynter.ai`" + `) added & registered via ` + "`wynter-analytics add <host>`" + ` (for ` + "`*.wynter.ai`" + ` sites)
`
	case "rails", "ruby":
		stackSection = `
## Rails & Backend
- [ ] Database migrations reversible and indexed for key query paths
- [ ] N+1 queries and unpermitted parameters checked on hot endpoints
- [ ] Static analysis (RuboCop / Brakeman) clean
- [ ] Self-hosted Plausible analytics (` + "`stats.wynter.ai`" + `) added & registered via ` + "`wynter-analytics add <host>`" + ` (for ` + "`*.wynter.ai`" + ` sites)
`
	}

	return fmt.Sprintf(`# Project Checklist

> Human-readable big-picture standards, **big plans**, and **future roadmap** for **%s** (`+"`%s`"+`). Keep concise (<=30 items) — granular execution tasks belong in Bleeds (`+"`.bleeds/`"+`). Use `+"`[x]`"+` done, `+"`[ ]`"+` pending, or `+"`[-]`"+` skipped (excluded from completion %%).

## Foundation
- [x] Farmwork v3 initialized (`+"`.farmwork.json`"+` & `+"`AGENTS.md`"+`)
- [ ] `+"`justfile`"+` maintained with accurate dev, lint, test, and build recipes
- [ ] Active agent tasks & dependencies tracked in Bleeds (`+"`bd ready`"+` / `+"`bd close`"+`)
- [ ] README documents local setup and architecture
- [ ] Environment variables documented in `+"`.env.example`"+`

## Quality & Testing
- [ ] Automated test suite runs cleanly via `+"`farmwork_gates`"+`
- [ ] Linter / static analysis passes with zero errors
- [ ] Production build succeeds cleanly
- [ ] Implicit state machines (boolean flag clusters, loose status strings) audited and modeled with native types/enums
%s
## Security & Shipping
- [ ] Secrets excluded via `+"`.gitignore`"+` and never committed
- [ ] Error handling & logging verified for production paths
- [ ] Deployment / release workflow verified

## Big Plans & Future Roadmap
<!-- Concise big plans & future roadmap items for humans. Link Bleeds epics with `+"`(beads: <id>)`"+`; keep granular task breakdowns in Bleeds. -->
`, name, stack, stackSection)
}

func InitProject(cwd string, opts InitOptions) (InitResult, error) {
	dir := ResolveProjectPath(cwd)
	install := DetectFarmworkInstall(dir)

	if install.IsLegacy && !opts.Reinstall {
		return InitResult{
			Blocked:     true,
			Reason:      "legacy",
			Generation:  install.Generation,
			Version:     install.Version,
			LegacyFiles: install.LegacyFiles,
			Message:     fmt.Sprintf("Past Farmwork (%s) installation detected. Farmwork v3 does not auto-update past projects. Run `farmwork init --reinstall` to explicitly reinstall v3 here.", install.Generation),
		}, nil
	}

	includeMcp := true
	if opts.IncludeMcp != nil {
		includeMcp = *opts.IncludeMcp
	}
	includeJust := true
	if opts.IncludeJustfile != nil {
		includeJust = *opts.IncludeJustfile
	}
	includeBeads := true
	if opts.IncludeBeads != nil {
		includeBeads = *opts.IncludeBeads
	}

	detected := DetectProject(dir, opts.Reinstall || opts.Force)
	name := strings.TrimSpace(opts.ProjectName)
	if name == "" {
		name = detected.ProjectName
	}
	today := TodayISO()

	if err := os.MkdirAll(filepath.Join(dir, "_AUDIT"), 0o755); err != nil {
		return InitResult{}, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "_PLANS"), 0o755); err != nil {
		return InitResult{}, err
	}

	created := []string{}
	skipped := []string{}

	writeManaged := func(relPath, content string, overwriteOnReinstall bool) error {
		full := filepath.Join(dir, relPath)
		shouldOverwrite := opts.Force || (opts.Reinstall && overwriteOnReinstall)
		if PathExists(full) && !shouldOverwrite {
			skipped = append(skipped, relPath)
			return nil
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
		created = append(created, relPath)
		return nil
	}

	// 1. .farmwork.json
	manifest := map[string]any{
		"version":        Version,
		"name":           name,
		"stack":          detected.Stack,
		"packageManager": detected.PackageManager,
		"commands":       detected.Commands,
	}
	// A forced rewrite must not drop the list of files the user protected.
	if clean, ok := ReadManifestRaw(dir)["clean"]; ok {
		manifest["clean"] = clean
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return InitResult{}, err
	}
	if err := writeManaged(".farmwork.json", string(mb)+"\n", true); err != nil {
		return InitResult{}, err
	}

	mcpServerEntry := map[string]any{"command": "npx", "args": []string{"-y", "farmwork", "mcp"}}
	if !opts.UseNpx && IsGlobalFarmworkV3Available() {
		mcpServerEntry = map[string]any{"command": "farmwork", "args": []string{"mcp"}}
	}

	fmtCmd := func(c *string) string {
		if c != nil && *c != "" {
			return "`" + *c + "`"
		}
		return "_not configured_"
	}

	// 2. Lean AGENTS.md (<50 lines)
	flagExamples := fmt.Sprintf("^%sLoading^/^%sError^/^%sSaving^", "is", "is", "is")
	agentsTpl := `# %s — Agent Instructions

Uses **Farmwork v3** (^.mcp.json^ → ^farmwork mcp^), **Bleeds** (^.bleeds/^), and a maintained **^justfile^**.

## Workflow Rules
1. **Checklists = Humans & Big Picture (^_AUDIT/CHECKLIST.md^):** Keep concise (<=30 items) so humans can scan standards, **big plans**, and **future plans** at a glance. When the user says "big plan" or mentions a future plan, add one concise item under ^## Big Plans & Future Roadmap^ and link its Bleeds epic (^beads: <id>^). NEVER put granular tasks in the checklist.
2. **Bleeds = Agents & Execution (^.bleeds/^):** Break active work into granular tasks and dependencies in Bleeds (^bd ready^ → claim → close, or ^farmwork_bleeds^). Graduate plan steps via ^farmwork_plan^ (^to-beads^), which links the Bleeds epic back to the checklist; closing that epic checks the item off.
3. **Plan first:** Save non-trivial specs to ^_PLANS/^ via ^farmwork_plan^ (^create^) and confirm before large edits.
4. **Maintain ^justfile^:** Run ^just --list^ / ^just check^; update ^justfile^ whenever scripts change.
5. **Explicit state machines:** Avoid boolean flag explosions (%s) and loose status strings. Model lifecycles with native language types/enums and guarded transitions — no state-machine library required.
6. **Verify before shipping:** Run ^farmwork_gates^ (lint, test, build, security), verify non-trivial diffs in a fresh read-only subagent, only parallelize strictly disjoint ^lanes^ (^farmwork://standards^), keep modules under 700 lines, preserve "why" comments, plant tangents in ^_AUDIT/GARDEN.md^, and refresh ^_AUDIT/FARMHOUSE.md^ with ^farmwork_audit^. Leave no stray screenshots, notes, logs, or backup copies behind (^farmwork_clean^).
7. **Wynter Analytics:** Any web app on ^wynter.ai^ / ^*.wynter.ai^ must include ^<script defer data-domain="<host>,all.wynter.ai" src="https://stats.wynter.ai/js/script.outbound-links.tagged-events.js"></script>^ in ^<head>^ (allowing ^https://stats.wynter.ai^ in CSP) and register ^<host>^ with ^wynter-analytics add <host>^.

## Commands (^%s^)
- **Justfile:** ^just --list^ · ^just check^ · ^just ready^
- **Lint:** %s
- **Test:** %s
- **Build:** %s

## MCP Tools (^farmwork^)
^farmwork_status^ · ^farmwork_audit^ (incl. lazy ^security^/^performance^/^accessibility^/^code-quality^ pillars) · ^farmwork_gates^ · ^farmwork_bleeds^ (agent tasks) · ^farmwork_checklist^ (human big plans & standards) · ^farmwork_just^ · ^farmwork_garden^ · ^farmwork_plan^
`
	agentsMd := strings.ReplaceAll(fmt.Sprintf(agentsTpl, name, flagExamples, detected.Stack, fmtCmd(detected.Commands.Lint), fmtCmd(detected.Commands.Test), fmtCmd(detected.Commands.Build)), "^", "`")
	if err := writeManaged("AGENTS.md", agentsMd, true); err != nil {
		return InitResult{}, err
	}

	// 3. CLAUDE.md
	claudeMd := fmt.Sprintf("# %s\n\nRead and follow [AGENTS.md](./AGENTS.md).\n", name)
	if err := writeManaged("CLAUDE.md", claudeMd, true); err != nil {
		return InitResult{}, err
	}

	// 4. .mcp.json (non-destructive merge)
	if includeMcp {
		mcpPath := filepath.Join(dir, ".mcp.json")
		mcpObj := map[string]any{"mcpServers": map[string]any{}}
		existed := false
		if raw, err := os.ReadFile(mcpPath); err == nil {
			existed = true
			var tmp map[string]any
			if json.Unmarshal(raw, &tmp) == nil && tmp != nil {
				mcpObj = tmp
			}
		}
		servers, ok := mcpObj["mcpServers"].(map[string]any)
		if !ok || servers == nil {
			servers = map[string]any{}
			mcpObj["mcpServers"] = servers
		}
		if _, hasFW := servers["farmwork"]; !hasFW || opts.Force || opts.Reinstall {
			servers["farmwork"] = mcpServerEntry
			if err := WriteJSONFile(mcpPath, mcpObj); err != nil {
				return InitResult{}, err
			}
			if existed {
				created = append(created, ".mcp.json (merged)")
			} else {
				created = append(created, ".mcp.json")
			}
		} else {
			skipped = append(skipped, ".mcp.json")
		}
	}

	// 5. _AUDIT/GARDEN.md
	gardenMd := fmt.Sprintf(`# Idea Garden

> Nursery for pre-plan ideas. Ideas age naturally: **Fresh** (0–44d), **Wilting** (45–60d), and **Auto-Composted** (>60d during `+"`farmwork_audit`"+`).

**Last Updated:** %s
**Active Ideas:** 0
**Wilting Ideas:** 0

---

## Ideas

_No ideas planted yet. Use `+"`farmwork_garden`"+` (`+"`action: \"plant\"`"+`) to plant an idea._

---

## Graduated to Plans

| Idea | Plan | Date |
|------|------|------|

---

## Implemented

| Idea | Plan | Completed |
|------|------|-----------|
`, today)
	if err := writeManaged("_AUDIT/GARDEN.md", gardenMd, false); err != nil {
		return InitResult{}, err
	}

	// 6. _AUDIT/CHECKLIST.md
	if err := writeManaged("_AUDIT/CHECKLIST.md", buildStarterChecklist(name, detected.Stack), false); err != nil {
		return InitResult{}, err
	}

	// 7. justfile
	if includeJust {
		existingJust := FindJustfile(dir)
		if existingJust != nil && !opts.Force {
			skipped = append(skipped, existingJust.File)
		} else {
			jfName := "justfile"
			if existingJust != nil {
				jfName = existingJust.File
			}
			projCopy := detected
			projCopy.ProjectName = name
			if err := os.WriteFile(filepath.Join(dir, jfName), []byte(BuildStarterJustfile(dir, &projCopy)), 0o644); err != nil {
				return InitResult{}, err
			}
			created = append(created, jfName)
		}
	}

	// 8. Bleeds (.bleeds/)
	var beadsNote *string
	if includeBeads {
		if PathExists(filepath.Join(dir, ".bleeds", "bleeds.db")) {
			skipped = append(skipped, ".bleeds/")
		} else if !IsBeadsAvailable() {
			beadsNote = StrPtr("Bleeds CLI (`bleeds` / `bd`) not installed")
		} else if !PathExists(filepath.Join(dir, ".git")) {
			beadsNote = StrPtr("Not a git repo yet — run `git init && bleeds init` to enable Bleeds task tracking")
		} else {
			bdRes, err := InitBeads(dir, "")
			if err != nil {
				beadsNote = StrPtr("Bleeds init skipped (" + err.Error() + ")")
			} else if bdRes.Created {
				created = append(created, ".bleeds/")
			}
		}
	}

	// 9. Initial audit
	hadFarmhouse := PathExists(filepath.Join(dir, "_AUDIT", "FARMHOUSE.md"))
	auditRes, err := RunAudit(dir)
	if err != nil {
		return InitResult{}, err
	}
	if hadFarmhouse {
		created = append(created, "_AUDIT/FARMHOUSE.md (refreshed)")
	} else {
		created = append(created, "_AUDIT/FARMHOUSE.md")
	}

	var reinstalledFrom *string
	if opts.Reinstall && install.IsLegacy {
		gen := install.Generation
		reinstalledFrom = &gen
	}
	cmds := detected.Commands
	h := auditRes.Health

	return InitResult{
		Blocked:         false,
		ReinstalledFrom: reinstalledFrom,
		LegacyFiles:     install.LegacyFiles,
		ProjectName:     name,
		Stack:           detected.Stack,
		Commands:        &cmds,
		Created:         created,
		Skipped:         skipped,
		BeadsNote:       beadsNote,
		Health:          &h,
	}, nil
}

/* ============================================================================
   Local Docs & Multi-Farm Folder Scanner (for Local Farm Viewer)
   ============================================================================ */

func CountFarmDocs(cwd string) int {
	dir := ResolveProjectPath(cwd)
	count := 0
	for _, rootDoc := range []string{"AGENTS.md", "CLAUDE.md", "README.md"} {
		if PathExists(filepath.Join(dir, rootDoc)) {
			count++
		}
	}
	if FindJustfile(dir) != nil {
		count++
	}
	for _, sub := range []string{"_AUDIT", "_PLANS", "_OFFICE", "_RESEARCH"} {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				count++
			}
		}
	}
	return count
}

func ReadFarmDocs(cwd string) []FarmDoc {
	dir := ResolveProjectPath(cwd)
	docs := []FarmDoc{}

	addFile := func(relPath, category string) {
		full := filepath.Join(dir, relPath)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			return
		}
		raw, err := ReadFileContained(dir, full)
		if err != nil {
			return
		}
		content := string(raw)
		title := filepath.Base(relPath)
		if m := h1TitleRe.FindStringSubmatch(content); len(m) == 2 {
			title = strings.TrimSpace(m[1])
		}
		docs = append(docs, FarmDoc{
			Path:      relPath,
			Name:      filepath.Base(relPath),
			Category:  category,
			Title:     title,
			UpdatedAt: info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
			Content:   content,
		})
	}

	for _, rootDoc := range []string{"AGENTS.md", "CLAUDE.md", "README.md"} {
		addFile(rootDoc, "Root")
	}
	if justFound := FindJustfile(dir); justFound != nil {
		if info, err := os.Stat(justFound.FullPath); err == nil {
			if raw, err := ReadFileContained(dir, justFound.FullPath); err == nil {
				docs = append(docs, FarmDoc{
					Path:      justFound.File,
					Name:      justFound.File,
					Category:  "Root",
					Title:     fmt.Sprintf("Justfile (%s)", justFound.File),
					UpdatedAt: info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
					Content:   "```makefile\n" + string(raw) + "\n```",
				})
			}
		}
	}

	scanDir := func(subDir, category string) {
		entries, err := os.ReadDir(filepath.Join(dir, subDir))
		if err != nil {
			return
		}
		names := []string{}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			addFile(subDir+"/"+name, category)
		}
	}

	scanDir("_AUDIT", "Audit")
	scanDir("_PLANS", "Plans")
	scanDir("_OFFICE", "Legacy Office")
	scanDir("_RESEARCH", "Legacy Research")

	return docs
}

func ScanFarms(rootDir string) ScanFarmsResult {
	root := ResolveProjectPath(rootDir)
	found := []HealthReport{}
	seen := map[string]bool{}

	tryAdd := func(dir string) bool {
		resolved := ResolveProjectPath(dir)
		if seen[resolved] {
			return false
		}
		if IsFarmworkProject(resolved) {
			seen[resolved] = true
			found = append(found, ComputeHealth(resolved, false))
			return true
		}
		return false
	}

	rootIsFarm := tryAdd(root)

	var scanChildren func(parent string, depth int)
	scanChildren = func(parent string, depth int) {
		if depth > 2 {
			return
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || IgnoredDirs[e.Name()] {
				continue
			}
			child := filepath.Join(parent, e.Name())
			if tryAdd(child) {
				continue
			}
			if depth < 2 && !PathExists(filepath.Join(child, ".git")) {
				scanChildren(child, depth+1)
			}
		}
	}

	if !rootIsFarm || !PathExists(filepath.Join(root, ".git")) {
		scanChildren(root, 1)
	}

	sort.Slice(found, func(i, j int) bool {
		return strings.ToLower(found[i].ProjectName) < strings.ToLower(found[j].ProjectName)
	})
	return ScanFarmsResult{Root: root, Farms: found}
}
