package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestConsoleFlatEdges(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	for _, tc := range []struct {
		selector string
		want     []string
	}{
		{".toast", []string{"border:0", "border-radius:var(--r-lg)", "box-shadow:var(--shadow-pop)", "background:var(--bg)"}},
		{".toast-icon", []string{"width:16px", "height:16px", "flex:none"}},
		{".toast-title", []string{"font-size:13px", "font-weight:600"}},
		{".toast-desc", []string{"font-size:12px"}},
		{"#engine-menu .btn", []string{"border:0", "min-height:28px", "font-size:13px", "justify-content:flex-start", "padding:0 10px", "border-radius:var(--r-md)"}},
		{"#engine-menu .btn:hover,#engine-menu .btn:focus-visible", []string{"background:var(--bg-hover)"}},
		{"#engine-menu .btn:disabled", []string{"color:var(--muted)"}},
		{"#engine-menu", []string{"padding:4px", "border-radius:var(--r-lg)", "box-shadow:var(--shadow-pop)", "background:var(--bg)"}},
		{".run-open .run-heading", []string{"background:var(--bg-sub)", "font-weight:500"}},
		{".run-nested-heading", []string{"color:var(--text)", "height:32px"}},
		{".run-nested", []string{"margin-left:12px", "border-left:1px solid var(--line)"}},
		{".markdown blockquote", []string{"border-left:2px solid var(--line)"}},
	} {
		t.Run(tc.selector, func(t *testing.T) {
			match := regexp.MustCompile(`(?:^|[{}])\s*` + regexp.QuoteMeta(tc.selector) + `\{([^{}]*)\}`).FindStringSubmatch(css)
			if len(match) != 2 {
				t.Fatalf("missing CSS rule %s", tc.selector)
			}
			requireConsoleText(t, match[1], tc.want...)
			if tc.selector != ".run-nested" && tc.selector != ".markdown blockquote" && strings.Contains(match[1], "border-left") {
				t.Fatalf("one-sided border in %s: %s", tc.selector, match[1])
			}
		})
	}
}

func TestConsoleNoThickSideBorders(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	rules := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	sides := regexp.MustCompile(`^border-(left|inline-start|right|top|bottom)(-width)?$`)
	pixels := regexp.MustCompile(`([0-9]*\.?[0-9]+)px`)
	for _, rule := range rules.FindAllStringSubmatch(css, -1) {
		selector := strings.TrimSpace(rule[1])
		if selector == ".markdown blockquote" || selector == ".run-nested" {
			continue
		}
		for _, declaration := range strings.Split(rule[2], ";") {
			name, value, ok := strings.Cut(declaration, ":")
			if !ok || !sides.MatchString(strings.TrimSpace(name)) {
				continue
			}
			for _, size := range pixels.FindAllStringSubmatch(value, -1) {
				width, err := strconv.ParseFloat(size[1], 64)
				if err != nil {
					t.Fatal(err)
				}
				if width >= 2 {
					t.Errorf("thick one-sided border in %s: %s", selector, declaration)
				}
			}
			if strings.Contains(value, "medium") || strings.Contains(value, "thick") {
				t.Errorf("thick one-sided border in %s: %s", selector, declaration)
			}
		}
	}
}
