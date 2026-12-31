package core

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	IdeaLifecycleFresh   = "fresh"
	IdeaLifecycleWilting = "wilting"
	IdeaLifecycleExpired = "expired"
)

func resolveIdeaLifecycle(ageDays int) string {
	if ageDays > 60 {
		return IdeaLifecycleExpired
	}
	if ageDays >= 45 {
		return IdeaLifecycleWilting
	}
	return IdeaLifecycleFresh
}

type GardenIdea struct {
	Title       string   `json:"title"`
	Planted     *string  `json:"planted"`
	AgeDays     int      `json:"ageDays"`
	Lifecycle   string   `json:"lifecycle"`
	Description string   `json:"description"`
	Bullets     []string `json:"bullets"`
}

type GraduatedIdea struct {
	Idea string `json:"idea"`
	Plan string `json:"plan"`
	Date string `json:"date"`
}

type ImplementedIdea struct {
	Idea      string `json:"idea"`
	Plan      string `json:"plan"`
	Completed string `json:"completed"`
}

type GardenData struct {
	Exists      bool              `json:"exists"`
	Ideas       []GardenIdea      `json:"ideas"`
	Graduated   []GraduatedIdea   `json:"graduated"`
	Implemented []ImplementedIdea `json:"implemented"`
}

type CompostItem struct {
	Title       string  `json:"title"`
	Composted   *string `json:"composted"`
	Reason      string  `json:"reason"`
	Description string  `json:"description"`
	Auto        bool    `json:"auto"`
}

type CompostData struct {
	Exists bool          `json:"exists"`
	Items  []CompostItem `json:"items"`
}

type PlantIdeaResult struct {
	Added  bool        `json:"added"`
	Reason string      `json:"reason,omitempty"`
	Idea   *GardenIdea `json:"idea"`
}

type CompostIdeaResult struct {
	Composted  bool        `json:"composted"`
	FromGarden bool        `json:"fromGarden"`
	Entry      CompostItem `json:"entry"`
}

type TendGardenResult struct {
	Active        int      `json:"active"`
	Wilting       []string `json:"wilting"`
	AutoComposted []string `json:"autoComposted"`
}

var (
	htmlCommentRe    = regexp.MustCompile(`(?s)<!--.*?-->`)
	h3HeadingRe      = regexp.MustCompile(`(?m)^###\s+(.+)$`)
	wiltingSuffixRe  = regexp.MustCompile(`(?i)\s*⚠️\s*WILTING\s*$`)
	plantedDateRe    = regexp.MustCompile(`\*\*Planted:\*\*\s*(\d{4}-\d{2}-\d{2})`)
	compostedDateRe  = regexp.MustCompile(`\*\*Composted:\*\*\s*(\d{4}-\d{2}-\d{2})`)
	compostReasonRe  = regexp.MustCompile(`\*\*Reason:\*\*\s*(.+)`)
	autoCompostedRe  = regexp.MustCompile(`(?i)auto-composted`)
	h1TitleRe        = regexp.MustCompile(`(?m)^#\s+(.+)$`)
	planStatusRe     = regexp.MustCompile(`(?i)\*\*Status:\*\*\s*(.+)`)
	planCreatedRe    = regexp.MustCompile(`(?i)\*\*Created:\*\*\s*(\d{4}-\d{2}-\d{2})`)
	planEpicRe       = regexp.MustCompile(`(?i)\*\*(?:Bleeds|Beads) Epic:\*\*\s*([^\s]+)`)
	planCompleteRe   = regexp.MustCompile(`(?i)^complete(d)?$`)
	planCompletedLbl = regexp.MustCompile(`(?i)\*\*Completed:\*\*`)
	stepPrefixStrip  = regexp.MustCompile(`^(?:\d+\.\s+|-\s+(?:\[[ xX-]\]\s+)?)`)
)

func extractMarkdownSection(content, heading string, stopAtRule bool) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	target := "## " + strings.ToLower(strings.TrimSpace(heading))
	start := -1
	for i, line := range lines {
		if strings.ToLower(strings.TrimSpace(line)) == target {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return ""
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "## ") {
			end = i
			break
		}
		if stopAtRule && trimmed == "---" {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

func ParseGarden(cwd string) GardenData {
	dir := ResolveProjectPath(cwd)
	filePath := filepath.Join(dir, "_AUDIT", "GARDEN.md")
	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return GardenData{
			Exists:      false,
			Ideas:       []GardenIdea{},
			Graduated:   []GraduatedIdea{},
			Implemented: []ImplementedIdea{},
		}
	}
	content := string(raw)
	ideasBlock := htmlCommentRe.ReplaceAllString(extractMarkdownSection(content, "Ideas", true), "")

	ideas := []GardenIdea{}
	matches := h3HeadingRe.FindAllStringSubmatchIndex(ideasBlock, -1)
	for i, m := range matches {
		rawTitle := strings.TrimSpace(ideasBlock[m[2]:m[3]])
		title := strings.TrimSpace(wiltingSuffixRe.ReplaceAllString(rawTitle, ""))
		start := m[1]
		end := len(ideasBlock)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		body := strings.TrimSpace(htmlCommentRe.ReplaceAllString(ideasBlock[start:end], ""))
		var planted *string
		ageDays := 0
		if pm := plantedDateRe.FindStringSubmatch(body); len(pm) == 2 {
			v := pm[1]
			planted = &v
			ageDays = DaysBetween(v)
		}
		lifecycle := resolveIdeaLifecycle(ageDays)
		bullets := []string{}
		descParts := []string{}
		for _, rawLine := range strings.Split(body, "\n") {
			l := strings.TrimSpace(rawLine)
			if l == "" || strings.HasPrefix(l, "**Planted:**") {
				continue
			}
			if strings.HasPrefix(l, "- ") {
				bullets = append(bullets, strings.TrimSpace(l[2:]))
			} else {
				descParts = append(descParts, l)
			}
		}
		ideas = append(ideas, GardenIdea{
			Title:       title,
			Planted:     planted,
			AgeDays:     ageDays,
			Lifecycle:   lifecycle,
			Description: strings.TrimSpace(strings.Join(descParts, " ")),
			Bullets:     bullets,
		})
	}

	parseTableRows := func(sectionName string) [][]string {
		sec := extractMarkdownSection(content, sectionName, true)
		rows := [][]string{}
		for _, rawLine := range strings.Split(sec, "\n") {
			l := strings.TrimSpace(rawLine)
			if !strings.HasPrefix(l, "|") || strings.Contains(l, "---") || strings.Contains(strings.ToLower(l), "| idea |") {
				continue
			}
			parts := strings.Split(l, "|")
			if len(parts) < 3 {
				continue
			}
			cols := make([]string, 0, len(parts)-2)
			for _, c := range parts[1 : len(parts)-1] {
				cols = append(cols, strings.TrimSpace(c))
			}
			if len(cols) >= 2 && cols[0] != "" {
				rows = append(rows, cols)
			}
		}
		return rows
	}

	graduated := []GraduatedIdea{}
	for _, r := range parseTableRows("Graduated to Plans") {
		date := ""
		if len(r) >= 3 {
			date = r[2]
		}
		graduated = append(graduated, GraduatedIdea{Idea: r[0], Plan: r[1], Date: date})
	}

	implemented := []ImplementedIdea{}
	for _, r := range parseTableRows("Implemented") {
		comp := ""
		if len(r) >= 3 {
			comp = r[2]
		}
		implemented = append(implemented, ImplementedIdea{Idea: r[0], Plan: r[1], Completed: comp})
	}

	return GardenData{Exists: true, Ideas: ideas, Graduated: graduated, Implemented: implemented}
}

func ParseCompost(cwd string) CompostData {
	dir := ResolveProjectPath(cwd)
	filePath := filepath.Join(dir, "_AUDIT", "COMPOST.md")
	raw, err := ReadFileContained(dir, filePath)
	if err != nil {
		return CompostData{Exists: false, Items: []CompostItem{}}
	}
	content := string(raw)
	block := htmlCommentRe.ReplaceAllString(extractMarkdownSection(content, "Composted Ideas", false), "")
	items := []CompostItem{}
	matches := h3HeadingRe.FindAllStringSubmatchIndex(block, -1)
	for i, m := range matches {
		title := strings.TrimSpace(block[m[2]:m[3]])
		start := m[1]
		end := len(block)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		body := strings.TrimSpace(htmlCommentRe.ReplaceAllString(block[start:end], ""))
		var composted *string
		if dm := compostedDateRe.FindStringSubmatch(body); len(dm) == 2 {
			v := dm[1]
			composted = &v
		}
		reason := ""
		if rm := compostReasonRe.FindStringSubmatch(body); len(rm) == 2 {
			reason = strings.TrimSpace(rm[1])
		}
		descParts := []string{}
		for _, rawLine := range strings.Split(body, "\n") {
			l := strings.TrimSpace(rawLine)
			if l == "" || strings.HasPrefix(l, "**Composted:**") || strings.HasPrefix(l, "**Reason:**") {
				continue
			}
			descParts = append(descParts, l)
		}
		items = append(items, CompostItem{
			Title:       title,
			Composted:   composted,
			Reason:      reason,
			Description: strings.TrimSpace(strings.Join(descParts, " ")),
			Auto:        autoCompostedRe.MatchString(reason),
		})
	}
	return CompostData{Exists: true, Items: items}
}

func writeGarden(cwd string, g GardenData) error {
	dir := ResolveProjectPath(cwd)
	today := TodayISO()
	activeCount := 0
	wiltingCount := 0
	for _, idea := range g.Ideas {
		if idea.Lifecycle == IdeaLifecycleWilting {
			wiltingCount++
		} else {
			activeCount++
		}
	}

	var ideasMd string
	if len(g.Ideas) == 0 {
		ideasMd = `_No ideas planted yet. Use ` + "`farmwork_garden`" + ` (` + "`action: \"plant\"`" + `) or add an idea below._`
	} else {
		blocks := make([]string, 0, len(g.Ideas))
		for _, idea := range g.Ideas {
			heading := "### " + idea.Title
			if idea.Lifecycle == IdeaLifecycleWilting {
				heading += " ⚠️ WILTING"
			}
			planted := today
			if idea.Planted != nil && *idea.Planted != "" {
				planted = *idea.Planted
			}
			parts := []string{heading, "**Planted:** " + planted}
			if idea.Description != "" {
				parts = append(parts, idea.Description)
			}
			for _, b := range idea.Bullets {
				parts = append(parts, "- "+b)
			}
			blocks = append(blocks, strings.Join(parts, "\n"))
		}
		ideasMd = strings.Join(blocks, "\n\n")
	}

	var gradRows strings.Builder
	for _, row := range g.Graduated {
		d := row.Date
		if d == "" {
			d = today
		}
		fmt.Fprintf(&gradRows, "| %s | %s | %s |\n", row.Idea, row.Plan, d)
	}
	var implRows strings.Builder
	for _, row := range g.Implemented {
		d := row.Completed
		if d == "" {
			d = today
		}
		fmt.Fprintf(&implRows, "| %s | %s | %s |\n", row.Idea, row.Plan, d)
	}

	content := fmt.Sprintf(`# Idea Garden

> Nursery for pre-plan ideas. Ideas age naturally: **Fresh** (0–44d), **Wilting** (45–60d), and **Auto-Composted** (>60d during `+"`farmwork_audit`"+`).

**Last Updated:** %s
**Active Ideas:** %d
**Wilting Ideas:** %d

---

## Ideas

%s

---

## Graduated to Plans

| Idea | Plan | Date |
|------|------|------|
%s
---

## Implemented

| Idea | Plan | Completed |
|------|------|-----------|
%s`, today, activeCount, wiltingCount, ideasMd, gradRows.String(), implRows.String())

	if err := os.MkdirAll(filepath.Join(dir, "_AUDIT"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "_AUDIT", "GARDEN.md"), []byte(content), 0o644)
}

func writeCompost(cwd string, items []CompostItem) error {
	dir := ResolveProjectPath(cwd)
	today := TodayISO()
	autoCount := 0
	for _, it := range items {
		if it.Auto {
			autoCount++
		}
	}
	var body string
	if len(items) == 0 {
		body = "_No composted ideas yet._"
	} else {
		blocks := make([]string, 0, len(items))
		for _, it := range items {
			d := today
			if it.Composted != nil && *it.Composted != "" {
				d = *it.Composted
			}
			r := it.Reason
			if r == "" {
				r = "Retired"
			}
			parts := []string{"### " + it.Title, "**Composted:** " + d, "**Reason:** " + r}
			if it.Description != "" {
				parts = append(parts, it.Description)
			}
			blocks = append(blocks, strings.Join(parts, "\n"))
		}
		body = strings.Join(blocks, "\n\n")
	}

	content := fmt.Sprintf(`# Idea Compost

> Archive of retired ideas and why we passed on them — prevents re-proposing the same dead ends.

**Last Updated:** %s
**Composted Ideas:** %d
**Auto-Composted:** %d

---

## Composted Ideas

%s
`, today, len(items), autoCount, body)

	if err := os.MkdirAll(filepath.Join(dir, "_AUDIT"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "_AUDIT", "COMPOST.md"), []byte(content), 0o644)
}

func PlantIdea(cwd, title, description string, bullets []string) (PlantIdeaResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return PlantIdeaResult{}, err
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return PlantIdeaResult{}, fmt.Errorf("Idea title is required.")
	}
	garden := ParseGarden(dir)
	for i := range garden.Ideas {
		if strings.EqualFold(garden.Ideas[i].Title, cleanTitle) {
			return PlantIdeaResult{Added: false, Reason: "Idea already exists in GARDEN.md", Idea: &garden.Ideas[i]}, nil
		}
	}
	cleanBullets := []string{}
	for _, b := range bullets {
		if s := strings.TrimSpace(b); s != "" {
			cleanBullets = append(cleanBullets, s)
		}
	}
	today := TodayISO()
	newIdea := GardenIdea{
		Title:       cleanTitle,
		Planted:     &today,
		AgeDays:     0,
		Lifecycle:   IdeaLifecycleFresh,
		Description: strings.TrimSpace(description),
		Bullets:     cleanBullets,
	}
	garden.Ideas = append(garden.Ideas, newIdea)
	if err := writeGarden(dir, garden); err != nil {
		return PlantIdeaResult{}, err
	}
	return PlantIdeaResult{Added: true, Idea: &newIdea}, nil
}

func CompostIdea(cwd, title, reason, description string) (CompostIdeaResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return CompostIdeaResult{}, err
	}
	needle := strings.ToLower(strings.TrimSpace(title))
	if needle == "" {
		return CompostIdeaResult{}, fmt.Errorf("Idea title is required.")
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Retired"
	}
	garden := ParseGarden(dir)
	compost := ParseCompost(dir)

	idx := -1
	for i, idea := range garden.Ideas {
		low := strings.ToLower(idea.Title)
		if low == needle || strings.Contains(low, needle) {
			idx = i
			break
		}
	}
	var removed *GardenIdea
	if idx != -1 {
		r := garden.Ideas[idx]
		removed = &r
		garden.Ideas = append(garden.Ideas[:idx], garden.Ideas[idx+1:]...)
		if err := writeGarden(dir, garden); err != nil {
			return CompostIdeaResult{}, err
		}
	}

	entryTitle := strings.TrimSpace(title)
	entryDesc := strings.TrimSpace(description)
	if removed != nil {
		entryTitle = removed.Title
		if removed.Description != "" {
			entryDesc = removed.Description
		}
	}
	today := TodayISO()
	entry := CompostItem{
		Title:       entryTitle,
		Composted:   &today,
		Reason:      strings.TrimSpace(reason),
		Description: entryDesc,
		Auto:        autoCompostedRe.MatchString(reason),
	}
	compost.Items = append([]CompostItem{entry}, compost.Items...)
	if err := writeCompost(dir, compost.Items); err != nil {
		return CompostIdeaResult{}, err
	}
	return CompostIdeaResult{Composted: true, FromGarden: removed != nil, Entry: entry}, nil
}

func TendGarden(cwd string) (TendGardenResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return TendGardenResult{}, err
	}
	garden := ParseGarden(dir)
	if !garden.Exists {
		return TendGardenResult{Active: 0, Wilting: []string{}, AutoComposted: []string{}}, nil
	}
	compost := ParseCompost(dir)
	kept := []GardenIdea{}
	wilting := []string{}
	autoComposted := []string{}
	today := TodayISO()

	for _, idea := range garden.Ideas {
		next := resolveIdeaLifecycle(idea.AgeDays)
		if next == IdeaLifecycleExpired {
			compost.Items = append([]CompostItem{{
				Title:       idea.Title,
				Composted:   &today,
				Reason:      "Auto-composted: aged 60+ days without action",
				Description: idea.Description,
				Auto:        true,
			}}, compost.Items...)
			autoComposted = append(autoComposted, idea.Title)
		} else {
			if next == IdeaLifecycleWilting {
				wilting = append(wilting, idea.Title)
			}
			idea.Lifecycle = next
			kept = append(kept, idea)
		}
	}

	garden.Ideas = kept
	if err := writeGarden(dir, garden); err != nil {
		return TendGardenResult{}, err
	}
	if len(autoComposted) > 0 {
		if err := writeCompost(dir, compost.Items); err != nil {
			return TendGardenResult{}, err
		}
	}
	return TendGardenResult{Active: len(kept), Wilting: wilting, AutoComposted: autoComposted}, nil
}
