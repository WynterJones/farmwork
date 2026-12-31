package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

/* ============================================================================
   Bleeds Issue & Dependency Graph Integration (bleeds-first + bd fallback)
   ============================================================================ */

type BeadsSummary struct {
	Total      int `json:"total"`
	Open       int `json:"open"`
	InProgress int `json:"inProgress"`
	Blocked    int `json:"blocked"`
	Ready      int `json:"ready"`
	Closed     int `json:"closed"`
}

type BeadsIssue struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	Status          string `json:"status,omitempty"`
	Priority        int    `json:"priority"`
	IssueType       string `json:"issue_type,omitempty"`
	Assignee        string `json:"assignee,omitempty"`
	CreatedAt       string `json:"created_at,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
	ClosedAt        string `json:"closed_at,omitempty"`
	CloseReason     string `json:"close_reason,omitempty"`
	ParentID        string `json:"parent_id,omitempty"`
	DependencyCount int    `json:"dependency_count,omitempty"`
	DependentCount  int    `json:"dependent_count,omitempty"`
}

type BeadsState struct {
	Backend     string       `json:"backend,omitempty"`
	Installed   bool         `json:"installed"`
	Initialized bool         `json:"initialized"`
	Summary     BeadsSummary `json:"summary"`
	Ready       []BeadsIssue `json:"ready"`
	Issues      []BeadsIssue `json:"issues"`
}

type BeadsReadyResult struct {
	Backend     string        `json:"backend,omitempty"`
	Installed   bool          `json:"installed"`
	Initialized bool          `json:"initialized"`
	Summary     BeadsSummary  `json:"summary"`
	Ready       []BeadsIssue  `json:"ready"`
	Lanes       *LaneAnalysis `json:"lanes"`
}

type InitBeadsResult struct {
	Initialized bool   `json:"initialized"`
	Created     bool   `json:"created"`
	Backend     string `json:"backend,omitempty"`
	Prefix      string `json:"prefix,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type BeadsActionOptions struct {
	Action      string
	ID          string
	Title       string
	Type        string
	Priority    *int
	Description string
	Parent      string
	Status      string
	Assignee    string
	Reason      string
	BlockerID   string
	Prefix      string
	Limit       int
	Lane        string
	Paths       []string
}

type rawStatusPayload struct {
	Summary struct {
		TotalIssues      int `json:"total_issues"`
		OpenIssues       int `json:"open_issues"`
		InProgressIssues int `json:"in_progress_issues"`
		ClosedIssues     int `json:"closed_issues"`
		BlockedIssues    int `json:"blocked_issues"`
		ReadyIssues      int `json:"ready_issues"`
	} `json:"summary"`
}

type bbeadsReadyPayload struct {
	Summary struct {
		TotalIssues      int `json:"total_issues"`
		OpenIssues       int `json:"open_issues"`
		InProgressIssues int `json:"in_progress_issues"`
		ClosedIssues     int `json:"closed_issues"`
		BlockedIssues    int `json:"blocked_issues"`
		ReadyIssues      int `json:"ready_issues"`
	} `json:"summary"`
	Ready []BeadsIssue `json:"ready"`
	Lanes struct {
		Mode               string `json:"mode"`
		ParallelSafeCount  int    `json:"parallel_safe_count"`
		ParallelSafeGroups []struct {
			ID    string   `json:"id"`
			Title string   `json:"title"`
			Lane  string   `json:"lane"`
			Paths []string `json:"paths"`
		} `json:"parallel_safe_groups"`
		Overlaps []struct {
			AID   string `json:"a_id"`
			BID   string `json:"b_id"`
			PathA string `json:"path_a"`
			PathB string `json:"path_b"`
		} `json:"overlaps"`
		UnscopedIDs    []string `json:"unscoped_ids"`
		Recommendation string   `json:"recommendation"`
	} `json:"lanes"`
}

func extractJSONSlice(text string) []byte {
	s := strings.TrimSpace(text)
	if s == "" {
		return nil
	}
	if json.Valid([]byte(s)) {
		return []byte(s)
	}
	iObj := strings.IndexByte(s, '{')
	iArr := strings.IndexByte(s, '[')
	idx := -1
	if iObj >= 0 && (iArr < 0 || iObj < iArr) {
		idx = iObj
	} else if iArr >= 0 {
		idx = iArr
	}
	if idx >= 0 {
		sub := []byte(s[idx:])
		if json.Valid(sub) {
			return sub
		}
	}
	return nil
}

func runToolCmd(dir, bin string, args []string, timeoutMs int) (bool, string, string) {
	if timeoutMs <= 0 {
		timeoutMs = 4000
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return err == nil, stdout.String(), stderr.String()
}

func useBbeadsForRepo(dir string) (string, string, bool) {
	bin, ok := ResolveBbeadsBinary()
	if !ok {
		return "", "", false
	}
	dbPath := filepath.Join(dir, ".bleeds", "bleeds.db")
	if IsFile(dbPath) {
		return bin, dbPath, true
	}
	return "", "", false
}

func mapBbeadsLanes(p *bbeadsReadyPayload) *LaneAnalysis {
	nonEpics := 0
	byID := map[string]BeadsIssue{}
	for _, iss := range p.Ready {
		byID[iss.ID] = iss
		if iss.IssueType != "epic" {
			nonEpics++
		}
	}
	if nonEpics == 0 {
		return nil
	}

	safeGroups := make([]LaneGroup, 0, len(p.Lanes.ParallelSafeGroups))
	for _, g := range p.Lanes.ParallelSafeGroups {
		var lp *string
		if g.Lane != "" {
			v := g.Lane
			lp = &v
		}
		paths := g.Paths
		if paths == nil {
			paths = []string{}
		}
		safeGroups = append(safeGroups, LaneGroup{ID: g.ID, Title: g.Title, Lane: lp, Paths: paths})
	}

	// Group overlap pairs by (a_id, b_id) to match Farmwork's LaneOverlap shape
	type pairKey struct{ a, b string }
	pairIdx := map[pairKey]int{}
	overlaps := []LaneOverlap{}
	for _, o := range p.Lanes.Overlaps {
		k := pairKey{o.AID, o.BID}
		if idx, ok := pairIdx[k]; ok {
			overlaps[idx].SharedPaths = append(overlaps[idx].SharedPaths, SharedPathPair{PathA: o.PathA, PathB: o.PathB})
		} else {
			ia := byID[o.AID]
			ib := byID[o.BID]
			ma := ExtractLaneMetadata(ia.Description)
			mb := ExtractLaneMetadata(ib.Description)
			pairIdx[k] = len(overlaps)
			overlaps = append(overlaps, LaneOverlap{
				A:           LaneRef{ID: o.AID, Title: ia.Title, Lane: ma.Lane},
				B:           LaneRef{ID: o.BID, Title: ib.Title, Lane: mb.Lane},
				SharedPaths: []SharedPathPair{{PathA: o.PathA, PathB: o.PathB}},
			})
		}
	}

	unscoped := make([]UnscopedItem, 0, len(p.Lanes.UnscopedIDs))
	for _, uid := range p.Lanes.UnscopedIDs {
		title := uid
		if iss, ok := byID[uid]; ok && iss.Title != "" {
			title = iss.Title
		}
		unscoped = append(unscoped, UnscopedItem{ID: uid, Title: title})
	}

	return &LaneAnalysis{
		Mode:               p.Lanes.Mode,
		ParallelSafeCount:  p.Lanes.ParallelSafeCount,
		ParallelSafeGroups: safeGroups,
		Overlaps:           overlaps,
		Unscoped:           unscoped,
		Recommendation:     p.Lanes.Recommendation,
	}
}

func readBeadsJSONLFallback(beadsDir string) *BeadsState {
	candidates := []string{
		filepath.Join(beadsDir, "bleeds-backup", "issues.jsonl"),
		filepath.Join(beadsDir, "issues.jsonl"),
		filepath.Join(beadsDir, "backup", "issues.jsonl"),
	}
	var raw []byte
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil {
			raw = b
			break
		}
	}
	if len(raw) == 0 {
		return nil
	}
	issues := []BeadsIssue{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var iss BeadsIssue
		if json.Unmarshal([]byte(line), &iss) == nil && iss.ID != "" {
			issues = append(issues, iss)
		}
	}
	open, inProg, blocked, closed := 0, 0, 0, 0
	ready := []BeadsIssue{}
	for _, it := range issues {
		switch it.Status {
		case "open":
			open++
			ready = append(ready, it)
		case "in_progress":
			inProg++
			ready = append(ready, it)
		case "blocked":
			blocked++
		case "closed":
			closed++
		}
	}
	readySlice := ready
	if len(readySlice) > 25 {
		readySlice = readySlice[:25]
	}
	issuesSlice := issues
	if len(issuesSlice) > 50 {
		issuesSlice = issuesSlice[:50]
	}
	return &BeadsState{
		Backend:     "jsonl",
		Initialized: true,
		Summary: BeadsSummary{
			Total:      len(issues),
			Open:       open,
			InProgress: inProg,
			Blocked:    blocked,
			Ready:      len(ready),
			Closed:     closed,
		},
		Ready:  readySlice,
		Issues: issuesSlice,
	}
}

// hasBleedsStore reports whether a repo has task data. The folder alone is not enough:
// a fresh clone has only .bleeds/.gitignore.
func hasBleedsStore(dir string) bool {
	for _, f := range []string{"bleeds.db", "issues.jsonl", filepath.Join("backup", "issues.jsonl")} {
		if PathExists(filepath.Join(dir, ".bleeds", f)) {
			return true
		}
	}
	return false
}

func GetBeadsState(cwd string, includeIssues bool) BeadsState {
	dir := ResolveProjectPath(cwd)
	beadsDir := filepath.Join(dir, ".bleeds")
	installed := IsBeadsAvailable()
	initialized := hasBleedsStore(dir)

	empty := BeadsState{
		Installed:   installed,
		Initialized: initialized,
		Ready:       []BeadsIssue{},
		Issues:      []BeadsIssue{},
	}
	if !initialized {
		return empty
	}

	// 1. Prefer bleeds whenever .bleeds/bleeds.db exists
	if bin, dbPath, ok := useBbeadsForRepo(dir); ok {
		if !includeIssues {
			okRun, out, _ := runToolCmd(dir, bin, []string{"--db", dbPath, "status", "--json"}, 3000)
			if okRun {
				var st rawStatusPayload
				if raw := extractJSONSlice(out); raw != nil && json.Unmarshal(raw, &st) == nil {
					return BeadsState{
						Backend:     "bleeds",
						Installed:   true,
						Initialized: true,
						Summary: BeadsSummary{
							Total:      st.Summary.TotalIssues,
							Open:       st.Summary.OpenIssues,
							InProgress: st.Summary.InProgressIssues,
							Blocked:    st.Summary.BlockedIssues,
							Ready:      st.Summary.ReadyIssues,
							Closed:     st.Summary.ClosedIssues,
						},
						Ready:  []BeadsIssue{},
						Issues: []BeadsIssue{},
					}
				}
			}
		} else {
			okRun, out, _ := runToolCmd(dir, bin, []string{"--db", dbPath, "ready", "--lanes", "--limit", "25", "--json"}, 3000)
			if okRun {
				var rp bbeadsReadyPayload
				if raw := extractJSONSlice(out); raw != nil && json.Unmarshal(raw, &rp) == nil {
					ready := rp.Ready
					if ready == nil {
						ready = []BeadsIssue{}
					}
					issues := []BeadsIssue{}
					if okList, lout, _ := runToolCmd(dir, bin, []string{"--db", dbPath, "list", "--status", "all", "--limit", "50", "--json"}, 3000); okList {
						if lraw := extractJSONSlice(lout); lraw != nil {
							_ = json.Unmarshal(lraw, &issues)
						}
					}
					return BeadsState{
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
						Ready:  ready,
						Issues: issues,
					}
				}
			}
		}
	}

	// 2. Fallback to bd for Dolt-backed repos
	if IsBdAvailable() {
		okRun, out, _ := runToolCmd(dir, "bd", []string{"status", "--json"}, 3500)
		if okRun {
			var st rawStatusPayload
			if raw := extractJSONSlice(out); raw != nil && json.Unmarshal(raw, &st) == nil {
				ready := []BeadsIssue{}
				issues := []BeadsIssue{}
				if includeIssues {
					if okR, rout, _ := runToolCmd(dir, "bd", []string{"ready", "--limit", "25", "--json"}, 3500); okR {
						if rraw := extractJSONSlice(rout); rraw != nil {
							_ = json.Unmarshal(rraw, &ready)
						}
					}
					if okL, lout, _ := runToolCmd(dir, "bd", []string{"list", "--limit", "50", "--json"}, 3500); okL {
						if lraw := extractJSONSlice(lout); lraw != nil {
							_ = json.Unmarshal(lraw, &issues)
						}
					}
				}
				return BeadsState{
					Backend:     "bd",
					Installed:   true,
					Initialized: true,
					Summary: BeadsSummary{
						Total:      st.Summary.TotalIssues,
						Open:       st.Summary.OpenIssues,
						InProgress: st.Summary.InProgressIssues,
						Blocked:    st.Summary.BlockedIssues,
						Ready:      st.Summary.ReadyIssues,
						Closed:     st.Summary.ClosedIssues,
					},
					Ready:  ready,
					Issues: issues,
				}
			}
		}
	}

	// 3. Fallback to JSONL snapshot
	if fb := readBeadsJSONLFallback(beadsDir); fb != nil {
		fb.Installed = installed
		if !includeIssues {
			fb.Ready = []BeadsIssue{}
			fb.Issues = []BeadsIssue{}
		}
		return *fb
	}

	return empty
}

func makeBeadsPrefix(projectName string) string {
	clean := cleanPrefixRe.ReplaceAllString(strings.ToLower(projectName), "")
	if len(clean) > 6 {
		clean = clean[:6]
	}
	if clean == "" || clean == "test" {
		return "fw"
	}
	return clean
}

func InitBeads(cwd, prefix string) (InitBeadsResult, error) {
	dir := ResolveProjectPath(cwd)
	if _, err := AssertWritableV3(dir); err != nil {
		return InitBeadsResult{}, err
	}
	// A fresh clone has .bleeds/.gitignore but no database yet, so check for the database itself.
	if PathExists(filepath.Join(dir, ".bleeds", "bleeds.db")) {
		return InitBeadsResult{Initialized: true, Created: false, Reason: "Bleeds already initialized in .bleeds/"}, nil
	}
	if !IsBeadsAvailable() {
		return InitBeadsResult{
			Initialized: false,
			Created:     false,
			Reason:      "Bleeds is not installed. Install it with `npm install -g bleeds`",
		}, nil
	}
	project := DetectProject(dir, false)
	rawPref := prefix
	if strings.TrimSpace(rawPref) == "" {
		rawPref = makeBeadsPrefix(project.ProjectName)
	}
	safePref := safePrefixRe.ReplaceAllString(strings.ToLower(rawPref), "")
	if safePref == "" {
		safePref = "fw"
	}

	// Bleeds whenever it is installed; FARMWORK_BEADS_BACKEND=bd forces the old CLI.
	if bin, ok := ResolveBbeadsBinary(); ok && !strings.EqualFold(os.Getenv("FARMWORK_BEADS_BACKEND"), "bd") {
		dbPath := filepath.Join(dir, ".bleeds", "bleeds.db")
		okRun, out, errOut := runToolCmd(dir, bin, []string{"--db", dbPath, "init", "--prefix", safePref, "--json"}, 5000)
		if !okRun {
			return InitBeadsResult{}, fmt.Errorf("bleeds init failed: %s", strings.TrimSpace(errOut+"\n"+out))
		}
		return InitBeadsResult{Initialized: true, Created: true, Backend: "bleeds", Prefix: safePref}, nil
	}

	okRun, out, errOut := runToolCmd(dir, "bd", []string{"init", "--prefix", safePref, "--quiet"}, 15000)
	if !okRun && strings.Contains(strings.ToLower(errOut), "unknown flag") {
		okRun, out, errOut = runToolCmd(dir, "bd", []string{"init", "--prefix", safePref}, 15000)
	}
	if !okRun {
		return InitBeadsResult{}, fmt.Errorf("bd init failed: %s", strings.TrimSpace(errOut+"\n"+out))
	}
	reconcileLocalOnlyBeadsDocs(dir)
	return InitBeadsResult{Initialized: true, Created: true, Backend: "bd", Prefix: safePref}, nil
}

func reconcileLocalOnlyBeadsDocs(dir string) {
	okRun, out, _ := runToolCmd(dir, "bd", []string{"dolt", "remote", "list"}, 5000)
	if okRun {
		for _, line := range strings.Split(out, "\n") {
			t := strings.TrimSpace(line)
			low := strings.ToLower(t)
			if t != "" && !strings.HasPrefix(low, "no remotes") && !strings.HasPrefix(low, "none") {
				return
			}
		}
	}
	agentsPath := filepath.Join(dir, "AGENTS.md")
	raw, err := os.ReadFile(agentsPath)
	if err != nil {
		return
	}
	orig := string(raw)
	startIdx := strings.Index(orig, "<!-- BEGIN BEADS INTEGRATION -->")
	endIdx := strings.Index(orig, "<!-- END BEADS INTEGRATION -->")
	if startIdx == -1 || endIdx == -1 || endIdx <= startIdx {
		return
	}
	section := orig[startIdx:endIdx]
	rePush := regexp.MustCompile(`\bbd dolt push\b`)
	patched := rePush.ReplaceAllString(section, "bd backup  # (local Dolt only — use `bd dolt push` once a remote is added)")
	patched = strings.ReplaceAll(
		patched,
		"- Use `bd dolt push`/`bd dolt pull` for remote sync",
		"- Local Dolt only: run `bd backup` (`just sync`) instead of `bd dolt push` unless a Dolt remote is configured",
	)
	if patched != section {
		_ = os.WriteFile(agentsPath, []byte(orig[:startIdx]+patched+orig[endIdx:]), 0o644)
	}
}
