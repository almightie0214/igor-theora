package main

import (
	"strings"
	"testing"
)

func TestConsoleSelectedDistinct(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	for _, token := range []string{"--select:", "--selected:", "--preview:", "--preview-line:"} {
		if strings.Contains(css, token) {
			t.Fatal("retired token remains", token)
		}
	}
	for _, theme := range []struct{ selector, selected, running string }{
		{":root{", "#eeeefc", "#e2f5f7"},
		{":root[data-theme=dark]{", "rgba(124,124,240,.16)", "rgba(14,155,176,.20)"},
	} {
		block := cssVars(cssDeclBlock(t, css, theme.selector))
		if block["--accent-soft"] != theme.selected || block["--running-bg"] != theme.running || theme.selected == theme.running {
			t.Fatal("selection and running must be distinct indigo and teal", block)
		}
	}
	row := consoleTextSection(t, css, "tr.selected,tr[data-task].selected{", "}")
	requireConsoleText(t, row, "background:var(--accent-soft)", "box-shadow:inset 0 0 0 1px var(--accent-ring)")
	if strings.Contains(row, "outline") {
		t.Fatal("selection must not replace the focus outline")
	}
	requireConsoleSequence(t, css, "tr.in-scope{background:var(--bg-sub)}", "tr[data-task].selected{")
	node := consoleTextSection(t, css, ".graph-node.selected{", "}")
	requireConsoleText(t, node, "background:var(--accent-soft)", "box-shadow:inset 0 0 0 1px var(--accent-ring)")
	if strings.Contains(node, "outline") {
		t.Fatal("selected graph node must not use outline")
	}
	base := consoleTextSection(t, css, ".graph-node{", "}")
	requireConsoleText(t, base, "border:1px solid var(--line)", "border-radius:var(--r-lg)", "padding:8px 12px", "width:200px;height:96px")
	if strings.Contains(base, "border-left") || strings.Contains(css, ".graph-node[data-status=") {
		t.Fatal("graph cards must have neutral borders on all four sides")
	}
	requireConsoleText(t, css, ".graph-node:focus-visible{outline:2px solid var(--accent);outline-offset:2px}")
}
