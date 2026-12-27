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

type PillarAuditStatus struct {
	Key         string   `json:"key"`
	File        string   `json:"file"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Exists      bool     `json:"exists"`
	Score       *float64 `json:"score"`
	Status      *string  `json:"status"`
	LastUpdated *string  `json:"lastUpdated"`
}

type PillarFinding struct {
	Severity string `json:"severity,omitempty"`
	Title    string `json:"title,omitempty"`
	Location string `json:"location,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

type SavePillarAuditOptions struct {
	Pillar          string
	Score           float64
	Status          string
	Summary         string
	Findings        []PillarFinding
	Recommendations []string
}

type SavePillarAuditResult struct {
	Saved         bool    `json:"saved"`
	Pillar        string  `json:"pillar"`
	Path          string  `json:"path"`
	Score         float64 `json:"score"`
	Status        string  `json:"status"`
	FindingsCount int     `json:"findingsCount"`
}

var (
	pillarScoreRe   = regexp.MustCompile(`(?i)\*\*Score:\*\*\s*([\d.]+)\s*/\s*10`)
	pillarStatusRe  = regexp.MustCompile(`(?i)\*\*Status:\*\*\s*(.+)`)
	pillarUpdatedRe = regexp.MustCompile(`(?i)\*\*Last Updated:\*\*\s*(\d{4}-\d{2}-\d{2})`)
	timeoutStrRe    = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(ms|s|m)?$`)
	heavyStackRe    = regexp.MustCompile(`(?i)\b(swift|xcode|macos|ios|rust)\b`)
	heavyCmdRe      = regexp.MustCompile(`(?i)\b(xcodebuild|swift\s+(build|test)|cargo\s+(build|test))\b`)
)

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func extractAuditHistoryRows(content string) []string {
	sec := extractMarkdownSection(content, "Audit History", false)
	rows := []string{}
	for _, raw := range strings.Split(sec, "\n") {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "|") && !strings.Contains(l, "---") && !strings.Contains(strings.ToLower(l), "| date |") {
			rows = append(rows, l)
		}
	}
	return rows
}

func ParsePillarAudits(cwd string) []PillarAuditStatus {
	dir := ResolveProjectPath(cwd)
	out := make([]PillarAuditStatus, 0, len(PillarAuditOrder))
	for _, key := range PillarAuditOrder {
		meta := PillarAudits[key]
		rel := "_AUDIT/" + meta.File
		full := filepath.Join(dir, rel)
		raw, err := ReadFileContained(dir, full)
		if err != nil {
			out = append(out, PillarAuditStatus{
				Key: meta.Key, File: meta.File, Path: rel,
				Title: meta.Title, Description: meta.Description, Exists: false,
			})
			continue
		}
		content := string(raw)
		var score *float64
		if m := pillarScoreRe.FindStringSubmatch(content); len(m) == 2 {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil {
				score = &f
			}
		}
		status := "Audited"
		if m := pillarStatusRe.FindStringSubmatch(content); len(m) == 2 {
			status = strings.TrimSpace(m[1])
		}
		var updated *string
		if m := pillarUpdatedRe.FindStringSubmatch(content); len(m) == 2 {
			v := m[1]
			updated = &v
		}
		out = append(out, PillarAuditStatus{
			Key: meta.Key, File: meta.File, Path: rel,
			Title: meta.Title, Description: meta.Description,
			Exists: true, Score: score, Status: &status, LastUpdated: updated,
		})
	}
	return out
}

func SavePillarAudit(cwd string, opts SavePillarAuditOptions) (SavePillarAuditResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return SavePillarAuditResult{}, err
	}
	key := strings.ToLower(strings.TrimSpace(opts.Pillar))
	meta, ok := PillarAudits[key]
	if !ok {
		return SavePillarAuditResult{}, fmt.Errorf(`Unknown pillar "%s". Use: %s.`, opts.Pillar, strings.Join(PillarAuditOrder, ", "))
	}
	if math.IsNaN(opts.Score) || opts.Score < 0 || opts.Score > 10 {
		return SavePillarAuditResult{}, fmt.Errorf("Score must be a number between 0 and 10.")
	}
	rounded := round1(opts.Score)
	status := strings.TrimSpace(opts.Status)
	if status == "" {
		status = "Audited"
	}
	today := TodayISO()
	relPath := "_AUDIT/" + meta.File
	fullPath := filepath.Join(dir, relPath)

	var existingRows []string
	if raw, err := os.ReadFile(fullPath); err == nil {
		existingRows = extractAuditHistoryRows(string(raw))
	}

	findingsMd := "_No open issues recorded._"
	if len(opts.Findings) > 0 {
		fl := make([]string, 0, len(opts.Findings))
		for _, f := range opts.Findings {
			sev := strings.ToUpper(strings.TrimSpace(f.Severity))
			if sev == "" {
				sev = "MEDIUM"
			}
			loc := ""
			if f.Location != "" {
				loc = " (`" + f.Location + "`)"
			}
			fix := ""
			if f.Fix != "" {
				fix = " — **Fix:** " + f.Fix
			}
			title := f.Title
			if title == "" {
				title = f.Detail
			}
			if title == "" {
				title = "Finding"
			}
			detailSuffix := ""
			if f.Detail != "" && f.Title != "" {
				detailSuffix = ": " + f.Detail
			}
			fl = append(fl, fmt.Sprintf("- **[%s]** %s%s%s%s", sev, title, loc, detailSuffix, fix))
		}
		findingsMd = strings.Join(fl, "\n")
	}

	recsMd := "- _Keep gates green and re-audit after major architecture changes._"
	if len(opts.Recommendations) > 0 {
		rl := make([]string, 0, len(opts.Recommendations))
		for _, r := range opts.Recommendations {
			rl = append(rl, "- "+r)
		}
		recsMd = strings.Join(rl, "\n")
	}

	newRow := fmt.Sprintf("| %s | Score %g/10 · %s · %s |", today, rounded, Plural(len(opts.Findings), "finding"), status)
	rows := existingRows
	if len(rows) == 0 || rows[0] != newRow {
		rows = append([]string{newRow}, rows...)
	}
	if len(rows) > 15 {
		rows = rows[:15]
	}

	summary := strings.TrimSpace(opts.Summary)
	if summary == "" {
		summary = "_Audit completed via Farmwork v3._"
	}
	project := DetectProject(dir, false)
	content := fmt.Sprintf(`# %s — %s

> %s

**Last Updated:** %s
**Score:** %g/10
**Status:** %s

---

## Executive Summary

%s

---

## Findings

%s

---

## Recommendations

%s

---

## Audit History

| Date | Summary |
|------|---------|
%s
`, meta.Title, project.ProjectName, meta.Description, today, rounded, status, summary, findingsMd, recsMd, strings.Join(rows, "\n"))

	if err := os.MkdirAll(filepath.Join(dir, "_AUDIT"), 0o755); err != nil {
		return SavePillarAuditResult{}, err
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return SavePillarAuditResult{}, err
	}
	return SavePillarAuditResult{
		Saved: true, Pillar: meta.Key, Path: relPath, Score: rounded, Status: status, FindingsCount: len(opts.Findings),
	}, nil
}
