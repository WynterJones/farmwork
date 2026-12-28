package core_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farmwork/internal/core"
)

func TestLaneNormalizationAndPathsOverlap(t *testing.T) {
	if got := core.NormalizeLanePath(`./src\core//`); got != "src/core" {
		t.Fatalf("got %q", got)
	}
	if got := core.NormalizeLanePath("`web/`"); got != "web" {
		t.Fatalf("got %q", got)
	}
	if got := core.NormalizeLanePath("./"); got != "." {
		t.Fatalf("got %q", got)
	}
	if got := core.NormalizeLanePath(""); got != "" {
		t.Fatalf("got %q", got)
	}

	cases := []struct {
		a, b string
		want bool
	}{
		{"src/core", "src/core/audit.js", true},
		{"src/core/audit.js", "src/core", true},
		{"src/core", "src/core-extra/audit.js", false},
		{"web/", "api/", false},
		{"src/core/**", "src/core/lanes.js", true},
		{"src/*.js", "src/mcp.js", true},
		{"src/*.js", "src/mcp.ts", false},
		{"src/*.js", "src/core/audit.js", false},
		{".", "docs/README.md", true},
	}
	for _, tc := range cases {
		if got := core.PathsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("PathsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestExtractParseAndAnalyzeLanes(t *testing.T) {
	meta := core.ExtractLaneMetadata("From plan _PLANS/SPLIT.md\nLane: frontend\nPaths: `web/`, `public/styles.css`")
	if core.DerefStr(meta.Lane) != "frontend" || len(meta.Paths) != 2 || meta.Paths[0] != "web" || meta.Paths[1] != "public/styles.css" {
		t.Fatalf("unexpected lane meta: %+v", meta)
	}

	md := "# Multi-Area Feature\n\n## Work Lanes\n\n### Lane: frontend\n- **Paths:** `web/`, `styles/`\n1. Build UI controls\n2. Add client tests\n\n### Lane: api\n- **Paths:** `api/`, `db/`\n1. Add endpoints\n"
	parsed := core.ParsePlanLanes(md)
	if len(parsed) != 2 || parsed[0].Name != "frontend" || len(parsed[0].Paths) != 2 || len(parsed[0].Steps) != 2 {
		t.Fatalf("unexpected parsed lanes: %+v", parsed)
	}

	inputs := make([]core.LaneInput, 0, len(parsed))
	for _, p := range parsed {
		inputs = append(inputs, core.LaneInput{ID: p.Name, Title: p.Name, Lane: p.Name, Paths: p.Paths})
	}
	disjoint := core.AnalyzeLaneOverlaps(inputs)
	if disjoint.Mode != core.OrchestrationModeParallelLanes || disjoint.ParallelSafeCount != 2 || len(disjoint.Overlaps) != 0 {
		t.Fatalf("expected parallel_lanes(2), got %+v", disjoint)
	}

	overlapping := core.AnalyzeLaneOverlaps([]core.LaneInput{
		{ID: "ui", Title: "UI", Lane: "ui", Paths: []string{"src/core"}},
		{ID: "be", Title: "Core", Lane: "be", Paths: []string{"src/core/markdown.js"}},
	})
	if overlapping.Mode != core.OrchestrationModeSingleThread || len(overlapping.Overlaps) != 1 || !strings.Contains(strings.ToLower(overlapping.Recommendation), "overlap") {
		t.Fatalf("expected overlap single_thread, got %+v", overlapping)
	}

	unscoped := core.AnalyzeLaneOverlaps([]core.LaneInput{
		{ID: "t1", Title: "Fix A", Description: "No paths"},
		{ID: "t2", Title: "Fix B", Description: "Also no paths"},
	})
	if unscoped.Mode != core.OrchestrationModeSingleThread || len(unscoped.Unscoped) != 2 {
		t.Fatalf("expected unscoped single_thread, got %+v", unscoped)
	}
}

func TestCreatePlanWithLanesAndGraduateToBbeads(t *testing.T) {
	bleedsBin := "/Users/wynterjones/Work/bleeds/bleeds"
	if !core.IsFile(bleedsBin) {
		t.Skip("bleeds binary not built yet")
	}
	t.Setenv("BLEEDS_BIN", bleedsBin)
	t.Setenv("FARMWORK_BEADS_BACKEND", "bleeds")

	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	if _, err := core.InitProject(dir, core.InitOptions{ProjectName: "lanes-demo"}); err != nil {
		t.Fatal(err)
	}

	plan, err := core.CreatePlan(dir, core.CreatePlanOptions{
		Title:   "Parallel Dashboard & API",
		Summary: "Split cleanly into disjoint lanes",
		Lanes: []core.PlanLane{
			{Name: "web", Paths: []string{"web/", "styles/"}, Steps: []string{"Create components", "Wire views"}},
			{Name: "api", Paths: []string{"api/"}, Steps: []string{"Add route", "Add handler tests"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.LaneAnalysis == nil || plan.LaneAnalysis.Mode != core.OrchestrationModeParallelLanes || plan.LaneAnalysis.ParallelSafeCount != 2 {
		t.Fatalf("unexpected plan lane analysis: %+v", plan.LaneAnalysis)
	}
	mdRaw, _ := os.ReadFile(filepath.Join(dir, plan.Path))
	if !strings.Contains(string(mdRaw), "## Work Lanes") || !strings.Contains(string(mdRaw), "### Lane: web") {
		t.Fatalf("missing Work Lanes in plan md")
	}

	grad, err := core.GraduatePlanToBeads(dir, plan.Slug)
	if err != nil || !grad.Graduated || len(grad.Tasks) != 4 || grad.EpicID == nil {
		t.Fatalf("graduate failed: %+v err=%v", grad, err)
	}

	// Repeat call must be idempotent
	grad2, err := core.GraduatePlanToBeads(dir, plan.Slug)
	if err != nil || grad2.Graduated || !grad2.AlreadyGraduated || core.DerefStr(grad2.EpicID) != core.DerefStr(grad.EpicID) {
		t.Fatalf("expected idempotent 2nd graduation, got %+v err=%v", grad2, err)
	}

	// Single-call ready --lanes via bbeads surfaces ONLY the 1st task of each of the 2 lanes!
	readyAny, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	readyRes := readyAny.(core.BeadsReadyResult)
	if readyRes.Backend != "bleeds" {
		t.Fatalf("expected bleeds backend, got %q", readyRes.Backend)
	}
	nonEpics := 0
	for _, iss := range readyRes.Ready {
		if iss.IssueType != "epic" {
			nonEpics++
		}
	}
	if nonEpics != 2 {
		t.Fatalf("expected 2 ready non-epic frontier tasks, got %d (%+v)", nonEpics, readyRes.Ready)
	}
	if readyRes.Lanes == nil || readyRes.Lanes.Mode != core.OrchestrationModeParallelLanes || readyRes.Lanes.ParallelSafeCount != 2 || len(readyRes.Lanes.Unscoped) != 0 {
		t.Fatalf("unexpected lanes report: %+v", readyRes.Lanes)
	}
}
