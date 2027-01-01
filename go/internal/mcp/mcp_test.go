package mcp_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"farmwork/internal/core"
	"farmwork/internal/mcp"
)

func TestMcpServerJSONRPCAndTokenBudget(t *testing.T) {
	dir := t.TempDir()
	if _, err := core.InitProject(dir, core.InitOptions{ProjectName: "mcp-demo", IncludeBeads: core.BoolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	// Add 25 justfile recipes to verify compact status stays token-lean (~400-650 tokens)
	var jf strings.Builder
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&jf, "# Recipe description number %d with extra explanation text\nrecipe_%02d:\n    echo %d\n\n", i, i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "justfile"), []byte(jf.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := mcp.NewServer(dir)
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- srv.Serve(inR, outW)
		_ = outW.Close()
	}()

	reader := bufio.NewReader(outR)
	call := func(id int, method string, params any) map[string]any {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
		b, _ := json.Marshal(req)
		if _, err := inW.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response id=%d: %v", id, err)
		}
		var resp map[string]any
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("invalid json response id=%d: %v (%s)", id, err, string(line))
		}
		return resp
	}

	// 1. Initialize
	initResp := call(1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test-client", "version": "1.0.0"},
	})
	serverInfo := initResp["result"].(map[string]any)["serverInfo"].(map[string]any)
	if serverInfo["name"] != "farmwork" || serverInfo["version"] != core.Version {
		t.Fatalf("unexpected serverInfo: %+v", serverInfo)
	}

	// Notification (no response expected)
	_, _ = inW.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))

	// 2. tools/list -> exact 9 tools
	toolsResp := call(2, "tools/list", map[string]any{})
	rawTools := toolsResp["result"].(map[string]any)["tools"].([]any)
	names := make([]string, 0, len(rawTools))
	for _, rt := range rawTools {
		names = append(names, rt.(map[string]any)["name"].(string))
	}
	sort.Strings(names)
	wantTools := []string{
		"farmwork_audit", "farmwork_bleeds", "farmwork_checklist", "farmwork_clean", "farmwork_garden",
		"farmwork_gates", "farmwork_just", "farmwork_plan", "farmwork_status",
	}
	if strings.Join(names, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("tools mismatch: got %v, want %v", names, wantTools)
	}

	// 3. farmwork_status default (compact!) vs verbose:true
	stResp := call(3, "tools/call", map[string]any{"name": "farmwork_status", "arguments": map[string]any{}})
	stText := stResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if strings.Contains(stText, "\n  ") {
		t.Fatalf("MCP response must be compact JSON without 2-space indentation bloat")
	}
	var stObj map[string]any
	if err := json.Unmarshal([]byte(stText), &stObj); err != nil {
		t.Fatal(err)
	}
	if stObj["projectName"] != "mcp-demo" || stObj["score"].(float64) <= 0 {
		t.Fatalf("unexpected compact status: %+v", stObj)
	}
	// Token regression guard: compact status even with 25 recipes must be < 2400 bytes (~600 tokens)
	if len(stText) > 2400 {
		t.Fatalf("compact farmwork_status too large: %d bytes (~%d tokens), expected <= 2400 bytes", len(stText), len(stText)/4)
	}

	verboseResp := call(12, "tools/call", map[string]any{"name": "farmwork_status", "arguments": map[string]any{"verbose": true}})
	verboseText := verboseResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if len(verboseText) <= len(stText) {
		t.Fatalf("expected verbose status (%dB) larger than compact status (%dB)", len(verboseText), len(stText))
	}

	// 4. farmwork_garden plant + farmwork_plan graduate
	gResp := call(4, "tools/call", map[string]any{"name": "farmwork_garden", "arguments": map[string]any{"action": "plant", "title": "Unified Garden Tool"}})
	gText := gResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(gText, `"added":true`) {
		t.Fatalf("expected added:true, got %s", gText)
	}

	pResp := call(5, "tools/call", map[string]any{"name": "farmwork_plan", "arguments": map[string]any{"action": "create", "title": "Unified Plan Tool", "fromIdea": "Unified Garden Tool"}})
	pText := pResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(pText, `"graduated":true`) {
		t.Fatalf("expected graduated:true, got %s", pText)
	}

	// 5. Security & Code Quality pillars + save performance pillar
	secResp := call(6, "tools/call", map[string]any{"name": "farmwork_audit", "arguments": map[string]any{"pillar": "security"}})
	secText := secResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(secText, `"passed":true`) {
		t.Fatalf("expected passed:true, got %s", secText)
	}

	cqResp := call(7, "tools/call", map[string]any{"name": "farmwork_audit", "arguments": map[string]any{"pillar": "code-quality"}})
	cqText := cqResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(cqText, `"clean":true`) || !strings.Contains(cqText, `"stateRecommendation"`) {
		t.Fatalf("unexpected code-quality resp: %s", cqText)
	}

	perfResp := call(8, "tools/call", map[string]any{
		"name": "farmwork_audit",
		"arguments": map[string]any{
			"pillar":  "performance",
			"score":   8.6,
			"status":  "Fast",
			"summary": "Bundle and queries look lean.",
			"findings": []map[string]any{
				{"severity": "LOW", "title": "Lazy-load chart module", "location": "src/App.jsx:12"},
			},
		},
	})
	perfText := perfResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(perfText, `"_AUDIT/PERFORMANCE.md"`) || !strings.Contains(perfText, `8.6`) {
		t.Fatalf("unexpected perf save resp: %s", perfText)
	}

	// 6. prompts/list -> exact 9 prompts
	prResp := call(9, "prompts/list", map[string]any{})
	rawPrompts := prResp["result"].(map[string]any)["prompts"].([]any)
	pNames := make([]string, 0, len(rawPrompts))
	for _, rp := range rawPrompts {
		pNames = append(pNames, rp.(map[string]any)["name"].(string))
	}
	sort.Strings(pNames)
	wantPrompts := []string{"audit", "cleanup", "inspect", "new-ideas", "performance", "plan", "security", "ship", "verify"}
	if strings.Join(pNames, ",") != strings.Join(wantPrompts, ",") {
		t.Fatalf("prompts mismatch: got %v want %v", pNames, wantPrompts)
	}

	// 7. resources/read farmwork://standards
	resResp := call(10, "resources/read", map[string]any{"uri": "farmwork://standards"})
	stdText := resResp["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(stdText, "Agent Orchestration Contracts") || !strings.Contains(stdText, "Builder + Verifier") || !strings.Contains(stdText, "Team of Reviewers") {
		t.Fatalf("missing orchestration contracts in standards resource")
	}

	// 8. farmwork_plan with disjoint lanes
	laneResp := call(11, "tools/call", map[string]any{
		"name": "farmwork_plan",
		"arguments": map[string]any{
			"action": "create",
			"title":  "Split Lane Feature",
			"lanes": []map[string]any{
				{"name": "ui", "paths": []string{"web/"}, "steps": []string{"Update components"}},
				{"name": "api", "paths": []string{"server/"}, "steps": []string{"Add route"}},
			},
		},
	})
	laneText := laneResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(laneText, `"mode":"parallel_lanes"`) || !strings.Contains(laneText, `"parallelSafeCount":2`) {
		t.Fatalf("unexpected lane plan resp: %s", laneText)
	}

	// 9. Strict MCP enum validation — ZERO fall-through writes on unknown actions / gates / pillars!
	assertToolErr := func(id int, tool string, args map[string]any) {
		t.Helper()
		resp := call(id, "tools/call", map[string]any{"name": tool, "arguments": args})
		res := resp["result"].(map[string]any)
		if isErr, _ := res["isError"].(bool); !isErr {
			t.Fatalf("expected isError:true for %s %+v, got %+v", tool, args, res)
		}
	}

	// Plant an idea and verify unknown garden action does NOT fall through to compost it
	_ = call(20, "tools/call", map[string]any{"name": "farmwork_garden", "arguments": map[string]any{"action": "plant", "title": "Keep Me Alive"}})
	assertToolErr(21, "farmwork_garden", map[string]any{"action": "bogus", "title": "Keep Me Alive"})
	if len(core.ParseGarden(dir).Ideas) != 1 || len(core.ParseCompost(dir).Items) != 0 {
		t.Fatalf("invalid garden action fell through to compost!")
	}

	// Verify unknown plan action does NOT fall through to complete Split Lane Feature
	assertToolErr(22, "farmwork_plan", map[string]any{"action": "bogus", "plan": "SPLIT_LANE_FEATURE"})
	for _, p := range core.ListPlans(dir) {
		if p.Slug == "SPLIT_LANE_FEATURE" && p.Completed {
			t.Fatalf("invalid plan action fell through to complete plan!")
		}
	}

	// Verify unknown gate name in farmwork_gates does NOT pass or write lastGates
	assertToolErr(23, "farmwork_gates", map[string]any{"only": []string{"tests"}})
	if m := core.ReadManifest(dir); m != nil && m.LastGates != nil {
		t.Fatalf("unknown gate name must not write lastGates: %+v", m.LastGates)
	}

	// Verify strict action/pillar enums on just, checklist, beads, audit
	assertToolErr(24, "farmwork_just", map[string]any{"action": "bogus", "recipe": "recipe_01"})
	assertToolErr(25, "farmwork_checklist", map[string]any{"action": "bogus", "target": 1})
	assertToolErr(26, "farmwork_bleeds", map[string]any{"action": "bogus"})
	assertToolErr(27, "farmwork_audit", map[string]any{"pillar": "bogus"})

	_ = inW.Close()
	if err := <-doneCh; err != nil {
		t.Fatalf("server returned error: %v", err)
	}
}
