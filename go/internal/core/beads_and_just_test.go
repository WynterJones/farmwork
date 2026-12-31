package core_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farmwork/internal/core"
)

func TestJustfileAndBbeadsFirstBackend(t *testing.T) {
	bleedsBin := "/Users/wynterjones/Work/bleeds/bleeds"
	if core.IsFile(bleedsBin) {
		t.Setenv("BLEEDS_BIN", bleedsBin)
		t.Setenv("FARMWORK_BEADS_BACKEND", "bleeds")
	}

	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	writeJSON(t, filepath.Join(dir, "package.json"), map[string]any{
		"name": "homestead-app",
		"scripts": map[string]any{
			"test": "echo just-test-ok",
			"lint": "echo just-lint-ok",
		},
	})

	initRes, err := core.InitProject(dir, core.InitOptions{})
	if err != nil || initRes.Blocked {
		t.Fatalf("init failed: %+v err=%v", initRes, err)
	}
	if !core.PathExists(filepath.Join(dir, "justfile")) {
		t.Fatalf("expected justfile created")
	}

	justInfo := core.DetectJustfile(dir)
	if !justInfo.Exists {
		t.Fatalf("expected justfile detected")
	}
	names := map[string]bool{}
	for _, r := range justInfo.Recipes {
		names[r.Name] = true
	}
	for _, want := range []string{"help", "test", "lint", "check", "ready"} {
		if !names[want] {
			t.Fatalf("missing recipe %s", want)
		}
	}

	// Shell injection rejection
	if _, err := core.RunJustRecipe(dir, "test; rm -rf /", nil, 0); err == nil || !strings.Contains(err.Error(), "Invalid just recipe") {
		t.Fatalf("expected shell injection rejected, got %v", err)
	}

	if core.IsJustAvailable() {
		runRes, err := core.RunJustRecipe(dir, "test", nil, 0)
		if err != nil || !runRes.Passed || !strings.Contains(runRes.Output, "just-test-ok") {
			t.Fatalf("just test failed: %+v err=%v", runRes, err)
		}
	}

	if core.IsFile(bleedsBin) {
		if !core.PathExists(filepath.Join(dir, ".bleeds", "bleeds.db")) {
			t.Fatalf("expected .bleeds/bleeds.db initialized")
		}
		prio := 1
		createdAny, err := core.RunBeadsAction(dir, core.BeadsActionOptions{
			Action:   "create",
			Title:    "Ship bleeds-first backend",
			Type:     "feature",
			Priority: &prio,
		})
		if err != nil {
			t.Fatal(err)
		}
		created := createdAny.(map[string]any)
		iss := created["issue"].(*core.BeadsIssue)
		if iss == nil || iss.ID == "" {
			t.Fatalf("expected created issue id, got %+v", created)
		}

		st := core.GetBeadsState(dir, true)
		if st.Backend != "bleeds" || !st.Initialized || st.Summary.Ready != 1 {
			t.Fatalf("unexpected bleeds state: %+v", st)
		}

		if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "claim", ID: iss.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "close", ID: iss.ID, Reason: "Verified"}); err != nil {
			t.Fatal(err)
		}
		after := core.GetBeadsState(dir, false)
		if after.Backend != "bleeds" || after.Summary.Closed != 1 || after.Summary.Ready != 0 {
			t.Fatalf("unexpected state after close: %+v", after)
		}

		// Backup/sync works via bleeds
		if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "sync"}); err != nil {
			t.Fatal(err)
		}
		if !core.PathExists(filepath.Join(dir, ".bleeds", "bleeds-backup", "issues.jsonl")) {
			t.Fatalf("expected backup issues.jsonl after sync")
		}
	}

	// JSONL fallback works even without bleeds.db or bd
	fbDir := t.TempDir()
	writeFile(t, filepath.Join(fbDir, ".bleeds", "issues.jsonl"),
		`{"id":"fb-1","title":"Fallback issue","status":"open","priority":2,"issue_type":"task"}`+"\n")
	fbState := core.GetBeadsState(fbDir, true)
	if !fbState.Initialized || fbState.Summary.Total != 1 || fbState.Summary.Ready != 1 {
		t.Fatalf("expected jsonl fallback state, got %+v", fbState)
	}
}

func TestJustPrivateSmugglingAndTimeoutGroupKill(t *testing.T) {
	if !core.IsJustAvailable() {
		t.Skip("just not installed")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "priv_ran.txt")
	jf := "pub:\n    echo PUB\n\nwitharg x:\n    echo ARG={{x}}\n\n_priv:\n    echo BAD > " + marker + "\n\nhang:\n    sh -c 'sleep 6 & wait'\n"
	writeFile(t, filepath.Join(dir, "justfile"), jf)

	// Direct private recipe blocked
	if _, err := core.RunJustRecipe(dir, "_priv", nil, 0); err == nil {
		t.Fatalf("expected private recipe blocked")
	}
	// Extra arg smuggling on 0-param recipe blocked
	if _, err := core.RunJustRecipe(dir, "pub", []string{"_priv"}, 0); err == nil {
		t.Fatalf("expected smuggling _priv via pub args blocked")
	}
	// Extra arg smuggling past arity on 1-param recipe blocked
	if _, err := core.RunJustRecipe(dir, "witharg", []string{"ok", "_priv"}, 0); err == nil {
		t.Fatalf("expected smuggling _priv via witharg extra arg blocked")
	}
	// Option flag smuggling blocked
	if _, err := core.RunJustRecipe(dir, "witharg", []string{"--shell"}, 0); err == nil {
		t.Fatalf("expected flag arg blocked")
	}
	if core.PathExists(marker) {
		t.Fatalf("private recipe was executed!")
	}

	// Valid 1-arg invocation still works
	okRes, err := core.RunJustRecipe(dir, "witharg", []string{"hello"}, 0)
	if err != nil || !okRes.Passed || !strings.Contains(okRes.Output, "ARG=hello") {
		t.Fatalf("expected valid witharg run, got %+v err=%v", okRes, err)
	}

	// Timeout kills entire process group (grandchild sleep 6 must NOT hang)
	t0 := time.Now()
	hangRes, err := core.RunJustRecipe(dir, "hang", nil, 250)
	elapsed := time.Since(t0)
	if err != nil || hangRes.Passed || !hangRes.TimedOut {
		t.Fatalf("expected timed out hang recipe, got %+v err=%v", hangRes, err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("just hang grandchild was not killed on timeout (took %v)", elapsed)
	}
}

func TestBbeadsAtomicClaimWithPriorityDoesNotBypassClaim(t *testing.T) {
	bleedsBin := "/Users/wynterjones/Work/bleeds/bleeds"
	if !core.IsFile(bleedsBin) {
		t.Skip("bleeds binary not built yet")
	}
	t.Setenv("BLEEDS_BIN", bleedsBin)
	t.Setenv("FARMWORK_BEADS_BACKEND", "bleeds")

	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	if _, err := core.InitProject(dir, core.InitOptions{ProjectName: "claim-cas"}); err != nil {
		t.Fatal(err)
	}
	p2 := 2
	createdAny, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "create", Title: "Contested", Priority: &p2})
	if err != nil {
		t.Fatal(err)
	}
	id := createdAny.(map[string]any)["issue"].(*core.BeadsIssue).ID

	// agent-a claims it
	if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "claim", ID: id, Assignee: "agent-a"}); err != nil {
		t.Fatal(err)
	}

	// agent-b attempts claim WITH priority=0 -> must FAIL (must NOT bypass claim via update!)
	p0 := 0
	if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "claim", ID: id, Assignee: "agent-b", Priority: &p0}); err == nil {
		t.Fatalf("expected agent-b claim with priority to fail when already claimed by agent-a")
	}

	// Verify assignee is still agent-a and priority is still 2
	st := core.GetBeadsState(dir, true)
	if len(st.Issues) != 1 || st.Issues[0].Assignee != "agent-a" || st.Issues[0].Priority != 2 {
		t.Fatalf("issue was corrupted by rejected claim: %+v", st.Issues)
	}

	// Same actor re-claiming WITH priority=0 succeeds and updates priority
	if _, err := core.RunBeadsAction(dir, core.BeadsActionOptions{Action: "claim", ID: id, Assignee: "agent-a", Priority: &p0}); err != nil {
		t.Fatalf("expected owner claim+priority to succeed: %v", err)
	}
	st2 := core.GetBeadsState(dir, true)
	if st2.Issues[0].Assignee != "agent-a" || st2.Issues[0].Priority != 0 {
		t.Fatalf("expected priority updated to 0 for owner: %+v", st2.Issues)
	}
}

func TestFreshCloneWithOnlyBleedsGitignoreCanBeInitialized(t *testing.T) {
	if _, ok := core.ResolveBbeadsBinary(); !ok {
		t.Skip("bleeds is not installed")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".bleeds", ".gitignore"), "*.db\n")
	if core.GetBeadsState(dir, false).Initialized {
		t.Fatalf("a clone with only .bleeds/.gitignore must not count as initialized")
	}
	res, err := core.InitBeads(dir, "clone")
	if err != nil || !res.Created || res.Backend != "bleeds" {
		t.Fatalf("InitBeads on a fresh clone = %+v err=%v", res, err)
	}
	if !core.GetBeadsState(dir, false).Initialized {
		t.Fatalf("expected the clone to be initialized")
	}
}
