package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"farmwork/internal/core"
	"farmwork/internal/mcp"
	"farmwork/internal/viewer"
)

func runChecklistCmd(args []string, t *term, out io.Writer) int {
	var action, target, title, group string
	var beadsID, planPath *string
	var jsonMode bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--target":
			if i+1 < len(args) {
				i++
				target = args[i]
			}
		case "--title":
			if i+1 < len(args) {
				i++
				title = args[i]
			}
		case "--group":
			if i+1 < len(args) {
				i++
				group = args[i]
			}
		case "--beads":
			if i+1 < len(args) {
				i++
				v := args[i]
				beadsID = &v
			}
		case "--plan":
			if i+1 < len(args) {
				i++
				v := args[i]
				planPath = &v
			}
		case "--json":
			jsonMode = true
		default:
			if !strings.HasPrefix(args[i], "-") {
				if action == "" {
					action = args[i]
				} else if target == "" && title == "" {
					target = args[i]
					title = args[i]
				}
			}
		}
	}
	if action == "" {
		action = "list"
	}
	cwd, _ := os.Getwd()
	var res any
	var err error
	switch action {
	case "list":
		res = core.ParseChecklist(cwd)
	case "add":
		res, err = core.AddChecklistItem(cwd, group, title, beadsID, planPath)
	case "link":
		res, err = core.LinkChecklistItem(cwd, target, beadsID, planPath)
	case "complete", "pending", "skip":
		res, err = core.SetChecklistItem(cwd, target, action, beadsID, planPath)
	default:
		err = fmt.Errorf("unknown checklist action: %s", action)
	}
	if err != nil {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	cl := core.ParseChecklist(cwd)
	t.banner(core.Version)
	t.header("CHECKLIST")
	t.kv("Standards", fmt.Sprintf("%d%% (%d/%d)", cl.Summary.Standards.Percent, cl.Summary.Standards.Completed, cl.Summary.Standards.Active))
	t.kv("Big Plans", fmt.Sprintf("%d/%d done", cl.Summary.BigPlans.Completed, cl.Summary.BigPlans.Total))
	for _, it := range cl.Items {
		t.status(fmt.Sprintf("#%d %s", it.ID, it.Title), it.State == "complete", it.Group)
	}
	return 0
}

func runGardenCmd(args []string, t *term, out io.Writer) int {
	var action, title, desc, reason string
	var jsonMode bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--title":
			if i+1 < len(args) {
				i++
				title = args[i]
			}
		case "--description", "-d":
			if i+1 < len(args) {
				i++
				desc = args[i]
			}
		case "--reason", "-r":
			if i+1 < len(args) {
				i++
				reason = args[i]
			}
		case "--json":
			jsonMode = true
		default:
			if !strings.HasPrefix(args[i], "-") {
				if action == "" {
					action = args[i]
				} else if title == "" {
					title = args[i]
				}
			}
		}
	}
	if action == "" {
		action = "list"
	}
	cwd, _ := os.Getwd()
	var res any
	var err error
	switch action {
	case "list":
		res = map[string]any{"garden": core.ParseGarden(cwd), "compost": core.ParseCompost(cwd)}
	case "plant":
		res, err = core.PlantIdea(cwd, title, desc, nil)
	case "compost":
		res, err = core.CompostIdea(cwd, title, reason, desc)
	case "tend":
		res, err = core.TendGarden(cwd)
	default:
		err = fmt.Errorf("unknown garden action: %s", action)
	}
	if err != nil {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	g := core.ParseGarden(cwd)
	t.banner(core.Version)
	t.header("IDEA GARDEN")
	for _, idea := range g.Ideas {
		t.info(fmt.Sprintf("%s (%s, %dd)", idea.Title, idea.Lifecycle, idea.AgeDays))
	}
	if len(g.Ideas) == 0 {
		t.dim("No active ideas.")
	}
	return 0
}

func runPlanCmd(args []string, t *term, out io.Writer) int {
	var action, title, planRef, summary, fromIdea string
	var jsonMode bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--title":
			if i+1 < len(args) {
				i++
				title = args[i]
			}
		case "--plan":
			if i+1 < len(args) {
				i++
				planRef = args[i]
			}
		case "--summary":
			if i+1 < len(args) {
				i++
				summary = args[i]
			}
		case "--from-idea":
			if i+1 < len(args) {
				i++
				fromIdea = args[i]
			}
		case "--json":
			jsonMode = true
		default:
			if !strings.HasPrefix(args[i], "-") {
				if action == "" {
					action = args[i]
				} else if title == "" && planRef == "" {
					title = args[i]
					planRef = args[i]
				}
			}
		}
	}
	if action == "" {
		action = "list"
	}
	cwd, _ := os.Getwd()
	var res any
	var err error
	switch action {
	case "list":
		res = map[string]any{"plans": core.ListPlans(cwd)}
	case "create":
		res, err = core.CreatePlan(cwd, core.CreatePlanOptions{Title: title, Summary: summary, FromIdea: fromIdea})
	case "complete":
		if planRef == "" {
			planRef = title
		}
		res, err = core.CompletePlan(cwd, planRef)
	case "to-beads":
		if planRef == "" {
			planRef = title
		}
		res, err = core.GraduatePlanToBeads(cwd, planRef)
	default:
		err = fmt.Errorf("unknown plan action: %s", action)
	}
	if err != nil {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	plans := core.ListPlans(cwd)
	t.banner(core.Version)
	t.header("PLANS")
	for _, p := range plans {
		t.status(fmt.Sprintf("%s (%s)", p.Title, p.Path), p.Completed, p.Status)
	}
	return 0
}

func runJustCmd(args []string, t *term, out io.Writer) int {
	var doInit, force, jsonMode bool
	var recipe string
	for _, a := range args {
		switch a {
		case "--init":
			doInit = true
		case "-f", "--force":
			force = true
		case "--json":
			jsonMode = true
		default:
			if !strings.HasPrefix(a, "-") && recipe == "" {
				recipe = a
			}
		}
	}
	cwd, _ := os.Getwd()
	if doInit {
		res, err := core.InitJustfile(cwd, force)
		if err != nil {
			if jsonMode {
				writeJSONCompact(out, map[string]any{"error": err.Error()})
			} else {
				t.warn(err.Error())
			}
			return 1
		}
		if jsonMode {
			return writeJSONCompact(out, res)
		}
		t.banner(core.Version)
		t.header("JUSTFILE · INIT")
		msg := res.File + " already exists (pass --force to overwrite)"
		if res.Created {
			msg = fmt.Sprintf("Generated %s (%d recipes)", res.File, len(res.Recipes))
		}
		t.status(msg, true, "")
		return 0
	}
	if recipe != "" {
		res, err := core.RunJustRecipe(cwd, recipe, nil, 0)
		if err != nil {
			if jsonMode {
				writeJSONCompact(out, map[string]any{"error": err.Error()})
			} else {
				t.warn(err.Error())
			}
			return 1
		}
		if jsonMode {
			writeJSONCompact(out, res)
			if !res.Passed {
				return 1
			}
			return 0
		}
		t.banner(core.Version)
		t.header("JUST · " + res.Recipe)
		t.status(res.Command, res.Passed, fmt.Sprintf("%dms", res.DurationMs))
		if res.Output != "" {
			fmt.Fprintf(out, "\n%s\n\n", res.Output)
		}
		if !res.Passed {
			return 1
		}
		return 0
	}
	info := core.DetectJustfile(cwd)
	if jsonMode {
		return writeJSONCompact(out, info)
	}
	t.banner(core.Version)
	t.header("JUSTFILE · RECIPES")
	if !info.Exists {
		t.warn("No justfile found in this repository.")
		return 0
	}
	t.kv("File", core.DerefStr(info.File))
	for _, r := range info.Recipes {
		t.kv(r.Name, r.Description)
	}
	return 0
}

type doctorCheck struct {
	Label  string `json:"label"`
	Passed bool   `json:"passed"`
	Fix    string `json:"fix"`
}

func runDoctorCmd(args []string, t *term, out io.Writer) int {
	var jsonMode bool
	for _, a := range args {
		if a == "--json" {
			jsonMode = true
		}
	}
	cwd, _ := os.Getwd()
	health := core.ComputeHealth(cwd, false)
	cq := core.RunCodeQualityScan(cwd, 0, true, 0)
	isLegacy := health.Install.IsLegacy
	legacyList := []string{}
	for _, f := range health.Install.LegacyFiles {
		if !strings.HasPrefix(f, ".farmwork.json") {
			legacyList = append(legacyList, f)
		}
	}
	repairCmd := "Run `farmwork init`"
	if isLegacy {
		repairCmd = "Run `farmwork init --reinstall`"
	}
	hygieneFix := []string{}
	for _, iss := range health.ContextHygiene.Issues {
		hygieneFix = append(hygieneFix, iss.Detail)
	}
	cqFix := []string{}
	if len(cq.OversizedFiles) > 0 {
		cqFix = append(cqFix, fmt.Sprintf("%d oversized file(s)", len(cq.OversizedFiles)))
	}
	if len(cq.StateMachineHotspots) > 0 {
		cqFix = append(cqFix, fmt.Sprintf("%d state hotspot(s)", len(cq.StateMachineHotspots)))
	}
	if len(cq.DebugNoise) > 0 {
		cqFix = append(cqFix, fmt.Sprintf("%d debug breakpoint(s)", len(cq.DebugNoise)))
	}

	checks := []doctorCheck{
		{Label: ".farmwork.json v3 manifest", Passed: health.Files.V3Manifest, Fix: repairCmd},
		{Label: "AGENTS.md universal instructions", Passed: health.Files.AgentsMd, Fix: repairCmd},
		{Label: "CLAUDE.md pointer", Passed: health.Files.ClaudeMd, Fix: repairCmd},
		{Label: ".mcp.json MCP server config", Passed: health.Files.McpConfig, Fix: repairCmd},
		{Label: "_AUDIT/FARMHOUSE.md", Passed: health.Files.Farmhouse, Fix: "Run `farmwork audit`"},
		{Label: "_AUDIT/CHECKLIST.md", Passed: health.Files.Checklist, Fix: repairCmd},
		{Label: "_AUDIT/GARDEN.md", Passed: health.Files.Garden, Fix: repairCmd},
		{Label: "_PLANS/ directory", Passed: health.Files.PlansDir, Fix: repairCmd},
		{Label: "Maintained justfile present", Passed: health.Justfile.Exists, Fix: "Run `farmwork just --init`"},
		{Label: "Bleeds (.bleeds/) task graph initialized", Passed: health.Beads.Initialized, Fix: "Run `farmwork beads --init`"},
		{Label: "Context, checklist conciseness & justfile hygiene", Passed: health.ContextHygiene.Clean, Fix: strings.Join(hygieneFix, "; ")},
		{Label: "Code & state-machine hygiene", Passed: cq.Clean, Fix: strings.Join(cqFix, " · ")},
		{Label: "Automated test files detected", Passed: health.Metrics.TestFiles > 0, Fix: fmt.Sprintf(`Add tests for stack "%s"`, health.Stack)},
		{Label: "No legacy v1/v2 artifacts", Passed: len(legacyList) == 0, Fix: strings.Join(legacyList, ", ")},
	}

	passed := 0
	for _, c := range checks {
		if c.Passed {
			passed++
		}
	}
	failed := len(checks) - passed
	if jsonMode {
		return writeJSONCompact(out, map[string]any{
			"projectName":    health.ProjectName,
			"install":        health.Install,
			"passed":         passed,
			"failed":         failed,
			"checks":         checks,
			"codeQuality":    cq,
			"contextHygiene": health.ContextHygiene,
		})
	}
	t.banner(core.Version)
	t.header("DOCTOR · " + health.ProjectName)
	for _, c := range checks {
		fix := ""
		if !c.Passed {
			fix = c.Fix
		}
		t.status(c.Label, c.Passed, fix)
	}
	t.scoreBar("Doctor Score", float64(passed), float64(len(checks)))
	return 0
}

func runViewCmd(args []string, t *term) int {
	targetPath := "."
	port := 4174
	openBrowser := true
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-p", "--port":
			if i+1 < len(args) {
				i++
				if p, err := strconv.Atoi(args[i]); err == nil && p > 0 {
					port = p
				}
			}
		case "--no-open":
			openBrowser = false
		default:
			if !strings.HasPrefix(args[i], "-") {
				targetPath = args[i]
			}
		}
	}
	rootDir := core.ResolveProjectPath(targetPath)
	srv := viewer.NewServer(rootDir)
	defer srv.Close()

	ln, boundPort, err := viewer.ListenWithFallback("127.0.0.1", port, 20)
	if err != nil {
		t.warn(err.Error())
		return 1
	}
	url := fmt.Sprintf("http://127.0.0.1:%d", boundPort)
	scanned := core.ScanFarms(rootDir)

	t.banner(core.Version)
	t.header("LOCAL FARM VIEWER")
	if boundPort != port {
		t.warn(fmt.Sprintf("Port %d was busy — switched automatically to %d", port, boundPort))
	}
	t.kv("URL", url)
	t.kv("Watching Folder", rootDir)
	t.kv("Farms Found", strconv.Itoa(len(scanned.Farms)))
	t.dim("Reads & writes your local .md files directly on disk. Press Ctrl+C to stop.")

	if openBrowser {
		viewer.OpenBrowser(url)
	}

	httpSrv := &http.Server{Handler: srv.Handler()}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		_ = httpSrv.Close()
	}()
	_ = httpSrv.Serve(ln)
	return 0
}

func runMcpCmd(args []string, in io.Reader, out, errOut io.Writer) int {
	cwd := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--cwd" && i+1 < len(args) {
			i++
			cwd = args[i]
		}
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	srv := mcp.NewServer(cwd)
	if err := srv.Serve(in, out); err != nil {
		fmt.Fprintf(errOut, "farmwork mcp error: %v\n", err)
		return 1
	}
	return 0
}
