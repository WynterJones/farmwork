package core_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farmwork/internal/core"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, p string, v any) {
	t.Helper()
	if err := core.WriteJSONFile(p, v); err != nil {
		t.Fatal(err)
	}
}

func TestBloodInit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "package.blood"), `Package { name: "demo" }`)
	writeFile(t, filepath.Join(dir, "main.blood"), "namespace demo\n")
	writeFile(t, filepath.Join(dir, "main_tests.blood"), `test "works" { assert true }`)

	result, err := core.InitProject(dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	manifest := core.ReadManifest(dir)
	if manifest.Stack != "blood" || core.DerefStr(manifest.PackageManager) != "blood" {
		t.Errorf("unexpected Blood manifest: %+v", manifest)
	}
	cmds := manifest.Commands
	if core.DerefStr(cmds.Lint) != "blood lint" || core.DerefStr(cmds.Test) != "blood test" || core.DerefStr(cmds.Build) != "blood build" {
		t.Errorf("unexpected Blood commands: %v", core.ReadManifestRaw(dir)["commands"])
	}
	if got := result.Health.Metrics.TestFiles; got != 1 {
		t.Errorf("expected 1 Blood test file, got %d", got)
	}
}

func TestPolyglotDetection(t *testing.T) {
	// Rails + package.json
	railsDir := t.TempDir()
	writeFile(t, filepath.Join(railsDir, "Gemfile"), "source \"https://rubygems.org\"\ngem \"rails\"\n")
	writeJSON(t, filepath.Join(railsDir, "package.json"), map[string]any{
		"name":            "rails-assets",
		"devDependencies": map[string]any{"tailwindcss": "^4.0.0"},
	})
	writeFile(t, filepath.Join(railsDir, "bin", "rails"), "#!/usr/bin/env ruby\n")
	writeFile(t, filepath.Join(railsDir, "bin", "rubocop"), "#!/usr/bin/env ruby\n")
	writeFile(t, filepath.Join(railsDir, "test", "app_test.rb"), "class AppTest; end\n")

	detected := core.DetectProject(railsDir, false)
	if detected.Stack != "rails" {
		t.Fatalf("expected rails, got %s", detected.Stack)
	}
	if core.DerefStr(detected.Commands.Test) != "bin/rails test" {
		t.Fatalf("expected bin/rails test, got %q", core.DerefStr(detected.Commands.Test))
	}
	if core.DerefStr(detected.Commands.Lint) != "bin/rubocop" {
		t.Fatalf("expected bin/rubocop, got %q", core.DerefStr(detected.Commands.Lint))
	}
	if got := core.ComputeHealth(railsDir, false).Metrics.TestFiles; got != 1 {
		t.Fatalf("expected 1 test file, got %d", got)
	}

	// Vite + React with placeholder test script
	viteDir := t.TempDir()
	writeJSON(t, filepath.Join(viteDir, "package.json"), map[string]any{
		"name":            "my-vite-app",
		"dependencies":    map[string]any{"react": "^19.0.0"},
		"devDependencies": map[string]any{"vite": "^6.0.0"},
		"scripts": map[string]any{
			"build": "vite build",
			"test":  `echo "Error: no test specified" && exit 1`,
		},
	})
	viteDetected := core.DetectProject(viteDir, false)
	if viteDetected.Stack != "vite-react" {
		t.Fatalf("expected vite-react, got %s", viteDetected.Stack)
	}
	if core.DerefStr(viteDetected.Commands.Build) != "npm run build" {
		t.Fatalf("expected npm run build, got %q", core.DerefStr(viteDetected.Commands.Build))
	}
	if viteDetected.Commands.Test != nil {
		t.Fatalf("expected nil test command for placeholder script, got %q", *viteDetected.Commands.Test)
	}

	// MCP Node stack + checklist customization
	mcpDir := t.TempDir()
	writeJSON(t, filepath.Join(mcpDir, "package.json"), map[string]any{
		"name":         "msai-mcp-demo",
		"dependencies": map[string]any{"@modelcontextprotocol/sdk": "^1.32.2"},
		"scripts":      map[string]any{"test": "node --test"},
	})
	if got := core.DetectProject(mcpDir, false).Stack; got != "mcp-node" {
		t.Fatalf("expected mcp-node, got %s", got)
	}
	if _, err := core.InitProject(mcpDir, core.InitOptions{IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	clRaw, err := os.ReadFile(filepath.Join(mcpDir, "_AUDIT", "CHECKLIST.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(clRaw), "MCP Server Standards") || !strings.Contains(string(clRaw), "Implicit state machines") {
		t.Fatalf("unexpected MCP checklist contents")
	}

	// Rust
	rustDir := t.TempDir()
	writeFile(t, filepath.Join(rustDir, "Cargo.toml"), "[package]\nname = \"demo\"\n")
	rustDet := core.DetectProject(rustDir, false)
	if rustDet.Stack != "rust" || core.DerefStr(rustDet.Commands.Test) != "cargo test" {
		t.Fatalf("unexpected rust detection: %+v", rustDet)
	}

	// Go
	goDir := t.TempDir()
	writeFile(t, filepath.Join(goDir, "go.mod"), "module example.com/demo\n")
	goDet := core.DetectProject(goDir, false)
	if goDet.Stack != "go" || core.DerefStr(goDet.Commands.Lint) != "go vet ./..." {
		t.Fatalf("unexpected go detection: %+v", goDet)
	}

	// Python MCP + uv
	pyDir := t.TempDir()
	writeFile(t, filepath.Join(pyDir, "pyproject.toml"), "dependencies = [\"fastmcp\"]\n")
	writeFile(t, filepath.Join(pyDir, "uv.lock"), "")
	pyDet := core.DetectProject(pyDir, false)
	if pyDet.Stack != "mcp-python" || core.DerefStr(pyDet.Commands.Test) != "uv run pytest" {
		t.Fatalf("unexpected python detection: %+v", pyDet)
	}

	// --npx option writes npx command
	npxDir := t.TempDir()
	if _, err := core.InitProject(npxDir, core.InitOptions{UseNpx: true, IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	mcpRaw, err := os.ReadFile(filepath.Join(npxDir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mcpObj map[string]map[string]map[string]any
	if err := json.Unmarshal(mcpRaw, &mcpObj); err != nil {
		t.Fatal(err)
	}
	if mcpObj["mcpServers"]["farmwork"]["command"] != "npx" {
		t.Fatalf("expected npx in .mcp.json, got %+v", mcpObj)
	}
}

func TestLegacyProtectionAndReinstall(t *testing.T) {
	workspace := t.TempDir()
	v1Dir := filepath.Join(workspace, "old-v1")
	v2Dir := filepath.Join(workspace, "old-v2")

	writeJSON(t, filepath.Join(v1Dir, ".mcp.json"), map[string]any{
		"mcpServers": map[string]any{"msai": map[string]any{"command": "node", "args": []string{"./msai.js"}}},
	})
	writeJSON(t, filepath.Join(v1Dir, ".farmwork.json"), map[string]any{
		"version":     "1.5.0",
		"projectName": "old-v1-app",
		"commands":    map[string]any{"test": "npm run stale-test"},
	})
	origFarmhouse := "# Legacy Farmhouse\n**Score:** 6.0/10\n"
	writeFile(t, filepath.Join(v1Dir, "_AUDIT", "FARMHOUSE.md"), origFarmhouse)
	writeFile(t, filepath.Join(v1Dir, "_OFFICE", "notes.md"), "legacy\n")
	writeFile(t, filepath.Join(v1Dir, "_AUDIT", "GARDEN.md"),
		"# Idea Garden\n\n## Ideas\n\n_None yet._\n\n<!--\n### [Example Idea]\n**Planted:** 2025-01-01\n-->\n")

	writeFile(t, filepath.Join(v2Dir, "_AUDIT", "FARMHOUSE.md"), "# Legacy v2 Farmhouse\n")
	writeFile(t, filepath.Join(v2Dir, ".claude", "commands", "audit.md"), "# /audit\n")

	if got := core.DetectFarmworkInstall(v1Dir).Generation; got != "v1" {
		t.Fatalf("expected v1, got %s", got)
	}
	if got := core.DetectFarmworkInstall(v2Dir).Generation; got != "v2" {
		t.Fatalf("expected v2, got %s", got)
	}
	if got := len(core.ParseGarden(v1Dir).Ideas); got != 0 {
		t.Fatalf("expected HTML commented example idea ignored, got %d", got)
	}

	blockedV1, err := core.InitProject(v1Dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	if err != nil || !blockedV1.Blocked {
		t.Fatalf("expected v1 init blocked, got %+v err=%v", blockedV1, err)
	}
	rawFH, _ := os.ReadFile(filepath.Join(v1Dir, "_AUDIT", "FARMHOUSE.md"))
	if string(rawFH) != origFarmhouse {
		t.Fatalf("legacy FARMHOUSE.md was modified!")
	}
	if core.PathExists(filepath.Join(v1Dir, "AGENTS.md")) {
		t.Fatalf("AGENTS.md should not be created on legacy repo")
	}

	blockedV2, err := core.InitProject(v2Dir, core.InitOptions{IncludeBeads: core.BoolPtr(false)})
	if err != nil || !blockedV2.Blocked {
		t.Fatalf("expected v2 init blocked")
	}

	if _, err := core.RunAudit(v1Dir); err == nil {
		t.Fatalf("expected RunAudit on v1 to fail with LegacyFarmworkError")
	} else if _, ok := core.IsLegacyError(err); !ok {
		t.Fatalf("expected LegacyFarmworkError, got %T", err)
	}
	if _, err := core.PlantIdea(v1Dir, "Nope", "", nil); err == nil {
		t.Fatalf("expected PlantIdea on v1 to fail")
	}
	if _, err := core.RunAudit(v2Dir); err == nil {
		t.Fatalf("expected RunAudit on v2 to fail")
	}

	reinstalled, err := core.InitProject(v1Dir, core.InitOptions{Reinstall: true, IncludeBeads: core.BoolPtr(false)})
	if err != nil || reinstalled.Blocked {
		t.Fatalf("expected reinstall to succeed, got %+v err=%v", reinstalled, err)
	}
	if core.DerefStr(reinstalled.ReinstalledFrom) != "v1" {
		t.Fatalf("expected reinstalledFrom=v1, got %q", core.DerefStr(reinstalled.ReinstalledFrom))
	}
	if core.DetectFarmworkInstall(v1Dir).Generation != "v3" {
		t.Fatalf("expected v3 after reinstall")
	}
	mcpRaw, _ := os.ReadFile(filepath.Join(v1Dir, ".mcp.json"))
	var merged map[string]map[string]any
	_ = json.Unmarshal(mcpRaw, &merged)
	if merged["mcpServers"]["msai"] == nil || merged["mcpServers"]["farmwork"] == nil {
		t.Fatalf("expected .mcp.json to preserve msai and add farmwork: %+v", merged)
	}
}
