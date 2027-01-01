package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// agentScratchDir is where agents drop test runs, exports and worktrees. Git ignores it,
// so it grows without showing up in any diff.
const agentScratchDir = ".farmwork"

// scanAgentLeftovers lists whole entries of .farmwork/, since a test run is junk or not
// as a unit. Worktrees are listed but CleanJunk refuses them: git has to remove those.
func scanAgentLeftovers(dir string, tracked map[string]bool, keep []string) ([]junkCandidate, map[string]time.Time) {
	cands, newest := []junkCandidate{}, map[string]time.Time{}
	entries, err := os.ReadDir(filepath.Join(dir, agentScratchDir))
	if err != nil {
		return cands, newest
	}
	worktrees := worktreePaths(dir)
	for _, e := range entries {
		rel := agentScratchDir + "/" + e.Name()
		if e.Type()&fs.ModeSymlink != 0 || osLeftoverRe.MatchString(e.Name()) || matchesKeep(rel, keep) || holdsAny(rel, tracked) {
			continue
		}
		full := filepath.Join(dir, agentScratchDir, e.Name())
		size, at, complete := measureTree(full)
		if !complete {
			continue
		}
		c := junkCandidate{
			finding: JunkFinding{File: rel, Kind: "agent-leftover", Tier: JunkTierReview, Bytes: size, Reason: "Left in `.farmwork/` by earlier work, and nothing mentions it"},
			minAge:  junkMinAgeDays, needRef: true,
		}
		canonical := CanonicalPathWithMissing(full)
		for _, w := range worktrees {
			if w == canonical || strings.HasPrefix(w, canonical+string(filepath.Separator)) {
				c.finding.Kind = junkKindWorktree
				c.finding.Reason = "Git worktree nobody has touched lately. Check its branch, then use `git worktree remove`"
				c.needRef = false
				break
			}
		}
		cands = append(cands, c)
		newest[rel] = at
	}
	return cands, newest
}

func holdsAny(rel string, files map[string]bool) bool {
	if files[rel] {
		return true
	}
	for f := range files {
		if strings.HasPrefix(f, rel+"/") {
			return true
		}
	}
	return false
}

func worktreePaths(dir string) []string {
	out, err := gitOutput(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	paths := []string{}
	for _, line := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			paths = append(paths, CanonicalPathWithMissing(p))
		}
	}
	return paths
}

// measureTree returns the total size and the newest change. Installed packages and git's
// own files count toward size only: their dates say nothing about when the work happened,
// and even `git status` rewrites the index. Folder dates count only when there are no
// files, because deleting a stray file refreshes the folder.
func measureTree(root string) (size int64, newest time.Time, complete bool) {
	var rootAt time.Time
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if p == root {
			rootAt = info.ModTime()
		}
		if info.Mode().IsRegular() {
			size += info.Size()
		}
		inside := p[len(root):] + "/"
		undated := strings.Contains(inside, "/node_modules/") || strings.Contains(inside, "/.git/")
		if !undated && d.Name() != ".DS_Store" && !d.IsDir() && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	if newest.IsZero() {
		newest = rootAt
	}
	return size, newest, err == nil
}
