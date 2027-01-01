package core_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"farmwork/internal/core"
)

func staleDocs(t *testing.T, dir string) []string {
	t.Helper()
	res, err := core.ScanJunk(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, f := range res.Findings {
		if f.Kind != "stale-doc" {
			continue
		}
		if f.Tier != core.JunkTierReview {
			t.Errorf("%s must never be cleared without being named", f.File)
		}
		out = append(out, f.File)
	}
	return out
}

func wantStale(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := staleDocs(t, dir); !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Errorf("stale docs:\n got %q\nwant %q", got, want)
	}
}

func TestStaleDocsListsOldPlanningDocsEvenWhenLinked(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		"README.md":                      "Read [the plan](./prd.md), then docs/LAUNCH_BRIEF.md. Old: handoff/phase1/README.md",
		"AGENTS.md":                      "Start with prd.md",
		".dockerignore":                  "handoff/\nprd.md",
		"prd.md":                         "plan",
		"docs/LAUNCH_BRIEF.md":           "brief",
		"docs/guide.md":                  "guide",
		"docs/debrief.md":                "not a brief",
		"src/prompts/brief.md":           "loaded by folder",
		"templates/shop/PRD.md":          "product content",
		"_PLANS/HANDOFF_PLAN.md":         "plan",
		"handoff/phase1/README.md":       "done",
		"handoff/phase1/steps/one.md":    "done",
		"handoff/phase10/README.md":      "done",
		"handoff/live/run.mjs":           "code",
		"handoff/live/README.md":         "used by just",
		"handoff/notes.md":               "loose",
		"justfile":                       "run:\n  node handoff/live/run.mjs",
		"src/handoff/screen.js":          "feature",
		"src/handoff/README.md":          "feature docs",
		"docs/overskill-handoff/a/01.md": "done",
	}, 60)
	wantStale(t, dir, "docs/LAUNCH_BRIEF.md", "docs/overskill-handoff/a", "handoff/notes.md", "handoff/phase1", "handoff/phase10", "prd.md")

	got := scanJunk(t, dir)
	if want := []string{"AGENTS.md", "README.md"}; !reflect.DeepEqual(got["prd.md"].Mentions, want) {
		t.Errorf("prd.md mentions: got %q, want %q", got["prd.md"].Mentions, want)
	}
	if !strings.Contains(got["prd.md"].Reason, "`AGENTS.md`, `README.md`") {
		t.Errorf("the reason should name the linking docs: %q", got["prd.md"].Reason)
	}
	if m := got["handoff/phase10"].Mentions; len(m) != 0 {
		t.Errorf("a link to phase1 is not a link to phase10: %q", m)
	}
}

func TestStaleDocsAgeIgnoresTouchUpsButNotRealEdits(t *testing.T) {
	long := strings.Repeat("line\n", 100)
	dir := junkRepo(t, map[string]string{"prd.md": long, "ROADMAP.md": long, "handoff/a/x.md": long, "handoff/b/x.md": long, "handoff/c/x.md": long, "handoff/c/gone.md": long}, 60)
	writeFile(t, filepath.Join(dir, "prd.md"), "new link\n"+long)
	writeFile(t, filepath.Join(dir, "handoff/a/x.md"), "new link\n"+long)
	writeFile(t, filepath.Join(dir, "handoff/b/more.md"), long)
	if err := os.Remove(filepath.Join(dir, "handoff/c/gone.md")); err != nil {
		t.Fatal(err)
	}
	commitOld(t, dir, 3)
	// Small edits add up: 6 + 6 lines in a 100 line roadmap is real work.
	writeFile(t, filepath.Join(dir, "ROADMAP.md"), strings.Repeat("a\n", 6)+long)
	commitOld(t, dir, 2)
	writeFile(t, filepath.Join(dir, "ROADMAP.md"), strings.Repeat("a\n", 12)+long)
	commitOld(t, dir, 1)
	wantStale(t, dir, "handoff/a", "prd.md")
	if age := scanJunk(t, dir)["prd.md"].AgeDays; age < 59 {
		t.Errorf("a one line touch-up reset the age to %d", age)
	}
}

func TestStaleDocsSkipsAnythingInUse(t *testing.T) {
	files := map[string]string{
		"handoff/a/README.md": "x", "handoff/b/README.md": "x", "handoff/c/README.md": "x",
		"docs/PLAN.md": "x", "HANDOFF.md": "x", ".farmwork.json": `{"clean":{"keep":["HANDOFF.md","handoff/c/README.md"]}}`,
	}
	dir := junkRepo(t, files, 60)
	wantStale(t, dir, "docs/PLAN.md", "handoff/a", "handoff/b")

	writeFile(t, filepath.Join(dir, "docs/PLAN.md"), "being edited")
	writeFile(t, filepath.Join(dir, "handoff/a/new.md"), "never committed")
	wantStale(t, dir, "handoff/b")

	files["build.js"] = "glob(join('handoff', name))"
	wantStale(t, junkRepo(t, files, 60), "docs/PLAN.md")
}

func TestStaleHandoffFolderMovesAndComesBackWhole(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		"README.md": "hi", "handoff/a/README.md": "x", "handoff/a/sub/Screenshot 1.png": "png",
		"handoff/a/debug.log": "log", "handoff/b/README.md": "x",
	}, 60)
	if got := scanJunk(t, dir); len(got) != 2 {
		t.Fatalf("files inside a listed folder should not be listed again: %+v", got)
	}
	if res, err := core.CleanJunk(dir, nil); err != nil || len(res.Moved) != 0 {
		t.Fatalf("plain apply must not move planning docs: %+v %v", res, err)
	}
	if _, err := core.CleanJunk(dir, []string{"handoff/a/"}); err != nil {
		t.Fatal(err)
	}
	if core.PathExists(filepath.Join(dir, "handoff/a")) || !core.PathExists(filepath.Join(dir, "handoff/b/README.md")) {
		t.Fatal("only the named folder should move")
	}
	if _, err := core.RestoreJunk(dir, ""); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"README.md", "sub/Screenshot 1.png", "debug.log"} {
		if !core.PathExists(filepath.Join(dir, "handoff/a", f)) {
			t.Errorf("%s did not come back", f)
		}
	}
	status := exec.Command("git", "status", "--porcelain")
	status.Dir = dir
	if out, err := status.CombinedOutput(); err != nil || len(out) != 0 {
		t.Errorf("restore should leave git clean: %s %v", out, err)
	}
}

func TestStaleDocsInUseByRelativePathsLinksAndDocsSites(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		"handoff/run.sh": "node ./phase1/run.mjs", "handoff/phase1/run.mjs": "x", "handoff/phase1/README.md": "x",
		"handoff/phase2/README.md": "x", "handoff/index.md": "see ./phase2/README.md",
		"docs/PLAN.md": "x", "docs/ROADMAP.md": "x", "docs/PROPOSAL.md": "x", "sidebars.js": "['ROADMAP']",
		"build/gen.sh": "cat docs/PROPOSAL.md", "docs/index.md": "see prds/a/x.md", "docs/prds/a/x.md": "x",
	}, 60)
	if err := os.Symlink("docs/PLAN.md", filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	commitOld(t, dir, 60)
	wantStale(t, dir, "docs/prds/a", "handoff/index.md", "handoff/phase2")
	got := scanJunk(t, dir)
	if m := got["handoff/phase2"].Mentions; !reflect.DeepEqual(m, []string{"handoff/index.md"}) {
		t.Errorf("relative link not reported: %q", m)
	}
	if m := got["docs/prds/a"].Mentions; !reflect.DeepEqual(m, []string{"docs/index.md"}) {
		t.Errorf("link relative to docs/ not reported: %q", m)
	}

	joined := junkRepo(t, map[string]string{"docs/handoff/a.md": "x", "gen.js": "path.join('docs', 'handoff')"}, 60)
	wantStale(t, joined)
}

func TestStaleDocsKeepFoldersWithUncommittedFilesOrSymlinks(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		".gitignore": ".env\nactive/\n", "handoff/a/README.md": "x", "handoff/b/README.md": "x",
		"handoff/c/README.md": "x", "handoff/c/build/notes.md": "x", "docs/handoff/README.md": "x", "real.md": "x",
	}, 60)
	writeFile(t, filepath.Join(dir, "handoff/a/.env"), "ignored")
	writeFile(t, filepath.Join(dir, "handoff/c/build/notes.md"), "being edited")
	writeFile(t, filepath.Join(dir, "docs/handoff/active/x.md"), "ignored")
	writeFile(t, filepath.Join(dir, "handoff/b/.DS_Store"), "x")
	if err := os.Symlink("real.md", filepath.Join(dir, "prd.md")); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", "prd.md")
	commit := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "link", "--date=2020-01-01T00:00:00Z", "--", "prd.md")
	commit.Dir, commit.Env = dir, append(os.Environ(), "GIT_COMMITTER_DATE=2020-01-01T00:00:00Z")
	if out, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	wantStale(t, dir, "handoff/b")
}

func TestStaleDocsJudgeEachFileByItsOwnEdits(t *testing.T) {
	long := strings.Repeat("line\n", 300)
	dir := junkRepo(t, map[string]string{
		"docs/prds/one.md": long, "docs/prds/two.md": long, "handoff/demo.mp4": strings.Repeat("\x00\n", 9000),
		"handoff/README.md": "a\nb\n", "brief.md": strings.Repeat("line\n", 29), "plan.md": strings.Repeat("line\n", 100),
	}, 60)
	writeFile(t, filepath.Join(dir, "docs/prds/new.md"), long)
	writeFile(t, filepath.Join(dir, "handoff/README.md"), "rewritten\nall\n")
	writeFile(t, filepath.Join(dir, "brief.md"), "fixed link\n"+strings.Repeat("line\n", 28))
	writeFile(t, filepath.Join(dir, "plan.md"), strings.Repeat("new\n", 9)+strings.Repeat("line\n", 91))
	commitOld(t, dir, 1)
	wantStale(t, dir, "brief.md", "docs/prds/one.md", "docs/prds/two.md", "plan.md")
}
