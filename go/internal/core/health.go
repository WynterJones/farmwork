package core

import (
	"fmt"
	"math"
	"path/filepath"
)

type BreakdownItem struct {
	Label  string  `json:"label"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	Passed bool    `json:"passed"`
}

type HealthMetrics struct {
	TestFiles          int `json:"testFiles"`
	TotalPlans         int `json:"totalPlans"`
	CompletedPlans     int `json:"completedPlans"`
	ActiveIdeas        int `json:"activeIdeas"`
	WiltingIdeas       int `json:"wiltingIdeas"`
	CompostedIdeas     int `json:"compostedIdeas"`
	ChecklistPercent   int `json:"checklistPercent"`
	ChecklistCompleted int `json:"checklistCompleted"`
	ChecklistActive    int `json:"checklistActive"`
	BigPlans           int `json:"bigPlans"`
	BigPlansCompleted  int `json:"bigPlansCompleted"`
	JustRecipes        int `json:"justRecipes"`
	BeadsReady         int `json:"beadsReady"`
	BeadsOpen          int `json:"beadsOpen"`
	BeadsClosed        int `json:"beadsClosed"`
}

type HealthFiles struct {
	Manifest   bool `json:"manifest"`
	V3Manifest bool `json:"v3Manifest"`
	AgentsMd   bool `json:"agentsMd"`
	ClaudeMd   bool `json:"claudeMd"`
	McpConfig  bool `json:"mcpConfig"`
	Justfile   bool `json:"justfile"`
	Beads      bool `json:"beads"`
	Farmhouse  bool `json:"farmhouse"`
	Garden     bool `json:"garden"`
	Compost    bool `json:"compost"`
	Checklist  bool `json:"checklist"`
	PlansDir   bool `json:"plansDir"`
}

type HealthReport struct {
	ProjectName     string               `json:"projectName"`
	Path            string               `json:"path"`
	Stack           string               `json:"stack"`
	PackageManager  *string              `json:"packageManager"`
	Commands        Commands             `json:"commands"`
	LastGates       *GateSummary         `json:"lastGates"`
	FarmworkVersion *string              `json:"farmworkVersion"`
	Install         InstallInfo          `json:"install"`
	Initialized     bool                 `json:"initialized"`
	Score           float64              `json:"score"`
	Status          string               `json:"status"`
	Breakdown       []BreakdownItem      `json:"breakdown"`
	Pillars         []PillarAuditStatus  `json:"pillars"`
	Justfile        JustfileInfo         `json:"justfile"`
	Beads           BeadsState           `json:"beads"`
	ContextHygiene  ContextHygieneResult `json:"contextHygiene"`
	Metrics         HealthMetrics        `json:"metrics"`
	Files           HealthFiles          `json:"files"`
	Git             GitState             `json:"git"`
	DocCount        int                  `json:"docCount,omitempty"`
}

/* Token-saving compact status view (target ~400–650 tokens vs 3,883 tokens) */

type CompactJustfile struct {
	Exists      bool     `json:"exists"`
	File        *string  `json:"file,omitempty"`
	RecipeCount int      `json:"recipeCount"`
	Recipes     []string `json:"recipes,omitempty"`
}

type CompactBeads struct {
	Backend     string `json:"backend,omitempty"`
	Initialized bool   `json:"initialized"`
	Ready       int    `json:"ready"`
	Open        int    `json:"open"`
	InProgress  int    `json:"inProgress"`
	Blocked     int    `json:"blocked"`
	Closed      int    `json:"closed"`
}

type CompactPillar struct {
	Key         string   `json:"key"`
	Score       *float64 `json:"score"`
	Status      *string  `json:"status,omitempty"`
	LastUpdated *string  `json:"lastUpdated,omitempty"`
}

type CompactHygiene struct {
	Clean       bool           `json:"clean"`
	AgentsLines int            `json:"agentsLines"`
	Issues      []HygieneIssue `json:"issues,omitempty"`
}

type CompactGit struct {
	IsGitRepo  bool    `json:"isGitRepo"`
	Branch     *string `json:"branch,omitempty"`
	HeadSha    *string `json:"headSha,omitempty"`
	DirtyCount int     `json:"dirtyCount"`
	Ahead      int     `json:"ahead,omitempty"`
	Behind     int     `json:"behind,omitempty"`
}

type CompactStatus struct {
	ProjectName     string            `json:"projectName"`
	Path            string            `json:"path"`
	Stack           string            `json:"stack"`
	Initialized     bool              `json:"initialized"`
	FarmworkVersion *string           `json:"farmworkVersion,omitempty"`
	Legacy          *InstallInfo      `json:"legacy,omitempty"`
	Score           float64           `json:"score"`
	Status          string            `json:"status"`
	Commands        map[string]string `json:"commands,omitempty"`
	LastGates       *GateSummary      `json:"lastGates,omitempty"`
	Metrics         HealthMetrics     `json:"metrics"`
	Beads           CompactBeads      `json:"beads"`
	Justfile        CompactJustfile   `json:"justfile"`
	Hygiene         CompactHygiene    `json:"hygiene"`
	AuditedPillars  []CompactPillar   `json:"auditedPillars,omitempty"`
	MissingFiles    []string          `json:"missingFiles,omitempty"`
	Breakdown       []BreakdownItem   `json:"breakdown"`
	Git             CompactGit        `json:"git"`
}

func CompactHealth(h HealthReport) CompactStatus {
	cmds := map[string]string{}
	if h.Commands.Lint != nil && *h.Commands.Lint != "" {
		cmds["lint"] = *h.Commands.Lint
	}
	if h.Commands.Test != nil && *h.Commands.Test != "" {
		cmds["test"] = *h.Commands.Test
	}
	if h.Commands.Build != nil && *h.Commands.Build != "" {
		cmds["build"] = *h.Commands.Build
	}
	recipeNames := make([]string, 0, len(h.Justfile.Recipes))
	for _, r := range h.Justfile.Recipes {
		recipeNames = append(recipeNames, r.Name)
	}
	audited := []CompactPillar{}
	for _, p := range h.Pillars {
		if p.Exists {
			audited = append(audited, CompactPillar{
				Key:         p.Key,
				Score:       p.Score,
				Status:      p.Status,
				LastUpdated: p.LastUpdated,
			})
		}
	}
	missing := []string{}
	if !h.Files.V3Manifest {
		missing = append(missing, ".farmwork.json")
	}
	if !h.Files.AgentsMd {
		missing = append(missing, "AGENTS.md")
	}
	if !h.Files.ClaudeMd {
		missing = append(missing, "CLAUDE.md")
	}
	if !h.Files.McpConfig {
		missing = append(missing, ".mcp.json")
	}
	if !h.Files.Justfile {
		missing = append(missing, "justfile")
	}
	if !h.Files.Beads {
		missing = append(missing, ".bleeds/")
	}
	if !h.Files.Farmhouse {
		missing = append(missing, "_AUDIT/FARMHOUSE.md")
	}
	if !h.Files.Checklist {
		missing = append(missing, "_AUDIT/CHECKLIST.md")
	}
	if !h.Files.Garden {
		missing = append(missing, "_AUDIT/GARDEN.md")
	}
	if !h.Files.PlansDir {
		missing = append(missing, "_PLANS/")
	}

	var legacy *InstallInfo
	if h.Install.IsLegacy {
		li := h.Install
		legacy = &li
	}

	return CompactStatus{
		ProjectName:     h.ProjectName,
		Path:            h.Path,
		Stack:           h.Stack,
		Initialized:     h.Initialized,
		FarmworkVersion: h.FarmworkVersion,
		Legacy:          legacy,
		Score:           h.Score,
		Status:          h.Status,
		Commands:        cmds,
		LastGates:       h.LastGates,
		Metrics:         h.Metrics,
		Beads: CompactBeads{
			Backend:     h.Beads.Backend,
			Initialized: h.Beads.Initialized,
			Ready:       h.Beads.Summary.Ready,
			Open:        h.Beads.Summary.Open,
			InProgress:  h.Beads.Summary.InProgress,
			Blocked:     h.Beads.Summary.Blocked,
			Closed:      h.Beads.Summary.Closed,
		},
		Justfile: CompactJustfile{
			Exists:      h.Justfile.Exists,
			File:        h.Justfile.File,
			RecipeCount: len(h.Justfile.Recipes),
			Recipes:     recipeNames,
		},
		Hygiene: CompactHygiene{
			Clean:       h.ContextHygiene.Clean,
			AgentsLines: h.ContextHygiene.AgentsLines,
			Issues:      h.ContextHygiene.Issues,
		},
		AuditedPillars: audited,
		MissingFiles:   missing,
		Breakdown:      h.Breakdown,
		Git: CompactGit{
			IsGitRepo:  h.Git.IsGitRepo,
			Branch:     h.Git.Branch,
			HeadSha:    h.Git.HeadSha,
			DirtyCount: h.Git.DirtyCount,
			Ahead:      h.Git.Ahead,
			Behind:     h.Git.Behind,
		},
	}
}

func ComputeHealth(cwd string, assumeFarmhouse bool) HealthReport {
	dir := ResolveProjectPath(cwd)
	install := DetectFarmworkInstall(dir)
	project := DetectProject(dir, false)
	git := GetGitState(dir)
	testFiles := CountTestFiles(dir)
	garden := ParseGarden(dir)
	compost := ParseCompost(dir)
	checklist := ParseChecklist(dir)
	plans := ListPlans(dir)
	justfile := DetectJustfile(dir)
	beads := GetBeadsState(dir, false)
	hygiene := CheckContextHygiene(dir, 180)

	hasAgentsMd := PathExists(filepath.Join(dir, "AGENTS.md"))
	hasClaudeMd := PathExists(filepath.Join(dir, "CLAUDE.md"))
	hasMcpConfig := PathExists(filepath.Join(dir, ".mcp.json"))
	hasFarmhouse := assumeFarmhouse || PathExists(filepath.Join(dir, "_AUDIT", "FARMHOUSE.md"))
	hasPlansDir := PathExists(filepath.Join(dir, "_PLANS"))

	breakdown := make([]BreakdownItem, 0, 5)
	earned := 0.0

	// 1. Setup & Living Docs (2.0 pts)
	setupPts := 0.0
	if project.HasV3Manifest {
		setupPts += 0.5
	}
	if hasAgentsMd || hasClaudeMd {
		setupPts += 0.5
	}
	if hasMcpConfig {
		setupPts += 0.3
	}
	if hasFarmhouse {
		setupPts += 0.3
	}
	if checklist.Exists {
		setupPts += 0.2
	}
	if garden.Exists {
		setupPts += 0.2
	}
	setupPts = round1(setupPts)
	earned += setupPts
	breakdown = append(breakdown, BreakdownItem{
		Label:  "Setup & Living Docs (.farmwork.json, AGENTS.md, .mcp.json, _AUDIT/)",
		Points: setupPts,
		Max:    2.0,
		Passed: setupPts >= 1.7,
	})

	// 2. Checklist Standards (3.0 pts)
	standards := checklist.Summary.Standards
	checklistPts := 0.0
	if checklist.Exists {
		checklistPts = round1((float64(standards.Percent) / 100.0) * 3.0)
	}
	earned += checklistPts
	breakdown = append(breakdown, BreakdownItem{
		Label:  fmt.Sprintf("Checklist Standards (%d%% of %d active)", standards.Percent, standards.Active),
		Points: checklistPts,
		Max:    3.0,
		Passed: checklist.Exists && standards.Percent >= 70,
	})

	// 3. Automated Tests (1.5 pts)
	testPts := 0.0
	if testFiles >= 5 {
		testPts = 1.5
	} else if testFiles >= 1 {
		testPts = 1.0
	}
	earned += testPts
	breakdown = append(breakdown, BreakdownItem{
		Label:  fmt.Sprintf("Automated Tests (%s found)", Plural(testFiles, "test file")),
		Points: testPts,
		Max:    1.5,
		Passed: testFiles >= 1,
	})

	// 4. Verified Quality Gates (2.5 pts)
	var lastGates *GateSummary
	var commitsSince *int
	gatesStale := false
	if project.LastGates != nil {
		lg := *project.LastGates
		if lg.CommitSha != nil && git.IsGitRepo {
			commitsSince = CountCommitsSince(dir, *lg.CommitSha, true)
		}
		if commitsSince != nil && *commitsSince > 0 {
			gatesStale = true
		}
		lg.CommitsSince = commitsSince
		lg.Stale = BoolPtr(gatesStale)
		lastGates = &lg
	}

	gatePts := 0.0
	gateLabel := "Quality Gates (not yet verified — run `farmwork gates`)"
	gatePassed := false
	if lastGates != nil && lastGates.RanCount > 0 {
		if lastGates.AllPassed && !gatesStale {
			gatePts = 2.5
			gatePassed = true
			gateLabel = fmt.Sprintf("Quality Gates (%d/%d passed on %s)", lastGates.PassedCount, lastGates.RanCount, lastGates.Date)
		} else if lastGates.AllPassed && gatesStale {
			gatePts = 1.5
			gatePassed = false
			cs := 0
			if commitsSince != nil {
				cs = *commitsSince
			}
			gateLabel = fmt.Sprintf("Quality Gates (passed %s ago — stale, re-run `farmwork gates`)", Plural(cs, "commit"))
		} else {
			gatePts = 0.5
			gateLabel = fmt.Sprintf("Quality Gates (%d/%d passed on %s — failures present)", lastGates.PassedCount, lastGates.RanCount, lastGates.Date)
		}
	} else if lastGates != nil && lastGates.RanCount == 0 {
		gatePts = 0.5
		gateLabel = "Quality Gates (no lint/test/build commands configured)"
	}
	earned += gatePts
	breakdown = append(breakdown, BreakdownItem{
		Label:  gateLabel,
		Points: gatePts,
		Max:    2.5,
		Passed: gatePassed,
	})

	// 5. Planning & Garden Hygiene (1.0 pt)
	expiredIdeas := 0
	wiltingIdeas := 0
	for _, idea := range garden.Ideas {
		if idea.Lifecycle == IdeaLifecycleExpired {
			expiredIdeas++
		} else if idea.Lifecycle == IdeaLifecycleWilting {
			wiltingIdeas++
		}
	}
	hygienePts := 0.0
	if hasPlansDir {
		hygienePts += 0.5
	}
	if expiredIdeas == 0 {
		hygienePts += 0.5
	}
	earned += hygienePts
	breakdown = append(breakdown, BreakdownItem{
		Label:  fmt.Sprintf("Planning & Garden Hygiene (%s, %s)", Plural(len(plans), "plan"), Plural(expiredIdeas, "overdue idea")),
		Points: hygienePts,
		Max:    1.0,
		Passed: hygienePts == 1.0,
	})

	score := math.Min(10.0, round1(earned))
	status := "Initial setup"
	if score >= 8.5 {
		status = "Thriving"
	} else if score >= 6.5 {
		status = "Healthy"
	} else if score >= 4.5 {
		status = "Needs tending"
	}

	completedPlans := 0
	for _, p := range plans {
		if p.Completed {
			completedPlans++
		}
	}

	return HealthReport{
		ProjectName:     project.ProjectName,
		Path:            dir,
		Stack:           project.Stack,
		PackageManager:  project.PackageManager,
		Commands:        project.Commands,
		LastGates:       lastGates,
		FarmworkVersion: project.FarmworkVersion,
		Install:         install,
		Initialized:     IsFarmworkProject(dir),
		Score:           score,
		Status:          status,
		Breakdown:       breakdown,
		Pillars:         ParsePillarAudits(dir),
		Justfile:        justfile,
		Beads:           beads,
		ContextHygiene:  hygiene,
		Metrics: HealthMetrics{
			TestFiles:          testFiles,
			TotalPlans:         len(plans),
			CompletedPlans:     completedPlans,
			ActiveIdeas:        len(garden.Ideas),
			WiltingIdeas:       wiltingIdeas,
			CompostedIdeas:     len(compost.Items),
			ChecklistPercent:   standards.Percent,
			ChecklistCompleted: standards.Completed,
			ChecklistActive:    standards.Active,
			BigPlans:           checklist.Summary.BigPlans.Total,
			BigPlansCompleted:  checklist.Summary.BigPlans.Completed,
			JustRecipes:        len(justfile.Recipes),
			BeadsReady:         beads.Summary.Ready,
			BeadsOpen:          beads.Summary.Open + beads.Summary.InProgress,
			BeadsClosed:        beads.Summary.Closed,
		},
		Files: HealthFiles{
			Manifest:   project.HasManifest,
			V3Manifest: project.HasV3Manifest,
			AgentsMd:   hasAgentsMd,
			ClaudeMd:   hasClaudeMd,
			McpConfig:  hasMcpConfig,
			Justfile:   justfile.Exists,
			Beads:      beads.Initialized,
			Farmhouse:  hasFarmhouse,
			Garden:     garden.Exists,
			Compost:    compost.Exists,
			Checklist:  checklist.Exists,
			PlansDir:   hasPlansDir,
		},
		Git: git,
	}
}
