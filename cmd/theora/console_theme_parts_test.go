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
	vendor, err := console.Files.ReadFile("webawesome/3.14.0/chunks/chunk.K5Q2EBKV.js")
	if err != nil {
		t.Fatal(err)
	}
	wa, err := themePartWAColors(string(palette), string(vendor))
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
		if err := themePartScope(file.Name(), string(css), colors, wa); err != nil {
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
	t.Run("StateScope", func(t *testing.T) { checkThemePartScopes(t, colors, wa) })
	t.Run("WABindings", func(t *testing.T) { checkThemePartWABindings(t, string(palette), string(vendor)) })
}

func checkThemePartScopes(t *testing.T, colors, wa map[string]bool) {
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
		{"WA active", "02-base.css", "wa-button::part(base):active{background-color:var(--wa-color-neutral-fill-normal)}", ""},
		{"WA state function", "02-base.css", "wa-button::part(base):is(:hover,:active){background:var(--wa-color-fill-loud,var(--wa-color-neutral-fill-loud))}", ""},
		{"WA state list", "02-base.css", "wa-button::part(base):hover,wa-button::part(base):active{background:var(--wa-color-brand-fill-loud)}", ""},
		{"WA danger", "02-base.css", "wa-button[variant=danger]::part(base):hover{background:var(--wa-color-danger-fill-loud)}", ""},
		{"WA native", "02-base.css", "button:hover{background:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA mixed", "02-base.css", "wa-button::part(base):is(:hover,:active),button:active{background:var(--wa-color-fill-loud)}", "button:active"},
		{"WA other part", "02-base.css", "wa-button::part(label):hover{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA other component", "02-base.css", "wa-input::part(base):hover{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA outside file", "54-dialogs.css", "wa-button::part(base):hover{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA no state", "02-base.css", "wa-button::part(base){color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA other state", "02-base.css", "wa-button::part(base):focus{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA undefined", "02-base.css", "wa-button::part(base):hover{color:var(--wa-color-absent)}", "--wa-color-absent"},
		{"WA dimension", "02-base.css", "wa-button::part(base):hover{color:var(--wa-font-size-m)}", "--wa-font-size-m"},
		{"WA unconnected variant", "02-base.css", "wa-button[variant=success]::part(base):hover{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA unconnected variant name", "02-base.css", "wa-button[variant=accent]::part(base):hover{color:var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA shorthand scope", "02-base.css", "button:hover{border:1px solid var(--wa-color-fill-loud)}", "--wa-color-fill-loud"},
		{"WA unconnected alias", "02-base.css", "wa-button::part(base):hover{color:var(--wa-color-success-fill-loud)}", "--wa-color-success-fill-loud"},
		{"WA forbidden fallback", "02-base.css", "wa-button::part(base):hover{color:var(--wa-color-fill-loud,var(--accent-text))}", "--accent-text"},
		{"WA mixed native alias", "02-base.css", "wa-button::part(base):hover,button:hover{color:var(--wa-color-neutral-fill-loud)}", "button:hover"},
	} {
		t.Run(row.name, func(t *testing.T) {
			err := themePartScope(row.file, row.css, colors, wa)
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

func themePartWAColors(palette, vendor string) (map[string]bool, error) {
	shared, _, _ := themeRules(palette)
	colors := themePartColors(palette)
	wa := map[string]bool{}
	for name, target := range map[string]string{
		"--wa-color-neutral-fill-normal": "--bg-active",
		"--wa-color-neutral-fill-loud":   "--text",
		"--wa-color-brand-fill-loud":     "--accent-fill",
		"--wa-color-danger-fill-loud":    "--danger-fill",
	} {
		if shared[name] != "var("+target+")" || !colors[target] {
			return nil, fmt.Errorf("invalid WA binding %s: %s", name, shared[name])
		}
		wa[name] = true
	}
	blocks := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(vendor, -1)
	for _, variant := range []string{"neutral", "brand", "danger"} {
		connected := false
		for _, block := range blocks {
			for _, selector := range themeArguments(block[1]) {
				if selector == ":host([variant='"+variant+"'])" {
					connected = themeDeclarations(block[2])["--wa-color-fill-loud"] == "var(--wa-color-"+variant+"-fill-loud)"
				}
			}
		}
		if !connected {
			return nil, fmt.Errorf("invalid WA variant binding %s", variant)
		}
	}
	wa["--wa-color-fill-loud"] = true
	return wa, nil
}

func checkThemePartWABindings(t *testing.T, palette, vendor string) {
	for _, row := range []struct {
		name, old, replacement, want string
		vendor                       bool
	}{
		{"undefined", "--wa-color-neutral-fill-normal:var(--bg-active)", "--wa-color-unused:var(--bg-active)", "--wa-color-neutral-fill-normal", false},
		{"dimension", "--wa-color-neutral-fill-normal:var(--bg-active)", "--wa-color-neutral-fill-normal:var(--fs-xs)", "--wa-color-neutral-fill-normal", false},
		{"literal", "--wa-color-neutral-fill-loud:var(--text)", "--wa-color-neutral-fill-loud:#ffffff", "--wa-color-neutral-fill-loud", false},
		{"brand target", "--wa-color-brand-fill-loud:var(--accent-fill)", "--wa-color-brand-fill-loud:var(--text)", "--wa-color-brand-fill-loud", false},
		{"danger target", "--wa-color-danger-fill-loud:var(--danger-fill)", "--wa-color-danger-fill-loud:var(--text)", "--wa-color-danger-fill-loud", false},
		{"neutral miswire", "--wa-color-fill-loud: var(--wa-color-neutral-fill-loud)", "--wa-color-fill-loud: var(--wa-color-brand-fill-loud)", "variant binding neutral", true},
		{"brand miswire", "--wa-color-fill-loud: var(--wa-color-brand-fill-loud)", "--wa-color-fill-loud: var(--wa-color-success-fill-loud)", "variant binding brand", true},
		{"danger missing", "--wa-color-fill-loud: var(--wa-color-danger-fill-loud)", "--wa-color-unused: var(--wa-color-danger-fill-loud)", "variant binding danger", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			p, v := palette, vendor
			if row.vendor {
				v = strings.Replace(v, row.old, row.replacement, 1)
			} else {
				p = strings.Replace(p, row.old, row.replacement, 1)
			}
			if p == palette && v == vendor {
				t.Fatal("binding mutation did not change source")
			}
			_, err := themePartWAColors(p, v)
			if err == nil || !strings.Contains(err.Error(), row.want) {
				t.Fatalf("error = %v, want %q", err, row.want)
			}
		})
	}
}

func themePartReferences(file, selector, body string, colors, shared, wa map[string]bool) error {
	state := regexp.MustCompile(`^wa-button(?:\[variant=(?:neutral|brand|danger)\]|\[appearance=accent\]|:not\(\[appearance=accent\]\)|:not\(\[loading\]\)|:not\(:state\(disabled\)\))*::part\(base\)(?::not\(:disabled\))?(?::hover|:active|:is\(:hover,\s*:active\))$`)
	refs := regexp.MustCompile(`var\(\s*(--[\w-]+)`)
	for property, value := range themeDeclarations(body) {
		colorProperty := property == "color" || property == "background" || strings.HasSuffix(property, "-color")
		for _, ref := range refs.FindAllStringSubmatch(value, -1) {
			name := ref[1]
			if strings.HasPrefix(name, "--wa-color-") || strings.HasPrefix(name, "--wa-") && colorProperty {
				if file != "02-base.css" || !state.MatchString(selector) || !wa[name] {
					return fmt.Errorf("%s directly reads invalid WA color %s", selector, name)
				}
			}
			if colors[name] && !shared[name] {
				return fmt.Errorf("%s directly reads %s", selector, name)
			}
		}
	}
	return nil
}

func themePartColors(css string) map[string]bool {
	colors := map[string]bool{}
	blocks := regexp.MustCompile(`(?:\:root,\[data-theme\]|(?:\:root,)?\[data-(?:theme|scheme)=[\w-]+\])\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	colorValue := regexp.MustCompile(`^(?:#[\da-fA-F]{3,8}$|rgba?\(|color-mix\(|var\(--)`)
	for _, block := range blocks {
		for name, value := range themeDeclarations(block[1]) {
			if strings.HasPrefix(name, "--") && !strings.HasPrefix(name, "--p-") && !strings.HasPrefix(name, "--wa-") && colorValue.MatchString(value) {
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

func themePartScope(file, css string, colors, wa map[string]bool) error {
	if file == "01-parts.css" || file == "58-theme-edit.css" {
		return nil
	}
	css = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	blocks := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	definition := regexp.MustCompile(`^(?::root|\[data-(?:theme|scheme)(?:=[^\]]+)?\])$`)
	card := regexp.MustCompile(`^(?:#theme-menu\s+\.theme-card|\.theme-(?:mock|run|log|read|note|actions|primary|link))(?:$|[\s:.#\[])`)
	shared := map[string]bool{"--bg": true, "--text": true, "--text-sub": true, "--muted": true, "--line": true, "--bg-hover": true, "--accent-ring": true}
	for _, block := range blocks {
		for _, selector := range themeArguments(block[1]) {
			selector = strings.TrimSpace(selector)
			if definition.MatchString(selector) || file == "48-toolbar.css" && card.MatchString(selector) {
				continue
			}
			if err := themePartReferences(file, selector, block[2], colors, shared, wa); err != nil {
				return err
			}
		}
	}
	return nil
}
