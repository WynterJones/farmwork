package core_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farmwork/internal/core"
)

func commitOld(t *testing.T, dir string, days int) {
	t.Helper()
	runGitTest(t, dir, "add", "-A", "-f")
	date := time.Now().AddDate(0, 0, -days).Format(time.RFC3339)
	cmd := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "old")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit failed: %v\n%s", err, out)
	}
}

func junkRepo(t *testing.T, files map[string]string, days int) string {
	t.Helper()
	t.Setenv("FARMWORK_HOME", t.TempDir())
	dir := t.TempDir()
	runGitTest(t, dir, "init", "-q")
	for p, c := range files {
		writeFile(t, filepath.Join(dir, p), c)
	}
	commitOld(t, dir, days)
	return dir
}

func scanJunk(t *testing.T, dir string) map[string]core.JunkFinding {
	t.Helper()
	res, err := core.ScanJunk(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]core.JunkFinding{}
	for _, f := range res.Findings {
		out[f.File] = f
	}
	if len(out) != res.SafeCount+res.ReviewCount || res.Clean != (len(out) == 0) {
		t.Fatalf("counts do not match findings: %+v", res)
	}
	return out
}

func TestScanJunkFindsJunkAndKeepsRealFiles(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		".DS_Store":                   "x",
		"src/app.js":                  "code",
		"src/app.js.orig":             "code",
		"src/app copy.js":             "code",
		"config.yml":                  "a",
		"config-old.yml":              "a",
		"debug.log":                   "x",
		"Screenshot 2026-01-02.png":   "png",
		"HANDOFF.md":                  "old notes",
		"docs/empty.md":               "",
		"README.md":                   "See ![ui](docs/screenshot-home.png), [two](docs/screenshot%20two.png) and MIGRATION_NOTES.md",
		"docs/screenshot-home.png":    "png",
		"docs/screenshot two.png":     "png",
		"MIGRATION_NOTES.md":          "used",
		"app/models/home.rb":          "code",
		"app/models/home_copy.rb":     "code",
		"app/icons/ui-copy.svg":       "svg",
		"db/migrate/030_backup.sql":   "sql",
		"store/screenshot-01.png":     "png",
		"chrome-web-store/shot.png":   "png",
		"chrome-web-store/before.png": "png",
		"_PLANS/BELL_FIXES.md":        "plan",
		"docs/guide.md":               "guide",
		"src/ScreenshotEditor.swift":  "code",
	}, 60)
	got := scanJunk(t, dir)
	want := map[string]core.JunkTier{
		".DS_Store":                 core.JunkTierSafe,
		"src/app.js.orig":           core.JunkTierSafe,
		"src/app copy.js":           core.JunkTierReview,
		"config-old.yml":            core.JunkTierReview,
		"debug.log":                 core.JunkTierReview,
		"Screenshot 2026-01-02.png": core.JunkTierReview,
		"HANDOFF.md":                core.JunkTierReview,
		"docs/empty.md":             core.JunkTierReview,
	}
	for f, tier := range want {
		if got[f].Tier != tier {
			t.Errorf("%s: want tier %q, got %q", f, tier, got[f].Tier)
		}
	}
	for f := range got {
		if _, ok := want[f]; !ok {
			t.Errorf("real file reported as junk: %s", f)
		}
	}
}

func TestScanJunkLeavesFreshEditedAndKeptFilesAlone(t *testing.T) {
	dir := junkRepo(t, map[string]string{"HANDOFF.md": "a", "debug.log": "a", "notes/trace.log": "a", "old.bak": "a"}, 20)
	if got := scanJunk(t, dir); len(got) != 3 || got["HANDOFF.md"].File != "" {
		t.Fatalf("a 20 day old note is too fresh, the other 3 are not: %+v", got)
	}
	writeFile(t, filepath.Join(dir, "debug.log"), "being edited")
	writeFile(t, filepath.Join(dir, "old.bak"), "staged")
	runGitTest(t, dir, "add", "old.bak")
	writeFile(t, filepath.Join(dir, "screenshot-new.png"), "untracked and new")
	writeJSON(t, filepath.Join(dir, ".farmwork.json"), map[string]any{"version": "3.4.0", "clean": map[string]any{"keep": []string{"notes/"}}})
	if got := scanJunk(t, dir); len(got) != 0 {
		t.Fatalf("expected nothing, got %+v", got)
	}
}

func TestCleanAndRestoreJunk(t *testing.T) {
	dir := junkRepo(t, map[string]string{".DS_Store": "x", "debug.log": "log body", "HANDOFF.md": "note", "main.go": "code"}, 60)
	exists := func(p string) bool { return core.PathExists(filepath.Join(dir, p)) }

	for _, bad := range []string{"main.go", "../main.go", filepath.Join(dir, "debug.log")} {
		if _, err := core.CleanJunk(dir, []string{"debug.log", bad}); err == nil {
			t.Fatalf("%s must be refused", bad)
		}
	}
	if !exists("debug.log") || !exists("main.go") {
		t.Fatal("a refused request must move nothing")
	}

	safe, err := core.CleanJunk(dir, nil)
	if err != nil || strings.Join(safe.Moved, ",") != ".DS_Store" || safe.NeedsReview != 2 {
		t.Fatalf("only the safe file should move by default: %+v %v", safe, err)
	}
	if exists(".DS_Store") || !exists("debug.log") || !exists("HANDOFF.md") {
		t.Fatal("wrong files moved")
	}

	named, err := core.CleanJunk(dir, []string{"./debug.log", "debug.log"})
	if err != nil || len(named.Moved) != 1 || named.NeedsReview != 1 || exists("debug.log") {
		t.Fatalf("named file should move once: %+v %v", named, err)
	}

	if _, err := core.RestoreJunk(dir, "../"+named.ID); err == nil {
		t.Fatal("a path must not be accepted as an id")
	}
	writeFile(t, filepath.Join(dir, "debug.log"), "newer")
	res, err := core.RestoreJunk(dir, "")
	if err != nil || len(res.Skipped) != 1 || len(res.Restored) != 0 {
		t.Fatalf("restore must not overwrite: %+v %v", res, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "debug.log")); string(raw) != "newer" {
		t.Fatal("newer file was overwritten")
	}
	_ = os.Remove(filepath.Join(dir, "debug.log"))
	if _, err := core.RestoreJunk(dir, named.ID); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "debug.log")); string(raw) != "log body" {
		t.Fatalf("restored content is wrong: %q", raw)
	}
	if _, err := core.RestoreJunk(dir, safe.ID); err != nil || !exists(".DS_Store") {
		t.Fatalf("older cleanup should restore by id: %v", err)
	}
	if _, err := core.RestoreJunk(dir, ""); err == nil {
		t.Fatal("nothing should be left to restore")
	}
}

func TestAuditReportsJunkAndStaysStable(t *testing.T) {
	dir := junkRepo(t, map[string]string{"package.json": `{"name":"junk-demo"}`, "debug.log": "x"}, 60)
	if _, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		res, err := core.RunAudit(dir)
		if err != nil || res.Junk.ReviewCount != 1 {
			t.Fatalf("audit should report the log: %+v %v", res.Junk, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "_AUDIT", "FARMHOUSE.md"))
	if !strings.Contains(string(raw), "| Junk Files | 0 safe to clear · 1 to review") || strings.Contains(string(raw), "%!") {
		t.Fatalf("report row missing or malformed:\n%s", raw)
	}
	if !core.PathExists(filepath.Join(dir, "debug.log")) {
		t.Fatal("an audit must never move files")
	}
}

func TestForcedInitKeepsCleanConfig(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"version":"3.4.0","name":"x","clean":{"keep":["evidence/"]}}`
	if err := os.WriteFile(filepath.Join(dir, ".farmwork.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	no := false
	if _, err := core.InitProject(dir, core.InitOptions{Force: true, IncludeBeads: &no}); err != nil {
		t.Fatal(err)
	}
	m := core.ReadManifest(dir)
	if m == nil || len(m.Clean.Keep) != 1 || m.Clean.Keep[0] != "evidence/" {
		t.Fatalf("keep list lost after forced init: %+v", m)
	}
}

func TestScanJunkFindsNeverCommittedFilesAndAgentLeftovers(t *testing.T) {
	dir := junkRepo(t, map[string]string{
		".gitignore": ".farmwork/\n", "README.md": "see used.png and .farmwork/evidence and old work in run", "src/app.js": "code",
	}, 60)
	old := time.Now().AddDate(0, 0, -40)
	write := func(rel string, at time.Time) {
		p := filepath.Join(dir, rel)
		writeFile(t, p, "chart.png used.png")
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"docs/chart.png", "docs/make_chart.py", "used.png", "public/logo.png", ".env.local",
		".farmwork/run/a.log", ".farmwork/run/node_modules/x/i.js", ".farmwork/export.csv", ".farmwork/evidence/a.txt", ".farmwork/active/old.txt"} {
		write(rel, old)
	}
	write("new.py", time.Now())
	write(".farmwork/active/new.txt", time.Now())
	write(".farmwork/run/node_modules/x/fresh.js", time.Now())
	write(".farmwork/run/clone/.git/index", time.Now())
	runGitTest(t, dir, "worktree", "add", "-q", ".farmwork/tree", "-b", "side")
	for _, rel := range []string{".farmwork/tree/.git", ".farmwork/tree/.gitignore", ".farmwork/tree/README.md", ".farmwork/tree/src/app.js"} {
		if err := os.Chtimes(filepath.Join(dir, rel), old, old); err != nil {
			t.Fatal(err)
		}
	}

	got := scanJunk(t, dir)
	want := map[string]string{
		"docs/chart.png": "never-committed", "docs/make_chart.py": "never-committed",
		".farmwork/run": "agent-leftover", ".farmwork/export.csv": "agent-leftover", ".farmwork/tree": "worktree",
	}
	for f, kind := range want {
		if got[f].Kind != kind || got[f].Tier != core.JunkTierReview {
			t.Errorf("%s: want %s for review, got %+v", f, kind, got[f])
		}
	}
	for f := range got {
		if want[f] == "" {
			t.Errorf("should have been left alone: %s", f)
		}
	}

	if _, err := core.CleanJunk(dir, []string{".farmwork/run", ".farmwork/tree"}); err == nil || !strings.Contains(err.Error(), "git worktree remove") {
		t.Fatalf("a worktree must be refused: %v", err)
	}
	if !core.PathExists(filepath.Join(dir, ".farmwork/run/a.log")) {
		t.Fatal("a refused cleanup must not move anything")
	}
	res, err := core.CleanJunk(dir, []string{".farmwork/run/", "docs/chart.png"})
	if err != nil || len(res.Moved) != 2 || core.PathExists(filepath.Join(dir, ".farmwork/run")) {
		t.Fatalf("folder was not moved: %+v %v", res, err)
	}
	back, err := core.RestoreJunk(dir, "")
	if err != nil || len(back.Restored) != 2 || !core.PathExists(filepath.Join(dir, ".farmwork/run/node_modules/x/i.js")) {
		t.Fatalf("folder was not restored: %+v %v", back, err)
	}
}
