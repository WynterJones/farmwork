package core

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type AuditResult struct {
	Health        HealthReport          `json:"health"`
	GardenResult  TendGardenResult      `json:"gardenResult"`
	CodeQuality   CodeQualityScanResult `json:"codeQuality"`
	Junk          JunkScanResult        `json:"junk"`
	FarmhousePath string                `json:"farmhousePath"`
}

type GateResult struct {
	Gate       string  `json:"gate"`
	Status     string  `json:"status"`
	ExitCode   *int    `json:"exitCode,omitempty"`
	Signal     *string `json:"signal,omitempty"`
	TimedOut   bool    `json:"timedOut"`
	TimeoutMs  int     `json:"timeoutMs,omitempty"`
	Command    *string `json:"command"`
	DurationMs int64   `json:"durationMs"`
	Output     string  `json:"output"`
}

type GatesRunResult struct {
	ProjectName   string       `json:"projectName"`
	Stack         string       `json:"stack"`
	AllPassed     bool         `json:"allPassed"`
	AnyTimedOut   bool         `json:"anyTimedOut"`
	TimedOutGates []string     `json:"timedOutGates"`
	Summary       GateSummary  `json:"summary"`
	Results       []GateResult `json:"results"`
}

func RunAudit(cwd string) (AuditResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return AuditResult{}, err
	}
	gardenResult, err := TendGarden(dir)
	if err != nil {
		return AuditResult{}, err
	}
	health := ComputeHealth(dir, true)
	codeQuality := RunCodeQualityScan(dir, 0, true, 0)
	junk, err := ScanJunk(dir)
	if err != nil {
		return AuditResult{}, err
	}
	today := TodayISO()
	farmhousePath := filepath.Join(dir, "_AUDIT", "FARMHOUSE.md")

	var existingRows []string
	if raw, err := os.ReadFile(farmhousePath); err == nil {
		existingRows = extractAuditHistoryRows(string(raw))
	}

	bits := []string{
		fmt.Sprintf("Score %g/10", health.Score),
		Plural(health.Metrics.TestFiles, "test"),
		fmt.Sprintf("%d%% checklist", health.metricsChecklistPct()),
		fmt.Sprintf("%d/%d plans", health.Metrics.CompletedPlans, health.Metrics.TotalPlans),
	}
	if len(gardenResult.AutoComposted) > 0 {
		bits = append(bits, fmt.Sprintf("auto-composted %d", len(gardenResult.AutoComposted)))
	}
	newRow := fmt.Sprintf("| %s | %s |", today, strings.Join(bits, " · "))
	rows := existingRows
	if len(rows) == 0 || rows[0] != newRow {
		rows = append([]string{newRow}, rows...)
	}
	if len(rows) > 15 {
		rows = rows[:15]
	}

	bRows := make([]string, 0, len(health.Breakdown))
	for _, b := range health.Breakdown {
		icon := "⚠️"
		if b.Passed {
			icon = "✅"
		}
		bRows = append(bRows, fmt.Sprintf("| %s %s | %g / %g |", icon, b.Label, b.Points, b.Max))
	}

	hotspotSummary := fmt.Sprintf("Clean (%d source files — 0 oversized, 0 state-machine hotspots, 0 debug breakpoints)", codeQuality.SourceFilesScanned)
	if !codeQuality.Clean {
		parts := []string{}
		if len(codeQuality.OversizedFiles) > 0 {
			parts = append(parts, fmt.Sprintf("%s (>%dL)", Plural(len(codeQuality.OversizedFiles), "oversized file"), codeQuality.MaxFileLines))
		}
		if len(codeQuality.StateMachineHotspots) > 0 {
			parts = append(parts, Plural(len(codeQuality.StateMachineHotspots), "state-machine hotspot"))
		}
		if len(codeQuality.DebugNoise) > 0 {
			parts = append(parts, Plural(len(codeQuality.DebugNoise), "debug breakpoint"))
		}
		hotspotSummary = strings.Join(parts, " · ")
	}

	beadsLine := "not initialized"
	if health.Beads.Initialized {
		beadsLine = fmt.Sprintf("%d ready · %d open · %d closed", health.Beads.Summary.Ready, health.Beads.Summary.Open+health.Beads.Summary.InProgress, health.Beads.Summary.Closed)
	}
	justLine := "not present"
	if health.Justfile.Exists {
		justLine = fmt.Sprintf("`%s` (%s)", DerefStr(health.Justfile.File), Plural(len(health.Justfile.Recipes), "recipe"))
	}
	ctxLine := fmt.Sprintf("%s (run `farmwork doctor`)", Plural(len(health.ContextHygiene.Issues), "warning"))
	if health.ContextHygiene.Clean {
		ctxLine = fmt.Sprintf("Clean (AGENTS.md %dL)", health.ContextHygiene.AgentsLines)
	}
	branch := "n/a"
	if health.Git.Branch != nil && *health.Git.Branch != "" {
		branch = *health.Git.Branch
	}
	fmtCmd := func(c *string) string {
		if c != nil && *c != "" {
			return "`" + *c + "`"
		}
		return "_not configured_"
	}

	content := fmt.Sprintf(`# Farmwork Farmhouse — %s

> Deterministic health report for **%s** (`+"`%s`"+`). Updated by `+"`farmwork audit`"+` or the `+"`farmwork_audit`"+` MCP tool.

**Last Updated:** %s
**Score:** %g/10
**Status:** %s

---

## Quick Metrics

| Metric | Value |
|--------|-------|
| Stack | `+"`%s`"+` |
| Test Files | %d |
| Checklist Standards | %d%% (%d/%d) |
| Big Plans | %d / %d done (granular tasks in Bleeds) |
| Plans | %d / %d complete |
| Active Ideas | %d (%d wilting) |
| Composted Ideas | %d |
| Bleeds Issues | %s |
| Justfile | %s |
| State & Hygiene Signals | %s |
| Context Hygiene | %s |
| Junk Files | %s |
| Git Branch | `+"`%s`"+` (%d uncommitted) |

---

## Health Score Breakdown

| Check | Points |
|-------|--------|
%s

---

## Quality Gate Commands

- **Lint:** %s
- **Test:** %s
- **Build:** %s

---

## Audit History

| Date | Summary |
|------|---------|
%s
`,
		health.ProjectName, health.ProjectName, health.Stack, today, health.Score, health.Status,
		health.Stack, health.Metrics.TestFiles,
		health.Metrics.ChecklistPercent, health.Metrics.ChecklistCompleted, health.Metrics.ChecklistActive,
		health.Metrics.BigPlansCompleted, health.Metrics.BigPlans,
		health.Metrics.CompletedPlans, health.Metrics.TotalPlans,
		health.Metrics.ActiveIdeas, health.Metrics.WiltingIdeas,
		health.Metrics.CompostedIdeas,
		beadsLine, justLine, hotspotSummary, ctxLine, junk.Summary(),
		branch, health.Git.DirtyCount,
		strings.Join(bRows, "\n"),
		fmtCmd(health.Commands.Lint), fmtCmd(health.Commands.Test), fmtCmd(health.Commands.Build),
		strings.Join(rows, "\n"),
	)

	if err := os.MkdirAll(filepath.Join(dir, "_AUDIT"), 0o755); err != nil {
		return AuditResult{}, err
	}
	if err := os.WriteFile(farmhousePath, []byte(content), 0o644); err != nil {
		return AuditResult{}, err
	}

	return AuditResult{
		Health:        health,
		GardenResult:  gardenResult,
		CodeQuality:   codeQuality,
		Junk:          junk.Brief(),
		FarmhousePath: farmhousePath,
	}, nil
}

func (h HealthReport) metricsChecklistPct() int {
	return h.Metrics.ChecklistPercent
}

const (
	DefaultGateTimeoutMs    = 120000
	HeavyBuildGateTimeoutMs = 300000
)

func parseTimeoutValueMs(val any) int {
	switch v := val.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return 0
		}
		if v <= 3600 {
			return int(math.Round(v * 1000))
		}
		return int(math.Round(v))
	case int:
		if v <= 0 {
			return 0
		}
		if v <= 3600 {
			return v * 1000
		}
		return v
	case string:
		trimmed := strings.ToLower(strings.TrimSpace(v))
		m := timeoutStrRe.FindStringSubmatch(trimmed)
		if len(m) != 3 {
			return 0
		}
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil || n <= 0 {
			return 0
		}
		unit := m[2]
		if unit == "" {
			if n <= 3600 {
				unit = "s"
			} else {
				unit = "ms"
			}
		}
		switch unit {
		case "m":
			return int(math.Round(n * 60 * 1000))
		case "s":
			return int(math.Round(n * 1000))
		default:
			return int(math.Round(n))
		}
	}
	return 0
}

func ResolveGateTimeoutMs(gateName string, manifest *Manifest, stack, command string, explicitTimeoutMs int) int {
	if explicitTimeoutMs > 0 {
		return explicitTimeoutMs
	}
	if manifest != nil {
		if manifest.GateTimeouts != nil {
			if ms := parseTimeoutValueMs(manifest.GateTimeouts[gateName]); ms > 0 {
				return ms
			}
		}
		if manifest.GateTimeoutMs != nil && *manifest.GateTimeoutMs > 0 {
			return int(math.Round(*manifest.GateTimeoutMs))
		}
		if manifest.GateTimeoutSec != nil && *manifest.GateTimeoutSec > 0 {
			return int(math.Round(*manifest.GateTimeoutSec * 1000))
		}
	}
	if heavyStackRe.MatchString(stack) || heavyCmdRe.MatchString(command) {
		return HeavyBuildGateTimeoutMs
	}
	return DefaultGateTimeoutMs
}

func gateEnv() []string {
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	env := os.Environ()
	if home == "" {
		return env
	}
	shims := filepath.Join(home, ".rbenv", "shims")
	if !PathExists(shims) {
		return env
	}
	curPath := os.Getenv("PATH")
	parts := strings.Split(curPath, string(os.PathListSeparator))
	if len(parts) > 0 && parts[0] == shims {
		return env
	}
	filtered := []string{shims}
	for _, p := range parts {
		if p != "" && p != shims {
			filtered = append(filtered, p)
		}
	}
	newPath := "PATH=" + strings.Join(filtered, string(os.PathListSeparator))
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, newPath)
			replaced = true
		} else {
			out = append(out, kv)
		}
	}
	if !replaced {
		out = append(out, newPath)
	}
	return out
}

func runGateCommand(dir, command string, timeoutMs int) (int, bool, string, int64) {
	return RunProcessWithTimeout(dir, gateEnv(), timeoutMs, "sh", "-c", command)
}

var validGateSet = map[string]bool{
	"lint":     true,
	"test":     true,
	"build":    true,
	"security": true,
}

func ValidateGateNames(only []string) error {
	for _, name := range only {
		if !validGateSet[name] {
			return fmt.Errorf(`Unknown gate "%s". Valid gates: lint, test, build, security.`, name)
		}
	}
	return nil
}

func RunGates(cwd string, only []string, timeoutMs int) (GatesRunResult, error) {
	if err := ValidateGateNames(only); err != nil {
		return GatesRunResult{}, err
	}
	dir := ResolveProjectPath(cwd)
	project := DetectProject(dir, false)
	manifest := ReadManifest(dir)
	git := GetGitState(dir)

	gateNames := only
	if len(gateNames) == 0 {
		gateNames = []string{"lint", "test", "build", "security"}
	}

	results := make([]GateResult, 0, len(gateNames))
	for _, name := range gateNames {
		if name == "security" {
			start := time.Now()
			scan := RunSecurityScan(dir, true, 0)
			dur := time.Since(start).Milliseconds()
			st := "failed"
			ec := 1
			outStr := ""
			if scan.Passed {
				st = "passed"
				ec = 0
				outStr = fmt.Sprintf("Scanned %d files — 0 secrets/sensitive files found", scan.FilesScanned)
			} else {
				fl := make([]string, 0, len(scan.SecretFindings))
				for _, f := range scan.SecretFindings {
					linePart := ""
					if f.Line != nil {
						linePart = fmt.Sprintf(":%d", *f.Line)
					}
					fl = append(fl, fmt.Sprintf("[%s] %s: %s%s", f.Severity, f.Type, f.File, linePart))
				}
				outStr = strings.Join(fl, "\n")
			}
			secCmd := "farmwork security --skip-deps"
			results = append(results, GateResult{
				Gate: "security", Status: st, ExitCode: &ec, TimedOut: false,
				Command: &secCmd, DurationMs: dur, Output: outStr,
			})
			continue
		}

		var cmdPtr *string
		switch name {
		case "lint":
			cmdPtr = project.Commands.Lint
		case "test":
			cmdPtr = project.Commands.Test
		case "build":
			cmdPtr = project.Commands.Build
		}
		if cmdPtr == nil || *cmdPtr == "" {
			results = append(results, GateResult{
				Gate: name, Status: "skipped", TimedOut: false, Command: nil, DurationMs: 0, Output: "No command configured",
			})
			continue
		}

		cmdStr := *cmdPtr
		effectiveTimeout := ResolveGateTimeoutMs(name, manifest, project.Stack, cmdStr, timeoutMs)
		code, timedOut, combined, dur := runGateCommand(dir, cmdStr, effectiveTimeout)
		tail := tailLines(combined, 35)
		output := tail
		if timedOut {
			label := fmt.Sprintf("%dms", effectiveTimeout)
			if effectiveTimeout >= 1000 {
				label = fmt.Sprintf("%ds", int(math.Round(float64(effectiveTimeout)/1000.0)))
			}
			msg := fmt.Sprintf(`[TIMED OUT after %s — increase via --timeout <sec> or .farmwork.json "gateTimeoutSec" / "gateTimeouts.%s"]`, label, name)
			if tail != "" {
				output = msg + "\n" + tail
			} else {
				output = msg
			}
		}

		st := "failed"
		if !timedOut && code == 0 {
			st = "passed"
		}
		results = append(results, GateResult{
			Gate:       name,
			Status:     st,
			ExitCode:   &code,
			TimedOut:   timedOut,
			TimeoutMs:  effectiveTimeout,
			Command:    &cmdStr,
			DurationMs: dur,
			Output:     output,
		})
	}

	allPassed := true
	ranCount := 0
	passedCount := 0
	timedOutGates := []string{}
	gatesMap := map[string]string{}
	for _, r := range results {
		if r.Status == "failed" {
			allPassed = false
		}
		if r.Status != "skipped" {
			ranCount++
			if r.Status == "passed" {
				passedCount++
			}
		}
		if r.TimedOut {
			timedOutGates = append(timedOutGates, r.Gate)
			gatesMap[r.Gate] = "timed_out"
		} else {
			gatesMap[r.Gate] = r.Status
		}
	}

	summary := GateSummary{
		Date:          TodayISO(),
		CommitSha:     git.HeadSha,
		AllPassed:     allPassed,
		AnyTimedOut:   len(timedOutGates) > 0,
		TimedOutGates: timedOutGates,
		RanCount:      ranCount,
		PassedCount:   passedCount,
		Gates:         gatesMap,
	}

	if install := DetectFarmworkInstall(dir); install.Generation == "v3" {
		if rawMap := ReadManifestRaw(dir); rawMap != nil {
			rawMap["lastGates"] = summary
			_ = WriteJSONFile(filepath.Join(dir, ".farmwork.json"), rawMap)
		}
	}

	return GatesRunResult{
		ProjectName:   project.ProjectName,
		Stack:         project.Stack,
		AllPassed:     allPassed,
		AnyTimedOut:   len(timedOutGates) > 0,
		TimedOutGates: timedOutGates,
		Summary:       summary,
		Results:       results,
	}, nil
}
