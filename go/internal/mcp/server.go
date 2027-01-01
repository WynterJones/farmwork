package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"farmwork/internal/core"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	IsError bool          `json:"isError,omitempty"`
	Content []toolContent `json:"content"`
}

type Server struct {
	baseCwd string
}

func NewServer(defaultCwd string) *Server {
	return &Server{baseCwd: core.ResolveProjectPath(defaultCwd)}
}

func (s *Server) resolveDir(projectPath string) string {
	if strings.TrimSpace(projectPath) == "" {
		return s.baseCwd
	}
	return core.ResolveProjectPath(projectPath)
}

func jsonResult(data any) toolCallResult {
	// Compact JSON — zero 2-space pretty-print bloat in MCP tool responses.
	b, err := json.Marshal(data)
	if err != nil {
		return errorResult(err)
	}
	return toolCallResult{Content: []toolContent{{Type: "text", Text: string(b)}}}
}

func errorResult(err error) toolCallResult {
	return toolCallResult{
		IsError: true,
		Content: []toolContent{{Type: "text", Text: "Error: " + err.Error()}},
	}
}

func (s *Server) Serve(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 4*1024*1024)
	writer := bufio.NewWriter(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			resp := rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "Parse error: " + err.Error()},
			}
			_ = writeResp(writer, resp)
			continue
		}

		// Notifications have no id -> no response
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		resp := s.handleRequest(req)
		if err := writeResp(writer, resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func writeResp(w *bufio.Writer, resp rpcResponse) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		return err
	}
	if err := w.WriteByte('\n'); err != nil {
		return err
	}
	return w.Flush()
}

func (s *Server) handleRequest(req rpcRequest) rpcResponse {
	ok := func(result any) rpcResponse {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	fail := func(code int, msg string) rpcResponse {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}
	}

	switch req.Method {
	case "initialize":
		proto := "2024-11-05"
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			proto = p.ProtocolVersion
		}
		return ok(map[string]any{
			"protocolVersion": proto,
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
				"prompts":   map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "farmwork",
				"version": core.Version,
			},
		})

	case "ping":
		return ok(map[string]any{})

	case "tools/list":
		return ok(map[string]any{"tools": toolDefinitions()})

	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "Invalid params: "+err.Error())
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		res, found := s.callTool(p.Name, p.Arguments)
		if !found {
			return fail(-32602, fmt.Sprintf("Unknown tool: %s", p.Name))
		}
		return ok(res)

	case "resources/list":
		return ok(map[string]any{"resources": resourceDefinitions()})

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "Invalid params: "+err.Error())
		}
		res, err := s.readResource(p.URI)
		if err != nil {
			return fail(-32602, err.Error())
		}
		return ok(res)

	case "prompts/list":
		return ok(map[string]any{"prompts": promptDefinitions()})

	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "Invalid params: "+err.Error())
		}
		res, err := getPrompt(p.Name, p.Arguments)
		if err != nil {
			return fail(-32602, err.Error())
		}
		return ok(res)

	default:
		return fail(-32601, "Method not found: "+req.Method)
	}
}

func argStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	return fmt.Sprint(v)
}

func argOptStr(m map[string]any, key string) *string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	s := argStr(m, key)
	return &s
}

func argBool(m map[string]any, key string) (bool, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func argFloat(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

func argInt(m map[string]any, key string) (int, bool) {
	f, ok := argFloat(m, key)
	if !ok {
		return 0, false
	}
	return int(f), true
}

func argStrSlice(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) callTool(name string, args map[string]any) (toolCallResult, bool) {
	dir := s.resolveDir(argStr(args, "projectPath"))

	switch name {
	case "farmwork_status":
		health := core.ComputeHealth(dir, false)
		verbose, _ := argBool(args, "verbose")
		if verbose {
			return jsonResult(health), true
		}
		return jsonResult(core.CompactHealth(health)), true

	case "farmwork_audit":
		pillar := strings.TrimSpace(argStr(args, "pillar"))
		if pillar != "" {
			if _, ok := core.PillarAudits[strings.ToLower(pillar)]; !ok {
				return errorResult(fmt.Errorf(`Unknown pillar "%s". Use: security, performance, accessibility, code-quality.`, pillar)), true
			}
			if score, hasScore := argFloat(args, "score"); hasScore {
				findings := []core.PillarFinding{}
				if rawF, ok := args["findings"].([]any); ok {
					for _, it := range rawF {
						if fm, ok := it.(map[string]any); ok {
							findings = append(findings, core.PillarFinding{
								Severity: argStr(fm, "severity"),
								Title:    argStr(fm, "title"),
								Location: argStr(fm, "location"),
								Detail:   argStr(fm, "detail"),
								Fix:      argStr(fm, "fix"),
							})
						}
					}
				}
				saved, err := core.SavePillarAudit(dir, core.SavePillarAuditOptions{
					Pillar:          pillar,
					Score:           score,
					Status:          argStr(args, "status"),
					Summary:         argStr(args, "summary"),
					Findings:        findings,
					Recommendations: argStrSlice(args, "recommendations"),
				})
				if err != nil {
					return errorResult(err), true
				}
				resp := map[string]any{"saved": saved}
				if pillar == "security" {
					resp["securityScan"] = core.RunSecurityScan(dir, false, 0)
				}
				if pillar == "code-quality" {
					resp["codeQualityScan"] = core.RunCodeQualityScan(dir, 0, true, 0)
				}
				return jsonResult(resp), true
			}
			if pillar == "security" {
				return jsonResult(core.RunSecurityScan(dir, false, 0)), true
			}
			if pillar == "code-quality" {
				return jsonResult(core.RunCodeQualityScan(dir, 0, false, 0)), true
			}
			return errorResult(fmt.Errorf(`Provide a numeric `+"`score`"+` (0-10) to save a "%s" pillar audit.`, pillar)), true
		}
		res, err := core.RunAudit(dir)
		if err != nil {
			return errorResult(err), true
		}
		return jsonResult(res), true

	case "farmwork_clean":
		switch action := argStr(args, "action"); action {
		case "", "list":
			res, err := core.ScanJunk(dir)
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "apply":
			res, err := core.CleanJunk(dir, argStrSlice(args, "files"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "restore":
			res, err := core.RestoreJunk(dir, argStr(args, "id"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		default:
			return errorResult(fmt.Errorf(`Unknown clean action "%s". Use: list, apply, restore.`, action)), true
		}

	case "farmwork_gates":
		only := argStrSlice(args, "only")
		timeoutMs := 0
		if sec, ok := argFloat(args, "timeoutSec"); ok && sec > 0 {
			timeoutMs = int(sec * 1000)
		}
		res, err := core.RunGates(dir, only, timeoutMs)
		if err != nil {
			return errorResult(err), true
		}
		return jsonResult(res), true

	case "farmwork_checklist":
		action := argStr(args, "action")
		if action == "" {
			action = "list"
		}
		switch action {
		case "list":
			return jsonResult(core.ParseChecklist(dir)), true
		case "add":
			group := argStr(args, "group")
			if group == "" {
				group = core.BigPlansGroup
			}
			res, err := core.AddChecklistItem(dir, group, argStr(args, "title"), argOptStr(args, "beadsId"), argOptStr(args, "planPath"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "link":
			res, err := core.LinkChecklistItem(dir, argStr(args, "target"), argOptStr(args, "beadsId"), argOptStr(args, "planPath"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "complete", "pending", "skip":
			res, err := core.SetChecklistItem(dir, argStr(args, "target"), action, argOptStr(args, "beadsId"), argOptStr(args, "planPath"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		default:
			return errorResult(fmt.Errorf(`Unknown checklist action "%s". Use: list, complete, pending, skip, add, link.`, action)), true
		}

	case "farmwork_garden":
		action := argStr(args, "action")
		if action == "" {
			action = "list"
		}
		switch action {
		case "list":
			return jsonResult(map[string]any{
				"garden":  core.ParseGarden(dir),
				"compost": core.ParseCompost(dir),
			}), true
		case "plant":
			res, err := core.PlantIdea(dir, argStr(args, "title"), argStr(args, "description"), argStrSlice(args, "bullets"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "compost":
			reason := argStr(args, "reason")
			if reason == "" {
				reason = "Retired"
			}
			res, err := core.CompostIdea(dir, argStr(args, "title"), reason, argStr(args, "description"))
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		default:
			return errorResult(fmt.Errorf(`Unknown garden action "%s". Use: list, plant, compost.`, action)), true
		}

	case "farmwork_plan":
		action := argStr(args, "action")
		if action == "" {
			action = "list"
		}
		switch action {
		case "list":
			return jsonResult(map[string]any{"plans": core.ListPlans(dir)}), true
		case "create":
			var lanes []core.PlanLane
			if rawL, ok := args["lanes"].([]any); ok {
				for _, it := range rawL {
					if lm, ok := it.(map[string]any); ok {
						lanes = append(lanes, core.PlanLane{
							Name:  argStr(lm, "name"),
							Paths: argStrSlice(lm, "paths"),
							Steps: argStrSlice(lm, "steps"),
						})
					}
				}
			}
			var addCL *bool
			if b, ok := argBool(args, "addToChecklist"); ok {
				addCL = &b
			}
			res, err := core.CreatePlan(dir, core.CreatePlanOptions{
				Title:          argStr(args, "title"),
				Summary:        argStr(args, "summary"),
				Approach:       argStr(args, "approach"),
				Files:          argStrSlice(args, "files"),
				Steps:          argStrSlice(args, "steps"),
				Lanes:          lanes,
				Risks:          argStrSlice(args, "risks"),
				FromIdea:       argStr(args, "fromIdea"),
				AddToChecklist: addCL,
			})
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "to-beads":
			ref := argStr(args, "plan")
			if ref == "" {
				ref = argStr(args, "title")
			}
			res, err := core.GraduatePlanToBeads(dir, ref)
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "complete":
			ref := argStr(args, "plan")
			if ref == "" {
				ref = argStr(args, "title")
			}
			res, err := core.CompletePlan(dir, ref)
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		default:
			return errorResult(fmt.Errorf(`Unknown plan action "%s". Use: list, create, to-beads, complete.`, action)), true
		}

	case "farmwork_bleeds", "farmwork_beads": // old name kept for chats and docs written before the rename
		action := argStr(args, "action")
		if action == "" {
			action = "ready"
		}
		switch action {
		case "status", "ready", "list", "create", "claim", "update", "close", "dep", "sync", "init":
		default:
			return errorResult(fmt.Errorf(`Unknown beads action "%s". Use: status, ready, list, create, claim, update, close, dep, sync, init.`, action)), true
		}
		itype := argStr(args, "type")
		if itype != "" {
			switch itype {
			case "task", "bug", "feature", "epic", "chore":
			default:
				return errorResult(fmt.Errorf(`Invalid beads issue type "%s". Use: task, bug, feature, epic, chore.`, itype)), true
			}
		}
		var prio *int
		if p, ok := argInt(args, "priority"); ok {
			if p < 0 || p > 4 {
				return errorResult(fmt.Errorf("Invalid priority %d (must be 0..4).", p)), true
			}
			prio = &p
		}
		limit, _ := argInt(args, "limit")
		res, err := core.RunBeadsAction(dir, core.BeadsActionOptions{
			Action:      action,
			ID:          argStr(args, "id"),
			Title:       argStr(args, "title"),
			Type:        itype,
			Priority:    prio,
			Description: argStr(args, "description"),
			Lane:        argStr(args, "lane"),
			Paths:       argStrSlice(args, "paths"),
			Parent:      argStr(args, "parent"),
			Status:      argStr(args, "status"),
			Assignee:    argStr(args, "assignee"),
			Reason:      argStr(args, "reason"),
			BlockerID:   argStr(args, "blockerId"),
			Prefix:      argStr(args, "prefix"),
			Limit:       limit,
		})
		if err != nil {
			return errorResult(err), true
		}
		return jsonResult(res), true

	case "farmwork_just":
		action := argStr(args, "action")
		if action == "" {
			action = "list"
		}
		switch action {
		case "list":
			return jsonResult(core.DetectJustfile(dir)), true
		case "init":
			force, _ := argBool(args, "force")
			res, err := core.InitJustfile(dir, force)
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		case "run":
			res, err := core.RunJustRecipe(dir, argStr(args, "recipe"), argStrSlice(args, "args"), 0)
			if err != nil {
				return errorResult(err), true
			}
			return jsonResult(res), true
		default:
			return errorResult(fmt.Errorf(`Unknown just action "%s". Use: list, run, init.`, action)), true
		}
	}

	return toolCallResult{}, false
}

func (s *Server) readResource(uri string) (map[string]any, error) {
	readDoc := func(relPath string) (map[string]any, error) {
		full := filepath.Join(s.baseCwd, relPath)
		text := fmt.Sprintf("_%s does not exist yet._", relPath)
		if core.PathExists(full) {
			b, err := core.ReadFileContained(s.baseCwd, full)
			if err != nil {
				return nil, err
			}
			text = string(b)
		}
		return map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "text/markdown", "text": text}},
		}, nil
	}

	switch uri {
	case "farmwork://standards":
		return map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "text/markdown", "text": core.FarmworkStandardsMD}},
		}, nil
	case "farmwork://farmhouse":
		return readDoc("_AUDIT/FARMHOUSE.md")
	case "farmwork://garden":
		return readDoc("_AUDIT/GARDEN.md")
	case "farmwork://compost":
		return readDoc("_AUDIT/COMPOST.md")
	case "farmwork://checklist":
		return readDoc("_AUDIT/CHECKLIST.md")
	case "farmwork://justfile":
		text := "# No justfile yet. Run `farmwork just --init` or `farmwork_just` (action: 'init').\n"
		if found := core.FindJustfile(s.baseCwd); found != nil {
			b, err := core.ReadFileContained(s.baseCwd, found.FullPath)
			if err != nil {
				return nil, err
			}
			text = string(b)
		}
		return map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "text/plain", "text": text}},
		}, nil
	default:
		return nil, fmt.Errorf("Unknown resource URI: %s", uri)
	}
}
