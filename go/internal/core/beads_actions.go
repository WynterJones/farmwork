package core

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

func analyzeReadyIssues(ready []BeadsIssue) *LaneAnalysis {
	inputs := []LaneInput{}
	for _, iss := range ready {
		if iss.IssueType == "epic" {
			continue
		}
		inputs = append(inputs, LaneInput{
			ID:          iss.ID,
			Title:       iss.Title,
			Description: iss.Description,
		})
	}
	if len(inputs) == 0 {
		return nil
	}
	a := AnalyzeLaneOverlaps(inputs)
	return &a
}

func RunBeadsAction(cwd string, opts BeadsActionOptions) (any, error) {
	dir := ResolveProjectPath(cwd)
	action := strings.ToLower(strings.TrimSpace(opts.Action))
	if action == "" {
		action = "status"
	}

	if action == "status" {
		return GetBeadsState(dir, false), nil
	}

	if action == "ready" {
		// Fast path: 1 single bleeds call (`ready --lanes --json`) instead of 3 sequential bd calls!
		if bin, dbPath, ok := useBbeadsForRepo(dir); ok {
			limit := opts.Limit
			if limit <= 0 {
				limit = 25
			}
			okRun, out, _ := runToolCmd(dir, bin, []string{"--db", dbPath, "ready", "--lanes", "--limit", strconv.Itoa(limit), "--json"}, 3500)
			if okRun {
				var rp bbeadsReadyPayload
				if raw := extractJSONSlice(out); raw != nil && json.Unmarshal(raw, &rp) == nil {
					ready := rp.Ready
					if ready == nil {
						ready = []BeadsIssue{}
					}
					return BeadsReadyResult{
						Backend:     "bleeds",
						Installed:   true,
						Initialized: true,
						Summary: BeadsSummary{
							Total:      rp.Summary.TotalIssues,
							Open:       rp.Summary.OpenIssues,
							InProgress: rp.Summary.InProgressIssues,
							Blocked:    rp.Summary.BlockedIssues,
							Ready:      rp.Summary.ReadyIssues,
							Closed:     rp.Summary.ClosedIssues,
						},
						Ready: ready,
						Lanes: mapBbeadsLanes(&rp),
					}, nil
				}
			}
		}

		state := GetBeadsState(dir, true)
		return BeadsReadyResult{
			Backend:     state.Backend,
			Installed:   state.Installed,
			Initialized: state.Initialized,
			Summary:     state.Summary,
			Ready:       state.Ready,
			Lanes:       analyzeReadyIssues(state.Ready),
		}, nil
	}

	if action == "list" {
		if !PathExists(filepath.Join(dir, ".bleeds")) {
			return GetBeadsState(dir, false), nil
		}
		limit := opts.Limit
		if limit <= 0 {
			limit = 50
		}
		if bin, dbPath, ok := useBbeadsForRepo(dir); ok {
			args := []string{"--db", dbPath, "list", "--limit", strconv.Itoa(limit), "--json"}
			if opts.Status != "" {
				args = append(args, "--status", opts.Status)
			} else {
				args = append(args, "--status", "all")
			}
			if opts.Type != "" {
				args = append(args, "--type", opts.Type)
			}
			okRun, out, errOut := runToolCmd(dir, bin, args, 5000)
			if !okRun {
				return nil, fmt.Errorf("bleeds list failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
			issues := []BeadsIssue{}
			if raw := extractJSONSlice(out); raw != nil {
				_ = json.Unmarshal(raw, &issues)
			}
			return map[string]any{"backend": "bleeds", "issues": issues}, nil
		}
		if !IsBdAvailable() {
			return GetBeadsState(dir, true), nil
		}
		args := []string{"list", "--limit", strconv.Itoa(limit), "--json"}
		if opts.Status != "" {
			args = append(args, "--status", opts.Status)
		}
		if opts.Type != "" {
			args = append(args, "--type", opts.Type)
		}
		okRun, out, errOut := runToolCmd(dir, "bd", args, 5000)
		if !okRun {
			return nil, fmt.Errorf("bd list failed: %s", strings.TrimSpace(errOut+"\n"+out))
		}
		issues := []BeadsIssue{}
		if raw := extractJSONSlice(out); raw != nil {
			_ = json.Unmarshal(raw, &issues)
		}
		return map[string]any{"backend": "bd", "issues": issues}, nil
	}

	if _, err := AssertWritableV3(dir); err != nil {
		return nil, err
	}
	if action == "init" {
		return InitBeads(dir, opts.Prefix)
	}
	if !IsBeadsAvailable() {
		return nil, fmt.Errorf("Beads CLI (`bd` / `bbeads`) is not installed. Install from https://beads.gascity.com/")
	}
	if !PathExists(filepath.Join(dir, ".bleeds")) {
		return nil, fmt.Errorf("Bleeds is not initialized in this repo. Run `bleeds init` or `farmwork_beads` with action='init'.")
	}

	bbBin, bbDB, useBB := useBbeadsForRepo(dir)

	if action == "create" {
		cleanTitle := strings.TrimSpace(opts.Title)
		if cleanTitle == "" {
			return nil, fmt.Errorf("Issue title is required for beads create.")
		}
		itype := opts.Type
		if itype == "" {
			itype = "task"
		}
		prio := 2
		if opts.Priority != nil {
			prio = *opts.Priority
		}
		laneMeta := FormatLaneMetadata(opts.Lane, opts.Paths)
		descParts := []string{}
		if strings.TrimSpace(opts.Description) != "" {
			descParts = append(descParts, strings.TrimSpace(opts.Description))
		}
		if laneMeta != "" {
			descParts = append(descParts, laneMeta)
		}
		fullDesc := strings.Join(descParts, "\n")

		var okRun bool
		var out, errOut string
		if useBB {
			args := []string{"--db", bbDB, "create", cleanTitle, "-t", itype, "-p", strconv.Itoa(prio), "--json"}
			if fullDesc != "" {
				args = append(args, "--description", fullDesc)
			}
			if opts.Parent != "" {
				args = append(args, "--parent", opts.Parent)
			}
			okRun, out, errOut = runToolCmd(dir, bbBin, args, 8000)
			if !okRun {
				return nil, fmt.Errorf("bleeds create failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		} else {
			args := []string{"create", cleanTitle, "-t", itype, "-p", strconv.Itoa(prio), "--json"}
			if fullDesc != "" {
				args = append(args, "--description", fullDesc)
			}
			if opts.Parent != "" {
				args = append(args, "--parent", opts.Parent)
			}
			okRun, out, errOut = runToolCmd(dir, "bd", args, 8000)
			if !okRun {
				return nil, fmt.Errorf("bd create failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		}
		var iss BeadsIssue
		if raw := extractJSONSlice(out); raw != nil && json.Unmarshal(raw, &iss) == nil && iss.ID != "" {
			return map[string]any{"created": true, "issue": &iss}, nil
		}
		return map[string]any{"created": true, "issue": &BeadsIssue{Title: cleanTitle}}, nil
	}

	if action == "update" || action == "claim" {
		cleanID := strings.TrimSpace(opts.ID)
		if cleanID == "" {
			return nil, fmt.Errorf("Issue id is required for beads update.")
		}
		if opts.Priority != nil && (*opts.Priority < 0 || *opts.Priority > 4) {
			return nil, fmt.Errorf("Invalid priority %d (must be 0..4).", *opts.Priority)
		}
		var okRun bool
		var out, errOut string
		if useBB {
			if action == "claim" {
				// Always run atomic CAS claim FIRST; never bypass claim via update when extra fields are set
				claimArgs := []string{"--db", bbDB, "claim", cleanID, "--json"}
				if opts.Assignee != "" {
					claimArgs = append(claimArgs, "--assignee", opts.Assignee)
				}
				okRun, out, errOut = runToolCmd(dir, bbBin, claimArgs, 8000)
				if !okRun {
					return nil, fmt.Errorf("bleeds claim failed: %s", strings.TrimSpace(errOut+"\n"+out))
				}
				needsExtraUpdate := opts.Priority != nil || (opts.Status != "" && opts.Status != "in_progress")
				if needsExtraUpdate {
					updArgs := []string{"--db", bbDB, "update", cleanID, "--json"}
					if opts.Status != "" && opts.Status != "in_progress" {
						updArgs = append(updArgs, "--status", opts.Status)
					}
					if opts.Priority != nil {
						updArgs = append(updArgs, "--priority", strconv.Itoa(*opts.Priority))
					}
					okRun, out, errOut = runToolCmd(dir, bbBin, updArgs, 8000)
					if !okRun {
						return nil, fmt.Errorf("bleeds update after claim failed: %s", strings.TrimSpace(errOut+"\n"+out))
					}
				}
			} else {
				args := []string{"--db", bbDB, "update", cleanID, "--json"}
				if opts.Status != "" {
					args = append(args, "--status", opts.Status)
				}
				if opts.Priority != nil {
					args = append(args, "--priority", strconv.Itoa(*opts.Priority))
				}
				if opts.Assignee != "" {
					args = append(args, "--assignee", opts.Assignee)
				}
				okRun, out, errOut = runToolCmd(dir, bbBin, args, 8000)
				if !okRun {
					return nil, fmt.Errorf("bleeds update failed: %s", strings.TrimSpace(errOut+"\n"+out))
				}
			}
		} else {
			args := []string{"update", cleanID, "--json"}
			if action == "claim" && opts.Status == "" {
				args = append(args, "--status", "in_progress")
			} else if opts.Status != "" {
				args = append(args, "--status", opts.Status)
			}
			if opts.Priority != nil {
				args = append(args, "--priority", strconv.Itoa(*opts.Priority))
			}
			if opts.Assignee != "" {
				args = append(args, "--assignee", opts.Assignee)
			}
			okRun, out, errOut = runToolCmd(dir, "bd", args, 8000)
			if !okRun {
				return nil, fmt.Errorf("bd update failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		}
		var parsed any
		if raw := extractJSONSlice(out); raw != nil {
			_ = json.Unmarshal(raw, &parsed)
		}
		return map[string]any{"updated": true, "id": cleanID, "issue": parsed}, nil
	}

	if action == "close" {
		cleanID := strings.TrimSpace(opts.ID)
		if cleanID == "" {
			return nil, fmt.Errorf("Issue id is required for beads close.")
		}
		var okRun bool
		var out, errOut string
		if useBB {
			args := []string{"--db", bbDB, "close", cleanID, "--json"}
			if opts.Reason != "" {
				args = append(args, "--reason", opts.Reason)
			}
			okRun, out, errOut = runToolCmd(dir, bbBin, args, 8000)
			if !okRun {
				return nil, fmt.Errorf("bleeds close failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		} else {
			args := []string{"close", cleanID, "--json"}
			if opts.Reason != "" {
				args = append(args, "--reason", opts.Reason)
			}
			okRun, out, errOut = runToolCmd(dir, "bd", args, 8000)
			if !okRun {
				return nil, fmt.Errorf("bd close failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		}
		var parsed any
		if raw := extractJSONSlice(out); raw != nil {
			_ = json.Unmarshal(raw, &parsed)
		}
		var checklistCompleted *string
		if item := CompleteChecklistForBeads(dir, cleanID); item != nil {
			s := item.DisplayTitle
			checklistCompleted = &s
		}
		return map[string]any{"closed": true, "id": cleanID, "issue": parsed, "checklistCompleted": checklistCompleted}, nil
	}

	if action == "dep" {
		cleanID := strings.TrimSpace(opts.ID)
		cleanBlocker := strings.TrimSpace(opts.BlockerID)
		if cleanID == "" || cleanBlocker == "" {
			return nil, fmt.Errorf("Both `id` and `blockerId` are required to add a dependency.")
		}
		var okRun bool
		var out, errOut string
		if useBB {
			okRun, out, errOut = runToolCmd(dir, bbBin, []string{"--db", bbDB, "dep", "add", cleanID, cleanBlocker}, 8000)
			if !okRun {
				return nil, fmt.Errorf("bleeds dep add failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		} else {
			okRun, out, errOut = runToolCmd(dir, "bd", []string{"dep", "add", cleanID, cleanBlocker}, 8000)
			if !okRun {
				return nil, fmt.Errorf("bd dep add failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		}
		return map[string]any{"linked": true, "id": cleanID, "blockedBy": cleanBlocker, "output": strings.TrimSpace(out)}, nil
	}

	if action == "sync" {
		var okRun bool
		var out, errOut string
		if useBB {
			okRun, out, errOut = runToolCmd(dir, bbBin, []string{"--db", bbDB, "backup"}, 15000)
			if !okRun {
				return nil, fmt.Errorf("bleeds backup failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		} else {
			okRun, out, errOut = runToolCmd(dir, "bd", []string{"backup"}, 15000)
			if !okRun {
				return nil, fmt.Errorf("bd backup failed: %s", strings.TrimSpace(errOut+"\n"+out))
			}
		}
		return map[string]any{"synced": true, "output": strings.TrimSpace(out + "\n" + errOut)}, nil
	}

	return nil, fmt.Errorf(`Unknown beads action "%s". Use: status, ready, list, create, update, claim, close, dep, sync, init.`, opts.Action)
}
