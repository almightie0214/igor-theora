package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestThemeParts(t *testing.T) {
	data, err := consoleAssetBytes(consoleFiles, "console.css")
	if err != nil {
		t.Fatal(err)
	}
	parts, err := consoleFiles.ReadFile("console/console.css.d/01-parts.css")
	if err != nil {
		t.Fatal(err)
	}
	palette, err := consoleFiles.ReadFile("console/console.css.d/00-tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	colors := themePartColors(string(palette))
	if err := themePartCheck(string(parts), string(data), colors); err != nil {
		t.Error(err)
	}
	for _, row := range []struct {
		name, defaults, css, want string
	}{
		{"allowed defaults", ":root,[data-theme]{--p-test-bg:var(--bg);--p-track-bg:transparent;--p-backdrop-bg:rgb(0 0 0 / .32)}", "a{color:var(--p-test-bg)}", ""},
		{"commented reference", ":root,[data-theme]{--p-test-bg:var(--bg)}", "/* a{color:var(--p-absent-text)} */", ""},
		{"missing reference", ":root,[data-theme]{--p-test-bg:var(--bg)}", "a{color:var(--p-absent-text)}", "missing default --p-absent-text"},
		{"dimension target", ":root,[data-theme]{--p-test-bg:var(--fs-xs)}", "", "invalid default --p-test-bg"},
		{"part target", ":root,[data-theme]{--p-test-bg:var(--p-other-bg)}", "", "invalid default --p-test-bg"},
		{"arbitrary literal", ":root,[data-theme]{--p-test-bg:#ffffff}", "", "invalid default --p-test-bg"},
		{"split blocks", ":root{--p-test-bg:var(--bg)}[data-theme]{--p-test-bg:var(--bg)}", "", "one :root,[data-theme] block"},
	} {
		t.Run(row.name, func(t *testing.T) {
			err := themePartCheck(row.defaults, row.css, colors)
			if row.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), row.want) {
				t.Fatalf("error = %v, want %q", err, row.want)
			}
		})
	}
}

func themePartColors(css string) map[string]bool {
	colors := map[string]bool{}
	blocks := regexp.MustCompile(`(?:\:root,\[data-theme\]|(?:\:root,)?\[data-(?:theme|scheme)=[\w-]+\])\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	colorValue := regexp.MustCompile(`^(?:#[\da-fA-F]{3,8}$|rgba?\(|color-mix\(|var\(--)`)
	for _, block := range blocks {
		for name, value := range themeDeclarations(block[1]) {
			if strings.HasPrefix(name, "--") && !strings.HasPrefix(name, "--p-") && colorValue.MatchString(value) {
				colors[name] = true
			}
		}
	}
	return colors
}

func themePartCheck(defaults, css string, colors map[string]bool) error {
	comments := regexp.MustCompile(`(?s)/\*.*?\*/`)
	defaults = comments.ReplaceAllString(defaults, "")
	css = comments.ReplaceAllString(css, "")
	block := regexp.MustCompile(`^\s*:root\s*,\s*\[data-theme\]\s*\{([^{}]*)\}\s*$`).FindStringSubmatch(defaults)
	if block == nil {
		return fmt.Errorf("part defaults must use one :root,[data-theme] block")
	}
	values := themeDeclarations(block[1])
	if len(values) == 0 {
		return fmt.Errorf("part default block is empty")
	}
	alias := regexp.MustCompile(`^var\((--[\w-]+)\)$`)
	for name, value := range values {
		if !strings.HasPrefix(name, "--p-") {
			return fmt.Errorf("not a part default: %s", name)
		}
		if value == "transparent" || value == "rgb(0 0 0 / .32)" {
			continue
		}
		match := alias.FindStringSubmatch(value)
		if match == nil || !colors[match[1]] {
			return fmt.Errorf("invalid default %s: %s", name, value)
		}
	}
	for _, ref := range regexp.MustCompile(`var\(\s*(--p-[\w-]+)`).FindAllStringSubmatch(css, -1) {
		if _, ok := values[ref[1]]; !ok {
			return fmt.Errorf("missing default %s", ref[1])
		}
	}
	return nil
}
