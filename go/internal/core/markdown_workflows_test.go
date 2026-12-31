package core_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"farmwork/internal/core"
)

func TestMarkdownWorkflowsEndToEnd(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{
		"name":    "sample-app",
		"scripts": map[string]any{"test": "echo ok"},
	})
	writeFile(t, filepath.Join(dir, "app.test.js"), "console.log('test');\n")

	initRes, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	if err != nil || initRes.Blocked {
		t.Fatalf("init failed: %+v err=%v", initRes, err)
	}
	if initRes.ProjectName != "sample-app" {
		t.Fatalf("expected sample-app, got %s", initRes.ProjectName)
	}
	if core.PathExists(filepath.Join(dir, "_AUDIT", "COMPOST.md")) {
		t.Fatalf("COMPOST.md must be created lazily")
	}
	agentsRaw, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if n := len(strings.Split(string(agentsRaw), "\n")); n >= 50 {
		t.Fatalf("expected lean AGENTS.md (<50L), got %d", n)
	}

	if _, err := core.PlantIdea(dir, "Dark Mode Toggle", "Support system theme", []string{"CSS vars"}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.PlantIdea(dir, "Old Stale Idea", "Should auto-compost", nil); err != nil {
		t.Fatal(err)
	}

	gardenPath := filepath.Join(dir, "_AUDIT", "GARDEN.md")
	oldDate := time.Now().UTC().AddDate(0, 0, -70).Format("2006-01-02")
	gRaw, _ := os.ReadFile(gardenPath)
	re := regexp.MustCompile(`### Old Stale Idea\n\*\*Planted:\*\* \d{4}-\d{2}-\d{2}`)
	updated := re.ReplaceAllString(string(gRaw), "### Old Stale Idea\n**Planted:** "+oldDate)
	writeFile(t, gardenPath, updated)

	auditRes, err := core.RunAudit(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(auditRes.GardenResult.AutoComposted) != 1 || auditRes.GardenResult.AutoComposted[0] != "Old Stale Idea" {
		t.Fatalf("expected Old Stale Idea auto-composted, got %+v", auditRes.GardenResult)
	}
	if len(core.ParseGarden(dir).Ideas) != 1 || len(core.ParseCompost(dir).Items) != 1 {
		t.Fatalf("unexpected garden/compost counts")
	}

	plan, err := core.CreatePlan(dir, core.CreatePlanOptions{
		Title:    "Dark Mode Toggle",
		Summary:  "Add theme support",
		Steps:    []string{"Add tokens", "Wire toggle"},
		FromIdea: "Dark Mode Toggle",
	})
	if err != nil || !plan.Graduated {
		t.Fatalf("createPlan failed: %+v err=%v", plan, err)
	}
	if len(core.ListPlans(dir)) != 1 || len(core.ParseGarden(dir).Ideas) != 0 || len(core.ParseGarden(dir).Graduated) != 1 {
		t.Fatalf("expected idea graduated to plan")
	}

	if _, err := core.CompletePlan(dir, plan.Slug); err != nil {
		t.Fatal(err)
	}
	if !core.ListPlans(dir)[0].Completed {
		t.Fatalf("expected plan completed")
	}

	// Checklist operations
	cl := core.ParseChecklist(dir)
	if len(cl.Items) < 6 {
		t.Fatalf("expected >=6 checklist items, got %d", len(cl.Items))
	}
	if _, err := core.SetChecklistItem(dir, "2", "complete", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := core.SetChecklistItem(dir, "3", "skip", nil, nil); err != nil {
		t.Fatal(err)
	}
	afterToggle := core.ParseChecklist(dir)
	if afterToggle.Items[1].State != "complete" || afterToggle.Items[2].State != "skip" || afterToggle.Summary.ActiveTotal != afterToggle.Summary.Total-1 {
		t.Fatalf("unexpected checklist state after toggle: %+v", afterToggle.Summary)
	}
	if _, err := core.AddChecklistItem(dir, "Release", "Verify changelog", nil, nil); err != nil {
		t.Fatal(err)
	}
	items := core.ParseChecklist(dir).Items
	if items[len(items)-1].Title != "Verify changelog" {
		t.Fatalf("expected Verify changelog at end, got %s", items[len(items)-1].Title)
	}

	if _, err := core.CompostIdea(dir, "Blockchain Auth", "Unnecessary complexity", ""); err != nil {
		t.Fatal(err)
	}
	if len(core.ParseCompost(dir).Items) != 2 {
		t.Fatalf("expected 2 compost items")
	}

	scoreBefore := core.ComputeHealth(dir, false).Score
	gRes, err := core.RunGates(dir, []string{"test"}, 0)
	if err != nil || !gRes.AllPassed || core.ComputeHealth(dir, false).Score <= scoreBefore {
		t.Fatalf("expected gates pass and score increase (err=%v)", err)
	}
}

func TestChecklistBigPlansAndCapAndBeadsLink(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{"name": "split-app", "scripts": map[string]any{"test": "echo ok"}})
	if _, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}

	for _, it := range core.ParseChecklist(dir).Items {
		if _, err := core.SetChecklistItem(dir, it.DisplayTitle, "complete", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	before := core.ComputeHealth(dir, false)
	plan, err := core.CreatePlan(dir, core.CreatePlanOptions{Title: "Offline Sync", Steps: []string{"Add queue", "Add retry"}})
	if err != nil || !plan.ChecklistLinked {
		t.Fatalf("expected plan linked to checklist: %+v err=%v", plan, err)
	}
	after := core.ComputeHealth(dir, false)
	if after.Metrics.ChecklistPercent != 100 || after.Metrics.BigPlans != 1 || after.Score != before.Score {
		t.Fatalf("big plan should not reduce health score: before=%v after=%v", before.Score, after.Score)
	}

	if _, err := core.LinkChecklistItem(dir, "Offline Sync", core.StrPtr("bd-42"), nil); err != nil {
		t.Fatal(err)
	}
	doneItem := core.CompleteChecklistForBeads(dir, "bd-42")
	if doneItem == nil || doneItem.State != "complete" {
		t.Fatalf("expected linked checklist item completed on beads close")
	}
	if core.CompleteChecklistForBeads(dir, "bd-unlinked") != nil {
		t.Fatalf("expected nil for unlinked beads id")
	}
	if core.ParseChecklist(dir).Summary.BigPlans.Completed != 1 {
		t.Fatalf("expected 1 big plan completed")
	}

	// Hard cap
	active := core.ParseChecklist(dir).Summary.ActiveTotal
	mRaw := core.ReadManifestRaw(dir)
	mRaw["limits"] = map[string]any{"maxChecklistItems": active}
	writeJSON(t, filepath.Join(dir, ".farmwork.json"), mRaw)

	if _, err := core.AddChecklistItem(dir, "", "Granular task 1", nil, nil); err == nil || !strings.Contains(err.Error(), "cap") {
		t.Fatalf("expected cap error, got %v", err)
	}
	capped, err := core.CreatePlan(dir, core.CreatePlanOptions{Title: "Billing Revamp"})
	if err != nil || capped.ChecklistLinked || capped.ChecklistWarning == nil || !strings.Contains(*capped.ChecklistWarning, "Bleeds") {
		t.Fatalf("expected capped plan warning, got %+v err=%v", capped, err)
	}
	if !core.PathExists(filepath.Join(dir, capped.Path)) {
		t.Fatalf("plan file should still be written when checklist capped")
	}
}
