package core

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type SecretFinding struct {
	Severity string `json:"severity"`
	Type     string `json:"type"`
	File     string `json:"file"`
	Line     *int   `json:"line"`
	Detail   string `json:"detail"`
}

type DependencyAudit struct {
	Status     string  `json:"status"`
	Tool       *string `json:"tool"`
	Command    *string `json:"command"`
	DurationMs int64   `json:"durationMs"`
	Reason     string  `json:"reason,omitempty"`
	Output     string  `json:"output,omitempty"`
}

type SecurityScanResult struct {
	ProjectName     string          `json:"projectName"`
	Stack           string          `json:"stack"`
	Passed          bool            `json:"passed"`
	FilesScanned    int             `json:"filesScanned"`
	SecretFindings  []SecretFinding `json:"secretFindings"`
	DependencyAudit DependencyAudit `json:"dependencyAudit"`
}

type OversizedFile struct {
	File   string `json:"file"`
	Lines  int    `json:"lines"`
	Limit  int    `json:"limit"`
	Detail string `json:"detail"`
}

type StateMachineHotspot struct {
	File     string   `json:"file"`
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Signals  []string `json:"signals,omitempty"`
	Lines    []int    `json:"lines,omitempty"`
	Detail   string   `json:"detail"`
}

type DebugNoiseItem struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Type string `json:"type"`
}

type DeadCodeAudit struct {
	Status     string  `json:"status"`
	Tool       *string `json:"tool"`
	Command    *string `json:"command"`
	DurationMs int64   `json:"durationMs,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	Output     string  `json:"output,omitempty"`
}

type CodeQualityScanResult struct {
	ProjectName          string                `json:"projectName"`
	Stack                string                `json:"stack"`
	Clean                bool                  `json:"clean"`
	SourceFilesScanned   int                   `json:"sourceFilesScanned"`
	MaxFileLines         int                   `json:"maxFileLines"`
	OversizedFiles       []OversizedFile       `json:"oversizedFiles"`
	StateMachineHotspots []StateMachineHotspot `json:"stateMachineHotspots"`
	StateRecommendation  string                `json:"stateRecommendation"`
	DebugNoise           []DebugNoiseItem      `json:"debugNoise"`
	DeadCodeAudit        DeadCodeAudit         `json:"deadCodeAudit"`
}

type HygieneIssue struct {
	Kind           string   `json:"kind"`
	Severity       string   `json:"severity"`
	Detail         string   `json:"detail"`
	Refs           []string `json:"refs,omitempty"`
	Missing        []string `json:"missing,omitempty"`
	ActiveItems    int      `json:"activeItems,omitempty"`
	MaxRecommended int      `json:"maxRecommended,omitempty"`
}

type ContextHygieneResult struct {
	Clean                   bool           `json:"clean"`
	AgentsLines             int            `json:"agentsLines"`
	MaxAgentsLines          int            `json:"maxAgentsLines"`
	BrokenRefs              []string       `json:"brokenRefs"`
	MissingJustRecipes      []string       `json:"missingJustRecipes"`
	ChecklistActiveItems    int            `json:"checklistActiveItems"`
	ChecklistMaxRecommended int            `json:"checklistMaxRecommended"`
	Issues                  []HygieneIssue `json:"issues"`
}

type labeledPattern struct {
	label string
	re    *regexp.Regexp
}

var (
	exampleSuffixRe = regexp.MustCompile(`(?i)\.(example|sample|template)$`)

	sensitiveTrackedPatterns = []labeledPattern{
		{"Committed .env file", regexp.MustCompile(`(?i)(^|/)\.env(\.(local|prod|production|staging|dev|development))?$`)},
		{"Private key or certificate", regexp.MustCompile(`(?i)\.(pem|p12|pfx|key|jks)$`)},
		{"SSH private key", regexp.MustCompile(`(?i)(^|/)id_(rsa|ed25519|ecdsa|dsa)$`)},
	}

	secretPatterns = []labeledPattern{
		{"AWS Access Key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
		{"GitHub Token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)},
		{"OpenAI / Anthropic API Key", regexp.MustCompile(`\bsk-(?:proj-|ant-api\d+-)?[A-Za-z0-9_-]{24,}\b`)},
		{"Stripe Live Secret Key", regexp.MustCompile(`\bsk_live_[A-Za-z0-9]{16,}\b`)},
		{"Slack Token", regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`)},
		{"Private Key Block", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`)},
	}

	skipContentExtRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|ico|woff2?|ttf|eot|pdf|zip|gz|tar|mp3|mp4|mov|sqlite|db|lock)$`)
	sourceCodeExtRe  = regexp.MustCompile(`(?i)\.(?:[cm]?[jt]sx?|rb|py|go|rs|blood)$`)
	networkErrRe     = regexp.MustCompile(`(?i)ENOTFOUND|EAI_AGAIN|ETIMEDOUT|network`)

	blockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	backtickCodeRe = regexp.MustCompile("\\`[^`\\n]+\\`")
	escBacktickRe  = regexp.MustCompile("\\\\`[^`\\n]+\\\\`")

	lifecycleBoolRe = regexp.MustCompile(`\b(?:is|has)(?:Loading|Loaded|Saving|Saved|Submitting|Submitted|Fetching|Pending|Processing|Error|Failed|Success|Succeeded|Ready|Open|Closed|Editing|Dirty|Valid|Active|Disabled|Cancelled|Canceled|Completed|Paid|Shipped|Delivered|Synced|Connected|Authenticated|Verified|Blocked|Retired|Archived|Running|Busy)\b`)

	looseStatusMutationRe = regexp.MustCompile(`(?i)(?:\.\b(?:status|state|lifecycle|phase|stage)\s*=\s*["'][a-z][a-z0-9_-]{1,24}["']|\bset(?:Status|State|Phase|Stage)\s*\(\s*["'][a-z][a-z0-9_-]{1,24}["']|\.update!?\s*\([^)]*\b(?:status|state)\s*:\s*(?:["':][a-z][a-z0-9_-]{1,24}))`)

	explicitTransitionRe = regexp.MustCompile(`\b(?:ALLOWED_TRANSITIONS|TRANSITIONS|VALID_TRANSITIONS|transition\w*\s*\(|switch\s*\([^)]*\.(?:kind|type|status|state)\b|enum\s*:\s*(?:status|state)\b)`)

	debugNoisePatterns = []labeledPattern{
		{"debugger statement", regexp.MustCompile(`^\s*debugger\s*;?\s*$`)},
		{"Ruby debugger (binding.pry / byebug)", regexp.MustCompile(`^\s*(?:binding\.pry|byebug|debugger)\b`)},
		{"Python breakpoint / pdb", regexp.MustCompile(`^\s*(?:breakpoint\(\)|(?:import\s+pdb;\s*)?pdb\.set_trace\(\))`)},
	}

	docRefRe       = regexp.MustCompile("`((?:\\.?[A-Za-z0-9_-]+/)+[A-Za-z0-9_.-]+\\.[A-Za-z0-9]+)`")
	lazyAuditDocRe = regexp.MustCompile(`^_AUDIT/(?:COMPOST|SECURITY|PERFORMANCE|ACCESSIBILITY|CODE_QUALITY)\.md$`)
	globMetaChars  = regexp.MustCompile(`[*<>\[\]{}]`)
)

func runShellTool(dir, command string, timeoutMs int) (int, string, int64) {
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	code, timedOut, out, dur := RunProcessWithTimeout(dir, nil, timeoutMs, "sh", "-c", command)
	if timedOut {
		if out != "" {
			out = fmt.Sprintf("[TIMED OUT after %dms]\n%s", timeoutMs, out)
		} else {
			out = fmt.Sprintf("[TIMED OUT after %dms]", timeoutMs)
		}
	}
	return code, out, dur
}

func tailLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) <= n {
		return strings.TrimSpace(text)
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func RunSecurityScan(cwd string, skipDeps bool, timeoutMs int) SecurityScanResult {
	dir := ResolveProjectPath(cwd)
	project := DetectProject(dir, false)
	files := ListTrackedFiles(dir)
	findings := []SecretFinding{}
	filesScanned := 0

	for _, rel := range files {
		base := filepath.Base(rel)
		if !exampleSuffixRe.MatchString(base) {
			for _, pat := range sensitiveTrackedPatterns {
				if pat.re.MatchString(rel) {
					findings = append(findings, SecretFinding{
						Severity: "CRITICAL",
						Type:     pat.label,
						File:     rel,
						Line:     nil,
						Detail:   "Remove from git history/tracking and add to .gitignore",
					})
				}
			}
		}

		if skipContentExtRe.MatchString(rel) || base == "package-lock.json" || base == "pnpm-lock.yaml" || base == "yarn.lock" {
			continue
		}

		full := filepath.Join(dir, rel)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() || info.Size() > 256*1024 {
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil || bytes.IndexByte(raw, 0) >= 0 {
			continue
		}
		filesScanned++
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			for _, pat := range secretPatterns {
				if pat.re.MatchString(line) {
					lineNum := idx + 1
					findings = append(findings, SecretFinding{
						Severity: "CRITICAL",
						Type:     pat.label,
						File:     rel,
						Line:     &lineNum,
						Detail:   "Possible hardcoded secret detected (value redacted)",
					})
					break
				}
			}
		}
	}

	depAudit := DependencyAudit{Status: "skipped", Reason: "Skipped"}
	if !skipDeps {
		var tool, command string
		if PathExists(filepath.Join(dir, "package-lock.json")) {
			tool = "npm audit"
			command = "npm audit --omit=dev --audit-level=high"
		} else if PathExists(filepath.Join(dir, "bin", "brakeman")) {
			tool = "brakeman"
			command = "bin/brakeman -q --no-pager"
		} else if PathExists(filepath.Join(dir, "Cargo.lock")) {
			if exec.Command("cargo", "audit", "--version").Run() == nil {
				tool = "cargo audit"
				command = "cargo audit"
			}
		} else if PathExists(filepath.Join(dir, "pyproject.toml")) || PathExists(filepath.Join(dir, "requirements.txt")) {
			if exec.Command("pip-audit", "--version").Run() == nil {
				tool = "pip-audit"
				command = "pip-audit"
			}
		}

		if command == "" {
			depAudit = DependencyAudit{
				Status: "skipped",
				Reason: "No supported lockfile or security scanner detected (npm audit / brakeman / cargo-audit / pip-audit)",
			}
		} else {
			code, combined, dur := runShellTool(dir, command, timeoutMs)
			tail := tailLines(combined, 30)
			if code != 0 && networkErrRe.MatchString(combined) {
				depAudit = DependencyAudit{
					Status:     "skipped",
					Tool:       &tool,
					Command:    &command,
					DurationMs: dur,
					Reason:     tool + " skipped (offline / registry unreachable)",
				}
			} else {
				st := "failed"
				if code == 0 {
					st = "passed"
				}
				depAudit = DependencyAudit{
					Status:     st,
					Tool:       &tool,
					Command:    &command,
					DurationMs: dur,
					Output:     tail,
				}
			}
		}
	}

	passed := len(findings) == 0 && depAudit.Status != "failed"
	return SecurityScanResult{
		ProjectName:     project.ProjectName,
		Stack:           project.Stack,
		Passed:          passed,
		FilesScanned:    filesScanned,
		SecretFindings:  findings,
		DependencyAudit: depAudit,
	}
}

func NativeStateRecommendation(stack string) string {
	switch stack {
	case "rails", "ruby":
		return "Use Rails `enum` + explicit guarded transition methods (e.g. `transition_to!`) and a frozen `ALLOWED_TRANSITIONS` map — no external state-machine gem required."
	case "rust":
		return "Model states as a native Rust `enum` with state-specific payloads and exhaustive `match` transitions."
	case "python", "mcp-python":
		return "Model states with `enum.StrEnum` or `typing.Literal` + `dataclass` payloads and an explicit `ALLOWED_TRANSITIONS` dict."
	case "go":
		return "Model states with a typed `string`/`iota` constant type and an explicit `switch` transition validator."
	case "vite-react", "next", "react", "vite":
		return "Model states as TypeScript discriminated unions (e.g. `{ kind: 'idle' } | { kind: 'loading' } | { kind: 'error'; message: string }`) or a frozen transition table — no XState required."
	default:
		return "Model states with a frozen state/transition map (or TypeScript discriminated union) and a single `transition(state, event)` function — no state-machine library required."
	}
}

func RunCodeQualityScan(cwd string, maxFileLines int, skipDeadCode bool, timeoutMs int) CodeQualityScanResult {
	dir := ResolveProjectPath(cwd)
	project := DetectProject(dir, false)
	limit := maxFileLines
	if limit <= 0 {
		limit = project.Limits.MaxFileLines
	}
	if limit <= 0 {
		limit = 700
	}
	files := ListTrackedFiles(dir)

	oversized := []OversizedFile{}
	hotspots := []StateMachineHotspot{}
	debugNoise := []DebugNoiseItem{}
	sourceFilesScanned := 0

	for _, rel := range files {
		if !sourceCodeExtRe.MatchString(rel) {
			continue
		}
		base := filepath.Base(rel)
		isTest := false
		for _, re := range TestFilePatterns {
			if re.MatchString(base) {
				isTest = true
				break
			}
		}
		if isTest {
			continue
		}

		full := filepath.Join(dir, rel)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() || info.Size() > 512*1024 {
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil || bytes.IndexByte(raw, 0) >= 0 {
			continue
		}
		sourceFilesScanned++
		text := string(raw)
		lines := strings.Split(text, "\n")

		if len(lines) > limit {
			oversized = append(oversized, OversizedFile{
				File:   rel,
				Lines:  len(lines),
				Limit:  limit,
				Detail: fmt.Sprintf("Exceeds %d-line guideline — split into focused modules", limit),
			})
		}

		codeLines := make([]string, 0, len(lines))
		statusMutationLines := []int{}
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if !strings.HasPrefix(t, "//") && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "*") {
				codeLines = append(codeLines, line)
				if looseStatusMutationRe.MatchString(line) {
					statusMutationLines = append(statusMutationLines, i+1)
				}
			}
			for _, pat := range debugNoisePatterns {
				if pat.re.MatchString(line) {
					debugNoise = append(debugNoise, DebugNoiseItem{File: rel, Line: i + 1, Type: pat.label})
					break
				}
			}
		}

		codeForBool := blockCommentRe.ReplaceAllString(strings.Join(codeLines, "\n"), "")
		codeForBool = escBacktickRe.ReplaceAllString(codeForBool, "")
		codeForBool = backtickCodeRe.ReplaceAllString(codeForBool, "")

		boolSet := map[string]bool{}
		boolOrder := []string{}
		for _, m := range lifecycleBoolRe.FindAllString(codeForBool, -1) {
			if !boolSet[m] {
				boolSet[m] = true
				boolOrder = append(boolOrder, m)
			}
		}
		if len(boolOrder) >= 3 {
			sev := "MEDIUM"
			if len(boolOrder) >= 5 {
				sev = "HIGH"
			}
			sigs := boolOrder
			if len(sigs) > 8 {
				sigs = sigs[:8]
			}
			preview := boolOrder
			if len(preview) > 5 {
				preview = preview[:5]
			}
			hotspots = append(hotspots, StateMachineHotspot{
				File:     rel,
				Kind:     "boolean-explosion",
				Severity: sev,
				Signals:  sigs,
				Detail:   fmt.Sprintf("%d lifecycle boolean flags (%s) — risks impossible 2^%d state combinations", len(boolOrder), strings.Join(preview, ", "), len(boolOrder)),
			})
		}

		hasExplicit := explicitTransitionRe.MatchString(text)
		if len(statusMutationLines) >= 2 && !hasExplicit {
			sev := "MEDIUM"
			if len(statusMutationLines) >= 4 {
				sev = "HIGH"
			}
			capped := statusMutationLines
			if len(capped) > 6 {
				capped = capped[:6]
			}
			pNums := make([]string, 0, 5)
			for i, ln := range statusMutationLines {
				if i >= 5 {
					break
				}
				pNums = append(pNums, fmt.Sprintf("%d", ln))
			}
			hotspots = append(hotspots, StateMachineHotspot{
				File:     rel,
				Kind:     "loose-status-mutations",
				Severity: sev,
				Lines:    capped,
				Detail:   fmt.Sprintf("%d raw status/state string assignments (lines %s) without an explicit transition validator", len(statusMutationLines), strings.Join(pNums, ", ")),
			})
		}
	}

	deadCode := DeadCodeAudit{Status: "skipped", Reason: "Skipped"}
	if !skipDeadCode {
		var tool, command string
		if PathExists(filepath.Join(dir, "node_modules", ".bin", "knip")) {
			tool = "knip"
			command = "npx knip --no-progress"
		} else if (PathExists(filepath.Join(dir, "pyproject.toml")) || PathExists(filepath.Join(dir, "requirements.txt"))) &&
			exec.Command("vulture", "--version").Run() == nil {
			tool = "vulture"
			command = "vulture . --min-confidence 80"
		} else if PathExists(filepath.Join(dir, "go.mod")) && exec.Command("deadcode", "-h").Run() == nil {
			tool = "deadcode"
			command = "deadcode ./..."
		}

		if command != "" {
			if timeoutMs <= 0 {
				timeoutMs = 20000
			}
			code, combined, dur := runShellTool(dir, command, timeoutMs)
			st := "issues"
			if code == 0 {
				st = "passed"
			}
			deadCode = DeadCodeAudit{
				Status:     st,
				Tool:       &tool,
				Command:    &command,
				DurationMs: dur,
				Output:     tailLines(combined, 30),
			}
		} else {
			deadCode = DeadCodeAudit{
				Status: "skipped",
				Reason: "No local dead-code scanner detected (knip / vulture / deadcode)",
			}
		}
	}

	sort.Slice(oversized, func(i, j int) bool { return oversized[i].Lines > oversized[j].Lines })
	clean := len(oversized) == 0 && len(hotspots) == 0 && len(debugNoise) == 0

	return CodeQualityScanResult{
		ProjectName:          project.ProjectName,
		Stack:                project.Stack,
		Clean:                clean,
		SourceFilesScanned:   sourceFilesScanned,
		MaxFileLines:         limit,
		OversizedFiles:       oversized,
		StateMachineHotspots: hotspots,
		StateRecommendation:  NativeStateRecommendation(project.Stack),
		DebugNoise:           debugNoise,
		DeadCodeAudit:        deadCode,
	}
}

func CheckContextHygiene(cwd string, maxAgentsLines int) ContextHygieneResult {
	if maxAgentsLines <= 0 {
		maxAgentsLines = 180
	}
	dir := ResolveProjectPath(cwd)
	project := DetectProject(dir, false)
	justInfo := DetectJustfile(dir)
	issues := []HygieneIssue{}

	agentsLines := 0
	brokenRefs := []string{}
	agentsPath := filepath.Join(dir, "AGENTS.md")
	if raw, err := os.ReadFile(agentsPath); err == nil {
		content := string(raw)
		agentsLines = len(strings.Split(content, "\n"))
		if agentsLines > maxAgentsLines {
			issues = append(issues, HygieneIssue{
				Kind:     "agents-bloat",
				Severity: "WARNING",
				Detail:   fmt.Sprintf("AGENTS.md is %d lines (recommended <= %d to avoid agent context bloat)", agentsLines, maxAgentsLines),
			})
		}
		checked := map[string]bool{}
		for _, m := range docRefRe.FindAllStringSubmatch(content, -1) {
			ref := m[1]
			if checked[ref] {
				continue
			}
			checked[ref] = true
			if globMetaChars.MatchString(ref) || strings.HasPrefix(ref, "http") || lazyAuditDocRe.MatchString(ref) {
				continue
			}
			if !PathExists(filepath.Join(dir, ref)) {
				brokenRefs = append(brokenRefs, ref)
			}
		}
		if len(brokenRefs) > 0 {
			issues = append(issues, HygieneIssue{
				Kind:     "broken-doc-refs",
				Severity: "WARNING",
				Refs:     brokenRefs,
				Detail:   "AGENTS.md references missing files: " + strings.Join(brokenRefs, ", "),
			})
		}
	}

	missingJustRecipes := []string{}
	if justInfo.Exists {
		recipeNames := map[string]bool{}
		for _, r := range justInfo.Recipes {
			recipeNames[r.Name] = true
		}
		gates := map[string]*string{
			"lint":  project.Commands.Lint,
			"test":  project.Commands.Test,
			"build": project.Commands.Build,
		}
		for _, gate := range []string{"lint", "test", "build"} {
			if gates[gate] != nil && *gates[gate] != "" && !recipeNames[gate] {
				missingJustRecipes = append(missingJustRecipes, gate)
			}
		}
		if len(missingJustRecipes) > 0 {
			issues = append(issues, HygieneIssue{
				Kind:     "justfile-drift",
				Severity: "WARNING",
				Missing:  missingJustRecipes,
				Detail:   fmt.Sprintf("%s is missing recipes for configured gates: %s", DerefStr(justInfo.File), strings.Join(missingJustRecipes, ", ")),
			})
		}
	}

	checklist := ParseChecklist(dir)
	if checklist.Exists && checklist.Summary.Bloated {
		issues = append(issues, HygieneIssue{
			Kind:           "checklist-bloat",
			Severity:       "WARNING",
			ActiveItems:    checklist.Summary.ActiveTotal,
			MaxRecommended: checklist.Summary.MaxRecommended,
			Detail:         DerefStr(checklist.Summary.Warning),
		})
	}

	return ContextHygieneResult{
		Clean:                   len(issues) == 0,
		AgentsLines:             agentsLines,
		MaxAgentsLines:          maxAgentsLines,
		BrokenRefs:              brokenRefs,
		MissingJustRecipes:      missingJustRecipes,
		ChecklistActiveItems:    checklist.Summary.ActiveTotal,
		ChecklistMaxRecommended: checklist.Summary.MaxRecommended,
		Issues:                  issues,
	}
}
