package mcp

import "fmt"

func resourceDefinitions() []map[string]any {
	return []map[string]any{
		{"name": "standards", "uri": "farmwork://standards", "description": "Farmwork v3 universal agent engineering standards", "mimeType": "text/markdown"},
		{"name": "farmhouse", "uri": "farmwork://farmhouse", "description": "Living audit health report (_AUDIT/FARMHOUSE.md)", "mimeType": "text/markdown"},
		{"name": "garden", "uri": "farmwork://garden", "description": "Pre-plan Idea Garden (_AUDIT/GARDEN.md)", "mimeType": "text/markdown"},
		{"name": "compost", "uri": "farmwork://compost", "description": "Retired ideas archive (_AUDIT/COMPOST.md)", "mimeType": "text/markdown"},
		{"name": "checklist", "uri": "farmwork://checklist", "description": "Engineering standards checklist (_AUDIT/CHECKLIST.md)", "mimeType": "text/markdown"},
		{"name": "justfile", "uri": "farmwork://justfile", "description": "Maintained repository justfile recipes", "mimeType": "text/plain"},
	}
}

func promptDefinitions() []map[string]any {
	return []map[string]any{
		{"name": "audit", "description": "Run a deterministic Farmwork audit, check state-machine/monolith hotspots, checklist conciseness, Bleeds ready work, and Justfile alignment."},
		{"name": "inspect", "description": "Team of Reviewers: run deterministic gates/scans, then fan out 4 parallel read-only single-lens pillar reviewers (Security, Performance, Accessibility, Code Quality)."},
		{
			"name":        "verify",
			"description": "Builder + Verifier: inspect git diff against _PLANS/ and verification criteria in a fresh read-only subagent thread without modifying files.",
			"arguments":   []map[string]any{{"name": "plan", "description": "Optional _PLANS/<SLUG>.md filename, slug, or title to verify against", "required": false}},
		},
		{"name": "cleanup", "description": "Clean-Up Crew: inspect junk files and agent leftovers, sort them into clear / keep / ask, and move only what the user approves."},
		{"name": "security", "description": "Run deterministic secrets/dependency scan + OWASP review and save _AUDIT/SECURITY.md."},
		{"name": "performance", "description": "Audit runtime speed, queries, bundle size, and rendering, then save _AUDIT/PERFORMANCE.md."},
		{
			"name":        "plan",
			"description": "Research the codebase, record a big plan in _PLANS/ (with optional disjoint lanes) + concise checklist item, and break granular tasks into Bleeds.",
			"arguments":   []map[string]any{{"name": "feature", "description": "Big plan or feature to plan", "required": true}},
		},
		{"name": "new-ideas", "description": "Review GARDEN.md and COMPOST.md, brainstorm 8 tailored ideas, and plant the user's picks."},
		{"name": "ship", "description": "Verify quality gates, run fresh read-only diff verification, close/sync Bleeds tasks, check off checklist items, and commit/push."},
	}
}

func getPrompt(name string, args map[string]string) (map[string]any, error) {
	msg := func(text string) map[string]any {
		return map[string]any{
			"messages": []map[string]any{{
				"role":    "user",
				"content": map[string]any{"type": "text", "text": text},
			}},
		}
	}
	switch name {
	case "audit":
		return msg(`Call ` + "`farmwork_audit`" + `, ` + "`farmwork_bleeds`" + ` (` + "`action: \"ready\"`" + `), and ` + "`farmwork_just`" + ` (` + "`action: \"list\"`" + `). Summarize the health score breakdown (flagging stale gates, bloated checklists >30 items that belong in Bleeds, or context drift), surface oversized files or implicit state-machine hotspots (boolean flag clusters or loose status mutations), list ready Bleeds tasks, list any junk files (open each review one via ` + "`farmwork_clean`" + ` and ask the user which to move), verify ` + "`justfile`" + ` matches configured scripts, and highlight the top 2–3 highest-leverage improvements. Do not commit any changes.`), nil
	case "inspect":
		return msg(`First run deterministic checks: ` + "`farmwork_status`" + `, ` + "`farmwork_gates`" + `, ` + "`farmwork_audit`" + ` (` + "`pillar: \"security\"`" + `), and ` + "`farmwork_audit`" + ` (` + "`pillar: \"code-quality\"`" + `). Then apply the Team of Reviewers pattern: if your host supports subagents, launch 4 parallel read-only single-lens reviewers (one dedicated solely to Security/OWASP, one to Performance, one to Accessibility, and one to Code Quality & state machines — recommending native language constructs first rather than external state-machine libraries). If single-threaded, execute 4 focused sequential passes without mixing lenses. Aggregate findings by severity (CRITICAL / HIGH / MEDIUM / LOW) with ` + "`file:line`" + ` references and save pillar reports via ` + "`farmwork_audit`" + ` (` + "`pillar`" + `, ` + "`score`" + `, ` + "`status`" + `, ` + "`summary`" + `, ` + "`findings`" + `, ` + "`recommendations`" + `).`), nil
	case "verify":
		plan := args["plan"]
		target := ` Check ` + "`farmwork_plan`" + ` (` + "`action: \"list\"`" + `) for any active plan.`
		if plan != "" {
			target = fmt.Sprintf(` Target plan: "%s".`, plan)
		}
		return msg(fmt.Sprintf(`Run a Builder + Verifier check using a fresh, read-only subagent thread (never review your own diff in the builder thread).%s Have the fresh read-only verifier inspect `+"`git status`"+`, `+"`git diff`"+`, `+"`farmwork_gates`"+`, and the matching `+"`_PLANS/*.md`"+` (`+"`## Overview`"+`, `+"`## Files to Modify`"+`, `+"`## Risks & Verification`"+`) without editing any files, and return a structured PASS or CHANGES NEEDED verdict with exact `+"`file:line`"+` gaps, missing edge cases, or stale gates.`, target)), nil
	case "cleanup":
		return msg(`Act as the Farmwork Clean-Up Crew. Call ` + "`farmwork_clean`" + ` (` + "`action: \"list\"`" + `). If more than 20 items need review and your host supports subagents, split them between up to 3 read-only inspectors. Open every review item (for folders, list the contents and check the biggest and newest files) and work out what made it, whether anything still needs it, and whether it can be rebuilt. For a worktree, compare its branch with the main branch and check for uncommitted changes. For a ` + "`stale-doc`" + ` (PRD, brief, plan or handoff folder), check its claims against the code and git history: CLEAR if the work shipped or was dropped, KEEP if it still describes unfinished work or is the only record of a decision or rule. If part of it is still worth having, say which part and where it should live. Also skim other old docs the scan can't judge, and report ones describing finished work without moving them. Sort everything into CLEAR, KEEP or ASK, with the size and a one-line reason each. Flag anything holding customer data, credentials or unpushed work, never quote its contents, and always put it in ASK. Show the user the list and wait for their OK. Then call ` + "`farmwork_clean`" + ` (` + "`action: \"apply\"`" + `) with only the approved paths, fix or remove the links in each moved item's ` + "`mentions`" + `, add KEEP items to ` + "`clean.keep`" + ` in ` + "`.farmwork.json`" + `, run ` + "`farmwork_gates`" + `, and restore the cleanup if a gate that passed before now fails. Report the space moved and the restore id. Moving files doesn't free disk space until the user deletes the compost folder.`), nil
	case "security":
		return msg(`Call ` + "`farmwork_audit`" + ` with ` + "`pillar: \"security\"`" + ` (no score yet) to run the deterministic secrets and dependency vulnerability scan. Then audit the codebase for OWASP Top 10 risks (auth, injection/XSS, secrets, access control, SSRF, headers). Save the structured findings and honest 0-10 score to ` + "`_AUDIT/SECURITY.md`" + ` by calling ` + "`farmwork_audit`" + ` with ` + "`pillar: \"security\"`" + `, ` + "`score`" + `, ` + "`summary`" + `, ` + "`findings`" + `, and ` + "`recommendations`" + `.`), nil
	case "performance":
		return msg(`Inspect this codebase for performance bottlenecks (N+1 queries, missing indexes, heavy bundles, blocking I/O, unnecessary re-renders, memory leaks). Save the structured findings and honest 0-10 score to ` + "`_AUDIT/PERFORMANCE.md`" + ` using ` + "`farmwork_audit`" + ` (` + "`pillar: \"performance\"`" + `, ` + "`score`" + `, ` + "`summary`" + `, ` + "`findings`" + `, ` + "`recommendations`" + `).`), nil
	case "plan":
		feature := args["feature"]
		return msg(fmt.Sprintf(`Investigate the codebase for: "%s". Check `+"`farmwork_garden`"+` (`+"`action: \"list\"`"+`), `+"`farmwork_checklist`"+` (`+"`action: \"list\"`"+`), and `+"`farmwork_bleeds`"+` (`+"`action: \"ready\"`"+`). Save a crisp plan using `+"`farmwork_plan`"+` (`+"`action: \"create\"`"+`) — this automatically adds ONE concise big-plan item to `+"`_AUDIT/CHECKLIST.md`"+` (`+"`Big Plans & Future Roadmap`"+`) for humans. If the work naturally splits across independent folders with zero shared-file edits, pass strictly disjoint `+"`lanes`"+` (`+"`name`"+`, `+"`paths`"+`, `+"`steps`"+`) so `+"`to-beads`"+` wires intra-lane dependencies and safe cross-lane parallelism; if steps are coupled or touch the same files, omit `+"`lanes`"+` and execute in 1 thread. NEVER add granular subtasks to the checklist; once confirmed, run `+"`farmwork_plan`"+` (`+"`action: \"to-beads\"`"+`). Ask for explicit confirmation before editing implementation code.`, feature)), nil
	case "new-ideas":
		return msg(`Call ` + "`farmwork_garden`" + ` (` + "`action: \"list\"`" + `) and inspect the repository structure. Propose 8 concrete, high-leverage ideas tailored to this project while avoiding anything already in COMPOST.md. Present them as a numbered list and ask which numbers the user wants to plant via ` + "`farmwork_garden`" + ` (` + "`action: \"plant\"`" + `).`), nil
	case "ship":
		return msg(`Run ` + "`farmwork_gates`" + ` to verify lint, test, build, and secrets security checks pass. For non-trivial or multi-file diffs, launch a fresh read-only verifier subagent (` + "`verify`" + ` prompt) against ` + "`_PLANS/`" + ` and ` + "`git diff`" + ` (and run ` + "`inspect`" + ` Team of Reviewers for large changes) instead of relying solely on same-thread self-review. Confirm ` + "`justfile`" + ` recipes still match any added or changed scripts, close finished granular agent tasks in Bleeds (` + "`farmwork_bleeds`" + ` ` + "`close`" + ` + ` + "`sync`" + `), check off any newly satisfied big-picture items in ` + "`_AUDIT/CHECKLIST.md`" + ` (` + "`farmwork_checklist`" + `), run ` + "`farmwork_audit`" + ` to refresh _AUDIT/FARMHOUSE.md, clear any screenshots, notes or logs this work left behind (` + "`farmwork_clean`" + `), and prepare a clean commit and push.`), nil
	default:
		return nil, fmt.Errorf("Unknown prompt: %s", name)
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "farmwork_status",
			"description": "Get deterministic Farmwork project health score (0-10), breakdown, Bleeds summary, Justfile recipes, detected stack/commands, test count, last gates, checklist %, Idea Garden counts, plans, and git state. Compact by default; pass verbose: true for full detail.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectPath": map[string]any{"type": "string", "description": "Path to the project directory (defaults to server cwd)"},
					"verbose":     map[string]any{"type": "boolean", "description": "Return complete detailed breakdown (default: false for compact token-saving brief)"},
				},
			},
		},
		{
			"name":        "farmwork_audit",
			"description": "Run a deterministic Farmwork audit (default: ages Idea Garden, checks state-machine/monolith hotspots, and refreshes _AUDIT/FARMHOUSE.md). Pass `pillar` ('security' | 'performance' | 'accessibility' | 'code-quality') with `score` to save a lazy pillar report to _AUDIT/<PILLAR>.md, or omit `score` with pillar='security' or pillar='code-quality'. Never modifies legacy v1/v2 repos.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectPath": map[string]any{"type": "string", "description": "Path to the project directory (defaults to server cwd)"},
					"pillar":      map[string]any{"type": "string", "enum": []string{"security", "performance", "accessibility", "code-quality"}},
					"score":       map[string]any{"type": "number", "minimum": 0, "maximum": 10},
					"status":      map[string]any{"type": "string"},
					"summary":     map[string]any{"type": "string"},
					"findings": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"severity": map[string]any{"type": "string", "enum": []string{"CRITICAL", "HIGH", "MEDIUM", "LOW"}},
								"title":    map[string]any{"type": "string"},
								"location": map[string]any{"type": "string"},
								"detail":   map[string]any{"type": "string"},
								"fix":      map[string]any{"type": "string"},
							},
							"required": []string{"title"},
						},
					},
					"recommendations": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			"name":        "farmwork_clean",
			"description": "Find and clear junk files: stray screenshots, stale notes, old PRDs and handoff folders, logs, backup copies, never-committed files, old work in .farmwork/. Actions: 'list' (read-only), 'apply' (moves files to ~/.farmwork/compost; without `files` it moves only tier 'safe'), 'restore'. `mentions` names docs that link to an item and need fixing if it goes. Open each 'review' file and get the user's OK before passing it in `files`.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "enum": []string{"list", "apply", "restore"}, "default": "list"},
					"files":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Exact paths from 'list' to move"},
					"id":          map[string]any{"type": "string", "description": "Cleanup id to restore (default: latest)"},
					"projectPath": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "farmwork_gates",
			"description": "Run the repository's configured quality gates (lint, test, build, and local secrets security check), record verified results for v3 repos, and return structured pass/fail output.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectPath": map[string]any{"type": "string"},
					"only":        map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"lint", "test", "build", "security"}}},
					"timeoutSec":  map[string]any{"type": "number", "exclusiveMinimum": 0},
				},
			},
		},
		{
			"name":        "farmwork_checklist",
			"description": "Manage the human-facing big-picture checklist (_AUDIT/CHECKLIST.md): engineering standards, 'big plans', and future roadmap items. Actions: 'list', 'complete', 'pending', 'skip', 'add', or 'link'.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "enum": []string{"list", "complete", "pending", "skip", "add", "link"}, "default": "list"},
					"target":      map[string]any{"oneOf": []map[string]any{{"type": "number"}, {"type": "string"}}},
					"title":       map[string]any{"type": "string"},
					"group":       map[string]any{"type": "string"},
					"beadsId":     map[string]any{"type": "string"},
					"planPath":    map[string]any{"type": "string"},
					"projectPath": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "farmwork_garden",
			"description": "Manage the Idea Garden (_AUDIT/GARDEN.md & lazy _AUDIT/COMPOST.md). Actions: 'list', 'plant', or 'compost'.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "enum": []string{"list", "plant", "compost"}, "default": "list"},
					"title":       map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"bullets":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"reason":      map[string]any{"type": "string"},
					"projectPath": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "farmwork_plan",
			"description": "Manage big-picture implementation plans in _PLANS/. Actions: 'list', 'create', 'to-beads', or 'complete'.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":   map[string]any{"type": "string", "enum": []string{"list", "create", "complete", "to-beads"}, "default": "list"},
					"title":    map[string]any{"type": "string"},
					"plan":     map[string]any{"type": "string"},
					"summary":  map[string]any{"type": "string"},
					"approach": map[string]any{"type": "string"},
					"files":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"steps":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"lanes": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":  map[string]any{"type": "string"},
								"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
								"steps": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							},
							"required": []string{"name", "paths"},
						},
					},
					"risks":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"fromIdea":       map[string]any{"type": "string"},
					"addToChecklist": map[string]any{"type": "boolean"},
					"projectPath":    map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "farmwork_bleeds",
			"description": "Agent-facing granular task & dependency execution tracker via Bleeds (bleeds-first when .bleeds/bleeds.db exists, bd fallback). Actions: 'status', 'ready', 'list', 'create', 'claim', 'update', 'close', 'dep', 'sync', or 'init'.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "enum": []string{"status", "ready", "list", "create", "claim", "update", "close", "dep", "sync", "init"}, "default": "ready"},
					"id":          map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"type":        map[string]any{"type": "string", "enum": []string{"task", "bug", "feature", "epic", "chore"}},
					"priority":    map[string]any{"type": "integer", "minimum": 0, "maximum": 4},
					"description": map[string]any{"type": "string"},
					"lane":        map[string]any{"type": "string"},
					"paths":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"parent":      map[string]any{"type": "string"},
					"status":      map[string]any{"type": "string"},
					"assignee":    map[string]any{"type": "string"},
					"reason":      map[string]any{"type": "string"},
					"blockerId":   map[string]any{"type": "string"},
					"prefix":      map[string]any{"type": "string"},
					"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
					"projectPath": map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "farmwork_just",
			"description": "Inspect, run, or initialize the repository's maintained `justfile`. Actions: 'list', 'run', or 'init'.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "enum": []string{"list", "run", "init"}, "default": "list"},
					"recipe":      map[string]any{"type": "string"},
					"args":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"force":       map[string]any{"type": "boolean"},
					"projectPath": map[string]any{"type": "string"},
				},
			},
		},
	}
}
