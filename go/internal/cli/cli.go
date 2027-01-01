package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"farmwork/internal/core"
)

const helpText = `Farmwork v3 — Agent-first standards, Bleeds, Justfile, MCP server, and local Farm Viewer

Usage:
  farmwork <command> [options]

Commands:
  init        Initialize Farmwork v3 (.farmwork.json, AGENTS.md, .mcp.json, justfile, .bleeds/, _AUDIT/, _PLANS/)
  status      Show deterministic project health, test count, checklists, and git state [--json] [--full]
  audit       Run a deterministic audit, tend the Idea Garden, and update _AUDIT/FARMHOUSE.md [--json]
  clean       List junk files, move them out of the repo, or put them back [--apply [FILES...]] [--restore [ID]] [--json]
  gates       Run detected lint, test, build, and security quality gates [--only ...] [--timeout SEC] [--json]
  security    Run deterministic secrets scan and stack dependency vulnerability audit [--skip-deps] [--json]
  beads       Show Bleeds issue summary and ready unblocked work (or initialize .bleeds/) [--init] [--json]
  checklist   Manage _AUDIT/CHECKLIST.md (list|add|complete|pending|skip|link) [--json]
  garden      Manage _AUDIT/GARDEN.md & COMPOST.md (list|plant|compost|tend) [--json]
  plan        Manage _PLANS/*.md (list|create|complete|to-beads) [--json]
  just        List maintained justfile recipes, run a recipe, or generate a starter justfile [--init] [--json]
  doctor      Diagnose Farmwork v3 configuration and setup health [--json]
  view [path] Open the Local Farm Viewer for a repo or folder [-p PORT] [--no-open]
  mcp         Start the Farmwork MCP server over stdio [--cwd PATH]

Options:
  -V, --version  Output the version number
  -h, --help     Display help
`

func writeJSONCompact(w io.Writer, v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintf(w, `{"error":%q}`+"\n", err.Error())
		return 1
	}
	_, _ = w.Write(append(b, '\n'))
	return 0
}

func expandEqArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			if idx := strings.IndexByte(a, '='); idx > 2 {
				out = append(out, a[:idx], a[idx+1:])
				continue
			}
		}
		out = append(out, a)
	}
	return out
}

func Run(rawArgs []string, in io.Reader, out, errOut io.Writer) int {
	args := expandEqArgs(rawArgs)
	if len(args) == 0 {
		fmt.Fprint(out, helpText)
		return 0
	}

	cmd := args[0]
	sub := args[1:]
	t := newTerm(out, errOut)

	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(out, helpText)
		return 0
	case "-V", "--version", "version":
		fmt.Fprintln(out, core.Version)
		return 0
	case "init":
		return runInit(sub, t)
	case "status":
		return runStatus(sub, t, out)
	case "audit":
		return runAuditCmd(sub, t, out)
	case "clean":
		return runCleanCmd(sub, t, out)
	case "gates":
		return runGatesCmd(sub, t, out)
	case "security":
		return runSecurityCmd(sub, t, out)
	case "beads":
		return runBeadsCmd(sub, t, out)
	case "checklist":
		return runChecklistCmd(sub, t, out)
	case "garden":
		return runGardenCmd(sub, t, out)
	case "plan":
		return runPlanCmd(sub, t, out)
	case "just":
		return runJustCmd(sub, t, out)
	case "doctor":
		return runDoctorCmd(sub, t, out)
	case "view":
		return runViewCmd(sub, t)
	case "mcp":
		return runMcpCmd(sub, in, out, errOut)
	default:
		fmt.Fprintf(errOut, "Unknown command: %s\nRun `farmwork --help` for usage.\n", cmd)
		return 1
	}
}

func runInit(args []string, t *term) int {
	var force, reinstall, useNpx, jsonMode bool
	includeMcp, includeJust, includeBeads := true, true, true
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-f", "--force":
			force = true
		case "--reinstall":
			reinstall = true
		case "--npx":
			useNpx = true
		case "-y", "--yes":
			// non-interactive default
		case "--no-mcp":
			includeMcp = false
		case "--no-justfile":
			includeJust = false
		case "--no-beads":
			includeBeads = false
		case "--json":
			jsonMode = true
		}
	}

	cwd, _ := os.Getwd()
	res, err := core.InitProject(cwd, core.InitOptions{
		Force:           force,
		Reinstall:       reinstall,
		UseNpx:          useNpx,
		IncludeMcp:      &includeMcp,
		IncludeJustfile: &includeJust,
		IncludeBeads:    &includeBeads,
	})
	if err != nil {
		if jsonMode {
			writeJSONCompact(t.out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		writeJSONCompact(t.out, res)
		if res.Blocked {
			return 1
		}
		return 0
	}

	t.banner(core.Version)
	t.header("FARMWORK INIT")
	if res.Blocked {
		t.warn(res.Message)
		return 1
	}
	t.section("Files Updated", "🌾")
	for _, f := range res.Created {
		t.status(f, true, "updated")
	}
	for _, f := range res.Skipped {
		t.dim("  • " + f + " (kept existing)")
	}
	if res.BeadsNote != nil {
		t.dim("  • Bleeds: " + *res.BeadsNote)
	}
	if res.Health != nil {
		t.section("Initial Health", "🚜")
		t.scoreBar("Score", res.Health.Score, 10)
	}
	return 0
}

func runStatus(args []string, t *term, out io.Writer) int {
	var jsonMode, full bool
	for _, a := range args {
		switch a {
		case "--json":
			jsonMode = true
		case "--full", "--verbose":
			full = true
		}
	}
	cwd, _ := os.Getwd()
	health := core.ComputeHealth(cwd, false)
	if jsonMode {
		if full {
			return writeJSONCompact(out, health)
		}
		return writeJSONCompact(out, core.CompactHealth(health))
	}

	t.banner(core.Version)
	t.header("STATUS · " + health.ProjectName)
	if !health.Initialized {
		t.warn("Farmwork is not initialized in this directory.")
		t.info("Run `farmwork init` to set up .farmwork.json, AGENTS.md, .mcp.json, and _AUDIT/.")
		return 0
	}
	if health.Install.IsLegacy {
		t.warn(fmt.Sprintf("Legacy Farmwork (%s) detected — read-only mode.", health.Install.Generation))
	}
	t.section("Overview", "🌾")
	t.kv("Stack", health.Stack)
	fwLabel := fmt.Sprintf("legacy (%s)", health.Install.Generation)
	if health.Install.Generation == "v3" {
		fwLabel = "v" + core.DerefStr(health.Install.Version)
	}
	t.kv("Farmwork", fwLabel)
	if health.Git.IsGitRepo {
		t.kv("Git", fmt.Sprintf("%s (%d uncommitted)", core.DerefStr(health.Git.Branch), health.Git.DirtyCount))
	} else {
		t.kv("Git", "not a git repo")
	}
	t.kv("Test Files", strconv.Itoa(health.Metrics.TestFiles))
	t.kv("Checklist", fmt.Sprintf("%d%% (%d/%d)", health.Metrics.ChecklistPercent, health.Metrics.ChecklistCompleted, health.Metrics.ChecklistActive))
	t.kv("Big Plans", fmt.Sprintf("%d/%d done", health.Metrics.BigPlansCompleted, health.Metrics.BigPlans))
	t.kv("Plans", fmt.Sprintf("%d/%d complete", health.Metrics.CompletedPlans, health.Metrics.TotalPlans))
	t.kv("Idea Garden", fmt.Sprintf("%d active (%d wilting), %d composted", health.Metrics.ActiveIdeas, health.Metrics.WiltingIdeas, health.Metrics.CompostedIdeas))
	if health.Beads.Initialized {
		t.kv("Bleeds", fmt.Sprintf("%d ready · %d open · %d closed", health.Beads.Summary.Ready, health.Beads.Summary.Open+health.Beads.Summary.InProgress, health.Beads.Summary.Closed))
	} else {
		t.kv("Bleeds", "not initialized")
	}
	if health.Justfile.Exists {
		t.kv("Justfile", fmt.Sprintf("%s (%d recipes)", core.DerefStr(health.Justfile.File), len(health.Justfile.Recipes)))
	} else {
		t.kv("Justfile", "none (run `farmwork just --init`)")
	}
	t.section("Health Score", "")
	t.scoreBar(health.Status, health.Score, 10)
	for _, item := range health.Breakdown {
		t.status(item.Label, item.Passed, fmt.Sprintf("%g/%g", item.Points, item.Max))
	}
	return 0
}

func runAuditCmd(args []string, t *term, out io.Writer) int {
	var jsonMode bool
	for _, a := range args {
		if a == "--json" {
			jsonMode = true
		}
	}
	cwd, _ := os.Getwd()
	res, err := core.RunAudit(cwd)
	if err != nil {
		if lerr, ok := core.IsLegacyError(err); ok {
			if jsonMode {
				writeJSONCompact(out, map[string]any{"error": lerr.Error(), "code": lerr.Code, "generation": lerr.Generation})
			} else {
				t.banner(core.Version)
				t.header("AUDIT · BLOCKED (LEGACY)")
				t.warn(lerr.Error())
			}
			return 1
		}
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	t.banner(core.Version)
	t.header("AUDIT · " + res.Health.ProjectName)
	t.scoreBar(res.Health.Status, res.Health.Score, 10)
	t.kv("Updated", "_AUDIT/FARMHOUSE.md")
	if len(res.GardenResult.Wilting) > 0 {
		t.warn("Wilting ideas (45-60d): " + strings.Join(res.GardenResult.Wilting, ", "))
	}
	if len(res.GardenResult.AutoComposted) > 0 {
		t.warn("Auto-composted (>60d): " + strings.Join(res.GardenResult.AutoComposted, ", "))
	}
	if !res.CodeQuality.Clean {
		t.section("State & Code Hygiene Signals", "")
		for _, f := range res.CodeQuality.OversizedFiles {
			t.warn(fmt.Sprintf("Oversized file: %s (%d lines > %d)", f.File, f.Lines, f.Limit))
		}
		for _, h := range res.CodeQuality.StateMachineHotspots {
			t.warn(fmt.Sprintf("State machine hotspot [%s]: %s — %s", h.Severity, h.File, h.Detail))
		}
		for _, d := range res.CodeQuality.DebugNoise {
			t.warn(fmt.Sprintf("Debug noise: %s:%d (%s)", d.File, d.Line, d.Type))
		}
	}
	t.kv("Junk Files", res.Junk.Summary())
	return 0
}

func runGatesCmd(args []string, t *term, out io.Writer) int {
	var only []string
	var timeoutMs int
	var jsonMode bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--only":
			if i+1 < len(args) {
				i++
				for _, p := range strings.Split(args[i], ",") {
					if s := strings.TrimSpace(p); s != "" {
						only = append(only, s)
					}
				}
			}
		case "--timeout":
			if i+1 < len(args) {
				i++
				if sec, err := strconv.ParseFloat(args[i], 64); err == nil && sec > 0 {
					timeoutMs = int(sec * 1000)
				}
			}
		case "--json":
			jsonMode = true
		}
	}
	cwd, _ := os.Getwd()
	res, err := core.RunGates(cwd, only, timeoutMs)
	if err != nil {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		writeJSONCompact(out, res)
		if !res.AllPassed {
			return 1
		}
		return 0
	}
	t.banner(core.Version)
	t.header("QUALITY GATES · " + res.ProjectName)
	for _, r := range res.Results {
		if r.Status == "skipped" {
			t.dim(fmt.Sprintf("• %s: skipped (no command configured)", r.Gate))
			continue
		}
		timing := fmt.Sprintf("%dms", r.DurationMs)
		if r.TimedOut {
			timing = fmt.Sprintf("TIMED OUT after %ds", r.TimeoutMs/1000)
		}
		t.status(fmt.Sprintf("%s (%s)", r.Gate, core.DerefStr(r.Command)), r.Status == "passed", timing)
		if r.Status == "failed" && r.Output != "" {
			fmt.Fprintf(out, "\n%s\n\n", r.Output)
		}
	}
	if !res.AllPassed {
		return 1
	}
	return 0
}

func runSecurityCmd(args []string, t *term, out io.Writer) int {
	var skipDeps, jsonMode bool
	for _, a := range args {
		switch a {
		case "--skip-deps":
			skipDeps = true
		case "--json":
			jsonMode = true
		}
	}
	cwd, _ := os.Getwd()
	res := core.RunSecurityScan(cwd, skipDeps, 0)
	if jsonMode {
		writeJSONCompact(out, res)
		if !res.Passed {
			return 1
		}
		return 0
	}
	t.banner(core.Version)
	t.header("SECURITY SCAN · " + res.ProjectName)
	t.section("Secrets & Sensitive Files", "")
	if len(res.SecretFindings) == 0 {
		t.status(fmt.Sprintf("Scanned %d files — no leaked secrets or committed .env/key files", res.FilesScanned), true, "")
	} else {
		for _, f := range res.SecretFindings {
			loc := f.File
			if f.Line != nil {
				loc = fmt.Sprintf("%s:%d", f.File, *f.Line)
			}
			t.status(fmt.Sprintf("%s: %s", f.Type, loc), false, f.Detail)
		}
	}
	if !res.Passed {
		return 1
	}
	return 0
}

func runBeadsCmd(args []string, t *term, out io.Writer) int {
	var doInit, jsonMode bool
	var prefix, action string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--init":
			doInit = true
		case "--prefix":
			if i+1 < len(args) {
				i++
				prefix = args[i]
			}
		case "--json":
			jsonMode = true
		default:
			if !strings.HasPrefix(args[i], "-") && action == "" {
				action = args[i]
			}
		}
	}
	cwd, _ := os.Getwd()
	if doInit || action == "init" {
		res, err := core.InitBeads(cwd, prefix)
		if err != nil {
			if jsonMode {
				writeJSONCompact(out, map[string]any{"error": err.Error()})
			} else {
				t.warn(err.Error())
			}
			return 1
		}
		if jsonMode {
			writeJSONCompact(out, res)
			if !res.Initialized {
				return 1
			}
			return 0
		}
		t.banner(core.Version)
		t.header("BEADS · INIT")
		msg := res.Reason
		if res.Created {
			msg = fmt.Sprintf("Initialized .bleeds/ (prefix: %s)", res.Prefix)
		}
		t.status(msg, res.Initialized, "")
		if !res.Initialized {
			return 1
		}
		return 0
	}

	if action == "" {
		action = "ready"
	}
	res, err := core.RunBeadsAction(cwd, core.BeadsActionOptions{Action: action})
	if err != nil {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	t.banner(core.Version)
	t.header("BEADS · PROJECT ISSUES")
	if rr, ok := res.(core.BeadsReadyResult); ok {
		if !rr.Initialized {
			t.warn("Bleeds is not initialized in this repository.")
			return 0
		}
		t.kv("Ready", strconv.Itoa(rr.Summary.Ready))
		t.kv("Open / Active", fmt.Sprintf("%d open · %d in progress · %d blocked", rr.Summary.Open, rr.Summary.InProgress, rr.Summary.Blocked))
		t.kv("Closed", strconv.Itoa(rr.Summary.Closed))
		t.section("Ready Work (Unblocked)", "🌾")
		if len(rr.Ready) == 0 {
			t.dim("  • No ready issues right now.")
		} else {
			for i, iss := range rr.Ready {
				if i >= 12 {
					break
				}
				t.info(fmt.Sprintf("[%s] (P%d %s) %s", iss.ID, iss.Priority, iss.IssueType, iss.Title))
			}
			if rr.Lanes != nil && (rr.Lanes.ParallelSafeCount >= 2 || len(rr.Lanes.Overlaps) > 0) {
				t.kv("Orchestration", rr.Lanes.Recommendation)
			}
		}
		return 0
	}
	return writeJSONCompact(out, res)
}
