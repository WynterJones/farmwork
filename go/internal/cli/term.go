package cli

import (
	"fmt"
	"io"
	"math"
	"strings"
)

type term struct {
	out io.Writer
	err io.Writer
}

func newTerm(out, err io.Writer) *term {
	return &term{out: out, err: err}
}

func (t *term) banner(version string) {
	fmt.Fprintf(t.out, "\n  ❖ FARMWORK v%s · Agent-First Standards & MCP\n\n", version)
}

func (t *term) header(title string) {
	pad := 48 - len(title)
	if pad < 4 {
		pad = 4
	}
	fmt.Fprintf(t.out, "── %s %s\n", title, strings.Repeat("─", pad))
}

func (t *term) section(title, icon string) {
	if icon != "" {
		fmt.Fprintf(t.out, "\n%s %s\n", icon, title)
	} else {
		fmt.Fprintf(t.out, "\n%s\n", title)
	}
}

func (t *term) info(msg string)    { fmt.Fprintf(t.out, "  %s\n", msg) }
func (t *term) success(msg string) { fmt.Fprintf(t.out, "  ✓ %s\n", msg) }
func (t *term) warn(msg string)    { fmt.Fprintf(t.out, "  ! %s\n", msg) }
func (t *term) dim(msg string)     { fmt.Fprintf(t.out, "  %s\n", msg) }

func (t *term) kv(label, value string) {
	fmt.Fprintf(t.out, "  %-18s %s\n", label, value)
}

func (t *term) status(label string, passed bool, detail string) {
	icon := "✗"
	if passed {
		icon = "✓"
	}
	if detail != "" {
		fmt.Fprintf(t.out, "  %s %s — %s\n", icon, label, detail)
	} else {
		fmt.Fprintf(t.out, "  %s %s\n", icon, label)
	}
}

func (t *term) scoreBar(label string, value, max float64) {
	ratio := 0.0
	if max > 0 {
		ratio = value / max
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(math.Round(ratio * 20))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", 20-filled)
	fmt.Fprintf(t.out, "  %-18s %s  %g/%g\n", label, bar, value, max)
}
