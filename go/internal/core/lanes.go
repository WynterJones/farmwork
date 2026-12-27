package core

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	OrchestrationModeSingleThread  = "single_thread"
	OrchestrationModeParallelLanes = "parallel_lanes"
)

type LaneMeta struct {
	Lane  *string  `json:"lane"`
	Paths []string `json:"paths"`
}

type PlanLane struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
	Steps []string `json:"steps"`
}

type LaneInput struct {
	ID          string
	Title       string
	Name        string
	Lane        string
	Description string
	Paths       []string
}

type LaneGroup struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Lane  *string  `json:"lane"`
	Paths []string `json:"paths"`
}

type LaneRef struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Lane  *string `json:"lane"`
}

type SharedPathPair struct {
	PathA string `json:"pathA"`
	PathB string `json:"pathB"`
}

type LaneOverlap struct {
	A           LaneRef          `json:"a"`
	B           LaneRef          `json:"b"`
	SharedPaths []SharedPathPair `json:"sharedPaths"`
}

type UnscopedItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type LaneAnalysis struct {
	Mode               string         `json:"mode"`
	ParallelSafeCount  int            `json:"parallelSafeCount"`
	ParallelSafeGroups []LaneGroup    `json:"parallelSafeGroups"`
	Overlaps           []LaneOverlap  `json:"overlaps"`
	Unscoped           []UnscopedItem `json:"unscoped"`
	Recommendation     string         `json:"recommendation"`
}

var (
	dupSlashesRe  = regexp.MustCompile(`/+`)
	trimQuotesRe  = regexp.MustCompile("^[\"`']+|[\"`']+$")
	extHintRe     = regexp.MustCompile(`(\.[A-Za-z0-9]+)$`)
	laneMetaRe    = regexp.MustCompile(`(?im)^(?:[-*]\s*)?(?:\*\*)?Lane(?:\*\*)?:\s*(.+)$`)
	pathsMetaRe   = regexp.MustCompile(`(?im)^(?:[-*]\s*)?(?:\*\*)?Paths(?:\*\*)?:\s*(.+)$`)
	workLanesRe   = regexp.MustCompile(`(?is)## Work Lanes\s*\n(.*?)(?:\n## |\n---|$)`)
	laneHeadingRe = regexp.MustCompile(`(?m)^###\s+(?:Lane:\s*)?(.+)$`)
	pathsPrefixRe = regexp.MustCompile(`(?i)^(?:[-*]\s*)?(?:\*\*)?Paths(?:\*\*)?:`)
	lanePrefixRe  = regexp.MustCompile(`(?i)^(?:[-*]\s*)?(?:\*\*)?Lane(?:\*\*)?:`)
	stepLineRe    = regexp.MustCompile(`^(?:\d+\.\s+|[-*]\s+(?:\[[ xX-]\]\s+)?)(.+)$`)
	italicPlaceRe = regexp.MustCompile(`^_.*_$`)
)

func NormalizeLanePath(rawPath string) string {
	clean := strings.TrimSpace(rawPath)
	clean = trimQuotesRe.ReplaceAllString(clean, "")
	clean = strings.ReplaceAll(clean, "\\", "/")
	clean = dupSlashesRe.ReplaceAllString(clean, "/")
	if clean == "" {
		return ""
	}
	if clean == "." || clean == "./" || clean == "/" {
		return "."
	}
	for strings.HasPrefix(clean, "./") {
		clean = clean[2:]
	}
	if clean == "" || clean == "." {
		return "."
	}
	clean = strings.TrimRight(clean, "/")
	if clean == "" {
		return "."
	}
	return clean
}

func globToRegex(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(glob); i++ {
		ch := glob[i]
		if ch == '*' {
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		} else if strings.ContainsRune(`.+?^${}()|[\]`, rune(ch)) {
			b.WriteByte('\\')
			b.WriteByte(ch)
		} else {
			b.WriteByte(ch)
		}
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String())
}

func stripTrailingGlob(normPath string) string {
	base := normPath
	for strings.HasSuffix(base, "/**") || strings.HasSuffix(base, "/*") {
		if strings.HasSuffix(base, "/**") {
			base = base[:len(base)-3]
		} else {
			base = base[:len(base)-2]
		}
	}
	if base == "" {
		return "."
	}
	return base
}

func isRootPath(normPath string) bool {
	return normPath == "." || normPath == "*" || normPath == "**"
}

func literalMatchesGlob(lit, glob string) bool {
	if globToRegex(glob).MatchString(lit) {
		return true
	}
	if strings.HasPrefix(glob, lit+"/") {
		return true
	}
	if idx := strings.Index(glob, "**"); idx >= 0 {
		prefix := strings.TrimRight(glob[:idx], "/")
		if prefix == "" || lit == prefix || strings.HasPrefix(lit, prefix+"/") {
			return true
		}
	}
	base := stripTrailingGlob(glob)
	if !strings.Contains(base, "*") && (lit == base || strings.HasPrefix(lit, base+"/")) {
		return true
	}
	return false
}

func PathsOverlap(pathA, pathB string) bool {
	a := NormalizeLanePath(pathA)
	b := NormalizeLanePath(pathB)
	if a == "" || b == "" {
		return false
	}
	if isRootPath(a) || isRootPath(b) || a == b {
		return true
	}
	baseA := stripTrailingGlob(a)
	baseB := stripTrailingGlob(b)
	if isRootPath(baseA) || isRootPath(baseB) {
		return true
	}

	aWild := strings.Contains(baseA, "*")
	bWild := strings.Contains(baseB, "*")
	if !aWild && !bWild {
		return baseA == baseB || strings.HasPrefix(baseB, baseA+"/") || strings.HasPrefix(baseA, baseB+"/")
	}
	if !aWild && bWild {
		return literalMatchesGlob(baseA, baseB)
	}
	if aWild && !bWild {
		return literalMatchesGlob(baseB, baseA)
	}

	prefixA := strings.TrimRight(strings.SplitN(baseA, "*", 2)[0], "/")
	prefixB := strings.TrimRight(strings.SplitN(baseB, "*", 2)[0], "/")
	if strings.Contains(baseA, "**") || strings.Contains(baseB, "**") {
		if prefixA == "" || prefixB == "" {
			return true
		}
		return prefixA == prefixB || strings.HasPrefix(prefixA, prefixB+"/") || strings.HasPrefix(prefixB, prefixA+"/")
	}

	dirA := "."
	fileA := baseA
	if idx := strings.LastIndex(baseA, "/"); idx >= 0 {
		dirA = baseA[:idx]
		fileA = baseA[idx+1:]
	}
	dirB := "."
	fileB := baseB
	if idx := strings.LastIndex(baseB, "/"); idx >= 0 {
		dirB = baseB[:idx]
		fileB = baseB[idx+1:]
	}
	if !strings.Contains(dirA, "*") && !strings.Contains(dirB, "*") && dirA != dirB {
		return false
	}
	extA := extHintRe.FindStringSubmatch(fileA)
	extB := extHintRe.FindStringSubmatch(fileB)
	if len(extA) == 2 && len(extB) == 2 && extA[1] != extB[1] {
		return false
	}
	return true
}

func FormatLaneMetadata(lane string, paths []string) string {
	cleanLane := strings.TrimSpace(lane)
	cleanPaths := []string{}
	seen := map[string]bool{}
	for _, p := range paths {
		norm := NormalizeLanePath(p)
		if norm != "" && !seen[norm] {
			seen[norm] = true
			cleanPaths = append(cleanPaths, norm)
		}
	}
	lines := []string{}
	if cleanLane != "" {
		lines = append(lines, "Lane: "+cleanLane)
	}
	if len(cleanPaths) > 0 {
		lines = append(lines, "Paths: "+strings.Join(cleanPaths, ", "))
	}
	return strings.Join(lines, "\n")
}

func ExtractLaneMetadata(text string) LaneMeta {
	var lane *string
	if m := laneMetaRe.FindStringSubmatch(text); len(m) == 2 {
		v := strings.TrimSpace(strings.ReplaceAll(m[1], "**", ""))
		if v != "" {
			lane = &v
		}
	}
	paths := []string{}
	seen := map[string]bool{}
	if m := pathsMetaRe.FindStringSubmatch(text); len(m) == 2 {
		cleaned := strings.ReplaceAll(m[1], "**", "")
		for _, part := range strings.Split(cleaned, ",") {
			norm := NormalizeLanePath(part)
			if norm != "" && !seen[norm] {
				seen[norm] = true
				paths = append(paths, norm)
			}
		}
	}
	return LaneMeta{Lane: lane, Paths: paths}
}

func ParsePlanLanes(markdownContent string) []PlanLane {
	sec := workLanesRe.FindStringSubmatch(markdownContent)
	if len(sec) < 2 {
		return []PlanLane{}
	}
	block := sec[1]
	matches := laneHeadingRe.FindAllStringSubmatchIndex(block, -1)
	lanes := []PlanLane{}
	for i, m := range matches {
		name := strings.TrimSpace(block[m[2]:m[3]])
		start := m[1]
		end := len(block)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		body := strings.TrimSpace(block[start:end])
		meta := ExtractLaneMetadata(body)
		steps := []string{}
		for _, rawLine := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" || pathsPrefixRe.MatchString(trimmed) || lanePrefixRe.MatchString(trimmed) {
				continue
			}
			if sm := stepLineRe.FindStringSubmatch(trimmed); len(sm) == 2 {
				step := strings.TrimSpace(sm[1])
				if step != "" && !italicPlaceRe.MatchString(step) {
					steps = append(steps, step)
				}
			}
		}
		if name != "" {
			lanes = append(lanes, PlanLane{Name: name, Paths: meta.Paths, Steps: steps})
		}
	}
	return lanes
}

func AnalyzeLaneOverlaps(items []LaneInput) LaneAnalysis {
	type normItem struct {
		id    string
		title string
		lane  *string
		paths []string
	}
	normalized := make([]normItem, 0, len(items))
	for idx, item := range items {
		meta := ExtractLaneMetadata(item.Description)
		rawPaths := item.Paths
		if len(rawPaths) == 0 {
			rawPaths = meta.Paths
		}
		paths := []string{}
		seen := map[string]bool{}
		for _, p := range rawPaths {
			norm := NormalizeLanePath(p)
			if norm != "" && !seen[norm] {
				seen[norm] = true
				paths = append(paths, norm)
			}
		}
		var lane *string
		laneVal := strings.TrimSpace(item.Lane)
		if laneVal == "" && meta.Lane != nil {
			laneVal = strings.TrimSpace(*meta.Lane)
		}
		if laneVal == "" {
			laneVal = strings.TrimSpace(item.Name)
		}
		if laneVal != "" {
			lv := laneVal
			lane = &lv
		}

		id := strings.TrimSpace(item.ID)
		if id == "" && lane != nil {
			id = *lane
		}
		if id == "" {
			id = strings.TrimSpace(item.Title)
		}
		if id == "" {
			id = fmt.Sprintf("item-%d", idx+1)
		}

		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = strings.TrimSpace(item.Name)
		}
		if title == "" && lane != nil {
			title = *lane
		}
		if title == "" {
			title = id
		}

		normalized = append(normalized, normItem{id: id, title: title, lane: lane, paths: paths})
	}

	scoped := []normItem{}
	unscoped := []UnscopedItem{}
	for _, it := range normalized {
		if len(it.paths) > 0 {
			scoped = append(scoped, it)
		} else {
			unscoped = append(unscoped, UnscopedItem{ID: it.id, Title: it.title})
		}
	}

	overlaps := []LaneOverlap{}
	overlappingIDs := map[string]bool{}

	for i := 0; i < len(scoped); i++ {
		for j := i + 1; j < len(scoped); j++ {
			a := scoped[i]
			b := scoped[j]
			shared := []SharedPathPair{}
			for _, pa := range a.paths {
				for _, pb := range b.paths {
					if PathsOverlap(pa, pb) {
						shared = append(shared, SharedPathPair{PathA: pa, PathB: pb})
					}
				}
			}
			if len(shared) > 0 {
				overlappingIDs[a.id] = true
				overlappingIDs[b.id] = true
				overlaps = append(overlaps, LaneOverlap{
					A:           LaneRef{ID: a.id, Title: a.title, Lane: a.lane},
					B:           LaneRef{ID: b.id, Title: b.title, Lane: b.lane},
					SharedPaths: shared,
				})
			}
		}
	}

	parallelSafeGroups := []LaneGroup{}
	for _, it := range scoped {
		if !overlappingIDs[it.id] {
			parallelSafeGroups = append(parallelSafeGroups, LaneGroup{
				ID:    it.id,
				Title: it.title,
				Lane:  it.lane,
				Paths: it.paths,
			})
		}
	}

	canParallelize := len(parallelSafeGroups) >= 2 && len(overlaps) == 0
	mode := OrchestrationModeSingleThread
	if canParallelize {
		mode = OrchestrationModeParallelLanes
	}

	var recommendation string
	if len(overlaps) > 0 {
		limit := len(overlaps)
		if limit > 3 {
			limit = 3
		}
		labels := make([]string, 0, limit)
		for _, o := range overlaps[:limit] {
			labels = append(labels, o.A.ID+" <-> "+o.B.ID)
		}
		recommendation = fmt.Sprintf(
			"Path overlap detected (%s). Overlapping edits cut success ~30%% — run overlapping work sequentially in 1 thread, then verify integration + gates.",
			strings.Join(labels, ", "),
		)
	} else if canParallelize && len(unscoped) > 0 {
		recommendation = fmt.Sprintf(
			"%d disjoint scoped lanes are safe to run in parallel; keep the %d unscoped item(s) single-threaded or add Paths first, then run integration checks + a fresh verifier.",
			len(parallelSafeGroups), len(unscoped),
		)
	} else if canParallelize {
		recommendation = fmt.Sprintf(
			"%d strictly disjoint lanes detected — safe to run in parallel without shared-file edits, followed by an integration check + fresh read-only verifier.",
			len(parallelSafeGroups),
		)
	} else if len(normalized) <= 1 {
		recommendation = "Single task ready — keep execution in 1 thread (fastest and lowest overhead)."
	} else {
		recommendation = "Tasks lack disjoint path scopes — default to 1 thread unless split into non-overlapping lanes."
	}

	return LaneAnalysis{
		Mode:               mode,
		ParallelSafeCount:  len(parallelSafeGroups),
		ParallelSafeGroups: parallelSafeGroups,
		Overlaps:           overlaps,
		Unscoped:           unscoped,
		Recommendation:     recommendation,
	}
}
