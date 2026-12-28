package core

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DetectedProject struct {
	ProjectName     string       `json:"projectName"`
	Stack           string       `json:"stack"`
	PackageManager  *string      `json:"packageManager"`
	Commands        Commands     `json:"commands"`
	Limits          Limits       `json:"limits"`
	LastGates       *GateSummary `json:"lastGates"`
	HasManifest     bool         `json:"hasManifest"`
	HasV3Manifest   bool         `json:"hasV3Manifest"`
	FarmworkVersion *string      `json:"farmworkVersion"`
}

type GitState struct {
	IsGitRepo         bool    `json:"isGitRepo"`
	Branch            *string `json:"branch"`
	HeadSha           *string `json:"headSha"`
	DirtyCount        int     `json:"dirtyCount"`
	Ahead             int     `json:"ahead"`
	Behind            int     `json:"behind"`
	LastCommitDate    *string `json:"lastCommitDate"`
	LastCommitMessage *string `json:"lastCommitMessage"`
}

var (
	placeholderTestRe = regexp.MustCompile(`(?i)no test specified`)
	mcpPythonRe       = regexp.MustCompile(`(?i)\b(fastmcp|mcp)\b`)
	aheadRe           = regexp.MustCompile(`\bahead (\d+)`)
	behindRe          = regexp.MustCompile(`\bbehind (\d+)`)
	hexShaRe          = regexp.MustCompile(`(?i)^[0-9a-f]{4,40}$`)
	farmworkMetaRe    = regexp.MustCompile(`^(?:\.farmwork\.json|_AUDIT/|_PLANS/|\.(?:bleeds|beads)/)`)
)

type packageJSON struct {
	Name            string            `json:"name"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func isPlaceholderTestScript(cmd string) bool {
	return placeholderTestRe.MatchString(cmd)
}

func detectNodeStack(dir string, pkg *packageJSON) string {
	deps := map[string]bool{}
	if pkg != nil {
		for k := range pkg.Dependencies {
			deps[k] = true
		}
		for k := range pkg.DevDependencies {
			deps[k] = true
		}
	}
	if deps["@modelcontextprotocol/sdk"] || deps["fastmcp"] {
		return "mcp-node"
	}
	hasVite := deps["vite"] ||
		PathExists(filepath.Join(dir, "vite.config.js")) ||
		PathExists(filepath.Join(dir, "vite.config.ts")) ||
		PathExists(filepath.Join(dir, "vite.config.mjs"))
	hasNext := deps["next"] ||
		PathExists(filepath.Join(dir, "next.config.js")) ||
		PathExists(filepath.Join(dir, "next.config.mjs")) ||
		PathExists(filepath.Join(dir, "next.config.ts"))
	hasReact := deps["react"]

	if hasNext {
		return "next"
	}
	if hasVite && hasReact {
		return "vite-react"
	}
	if hasVite {
		return "vite"
	}
	if hasReact {
		return "react"
	}
	return "node"
}

func DetectProject(cwd string, ignoreManifest bool) DetectedProject {
	dir := ResolveProjectPath(cwd)
	rawManifest := ReadManifest(dir)
	isV3Manifest := rawManifest != nil && isV3Version(rawManifest.Version)
	var manifest *Manifest
	if !ignoreManifest && isV3Manifest {
		manifest = rawManifest
	}

	stack := "generic"
	var packageManager *string
	projectName := filepath.Base(dir)
	var testCommand *string
	var buildCommand *string
	var lintCommand *string

	hasGemfile := PathExists(filepath.Join(dir, "Gemfile"))
	hasRailsBin := PathExists(filepath.Join(dir, "bin", "rails"))
	pkgPath := filepath.Join(dir, "package.json")

	if hasGemfile && hasRailsBin {
		stack = "rails"
		packageManager = StrPtr("bundler")
		if PathExists(filepath.Join(dir, "spec")) {
			testCommand = StrPtr("bundle exec rspec")
		} else {
			testCommand = StrPtr("bin/rails test")
		}
		buildCommand = StrPtr("SECRET_KEY_BASE_DUMMY=1 bin/rails assets:precompile")
		if PathExists(filepath.Join(dir, "bin", "rubocop")) {
			lintCommand = StrPtr("bin/rubocop")
		} else if PathExists(filepath.Join(dir, ".rubocop.yml")) {
			lintCommand = StrPtr("bundle exec rubocop")
		}
	} else if PathExists(filepath.Join(dir, "package.blood")) {
		stack = "blood"
		packageManager = StrPtr("blood")
		testCommand = StrPtr("blood test")
		buildCommand = StrPtr("blood build")
		lintCommand = StrPtr("blood lint")
	} else if PathExists(pkgPath) {
		stack = "node"
		if raw, err := os.ReadFile(pkgPath); err == nil {
			var pkg packageJSON
			if err := json.Unmarshal(raw, &pkg); err == nil {
				if pkg.Name != "" {
					projectName = pkg.Name
				}
				stack = detectNodeStack(dir, &pkg)
				pm := "npm"
				if PathExists(filepath.Join(dir, "bun.lockb")) || PathExists(filepath.Join(dir, "bun.lock")) {
					pm = "bun"
				} else if PathExists(filepath.Join(dir, "pnpm-lock.yaml")) {
					pm = "pnpm"
				} else if PathExists(filepath.Join(dir, "yarn.lock")) {
					pm = "yarn"
				}
				packageManager = StrPtr(pm)

				runScript := func(script string) *string {
					if cmd, ok := pkg.Scripts[script]; ok && cmd != "" && !isPlaceholderTestScript(cmd) {
						return StrPtr(pm + " run " + script)
					}
					return nil
				}
				if t := runScript("test"); t != nil {
					testCommand = t
				} else {
					testCommand = runScript("test:run")
				}
				buildCommand = runScript("build")
				if l := runScript("lint"); l != nil {
					lintCommand = l
				} else if l := runScript("check"); l != nil {
					lintCommand = l
				} else {
					lintCommand = runScript("typecheck")
				}
			}
		}
	} else if hasGemfile {
		stack = "ruby"
		packageManager = StrPtr("bundler")
		if PathExists(filepath.Join(dir, "spec")) {
			testCommand = StrPtr("bundle exec rspec")
		}
		if PathExists(filepath.Join(dir, "bin", "rubocop")) {
			lintCommand = StrPtr("bin/rubocop")
		} else if PathExists(filepath.Join(dir, ".rubocop.yml")) {
			lintCommand = StrPtr("bundle exec rubocop")
		}
	} else if PathExists(filepath.Join(dir, "Cargo.toml")) {
		stack = "rust"
		packageManager = StrPtr("cargo")
		testCommand = StrPtr("cargo test")
		buildCommand = StrPtr("cargo build")
		lintCommand = StrPtr("cargo clippy --all-targets")
	} else if PathExists(filepath.Join(dir, "go.mod")) {
		stack = "go"
		packageManager = StrPtr("go")
		testCommand = StrPtr("go test ./...")
		buildCommand = StrPtr("go build ./...")
		lintCommand = StrPtr("go vet ./...")
	} else if PathExists(filepath.Join(dir, "pyproject.toml")) || PathExists(filepath.Join(dir, "requirements.txt")) {
		isMcpPy := false
		metaPath := filepath.Join(dir, "pyproject.toml")
		if !PathExists(metaPath) {
			metaPath = filepath.Join(dir, "requirements.txt")
		}
		if b, err := os.ReadFile(metaPath); err == nil {
			isMcpPy = mcpPythonRe.Match(b)
		}
		if isMcpPy {
			stack = "mcp-python"
		} else {
			stack = "python"
		}
		if PathExists(filepath.Join(dir, "uv.lock")) {
			packageManager = StrPtr("uv")
			testCommand = StrPtr("uv run pytest")
			lintCommand = StrPtr("uv run ruff check .")
		} else {
			packageManager = StrPtr("pip")
			testCommand = StrPtr("pytest")
			lintCommand = StrPtr("ruff check .")
		}
	}

	if manifest != nil && manifest.Name != "" {
		projectName = manifest.Name
	} else if !ignoreManifest && rawManifest != nil && rawManifest.ProjectName != "" {
		projectName = rawManifest.ProjectName
	}
	if manifest != nil && manifest.Stack != "" {
		stack = manifest.Stack
	}
	if manifest != nil && manifest.PackageManager != nil {
		packageManager = manifest.PackageManager
	}
	cmds := Commands{Test: testCommand, Build: buildCommand, Lint: lintCommand}
	if manifest != nil && manifest.Commands != nil {
		if manifest.Commands.Test != nil {
			cmds.Test = manifest.Commands.Test
		}
		if manifest.Commands.Build != nil {
			cmds.Build = manifest.Commands.Build
		}
		if manifest.Commands.Lint != nil {
			cmds.Lint = manifest.Commands.Lint
		}
	}
	var limits Limits
	var lastGates *GateSummary
	if manifest != nil {
		limits = manifest.Limits
		lastGates = manifest.LastGates
	}
	var fwVer *string
	if rawManifest != nil && rawManifest.Version != "" {
		v := rawManifest.Version
		fwVer = &v
	}

	return DetectedProject{
		ProjectName:     projectName,
		Stack:           stack,
		PackageManager:  packageManager,
		Commands:        cmds,
		Limits:          limits,
		LastGates:       lastGates,
		HasManifest:     rawManifest != nil,
		HasV3Manifest:   isV3Manifest,
		FarmworkVersion: fwVer,
	}
}

func CountTestFiles(cwd string) int {
	dir := ResolveProjectPath(cwd)
	count := 0
	var walk func(current string, depth int)
	walk = func(current string, depth int) {
		if depth > 8 {
			return
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if IgnoredDirs[entry.Name()] {
				continue
			}
			full := filepath.Join(current, entry.Name())
			if entry.IsDir() {
				walk(full, depth+1)
			} else if entry.Type().IsRegular() {
				for _, re := range TestFilePatterns {
					if re.MatchString(entry.Name()) {
						count++
						break
					}
				}
			}
		}
	}
	walk(dir, 0)
	return count
}

func runGit(dir string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimRight(string(out), "\r\n"), true
}

func GetGitState(cwd string) GitState {
	dir := ResolveProjectPath(cwd)
	if !PathExists(filepath.Join(dir, ".git")) {
		return GitState{IsGitRepo: false}
	}

	statusOut, _ := runGit(dir, "status", "--porcelain=v1", "--branch")
	var branch *string
	ahead := 0
	behind := 0
	dirtyCount := 0

	if statusOut != "" {
		lines := strings.Split(statusOut, "\n")
		header := lines[0]
		if strings.HasPrefix(header, "## ") {
			rest := header[3:]
			lower := strings.ToLower(rest)
			if strings.HasPrefix(lower, "no commits yet on ") {
				b := strings.TrimSpace(rest[len("no commits yet on "):])
				branch = &b
			} else {
				part := strings.TrimSpace(strings.SplitN(rest, "...", 2)[0])
				if strings.HasPrefix(part, "HEAD") {
					branch = StrPtr("HEAD")
				} else {
					branch = &part
				}
			}
			if m := aheadRe.FindStringSubmatch(rest); len(m) == 2 {
				ahead, _ = strconv.Atoi(m[1])
			}
			if m := behindRe.FindStringSubmatch(rest); len(m) == 2 {
				behind, _ = strconv.Atoi(m[1])
			}
		}
		for _, l := range lines[1:] {
			if l != "" {
				dirtyCount++
			}
		}
	}

	logOut, _ := runGit(dir, "log", "-1", "--format=%h%x1f%cs%x1f%s")
	var headSha, lastDate, lastMsg *string
	if logOut != "" {
		parts := strings.SplitN(logOut, "\x1f", 3)
		if len(parts) > 0 && parts[0] != "" {
			s := parts[0]
			headSha = &s
		}
		if len(parts) > 1 && parts[1] != "" {
			s := parts[1]
			lastDate = &s
		}
		if len(parts) > 2 && parts[2] != "" {
			s := parts[2]
			lastMsg = &s
		}
	}

	return GitState{
		IsGitRepo:         true,
		Branch:            branch,
		HeadSha:           headSha,
		DirtyCount:        dirtyCount,
		Ahead:             ahead,
		Behind:            behind,
		LastCommitDate:    lastDate,
		LastCommitMessage: lastMsg,
	}
}

func CountCommitsSince(cwd, sha string, ignoreMetadata bool) *int {
	dir := ResolveProjectPath(cwd)
	if sha == "" || !hexShaRe.MatchString(sha) || !PathExists(filepath.Join(dir, ".git")) {
		return nil
	}
	if !ignoreMetadata {
		out, ok := runGit(dir, "rev-list", "--count", sha+"..HEAD")
		if !ok {
			return nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if err != nil {
			return nil
		}
		return &n
	}
	out, ok := runGit(dir, "-c", "core.quotePath=false", "log", "--format=COMMIT:%H", "--name-only", sha+"..HEAD")
	if !ok {
		return nil
	}
	count := 0
	inCommit := false
	currentHasCode := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "COMMIT:") {
			if inCommit && currentHasCode {
				count++
			}
			inCommit = true
			currentHasCode = false
		} else if line != "" && !farmworkMetaRe.MatchString(line) {
			currentHasCode = true
		}
	}
	if inCommit && currentHasCode {
		count++
	}
	return &count
}
