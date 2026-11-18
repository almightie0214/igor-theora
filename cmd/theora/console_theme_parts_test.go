package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestThemeParts(t *testing.T) {
	data, err := console.AssetBytes(console.Files, "console.css")
	if err != nil {
		t.Fatal(err)
	}
	parts, err := console.Files.ReadFile("console.css.d/01-parts.css")
	if err != nil {
		t.Fatal(err)
	}
	palette, err := console.Files.ReadFile("console.css.d/00-tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	colors := themePartColors(string(palette))
	if err := themePartCheck(string(parts), string(data), colors); err != nil {
		t.Error(err)
	}
	files, err := console.Files.ReadDir("console.css.d")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".css") {
			continue
		}
		css, err := console.Files.ReadFile("console.css.d/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		if err := themePartScope(file.Name(), string(css), colors); err != nil {
			t.Errorf("%s: %v", file.Name(), err)
		}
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
	for _, row := range []struct {
		name, file, css, want string
	}{
		{"shared parts", "02-base.css", "a{color:var(--text);background:var(--bg);border-color:var(--line);outline-color:var(--accent-ring)}b{color:var(--text-sub);background:var(--bg-hover)}small{color:var(--muted)}", ""},
		{"noncolor values", "02-base.css", "a{font-size:var(--fs-xs);box-shadow:var(--shadow-pop);color:var(--p-link-text)}", ""},
		{"direct color", "54-dialogs.css", "dialog{border-color:var( --line-strong )}", "--line-strong"},
		{"nested rule", "52-touch.css", "@media (width < 689px){@container (width < 500px){a{background:var(--accent-soft)}}}", "--accent-soft"},
		{"fallback color", "02-base.css", "a{color:var(--p-link-text,var(--accent-text))}", "--accent-text"},
		{"definitions", "00-tokens.css", ":root,[data-theme]{--tone:var(--accent)}[data-theme=dark]{--tone:var(--accent)}[data-scheme=light]{--tone:var(--accent)}", ""},
		{"mixed definition", "00-tokens.css", ":root,a{color:var(--accent)}", "--accent"},
		{"part defaults file", "01-parts.css", ".part{color:var(--accent)}", ""},
		{"editor", "58-theme-edit.css", ".theme-palette{background:var(--accent-soft)}", ""},
		{"card samples", "48-toolbar.css", "#theme-menu .theme-card:hover,.theme-mock,.theme-run,.theme-log,.theme-read,.theme-note,.theme-actions,.theme-primary,.theme-link{color:var(--accent)}", ""},
		{"card surface", "48-toolbar.css", "#theme-menu{background:var(--accent-soft)}", "--accent-soft"},
		{"mixed card rule", "48-toolbar.css", ".theme-mock,#bottom-menu{color:var(--accent)}", "--accent"},
		{"card outside file", "54-dialogs.css", ".theme-mock{color:var(--accent)}", "--accent"},
		{"card name boundary", "48-toolbar.css", ".theme-mock-extra{color:var(--accent)}", "--accent"},
		{"commented color", "02-base.css", "/* a{color:var(--accent)} */a{color:var(--text)}", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			err := themePartScope(row.file, row.css, colors)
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

func themePartScope(file, css string, colors map[string]bool) error {
	if file == "01-parts.css" || file == "58-theme-edit.css" {
		return nil
	}
	css = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	blocks := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	definition := regexp.MustCompile(`^(?::root|\[data-(?:theme|scheme)(?:=[^\]]+)?\])$`)
	card := regexp.MustCompile(`^(?:#theme-menu\s+\.theme-card|\.theme-(?:mock|run|log|read|note|actions|primary|link))(?:$|[\s:.#\[])`)
	refs := regexp.MustCompile(`var\(\s*(--[\w-]+)`)
	shared := map[string]bool{"--bg": true, "--text": true, "--text-sub": true, "--muted": true, "--line": true, "--bg-hover": true, "--accent-ring": true}
	for _, block := range blocks {
		for _, selector := range strings.Split(block[1], ",") {
			selector = strings.TrimSpace(selector)
			if definition.MatchString(selector) || file == "48-toolbar.css" && card.MatchString(selector) {
				continue
			}
			for _, ref := range refs.FindAllStringSubmatch(block[2], -1) {
				if colors[ref[1]] && !shared[ref[1]] {
					return fmt.Errorf("%s directly reads %s", selector, ref[1])
				}
			}
		}
	}
	return nil
}
