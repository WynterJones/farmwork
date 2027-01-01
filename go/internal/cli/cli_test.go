package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farmwork/internal/cli"
	"farmwork/internal/core"
)

func TestCLICommandsEndToEnd(t *testing.T) {
	// --version
	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"--version"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("--version exit %d", code)
	}
	if strings.TrimSpace(out.String()) != core.Version {
		t.Fatalf("expected %s, got %q", core.Version, out.String())
	}

	// --help
	out.Reset()
	if code := cli.Run([]string{"--help"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("--help exit %d", code)
	}
	if !strings.Contains(out.String(), "Farmwork v3") {
		t.Fatalf("unexpected help output")
	}

	dir := t.TempDir()
	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	_ = core.WriteJSONFile(filepath.Join(dir, "package.json"), map[string]any{
		"name":    "cli-demo",
		"scripts": map[string]any{"test": "echo cli-test-ok"},
	})

	run := func(args ...string) (int, string) {
		var o, e bytes.Buffer
		c := cli.Run(args, strings.NewReader(""), &o, &e)
		return c, o.String()
	}

	// init
	if code, body := run("init", "-y", "--no-beads", "--json"); code != 0 || !strings.Contains(body, `"projectName":"cli-demo"`) {
		t.Fatalf("init failed: code=%d body=%s", code, body)
	}

	// status --json (compact) vs status --json --full
	code, compactStr := run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json failed")
	}
	code, fullStr := run("status", "--json", "--full")
	if code != 0 {
		t.Fatalf("status --json --full failed")
	}
	if len(compactStr) >= len(fullStr) {
		t.Fatalf("expected compact status (%dB) smaller than full (%dB)", len(compactStr), len(fullStr))
	}

	// gates, security, audit, doctor, garden, checklist, plan, just, beads
	if code, body := run("gates", "--only", "test,security", "--json"); code != 0 || !strings.Contains(body, `"allPassed":true`) {
		t.Fatalf("gates failed: code=%d body=%s", code, body)
	}
	if code, body := run("security", "--skip-deps", "--json"); code != 0 || !strings.Contains(body, `"passed":true`) {
		t.Fatalf("security failed: code=%d body=%s", code, body)
	}
	if code, _ := run("audit", "--json"); code != 0 {
		t.Fatalf("audit failed")
	}
	if code, body := run("doctor", "--json"); code != 0 || !strings.Contains(body, `"checks"`) {
		t.Fatalf("doctor failed: code=%d body=%s", code, body)
	}
	if code, body := run("garden", "plant", "CLI Idea", "--json"); code != 0 || !strings.Contains(body, `"added":true`) {
		t.Fatalf("garden plant failed: code=%d body=%s", code, body)
	}
	if code, body := run("checklist", "add", "Ship v3.5", "--json"); code != 0 || !strings.Contains(body, "Ship v3.5") {
		t.Fatalf("checklist add failed: code=%d body=%s", code, body)
	}
	if code, body := run("plan", "create", "Go CLI Launch", "--json"); code != 0 || !strings.Contains(body, "GO_CLI_LAUNCH.md") {
		t.Fatalf("plan create failed: code=%d body=%s", code, body)
	}
	t.Setenv("FARMWORK_HOME", t.TempDir())
	_ = os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), 0o644)
	if code, body := run("clean", "--json"); code != 0 || !strings.Contains(body, `"safeCount":1`) {
		t.Fatalf("clean list failed: code=%d body=%s", code, body)
	}
	if code, body := run("clean", "package.json", "--json"); code == 0 || !strings.Contains(body, "--apply") {
		t.Fatalf("clean must not move files without --apply: code=%d body=%s", code, body)
	}
	if code, body := run("clean", "--apply", "--json"); code != 0 || !strings.Contains(body, `"moved":[".DS_Store"]`) {
		t.Fatalf("clean --apply failed: code=%d body=%s", code, body)
	}
	if code, body := run("clean", "--restore", "--json"); code != 0 || !strings.Contains(body, `"restored":[".DS_Store"]`) {
		t.Fatalf("clean --restore failed: code=%d body=%s", code, body)
	}
	if code, body := run("just", "--json"); code != 0 || !strings.Contains(body, `"exists":true`) {
		t.Fatalf("just list failed: code=%d body=%s", code, body)
	}
	if code, body := run("beads", "--json"); code != 0 {
		t.Fatalf("beads failed: code=%d body=%s", code, body)
	} else {
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatalf("invalid beads json: %v", err)
		}
	}
}
