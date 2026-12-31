package core

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	BigPlansGroup            = "Big Plans & Future Roadmap"
	DefaultMaxChecklistItems = 30
)

var (
	planRefRe      = regexp.MustCompile("`?(_PLANS/[A-Za-z0-9_.-]+\\.md)`?")
	beadsRefRe     = regexp.MustCompile("(?i)\\bbeads:\\s*`?([A-Za-z0-9._-]+)`?")
	trailingParen  = regexp.MustCompile(`\s*\(([^)]+)\)\s*$`)
	groupHeadingRe = regexp.MustCompile(`^##\s+(.+)$`)
	checkItemRe    = regexp.MustCompile(`^\s*-\s+\[([ xX-])\]\s+(.+)$`)
	digitsOnlyRe   = regexp.MustCompile(`^\d+$`)
)

type ChecklistMeta struct {
	Title        string
	DisplayTitle string
	PlanPath     *string
	BeadsID      *string
}

type ChecklistItem struct {
	ID           int     `json:"id"`
	Group        string  `json:"group"`
	Title        string  `json:"title"`
	DisplayTitle string  `json:"displayTitle"`
	State        string  `json:"state"`
	BeadsID      *string `json:"beadsId"`
	PlanPath     *string `json:"planPath"`
	LineIndex    int     `json:"lineIndex"`
}

type ChecklistStandardsSummary struct {
	Active    int `json:"active"`
	Completed int `json:"completed"`
	Percent   int `json:"percent"`
}

type ChecklistBigPlansSummary struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Completed int `json:"completed"`
}

type ChecklistSummary struct {
	Total          int                       `json:"total"`
	ActiveTotal    int                       `json:"activeTotal"`
	Completed      int                       `json:"completed"`
	Skipped        int                       `json:"skipped"`
	Pending        int                       `json:"pending"`
	Percent        int                       `json:"percent"`
	LinkedToBeads  int                       `json:"linkedToBeads"`
	Standards      ChecklistStandardsSummary `json:"standards"`
	BigPlans       ChecklistBigPlansSummary  `json:"bigPlans"`
	MaxRecommended int                       `json:"maxRecommended"`
	Bloated        bool                      `json:"bloated"`
	Warning        *string                   `json:"warning"`
}

type ChecklistData struct {
	Exists  bool             `json:"exists"`
	Items   []ChecklistItem  `json:"items"`
	Summary ChecklistSummary `json:"summary"`
}

type ChecklistUpdateResult struct {
	Item    *ChecklistItem   `json:"item"`
	Summary ChecklistSummary `json:"summary"`
}

func ParseChecklistMeta(rawTitle string) ChecklistMeta {
	full := strings.TrimSpace(rawTitle)
	var planPath, beadsID *string
	if m := planRefRe.FindStringSubmatch(full); len(m) == 2 {
		v := m[1]
		planPath = &v
	}
	if m := beadsRefRe.FindStringSubmatch(full); len(m) == 2 {
		v := m[1]
		beadsID = &v
	}
	display := full
	if idx := trailingParen.FindStringSubmatchIndex(full); len(idx) == 4 {
		inner := full[idx[2]:idx[3]]
		lowerInner := strings.ToLower(inner)
		if strings.Contains(lowerInner, "beads:") || strings.Contains(inner, "_PLANS/") {
			trimmed := strings.TrimSpace(full[:idx[0]])
			if trimmed != "" {
				display = trimmed
			}
		}
	}
	return ChecklistMeta{
		Title:        full,
		DisplayTitle: display,
		PlanPath:     planPath,
		BeadsID:      beadsID,
	}
}

func FormatChecklistTitle(rawTitle string, planPath *string, beadsID *string, setPlan, setBeads bool) string {
	existing := ParseChecklistMeta(rawTitle)
	nextPlan := existing.PlanPath
	if setPlan {
		nextPlan = planPath
	}
	nextBeads := existing.BeadsID
	if setBeads {
		nextBeads = beadsID
	}
	parts := []string{}
	if nextPlan != nil && strings.TrimSpace(*nextPlan) != "" {
		parts = append(parts, "`"+strings.TrimSpace(*nextPlan)+"`")
	}
	if nextBeads != nil && strings.TrimSpace(*nextBeads) != "" {
		parts = append(parts, "beads: `"+strings.TrimSpace(*nextBeads)+"`")
	}
	if len(parts) > 0 {
		return fmt.Sprintf("%s (%s)", existing.DisplayTitle, strings.Join(parts, ", "))
	}
	return existing.DisplayTitle
}

func ParseChecklist(cwd string) ChecklistData {
	dir := ResolveProjectPath(cwd)
	filePath := filepath.Join(dir, "_AUDIT", "CHECKLIST.md")
	project := DetectProject(dir, false)
	maxRec := project.Limits.MaxChecklistItems
	if maxRec <= 0 {
		maxRec = DefaultMaxChecklistItems
	}

	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return ChecklistData{
			Exists: false,
			Items:  []ChecklistItem{},
			Summary: ChecklistSummary{
				Standards:      ChecklistStandardsSummary{Percent: 100},
				MaxRecommended: maxRec,
			},
		}
	}

	lines := strings.Split(string(raw), "\n")
	currentGroup := "General"
	items := []ChecklistItem{}
	idCounter := 1

	for lineIdx, line := range lines {
		if m := groupHeadingRe.FindStringSubmatch(line); len(m) == 2 {
			currentGroup = strings.TrimSpace(m[1])
			continue
		}
		if m := checkItemRe.FindStringSubmatch(line); len(m) == 3 {
			mark := m[1]
			state := "pending"
			if mark == "x" || mark == "X" {
				state = "complete"
			} else if mark == "-" {
				state = "skip"
			}
			meta := ParseChecklistMeta(m[2])
			items = append(items, ChecklistItem{
				ID:           idCounter,
				Group:        currentGroup,
				Title:        meta.Title,
				DisplayTitle: meta.DisplayTitle,
				State:        state,
				BeadsID:      meta.BeadsID,
				PlanPath:     meta.PlanPath,
				LineIndex:    lineIdx,
			})
			idCounter++
		}
	}

	completed := 0
	skipped := 0
	linkedToBeads := 0
	standardsActive := 0
	standardsDone := 0
	plansActive := 0
	plansDone := 0
	bigGroupLower := strings.ToLower(BigPlansGroup)

	for _, it := range items {
		if it.State == "complete" {
			completed++
		} else if it.State == "skip" {
			skipped++
		}
		if it.BeadsID != nil && *it.BeadsID != "" {
			linkedToBeads++
		}
		if it.State != "skip" {
			if strings.ToLower(it.Group) == bigGroupLower {
				plansActive++
				if it.State == "complete" {
					plansDone++
				}
			} else {
				standardsActive++
				if it.State == "complete" {
					standardsDone++
				}
			}
		}
	}

	activeTotal := len(items) - skipped
	pending := activeTotal - completed
	percent := 100
	if activeTotal > 0 {
		percent = int(math.Round(float64(completed) / float64(activeTotal) * 100))
	}
	standardsPercent := 100
	if standardsActive > 0 {
		standardsPercent = int(math.Round(float64(standardsDone) / float64(standardsActive) * 100))
	}

	bloated := activeTotal > maxRec
	var warning *string
	if bloated {
		w := fmt.Sprintf(
			"Checklist has %d active items (recommended <= %d). Keep checklists concise for humans (big plans & standards); move granular tasks to Bleeds (.bleeds/).",
			activeTotal, maxRec,
		)
		warning = &w
	}

	return ChecklistData{
		Exists: true,
		Items:  items,
		Summary: ChecklistSummary{
			Total:         len(items),
			ActiveTotal:   activeTotal,
			Completed:     completed,
			Skipped:       skipped,
			Pending:       pending,
			Percent:       percent,
			LinkedToBeads: linkedToBeads,
			Standards: ChecklistStandardsSummary{
				Active:    standardsActive,
				Completed: standardsDone,
				Percent:   standardsPercent,
			},
			BigPlans: ChecklistBigPlansSummary{
				Total:     plansActive,
				Pending:   plansActive - plansDone,
				Completed: plansDone,
			},
			MaxRecommended: maxRec,
			Bloated:        bloated,
			Warning:        warning,
		},
	}
}

func findChecklistItem(parsed ChecklistData, target string) *ChecklistItem {
	t := strings.TrimSpace(target)
	if t == "" {
		return nil
	}
	if digitsOnlyRe.MatchString(t) {
		num, err := strconv.Atoi(t)
		if err == nil {
			for i := range parsed.Items {
				if parsed.Items[i].ID == num {
					return &parsed.Items[i]
				}
			}
		}
		return nil
	}
	needle := strings.ToLower(t)
	for i := range parsed.Items {
		if parsed.Items[i].PlanPath != nil && strings.ToLower(*parsed.Items[i].PlanPath) == needle {
			return &parsed.Items[i]
		}
	}
	for i := range parsed.Items {
		if parsed.Items[i].BeadsID != nil && strings.ToLower(*parsed.Items[i].BeadsID) == needle {
			return &parsed.Items[i]
		}
	}
	for i := range parsed.Items {
		if strings.ToLower(parsed.Items[i].DisplayTitle) == needle {
			return &parsed.Items[i]
		}
	}
	for i := range parsed.Items {
		if strings.ToLower(parsed.Items[i].Title) == needle {
			return &parsed.Items[i]
		}
	}
	for i := range parsed.Items {
		if strings.Contains(strings.ToLower(parsed.Items[i].DisplayTitle), needle) ||
			strings.Contains(strings.ToLower(parsed.Items[i].Title), needle) {
			return &parsed.Items[i]
		}
	}
	return nil
}

func SetChecklistItem(cwd, target, state string, beadsID, planPath *string) (ChecklistUpdateResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return ChecklistUpdateResult{}, err
	}
	filePath := filepath.Join(dir, "_AUDIT", "CHECKLIST.md")
	if !PathExists(filePath) {
		return ChecklistUpdateResult{}, fmt.Errorf("_AUDIT/CHECKLIST.md does not exist. Run farmwork init first.")
	}
	marks := map[string]string{"complete": "x", "pending": " ", "skip": "-"}
	mark, ok := marks[state]
	if !ok {
		return ChecklistUpdateResult{}, fmt.Errorf(`Invalid state "%s". Use: complete, pending, or skip.`, state)
	}
	parsed := ParseChecklist(dir)
	matched := findChecklistItem(parsed, target)
	if matched == nil {
		return ChecklistUpdateResult{}, fmt.Errorf(`Checklist item not found: "%s"`, target)
	}
	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return ChecklistUpdateResult{}, err
	}
	lines := strings.Split(string(raw), "\n")
	nextTitle := matched.Title
	if beadsID != nil || planPath != nil {
		nextTitle = FormatChecklistTitle(matched.Title, planPath, beadsID, planPath != nil, beadsID != nil)
	}
	lines[matched.LineIndex] = fmt.Sprintf("- [%s] %s", mark, nextTitle)
	if err := os.WriteFile(filePath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return ChecklistUpdateResult{}, err
	}
	updated := ParseChecklist(dir)
	var item *ChecklistItem
	for i := range updated.Items {
		if updated.Items[i].ID == matched.ID {
			item = &updated.Items[i]
			break
		}
	}
	return ChecklistUpdateResult{Item: item, Summary: updated.Summary}, nil
}

func LinkChecklistItem(cwd, target string, beadsID, planPath *string) (ChecklistUpdateResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return ChecklistUpdateResult{}, err
	}
	filePath := filepath.Join(dir, "_AUDIT", "CHECKLIST.md")
	if !PathExists(filePath) {
		return ChecklistUpdateResult{}, fmt.Errorf("_AUDIT/CHECKLIST.md does not exist. Run farmwork init first.")
	}
	if beadsID == nil && planPath == nil {
		return ChecklistUpdateResult{}, fmt.Errorf("Provide `beadsId` and/or `planPath` to link a checklist item.")
	}
	parsed := ParseChecklist(dir)
	matched := findChecklistItem(parsed, target)
	if matched == nil {
		return ChecklistUpdateResult{}, fmt.Errorf(`Checklist item not found: "%s"`, target)
	}
	mark := " "
	if matched.State == "complete" {
		mark = "x"
	} else if matched.State == "skip" {
		mark = "-"
	}
	nextTitle := FormatChecklistTitle(matched.Title, planPath, beadsID, planPath != nil, beadsID != nil)
	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return ChecklistUpdateResult{}, err
	}
	lines := strings.Split(string(raw), "\n")
	lines[matched.LineIndex] = fmt.Sprintf("- [%s] %s", mark, nextTitle)
	if err := os.WriteFile(filePath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return ChecklistUpdateResult{}, err
	}
	updated := ParseChecklist(dir)
	var item *ChecklistItem
	for i := range updated.Items {
		if updated.Items[i].ID == matched.ID {
			item = &updated.Items[i]
			break
		}
	}
	return ChecklistUpdateResult{Item: item, Summary: updated.Summary}, nil
}

func AddChecklistItem(cwd, group, title string, beadsID, planPath *string) (ChecklistData, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return ChecklistData{}, err
	}
	if strings.TrimSpace(group) == "" {
		group = BigPlansGroup
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return ChecklistData{}, fmt.Errorf("Checklist item title is required.")
	}

	formatted := FormatChecklistTitle(cleanTitle, planPath, beadsID, planPath != nil && *planPath != "", beadsID != nil && *beadsID != "")
	auditDir := filepath.Join(dir, "_AUDIT")
	if err := os.MkdirAll(auditDir, 0o755); err != nil {
		return ChecklistData{}, err
	}
	filePath := filepath.Join(auditDir, "CHECKLIST.md")
	if !PathExists(filePath) {
		content := fmt.Sprintf("# Project Checklist\n\n## %s\n- [ ] %s\n", group, formatted)
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			return ChecklistData{}, err
		}
		return ParseChecklist(dir), nil
	}

	existing := ParseChecklist(dir)
	needle := strings.ToLower(ParseChecklistMeta(cleanTitle).DisplayTitle)
	for _, it := range existing.Items {
		samePlan := planPath != nil && *planPath != "" && it.PlanPath != nil && strings.EqualFold(*it.PlanPath, *planPath)
		sameTitle := strings.ToLower(it.DisplayTitle) == needle
		if samePlan || sameTitle {
			if (beadsID != nil && *beadsID != "") || (planPath != nil && *planPath != "") {
				if _, err := LinkChecklistItem(dir, strconv.Itoa(it.ID), beadsID, planPath); err != nil {
					return ChecklistData{}, err
				}
			}
			return ParseChecklist(dir), nil
		}
	}

	if existing.Summary.ActiveTotal >= existing.Summary.MaxRecommended {
		return ChecklistData{}, fmt.Errorf(
			"Checklist is at its %d-item cap. Track granular tasks in Bleeds (`farmwork_bleeds` action='create'), or complete/skip/remove finished items first (cap: `limits.maxChecklistItems` in .farmwork.json).",
			existing.Summary.MaxRecommended,
		)
	}

	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return ChecklistData{}, err
	}
	content := string(raw)
	lines := strings.Split(content, "\n")
	headerTarget := "## " + strings.ToLower(group)
	headerIdx := -1
	for i, l := range lines {
		if strings.ToLower(strings.TrimSpace(l)) == headerTarget {
			headerIdx = i
			break
		}
	}

	if headerIdx != -1 {
		insertIdx := headerIdx + 1
		for insertIdx < len(lines) && !strings.HasPrefix(lines[insertIdx], "## ") {
			insertIdx++
		}
		for insertIdx > headerIdx+1 && strings.TrimSpace(lines[insertIdx-1]) == "" {
			insertIdx--
		}
		outLines := make([]string, 0, len(lines)+1)
		outLines = append(outLines, lines[:insertIdx]...)
		outLines = append(outLines, "- [ ] "+formatted)
		outLines = append(outLines, lines[insertIdx:]...)
		if err := os.WriteFile(filePath, []byte(strings.Join(outLines, "\n")), 0o644); err != nil {
			return ChecklistData{}, err
		}
	} else {
		suffix := "\n"
		if strings.HasSuffix(content, "\n") {
			suffix = ""
		}
		next := fmt.Sprintf("%s%s\n## %s\n- [ ] %s\n", content, suffix, group, formatted)
		if err := os.WriteFile(filePath, []byte(next), 0o644); err != nil {
			return ChecklistData{}, err
		}
	}

	return ParseChecklist(dir), nil
}

func CompleteChecklistForBeads(cwd, beadsID string) *ChecklistItem {
	needle := strings.ToLower(strings.TrimSpace(beadsID))
	if needle == "" {
		return nil
	}
	checklist := ParseChecklist(cwd)
	for _, it := range checklist.Items {
		if it.BeadsID != nil && strings.ToLower(*it.BeadsID) == needle {
			if it.State == "complete" {
				return nil
			}
			res, err := SetChecklistItem(cwd, strconv.Itoa(it.ID), "complete", nil, nil)
			if err != nil {
				return nil
			}
			return res.Item
		}
	}
	return nil
}
