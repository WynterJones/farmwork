package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type PlanSummary struct {
	File      string  `json:"file"`
	Slug      string  `json:"slug"`
	Path      string  `json:"path"`
	Title     string  `json:"title"`
	Status    string  `json:"status"`
	Completed bool    `json:"completed"`
	Created   *string `json:"created"`
	BeadsEpic *string `json:"beadsEpic"`
}

type CreatePlanOptions struct {
	Title          string
	Summary        string
	Approach       string
	Files          []string
	Steps          []string
	Risks          []string
	Lanes          []PlanLane
	FromIdea       string
	AddToChecklist *bool
}

type CreatePlanResult struct {
	File             string        `json:"file"`
	Path             string        `json:"path"`
	Slug             string        `json:"slug"`
	Graduated        bool          `json:"graduated"`
	ChecklistLinked  bool          `json:"checklistLinked"`
	ChecklistWarning *string       `json:"checklistWarning"`
	LaneAnalysis     *LaneAnalysis `json:"laneAnalysis"`
}

type CompletePlanResult struct {
	Completed        bool   `json:"completed"`
	Plan             string `json:"plan"`
	Title            string `json:"title"`
	ChecklistUpdated bool   `json:"checklistUpdated"`
}

type GraduatePlanResult struct {
	Graduated        bool          `json:"graduated"`
	AlreadyGraduated bool          `json:"alreadyGraduated"`
	Plan             string        `json:"plan"`
	EpicID           *string       `json:"epicId"`
	Tasks            []BeadsIssue  `json:"tasks"`
	LaneAnalysis     *LaneAnalysis `json:"laneAnalysis"`
	ChecklistLinked  bool          `json:"checklistLinked"`
	ChecklistWarning *string       `json:"checklistWarning"`
}

/* ============================================================================
   Plans (_PLANS/*.md)
   ============================================================================ */

func ListPlans(cwd string) []PlanSummary {
	dir := ResolveProjectPath(cwd)
	plansDir := filepath.Join(dir, "_PLANS")
	entries, err := os.ReadDir(plansDir)
	if err != nil {
		return []PlanSummary{}
	}
	mdFiles := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			mdFiles = append(mdFiles, e.Name())
		}
	}
	sort.Strings(mdFiles)
	out := make([]PlanSummary, 0, len(mdFiles))
	for _, file := range mdFiles {
		raw, err := ReadFileContained(dir, filepath.Join(plansDir, file))
		if err != nil {
			continue
		}
		content := string(raw)
		slug := strings.TrimSuffix(file, filepath.Ext(file))
		title := slug
		if m := h1TitleRe.FindStringSubmatch(content); len(m) == 2 {
			title = strings.TrimSpace(m[1])
		}
		status := "Draft"
		if m := planStatusRe.FindStringSubmatch(content); len(m) == 2 {
			status = strings.TrimSpace(m[1])
		}
		var created *string
		if m := planCreatedRe.FindStringSubmatch(content); len(m) == 2 {
			v := m[1]
			created = &v
		}
		var epic *string
		if m := planEpicRe.FindStringSubmatch(content); len(m) == 2 {
			v := strings.TrimSpace(m[1])
			epic = &v
		}
		out = append(out, PlanSummary{
			File:      file,
			Slug:      slug,
			Path:      "_PLANS/" + file,
			Title:     title,
			Status:    status,
			Completed: planCompleteRe.MatchString(status),
			Created:   created,
			BeadsEpic: epic,
		})
	}
	return out
}

func CreatePlan(cwd string, opts CreatePlanOptions) (CreatePlanResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return CreatePlanResult{}, err
	}
	cleanTitle := strings.TrimSpace(opts.Title)
	if cleanTitle == "" {
		return CreatePlanResult{}, fmt.Errorf("Plan title is required.")
	}
	slug := SlugifyPlan(cleanTitle)
	filename := slug + ".md"
	plansDir := filepath.Join(dir, "_PLANS")
	if err := os.MkdirAll(plansDir, 0o755); err != nil {
		return CreatePlanResult{}, err
	}
	planPath := filepath.Join(plansDir, filename)
	relPlanPath := "_PLANS/" + filename
	today := TodayISO()

	normLanes := []PlanLane{}
	for _, l := range opts.Lanes {
		name := strings.TrimSpace(l.Name)
		if name == "" {
			continue
		}
		seenP := map[string]bool{}
		ps := []string{}
		for _, p := range l.Paths {
			np := NormalizeLanePath(p)
			if np != "" && !seenP[np] {
				seenP[np] = true
				ps = append(ps, np)
			}
		}
		ss := []string{}
		for _, s := range l.Steps {
			if st := strings.TrimSpace(s); st != "" {
				ss = append(ss, st)
			}
		}
		normLanes = append(normLanes, PlanLane{Name: name, Paths: ps, Steps: ss})
	}

	effectiveFiles := opts.Files
	if len(effectiveFiles) == 0 && len(normLanes) > 0 {
		seen := map[string]bool{}
		for _, l := range normLanes {
			for _, p := range l.Paths {
				if !seen[p] {
					seen[p] = true
					effectiveFiles = append(effectiveFiles, p)
				}
			}
		}
	}
	effectiveSteps := opts.Steps
	if len(effectiveSteps) == 0 && len(normLanes) > 0 {
		for _, l := range normLanes {
			for _, s := range l.Steps {
				effectiveSteps = append(effectiveSteps, fmt.Sprintf("[%s] %s", l.Name, s))
			}
		}
	}

	filesMd := "- _TBD_"
	if len(effectiveFiles) > 0 {
		fl := make([]string, 0, len(effectiveFiles))
		for _, f := range effectiveFiles {
			fl = append(fl, "- `"+f+"`")
		}
		filesMd = strings.Join(fl, "\n")
	}
	stepsMd := "1. _Define concrete steps_"
	if len(effectiveSteps) > 0 {
		sl := make([]string, 0, len(effectiveSteps))
		for i, s := range effectiveSteps {
			sl = append(sl, fmt.Sprintf("%d. %s", i+1, s))
		}
		stepsMd = strings.Join(sl, "\n")
	}
	risksMd := "- _None identified yet_"
	if len(opts.Risks) > 0 {
		rl := make([]string, 0, len(opts.Risks))
		for _, r := range opts.Risks {
			rl = append(rl, "- "+r)
		}
		risksMd = strings.Join(rl, "\n")
	}

	lanesSectionMd := ""
	var laneAnalysis *LaneAnalysis
	if len(normLanes) > 0 {
		blocks := make([]string, 0, len(normLanes))
		inputs := make([]LaneInput, 0, len(normLanes))
		for idx, l := range normLanes {
			pathsLine := "_TBD_"
			if len(l.Paths) > 0 {
				bt := make([]string, 0, len(l.Paths))
				for _, p := range l.Paths {
					bt = append(bt, "`"+p+"`")
				}
				pathsLine = strings.Join(bt, ", ")
			}
			lsteps := []string{fmt.Sprintf("1. %s", l.Name)}
			if len(l.Steps) > 0 {
				lsteps = make([]string, 0, len(l.Steps))
				for i, s := range l.Steps {
					lsteps = append(lsteps, fmt.Sprintf("%d. %s", i+1, s))
				}
			}
			blocks = append(blocks, fmt.Sprintf("### Lane: %s\n- **Paths:** %s\n%s", l.Name, pathsLine, strings.Join(lsteps, "\n")))
			id := l.Name
			if id == "" {
				id = fmt.Sprintf("lane-%d", idx+1)
			}
			inputs = append(inputs, LaneInput{ID: id, Title: l.Name, Lane: l.Name, Paths: l.Paths})
		}
		lanesSectionMd = "\n## Work Lanes\n\n" + strings.Join(blocks, "\n\n") + "\n"
		a := AnalyzeLaneOverlaps(inputs)
		laneAnalysis = &a
	}

	gradLine := ""
	if strings.TrimSpace(opts.FromIdea) != "" {
		gradLine = fmt.Sprintf("**Graduated From:** %s\n", opts.FromIdea)
	}
	summary := opts.Summary
	if strings.TrimSpace(summary) == "" {
		summary = "_Describe the problem and goal._"
	}
	approach := opts.Approach
	if strings.TrimSpace(approach) == "" {
		approach = "_Outline architecture, key tradeoffs, and data flow._"
	}

	content := fmt.Sprintf(`# %s

**Status:** Draft
**Created:** %s
%s
---

## Overview

%s

## Technical Approach

%s

## Files to Modify

%s
%s
## Implementation Steps

%s

## Risks & Verification

%s
`, cleanTitle, today, gradLine, summary, approach, filesMd, lanesSectionMd, stepsMd, risksMd)

	if err := os.WriteFile(planPath, []byte(content), 0o644); err != nil {
		return CreatePlanResult{}, err
	}

	graduated := false
	if strings.TrimSpace(opts.FromIdea) != "" {
		garden := ParseGarden(dir)
		needle := strings.ToLower(strings.TrimSpace(opts.FromIdea))
		idx := -1
		for i, idea := range garden.Ideas {
			low := strings.ToLower(idea.Title)
			if low == needle || strings.Contains(low, needle) {
				idx = i
				break
			}
		}
		if idx != -1 {
			idea := garden.Ideas[idx]
			garden.Ideas = append(garden.Ideas[:idx], garden.Ideas[idx+1:]...)
			garden.Graduated = append(garden.Graduated, GraduatedIdea{Idea: idea.Title, Plan: relPlanPath, Date: today})
			_ = writeGarden(dir, garden)
			graduated = true
		}
	}

	addToChecklist := true
	if opts.AddToChecklist != nil {
		addToChecklist = *opts.AddToChecklist
	}
	checklistLinked := false
	var checklistWarning *string
	if addToChecklist && PathExists(filepath.Join(dir, "_AUDIT", "CHECKLIST.md")) {
		_, err := AddChecklistItem(dir, BigPlansGroup, cleanTitle, nil, &relPlanPath)
		if err != nil {
			w := err.Error()
			checklistWarning = &w
		} else {
			checklistLinked = true
		}
	}

	return CreatePlanResult{
		File:             filename,
		Path:             relPlanPath,
		Slug:             slug,
		Graduated:        graduated,
		ChecklistLinked:  checklistLinked,
		ChecklistWarning: checklistWarning,
		LaneAnalysis:     laneAnalysis,
	}, nil
}

func findPlanByRef(dir, slugOrTitle string) (PlanSummary, error) {
	plans := ListPlans(dir)
	needle := strings.ToLower(strings.TrimSpace(slugOrTitle))
	for _, p := range plans {
		if strings.ToLower(p.Slug) == needle ||
			strings.ToLower(p.File) == needle ||
			strings.ToLower(p.Title) == needle ||
			strings.Contains(strings.ToLower(p.Title), needle) {
			return p, nil
		}
	}
	return PlanSummary{}, fmt.Errorf(`Plan not found: "%s"`, slugOrTitle)
}

func CompletePlan(cwd, slugOrTitle string) (CompletePlanResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return CompletePlanResult{}, err
	}
	match, err := findPlanByRef(dir, slugOrTitle)
	if err != nil {
		return CompletePlanResult{}, err
	}

	fullPath := filepath.Join(dir, match.Path)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return CompletePlanResult{}, err
	}
	content := string(raw)
	today := TodayISO()

	if planStatusRe.MatchString(content) {
		content = planStatusRe.ReplaceAllString(content, "**Status:** Complete")
	} else {
		content = h1TitleRe.ReplaceAllString(content, "$0\n\n**Status:** Complete")
	}
	if !planCompletedLbl.MatchString(content) {
		content = strings.Replace(content, "**Status:** Complete", "**Status:** Complete\n**Completed:** "+today, 1)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return CompletePlanResult{}, err
	}

	garden := ParseGarden(dir)
	if garden.Exists {
		already := false
		for _, imp := range garden.Implemented {
			if imp.Plan == match.Path {
				already = true
				break
			}
		}
		if !already {
			garden.Implemented = append(garden.Implemented, ImplementedIdea{Idea: match.Title, Plan: match.Path, Completed: today})
			_ = writeGarden(dir, garden)
		}
	}

	checklistUpdated := false
	checklist := ParseChecklist(dir)
	if checklist.Exists {
		for _, it := range checklist.Items {
			samePlan := it.PlanPath != nil && strings.EqualFold(*it.PlanPath, match.Path)
			sameBeads := match.BeadsEpic != nil && it.BeadsID != nil && strings.EqualFold(*it.BeadsID, *match.BeadsEpic)
			sameTitle := strings.EqualFold(it.DisplayTitle, match.Title)
			if samePlan || sameBeads || sameTitle {
				if it.State != "complete" {
					if _, err := SetChecklistItem(dir, fmt.Sprintf("%d", it.ID), "complete", nil, nil); err == nil {
						checklistUpdated = true
					}
				}
				break
			}
		}
	}

	return CompletePlanResult{Completed: true, Plan: match.Path, Title: match.Title, ChecklistUpdated: checklistUpdated}, nil
}

func GraduatePlanToBeads(cwd, slugOrTitle string) (GraduatePlanResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return GraduatePlanResult{}, err
	}
	match, err := findPlanByRef(dir, slugOrTitle)
	if err != nil {
		return GraduatePlanResult{}, err
	}
	if match.BeadsEpic != nil && *match.BeadsEpic != "" {
		return GraduatePlanResult{
			Graduated:        false,
			AlreadyGraduated: true,
			Plan:             match.Path,
			EpicID:           match.BeadsEpic,
			Tasks:            []BeadsIssue{},
		}, nil
	}

	fullPath := filepath.Join(dir, match.Path)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return GraduatePlanResult{}, err
	}
	content := string(raw)
	planLanes := ParsePlanLanes(content)
	stepsSec := extractMarkdownSection(content, "Implementation Steps", true)
	steps := []string{}
	for _, rawLine := range strings.Split(stepsSec, "\n") {
		l := strings.TrimSpace(stepPrefixStrip.ReplaceAllString(strings.TrimSpace(rawLine), ""))
		if l != "" && !italicPlaceRe.MatchString(l) {
			steps = append(steps, l)
		}
	}

	epicPrio := 1
	epicAny, err := RunBeadsAction(dir, BeadsActionOptions{
		Action:      "create",
		Title:       match.Title,
		Type:        "epic",
		Priority:    &epicPrio,
		Description: "Plan: " + match.Path,
	})
	if err != nil {
		return GraduatePlanResult{}, err
	}
	var epicID *string
	if m, ok := epicAny.(map[string]any); ok {
		if iss, ok := m["issue"].(*BeadsIssue); ok && iss != nil && iss.ID != "" {
			id := iss.ID
			epicID = &id
		}
	}

	createdTasks := []BeadsIssue{}
	var laneAnalysis *LaneAnalysis
	taskPrio := 2

	if len(planLanes) > 0 {
		inputs := make([]LaneInput, 0, len(planLanes))
		for idx, lane := range planLanes {
			lsteps := lane.Steps
			if len(lsteps) == 0 {
				lsteps = []string{lane.Name}
			}
			laneMeta := FormatLaneMetadata(lane.Name, lane.Paths)
			desc := "From plan " + match.Path
			if laneMeta != "" {
				desc += "\n" + laneMeta
			}
			prevID := ""
			for _, step := range lsteps {
				tTitle := fmt.Sprintf("[%s] %s", lane.Name, step)
				if len(tTitle) > 140 {
					tTitle = tTitle[:140]
				}
				resAny, err := RunBeadsAction(dir, BeadsActionOptions{
					Action:      "create",
					Title:       tTitle,
					Type:        "task",
					Priority:    &taskPrio,
					Parent:      DerefStr(epicID),
					Description: desc,
				})
				if err != nil {
					return GraduatePlanResult{}, err
				}
				if m, ok := resAny.(map[string]any); ok {
					if iss, ok := m["issue"].(*BeadsIssue); ok && iss != nil {
						createdTasks = append(createdTasks, *iss)
						if prevID != "" && iss.ID != "" {
							_, _ = RunBeadsAction(dir, BeadsActionOptions{Action: "dep", ID: iss.ID, BlockerID: prevID})
						}
						prevID = iss.ID
					}
				}
			}
			id := lane.Name
			if id == "" {
				id = fmt.Sprintf("lane-%d", idx+1)
			}
			inputs = append(inputs, LaneInput{ID: id, Title: lane.Name, Lane: lane.Name, Paths: lane.Paths})
		}
		a := AnalyzeLaneOverlaps(inputs)
		laneAnalysis = &a
	} else {
		for _, step := range steps {
			tTitle := step
			if len(tTitle) > 140 {
				tTitle = tTitle[:140]
			}
			resAny, err := RunBeadsAction(dir, BeadsActionOptions{
				Action:      "create",
				Title:       tTitle,
				Type:        "task",
				Priority:    &taskPrio,
				Parent:      DerefStr(epicID),
				Description: "From plan " + match.Path,
			})
			if err != nil {
				return GraduatePlanResult{}, err
			}
			if m, ok := resAny.(map[string]any); ok {
				if iss, ok := m["issue"].(*BeadsIssue); ok && iss != nil {
					createdTasks = append(createdTasks, *iss)
				}
			}
		}
	}

	checklistLinked := false
	var checklistWarning *string
	if epicID != nil && *epicID != "" {
		if planStatusRe.MatchString(content) {
			loc := planStatusRe.FindStringIndex(content)
			if loc != nil {
				content = content[:loc[1]] + "\n**Bleeds Epic:** " + *epicID + content[loc[1]:]
			}
		} else {
			content = h1TitleRe.ReplaceAllString(content, "$0\n\n**Bleeds Epic:** "+*epicID)
		}
		_ = os.WriteFile(fullPath, []byte(content), 0o644)

		checklist := ParseChecklist(dir)
		if checklist.Exists {
			var existingItem *ChecklistItem
			for i := range checklist.Items {
				it := &checklist.Items[i]
				if (it.PlanPath != nil && strings.EqualFold(*it.PlanPath, match.Path)) ||
					strings.EqualFold(it.DisplayTitle, match.Title) {
					existingItem = it
					break
				}
			}
			p := match.Path
			if existingItem != nil {
				if _, err := LinkChecklistItem(dir, fmt.Sprintf("%d", existingItem.ID), epicID, &p); err == nil {
					checklistLinked = true
				}
			} else {
				if _, err := AddChecklistItem(dir, BigPlansGroup, match.Title, epicID, &p); err != nil {
					w := err.Error()
					checklistWarning = &w
				} else {
					checklistLinked = true
				}
			}
		}
	}

	return GraduatePlanResult{
		Graduated:        true,
		AlreadyGraduated: false,
		Plan:             match.Path,
		EpicID:           epicID,
		Tasks:            createdTasks,
		LaneAnalysis:     laneAnalysis,
		ChecklistLinked:  checklistLinked,
		ChecklistWarning: checklistWarning,
	}, nil
}
