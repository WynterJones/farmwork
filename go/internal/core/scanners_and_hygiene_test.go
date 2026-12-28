package core_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farmwork/internal/core"
)

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestBloodSourceAndTestFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"parser.blood", "parser_tests.blood", "lexer_test.blood", "tests.blood", ".blood/store/cached_tests.blood"} {
		writeFile(t, filepath.Join(dir, "src", name), strings.Repeat("// line\n", 701))
	}
	if got := core.CountTestFiles(dir); got != 3 {
		t.Errorf("expected 3 Blood test files, got %d", got)
	}
	scan := core.RunCodeQualityScan(dir, 0, true, 0)
	if scan.SourceFilesScanned != 1 || len(scan.OversizedFiles) != 1 || scan.OversizedFiles[0].File != "src/parser.blood" {
		t.Errorf("expected only parser.blood to be scanned and flagged, got %+v", scan)
	}
}

func TestSecurityScanAndPillarAudits(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{"name": "sec-demo"})
	if _, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	if core.PathExists(filepath.Join(dir, "_AUDIT", "SECURITY.md")) {
		t.Fatalf("SECURITY.md should be lazy")
	}
	for _, p := range core.ParsePillarAudits(dir) {
		if p.Exists {
			t.Fatalf("expected all pillars absent initially, found %s", p.Key)
		}
	}

	writeFile(t, filepath.Join(dir, ".env.example"), "API_KEY=replace-me\n")
	clean := core.RunSecurityScan(dir, true, 0)
	if !clean.Passed || len(clean.SecretFindings) != 0 {
		t.Fatalf("expected clean scan, got %+v", clean)
	}

	writeFile(t, filepath.Join(dir, ".env"), "SECRET=123\n")
	awsKey := "AKIA" + "1234567890ABCDEF"
	writeFile(t, filepath.Join(dir, "leak.js"), "const key = '"+awsKey+"';\n")
	dirty := core.RunSecurityScan(dir, true, 0)
	if dirty.Passed {
		t.Fatalf("expected dirty scan to fail")
	}
	foundEnv, foundAws := false, false
	for _, f := range dirty.SecretFindings {
		if f.File == ".env" {
			foundEnv = true
		}
		if f.File == "leak.js" && f.Type == "AWS Access Key" {
			foundAws = true
		}
	}
	if !foundEnv || !foundAws {
		t.Fatalf("missing expected findings: %+v", dirty.SecretFindings)
	}

	saved, err := core.SavePillarAudit(dir, core.SavePillarAuditOptions{
		Pillar:          "security",
		Score:           7.5,
		Status:          "Hardened",
		Summary:         "Removed leaked key and added CSP.",
		Findings:        []core.PillarFinding{{Severity: "HIGH", Title: "Missing CSP header", Location: "server.js:14", Fix: "Add CSP middleware"}},
		Recommendations: []string{"Enable strict CSP in production"},
	})
	if err != nil || saved.Path != "_AUDIT/SECURITY.md" {
		t.Fatalf("save pillar failed: %+v err=%v", saved, err)
	}
	h := core.ComputeHealth(dir, false)
	var secPillar *core.PillarAuditStatus
	for i := range h.Pillars {
		if h.Pillars[i].Key == "security" {
			secPillar = &h.Pillars[i]
		}
	}
	if secPillar == nil || !secPillar.Exists || secPillar.Score == nil || *secPillar.Score != 7.5 {
		t.Fatalf("expected security pillar 7.5, got %+v", secPillar)
	}
}

func TestCodeQualityScanner(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{
		"name":            "state-demo",
		"dependencies":    map[string]any{"react": "^19.0.0"},
		"devDependencies": map[string]any{"vite": "^6.0.0"},
	})

	writeFile(t, filepath.Join(dir, "src", "CheckoutForm.jsx"),
		"export function CheckoutForm() {\n  const isLoading = false;\n  const isSaving = false;\n  const isError = false;\n  const isSubmitted = false;\n  return isLoading || isSaving || isError || isSubmitted;\n}\n")

	writeFile(t, filepath.Join(dir, "src", "orderService.js"),
		"export function start(order) { order.status = 'pending'; }\nexport function finish(order) { order.status = 'shipped'; }\n")

	writeFile(t, filepath.Join(dir, "src", "cleanMachine.js"),
		"const ALLOWED_TRANSITIONS = Object.freeze({ draft: ['paid'], paid: ['shipped'] });\nexport function transitionOrder(o, next) { if (ALLOWED_TRANSITIONS[o.status]?.includes(next)) o.status = next; o.status = 'draft'; }\n")

	writeFile(t, filepath.Join(dir, "src", "docsHelper.js"),
		"export const TIP = 'Avoid `isLoading`/`isSaving`/`isError` flag clusters.';\n// Also ignore comments: isLoading isSaving isError isReady\n")

	var bigLines []string
	for i := 0; i < 65; i++ {
		bigLines = append(bigLines, fmt.Sprintf("export const x%d = %d;", i, i))
	}
	bigLines = append(bigLines, "debugger;")
	writeFile(t, filepath.Join(dir, "src", "bigFile.js"), strings.Join(bigLines, "\n")+"\n")

	scan := core.RunCodeQualityScan(dir, 50, true, 0)
	if scan.Clean {
		t.Fatalf("expected scan not clean")
	}
	if len(scan.OversizedFiles) != 1 || scan.OversizedFiles[0].File != "src/bigFile.js" {
		t.Fatalf("unexpected oversized files: %+v", scan.OversizedFiles)
	}
	foundBool, foundLoose, foundClean, foundDocs := false, false, false, false
	for _, h := range scan.StateMachineHotspots {
		if h.File == "src/CheckoutForm.jsx" && h.Kind == "boolean-explosion" {
			foundBool = true
		}
		if h.File == "src/orderService.js" && h.Kind == "loose-status-mutations" {
			foundLoose = true
		}
		if h.File == "src/cleanMachine.js" {
			foundClean = true
		}
		if h.File == "src/docsHelper.js" {
			foundDocs = true
		}
	}
	if !foundBool || !foundLoose || foundClean || foundDocs {
		t.Fatalf("unexpected state hotspots: %+v", scan.StateMachineHotspots)
	}
	if len(scan.DebugNoise) != 1 || scan.DebugNoise[0].File != "src/bigFile.js" {
		t.Fatalf("unexpected debug noise: %+v", scan.DebugNoise)
	}
	if !strings.Contains(scan.StateRecommendation, "discriminated unions") ||
		!strings.Contains(core.NativeStateRecommendation("rails"), "Rails `enum`") ||
		!strings.Contains(core.NativeStateRecommendation("rust"), "Rust `enum`") ||
		!strings.Contains(core.NativeStateRecommendation("python"), "StrEnum") ||
		!strings.Contains(core.NativeStateRecommendation("go"), "switch") {
		t.Fatalf("unexpected native recommendations")
	}
}

func TestContextHygiene(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{
		"name":    "ctx-demo",
		"scripts": map[string]any{"test": "echo ok", "lint": "echo ok", "build": "echo ok"},
	})
	if _, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	if !core.CheckContextHygiene(dir, 180).Clean {
		t.Fatalf("expected fresh init hygiene clean")
	}

	var lines []string
	for i := 0; i < 190; i++ {
		lines = append(lines, fmt.Sprintf("Line %d", i))
	}
	lines = append(lines, "See `src/does-not-exist.js`.")
	writeFile(t, filepath.Join(dir, "AGENTS.md"), strings.Join(lines, "\n")+"\n")
	writeFile(t, filepath.Join(dir, "justfile"), "test:\n    npm run test\nlint:\n    npm run lint\n")

	hygiene := core.CheckContextHygiene(dir, 180)
	if hygiene.Clean {
		t.Fatalf("expected hygiene issues")
	}
	kinds := map[string]bool{}
	for _, iss := range hygiene.Issues {
		kinds[iss.Kind] = true
	}
	if !kinds["agents-bloat"] || !kinds["broken-doc-refs"] || !kinds["justfile-drift"] {
		t.Fatalf("missing expected hygiene issues: %+v", hygiene.Issues)
	}
	if len(hygiene.BrokenRefs) != 1 || hygiene.BrokenRefs[0] != "src/does-not-exist.js" {
		t.Fatalf("unexpected broken refs: %+v", hygiene.BrokenRefs)
	}
	if len(hygiene.MissingJustRecipes) != 1 || hygiene.MissingJustRecipes[0] != "build" {
		t.Fatalf("unexpected missing recipes: %+v", hygiene.MissingJustRecipes)
	}
}

func TestGateStalenessAndRbenvAndTimeouts(t *testing.T) {
	// 1. Gate staleness
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	runGitTest(t, dir, "config", "user.email", "test@farmwork.dev")
	runGitTest(t, dir, "config", "user.name", "Farmwork Test")
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{
		"name":    "stale-demo",
		"scripts": map[string]any{"test": "echo ok"},
	})
	writeFile(t, filepath.Join(dir, "index.js"), "export const v = 1;\n")
	if _, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", "-A")
	runGitTest(t, dir, "commit", "-q", "-m", "initial")

	if _, err := core.RunGates(dir, []string{"test"}, 0); err != nil {
		t.Fatal(err)
	}
	fresh := core.ComputeHealth(dir, false)
	if fresh.LastGates == nil || fresh.LastGates.Stale == nil || *fresh.LastGates.Stale || fresh.Breakdown[3].Points != 2.5 {
		t.Fatalf("expected fresh gates 2.5, got %+v", fresh.Breakdown[3])
	}

	// Metadata-only commit stays fresh
	runGitTest(t, dir, "add", ".farmwork.json", "_AUDIT")
	runGitTest(t, dir, "commit", "-q", "-m", "update audit docs")
	afterMeta := core.ComputeHealth(dir, false)
	if afterMeta.LastGates.Stale == nil || *afterMeta.LastGates.Stale || afterMeta.Breakdown[3].Points != 2.5 {
		t.Fatalf("expected fresh after metadata commit, got %+v", afterMeta.Breakdown[3])
	}

	// Code commit triggers staleness
	writeFile(t, filepath.Join(dir, "index.js"), "export const v = 2;\n")
	runGitTest(t, dir, "add", "index.js")
	runGitTest(t, dir, "commit", "-q", "-m", "code change")
	stale := core.ComputeHealth(dir, false)
	if stale.LastGates.Stale == nil || !*stale.LastGates.Stale || stale.LastGates.CommitsSince == nil || *stale.LastGates.CommitsSince != 1 || stale.Breakdown[3].Points != 1.5 {
		t.Fatalf("expected stale gates 1.5, got %+v %+v", stale.LastGates, stale.Breakdown[3])
	}

	// 2. rbenv shims precedence
	rbDir := t.TempDir()
	fakeHome := t.TempDir()
	shims := filepath.Join(fakeHome, ".rbenv", "shims")
	if err := os.MkdirAll(shims, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shims, "ruby"), []byte("#!/bin/sh\necho shim-ruby-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(rbDir, "package.json"), map[string]any{"name": "rbenv-demo", "scripts": map[string]any{"test": "ruby -v"}})
	_, _ = core.InitProject(rbDir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	t.Setenv("HOME", fakeHome)
	rbRes, err := core.RunGates(rbDir, []string{"test"}, 0)
	if err != nil || !strings.Contains(rbRes.Results[0].Output, "shim-ruby-ok") {
		t.Fatalf("expected rbenv shim output, got %q err=%v", rbRes.Results[0].Output, err)
	}

	// 3. Timeout resolution + explicit ETIMEDOUT
	if got := core.ResolveGateTimeoutMs("build", nil, "node", "npm run build", 0); got != 120000 {
		t.Fatalf("expected 120000, got %d", got)
	}
	if got := core.ResolveGateTimeoutMs("build", nil, "generic", "xcodebuild -scheme App build", 0); got != 300000 {
		t.Fatalf("expected 300000, got %d", got)
	}
	sec240 := 240.0
	if got := core.ResolveGateTimeoutMs("test", &core.Manifest{GateTimeoutSec: &sec240}, "node", "", 0); got != 240000 {
		t.Fatalf("expected 240000, got %d", got)
	}
	if got := core.ResolveGateTimeoutMs("build", &core.Manifest{GateTimeoutSec: &sec240, GateTimeouts: map[string]any{"build": 600.0}}, "node", "", 0); got != 600000 {
		t.Fatalf("expected 600000, got %d", got)
	}
	if got := core.ResolveGateTimeoutMs("build", &core.Manifest{GateTimeouts: map[string]any{"build": "10m"}}, "node", "", 0); got != 600000 {
		t.Fatalf("expected 600000, got %d", got)
	}
	if got := core.ResolveGateTimeoutMs("build", &core.Manifest{GateTimeouts: map[string]any{"build": 600.0}}, "node", "", 45000); got != 45000 {
		t.Fatalf("expected 45000, got %d", got)
	}

	toDir := t.TempDir()
	writeJSON(t, filepath.Join(toDir, "package.json"), map[string]any{
		"name":    "timeout-demo",
		"scripts": map[string]any{"test": "sh -c 'sleep 6 & wait'"},
	})
	_, _ = core.InitProject(toDir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	t0 := time.Now()
	toRes, err := core.RunGates(toDir, []string{"test"}, 250)
	elapsed := time.Since(t0)
	if err != nil || toRes.AllPassed || !toRes.AnyTimedOut || !toRes.Results[0].TimedOut || toRes.Summary.Gates["test"] != "timed_out" || !strings.Contains(toRes.Results[0].Output, "TIMED OUT") {
		t.Fatalf("expected timed_out gate, got %+v err=%v", toRes, err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("grandchild process was not killed on timeout (took %v)", elapsed)
	}

	// Unknown gate name MUST fail explicitly and NEVER overwrite lastGates with allPassed:true
	if _, err := core.RunGates(toDir, []string{"tests"}, 0); err == nil {
		t.Fatalf("expected error for unknown gate 'tests'")
	}

	mRaw := core.ReadManifestRaw(toDir)
	mRaw["gateTimeouts"] = map[string]any{"test": "200ms"}
	writeJSON(t, filepath.Join(toDir, ".farmwork.json"), mRaw)
	mRes, err := core.RunGates(toDir, []string{"test"}, 0)
	if err != nil || !mRes.Results[0].TimedOut || mRes.Results[0].TimeoutMs != 200 {
		t.Fatalf("expected manifest 200ms timeout, got %+v err=%v", mRes.Results[0], err)
	}
}

func TestSecurityScanDetectsSecretsInNonASCIIFilenames(t *testing.T) {
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	runGitTest(t, dir, "config", "user.email", "test@farmwork.dev")
	runGitTest(t, dir, "config", "user.name", "Farmwork Test")
	awsKey := "AKIA" + "1234567890ABCDEF"
	writeFile(t, filepath.Join(dir, "café.js"), "export const k = '"+awsKey+"';\n")
	runGitTest(t, dir, "add", "café.js")
	runGitTest(t, dir, "commit", "-q", "-m", "add non-ascii file")

	scan := core.RunSecurityScan(dir, true, 0)
	if scan.Passed {
		t.Fatalf("expected secret in café.js to be detected (filesScanned=%d)", scan.FilesScanned)
	}
	found := false
	for _, f := range scan.SecretFindings {
		if f.File == "café.js" && f.Type == "AWS Access Key" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected finding in café.js, got %+v", scan.SecretFindings)
	}
}
