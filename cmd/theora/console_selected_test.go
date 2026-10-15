package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestConsoleSelectedDistinct(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	if count := strings.Count(css, "--selected:"); count != 2 {
		t.Fatalf("selected token declarations = %d, want 2", count)
	}
	for _, theme := range []struct {
		selector, selected, scope string
	}{
		{":root{", "#d9d9fb", "#eeeefc"},
		{":root[data-theme=dark]{", "rgba(124,124,240,.34)", "rgba(124,124,240,.16)"},
	} {
		t.Run(theme.selector, func(t *testing.T) {
			block := consoleTextSection(t, css, theme.selector, "}")
			selected := regexp.MustCompile(`--selected:([^;}]+)`).FindStringSubmatch(block)
			scope := regexp.MustCompile(`--select:([^;}]+)`).FindStringSubmatch(block)
			if len(selected) != 2 || len(scope) != 2 {
				t.Fatal("theme must declare both selected and scope colors")
			}
			if selected[1] == scope[1] || selected[1] != theme.selected || scope[1] != theme.scope {
				t.Fatalf("theme colors: selected=%q scope=%q", selected[1], scope[1])
			}
		})
	}
	row := consoleTextSection(t, css, "tr.selected,tr[data-task].selected{", "}")
	requireConsoleText(t, row, "background:var(--selected)", "outline:2px solid var(--accent)", "outline-offset:-2px")
	requireConsoleSequence(t, css, "tr.in-scope{background:var(--select)}", "tr[data-task].selected{")
	node := consoleTextSection(t, css, ".graph-node.selected{", "}")
	requireConsoleText(t, node, "background:var(--selected)", "box-shadow:inset 0 0 0 2px var(--accent)")
	if strings.Contains(node, "outline") {
		t.Fatal("selected graph node must not use outline")
	}
	base := consoleTextSection(t, css, ".graph-node{", "}")
	requireConsoleText(t, base, "border:1px solid var(--line)")
	if strings.Contains(base, "border-left") || strings.Contains(css, ".graph-node[data-status=") {
		t.Fatal("graph cards must have neutral borders on all four sides")
	}
	requireConsoleText(t, css, ".graph-node:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}")
}
