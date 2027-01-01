package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"farmwork/internal/core"
)

func runCleanCmd(args []string, t *term, out io.Writer) int {
	var apply, restore, jsonMode bool
	var names []string
	for _, a := range args {
		switch {
		case a == "--apply":
			apply = true
		case a == "--restore":
			restore = true
		case a == "--json":
			jsonMode = true
		case strings.HasPrefix(a, "-"):
			t.warn("Unknown option: " + a)
			return 1
		default:
			names = append(names, a)
		}
	}
	fail := func(err error) int {
		if jsonMode {
			writeJSONCompact(out, map[string]any{"error": err.Error()})
		} else {
			t.warn(err.Error())
		}
		return 1
	}
	if apply && restore {
		return fail(fmt.Errorf("use --apply or --restore, not both"))
	}
	if restore && len(names) > 1 {
		return fail(fmt.Errorf("--restore takes one cleanup id"))
	}
	if !apply && !restore && len(names) > 0 {
		return fail(fmt.Errorf("add --apply to move files: farmwork clean --apply %s", strings.Join(names, " ")))
	}

	cwd, _ := os.Getwd()
	if restore {
		res, err := core.RestoreJunk(cwd, strings.Join(names, ""))
		if err != nil {
			return fail(err)
		}
		if jsonMode {
			return writeJSONCompact(out, res)
		}
		t.header("CLEAN · RESTORED")
		for _, f := range res.Restored {
			t.success(f)
		}
		for _, f := range res.Skipped {
			t.warn(f + " was left alone because a file is already there")
		}
		return 0
	}
	if apply {
		res, err := core.CleanJunk(cwd, names)
		if err != nil {
			return fail(err)
		}
		if jsonMode {
			return writeJSONCompact(out, res)
		}
		t.header("CLEAN · MOVED")
		for _, f := range res.Moved {
			t.success(f)
		}
		if len(res.Moved) == 0 {
			t.info("Nothing was safe to move automatically.")
		} else {
			t.kv("Moved to", res.CompostPath)
			t.kv("Undo", "farmwork clean --restore "+res.ID)
		}
		if res.NeedsReview > 0 {
			t.info(fmt.Sprintf("%s to review. Name the ones to move: farmwork clean --apply FILE...", core.Plural(res.NeedsReview, "file")))
		}
		return 0
	}

	res, err := core.ScanJunk(cwd)
	if err != nil {
		return fail(err)
	}
	if jsonMode {
		return writeJSONCompact(out, res)
	}
	t.header("CLEAN · " + core.FormatBytes(res.TotalBytes))
	if res.Clean {
		t.success("No junk found")
		return 0
	}
	var tier core.JunkTier
	for _, f := range res.Findings {
		if f.Tier != tier {
			tier = f.Tier
			if tier == core.JunkTierSafe {
				t.section("Safe to clear (farmwork clean --apply)", "")
			} else {
				t.section("Look first (farmwork clean --apply FILE...)", "")
			}
		}
		t.info(fmt.Sprintf("%s — %s, %s, %s", f.File, f.Reason, core.FormatBytes(f.Bytes), core.Plural(f.AgeDays, "day")+" old"))
	}
	return 0
}
