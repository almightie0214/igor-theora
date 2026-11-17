package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

type themeColor struct {
	r, g, b, a float64
}

func TestThemeContrast(t *testing.T) {
	testHome(t)
	data, err := console.AssetBytes(console.Files, "console.css")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("RuleScopes", checkThemeRuleScopes)
	shared, schemes, themes := themeRules(string(data))
	if len(themes) != 28 || len(shared) == 0 || len(schemes) != 2 {
		t.Fatalf("theme rules: %d themes, %d shared declarations, %d schemes", len(themes), len(shared), len(schemes))
	}
	for id, theme := range themes {
		t.Run(id, func(t *testing.T) {
			values := map[string]string{}
			scheme, ok := schemes[theme["color-scheme"]]
			if !ok {
				t.Fatalf("unknown color-scheme %q", theme["color-scheme"])
			}
			for _, layer := range []map[string]string{shared, scheme, theme} {
				for name, value := range layer {
					values[name] = value
				}
			}
			checkThemeContrast(t, values)
			checkThemePartContrast(t, values)
		})
	}
	// Known channel results keep the CSS evaluator independent of the palettes.
	for _, row := range []struct {
		expr string
		want themeColor
	}{
		{"color-mix(in srgb, #ff0000 25%, #0000ff)", themeColor{.25, 0, .75, 1}},
		{"color-mix(in srgb, #ff0000, #0000ff 25%)", themeColor{.75, 0, .25, 1}},
		{"color-mix(in srgb, rgba(255,0,0,.5) 50%, transparent)", themeColor{1, 0, 0, .25}},
	} {
		got := themeValue(t, nil, row.expr, nil)
		if math.Abs(got.r-row.want.r)+math.Abs(got.g-row.want.g)+math.Abs(got.b-row.want.b)+math.Abs(got.a-row.want.a) > 1e-12 {
			t.Errorf("%s = %+v, want %+v", row.expr, got, row.want)
		}
	}
}

func themeRules(css string) (map[string]string, map[string]map[string]string, map[string]map[string]string) {
	css = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	blocks := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	selector := regexp.MustCompile(`^(?::root,)?\[data-(theme|scheme)=([\w-]+)\]$`)
	shared := map[string]string{}
	schemes, themes := map[string]map[string]string{}, map[string]map[string]string{}
	for _, block := range blocks {
		scope := strings.TrimSpace(block[1])
		values := shared
		if scope != ":root,[data-theme]" {
			match := selector.FindStringSubmatch(scope)
			if match == nil {
				continue
			}
			group := themes
			if match[1] == "scheme" {
				group = schemes
			}
			if group[match[2]] == nil {
				group[match[2]] = map[string]string{}
			}
			values = group[match[2]]
		}
		for name, value := range themeDeclarations(block[2]) {
			values[name] = value
		}
	}
	return shared, schemes, themes
}

func checkThemeRuleScopes(t *testing.T) {
	for _, scope := range []string{":root,[data-theme]", "[data-scheme=light]", "[data-theme=light]", ":root,[data-theme=light]"} {
		t.Run(scope, func(t *testing.T) {
			css := scope + "{--keep:#123456;--replace:#111111}" + scope + "{--replace:#222222;--duplicate:#333333;--duplicate:#444444}"
			css += "html[data-scheme=light]{--keep:bad;--extra:bad}"
			css += ".preview [data-theme=light]{--keep:bad;--extra:bad}"
			css += "[data-theme=light]:hover{--keep:bad;--extra:bad}"
			css += "/* [data-theme=comment]{--keep:bad} */"
			shared, schemes, themes := themeRules(css)
			values := shared
			if strings.Contains(scope, "data-scheme=") {
				values = schemes["light"]
			} else if strings.Contains(scope, "data-theme=light") {
				values = themes["light"]
			}
			if len(values) != 3 || values["--keep"] != "#123456" || values["--replace"] != "#222222" || values["--duplicate"] != "#444444" {
				t.Fatalf("scope declarations = %v", values)
			}
			if len(schemes)+len(themes) > 1 {
				t.Fatalf("partial selectors collected: schemes %v, themes %v", schemes, themes)
			}
		})
	}
}

func themeDeclarations(body string) map[string]string {
	values := map[string]string{}
	for _, declaration := range strings.Split(body, ";") {
		name, value, ok := strings.Cut(declaration, ":")
		if ok {
			values[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return values
}

func checkThemeContrast(t *testing.T, values map[string]string) {
	color := func(name string) themeColor {
		return themeValue(t, values, "var("+name+")", nil)
	}
	check := func(ink string, surface themeColor, label string, minimum float64) {
		ratio := themeRatio(themeOver(color(ink), surface), surface)
		if ratio < minimum {
			t.Errorf("%s on %s: %.9f < %.1f", ink, label, ratio, minimum)
		}
	}
	for _, base := range []string{"--bg", "--bg-sub"} {
		surface := color(base)
		if surface.a != 1 {
			t.Fatalf("%s must be opaque", base)
		}
		for _, ink := range []string{"--muted", "--danger-text", "--add-text", "--del-text"} {
			check(ink, surface, base, 4.5)
		}
		check("--line-strong", surface, base, 3)
		for _, state := range []string{"pending", "ready", "running", "blocked", "done", "warn"} {
			check("--"+state+"-icon", surface, base, 3)
			// Resolve each status background too, including those without a contrast bound.
			color("--" + state + "-bg")
		}
		for _, overlay := range []string{"", "--bg-hover", "--bg-active", "--accent-soft"} {
			face, label := surface, base
			if overlay != "" {
				face, label = themeOver(color(overlay), surface), overlay+" over "+base
			}
			for _, ink := range []string{"--text", "--text-sub", "--accent-text"} {
				check(ink, face, label, 4.5)
			}
			check("--accent-ring", face, label, 3)
		}
	}
	for _, ink := range []string{"--text", "--text-sub", "--muted"} {
		check(ink, color("--bg-group"), "--bg-group", 4.5)
	}
	for _, fill := range []string{"--accent-fill", "--danger-fill"} {
		check("--on-accent", color(fill), fill, 4.5)
	}
	// Badge ink sits on its state background, which is itself layered on each face.
	faces := []struct {
		face  themeColor
		label string
	}{
		{color("--bg"), "--bg"},
		{color("--bg-sub"), "--bg-sub"},
		{themeOver(color("--accent-soft"), color("--bg")), "--accent-soft over --bg"},
	}
	for _, badge := range faces {
		for _, state := range []string{"pending", "ready", "running", "blocked", "done", "warn"} {
			check("--"+state+"-label", themeOver(color("--"+state+"-bg"), badge.face), state+" badge on "+badge.label, 4.5)
		}
	}
}

func checkThemePartContrast(t *testing.T, values map[string]string) {
	color := func(name string) themeColor {
		return themeValue(t, values, "var("+name+")", nil)
	}
	faces := map[string]themeColor{}
	for _, base := range []string{"--bg", "--bg-sub"} {
		for _, overlay := range []string{"", "--bg-hover", "--bg-active", "--accent-soft"} {
			face := color(base)
			if overlay != "" {
				face = themeOver(color(overlay), face)
			}
			faces[base+overlay] = face
		}
	}
	check := func(ink, label string, face themeColor, minimum float64) {
		ratio := themeRatio(themeOver(color(ink), face), face)
		if ratio < minimum {
			t.Errorf("%s on %s: %.9f < %.1f", ink, label, ratio, minimum)
		}
	}
	for _, row := range []struct {
		parts   string
		overlay string
		minimum float64
	}{
		{"link-text nav-on-text tab-on-text tab-accent-text until-text priority-on-text menu-on-text chat-on-text label-on-text quota-account-on-text", "all", 4.5},
		{"segment-on-text", "active", 4.5},
		{"danger-text-text halt-text diff-add-text diff-del-text quota-reset-text log-ok-text log-error-text", "", 4.5},
		{"table-head-meta-text", "sub", 4.5},
		{"input-line", "", 3},
		{"selected-row-line nav-on-line chat-on-line quota-account-on-line graph-selected-line folder-on-line", "all", 3},
		{"state-icon-pending-icon state-icon-ready-icon state-icon-running-icon state-icon-blocked-icon state-icon-done-icon state-icon-warn-icon", "", 3},
	} {
		for _, part := range strings.Fields(row.parts) {
			ink := "--p-" + part
			for label, face := range faces {
				if themePartFace(label, row.overlay) {
					check(ink, label, face, row.minimum)
				}
			}
		}
	}
	for _, part := range []string{"primary", "danger", "popover", "dialog", "toast", "segment-on", "graph-node"} {
		ink, bg := "--p-"+part+"-text", "--p-"+part+"-bg"
		check(ink, bg, color(bg), 4.5)
	}
	for _, state := range []string{"pending", "ready", "running", "blocked", "done", "warn"} {
		bg, ink := "--p-badge-"+state+"-bg", "--p-badge-"+state+"-text"
		for _, label := range []string{"--bg", "--bg-sub", "--bg--accent-soft"} {
			check(ink, bg+" over "+label, themeOver(color(bg), faces[label]), 4.5)
		}
	}
}

func themePartFace(label, overlay string) bool {
	if overlay == "active" {
		return strings.HasSuffix(label, "--bg-active")
	}
	return overlay == "all" || label == "--bg-sub" || overlay == "" && label == "--bg"
}

func themeValue(t *testing.T, values map[string]string, expr string, trail []string) themeColor {
	expr = strings.TrimSpace(expr)
	if strings.HasPrefix(expr, "var(") && strings.HasSuffix(expr, ")") {
		name := expr[4 : len(expr)-1]
		for _, prior := range trail {
			if name == prior {
				t.Fatalf("cyclic color: %v -> %s", trail, name)
			}
		}
		value, ok := values[name]
		if !ok {
			t.Fatalf("missing color %s", name)
		}
		return themeValue(t, values, value, append(trail, name))
	}
	if strings.HasPrefix(expr, "color-mix(") && strings.HasSuffix(expr, ")") {
		return themeMix(t, values, expr, trail)
	}
	return themeLiteral(t, expr)
}

func themeMix(t *testing.T, values map[string]string, expr string, trail []string) themeColor {
	parts := themeArguments(expr[10 : len(expr)-1])
	if len(parts) != 3 || parts[0] != "in srgb" {
		t.Fatalf("unsupported mix %q", expr)
	}
	a, p := themeMixPart(t, values, parts[1], trail)
	b, q := themeMixPart(t, values, parts[2], trail)
	if p < 0 && q < 0 {
		p, q = .5, .5
	} else if p < 0 {
		p = 1 - q
	} else if q < 0 {
		q = 1 - p
	}
	if p < 0 || q < 0 || p+q == 0 {
		t.Fatalf("invalid mix weights %q", expr)
	}
	// CSS mixes premultiplied sRGB channels; transparent must not darken the ink.
	sum := p + q
	p, q = p/sum, q/sum
	alpha := a.a*p + b.a*q
	if alpha == 0 {
		return themeColor{}
	}
	return themeColor{(a.r*a.a*p + b.r*b.a*q) / alpha, (a.g*a.a*p + b.g*b.a*q) / alpha, (a.b*a.a*p + b.b*b.a*q) / alpha, alpha * math.Min(sum, 1)}
}

func themeArguments(expr string) []string {
	var parts []string
	depth, start := 0, 0
	for i, ch := range expr {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(expr[start:i]))
				start = i + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(expr[start:]))
}

func themeMixPart(t *testing.T, values map[string]string, part string, trail []string) (themeColor, float64) {
	weight := -1.0
	match := regexp.MustCompile(`^(.+)\s+(var\(--[\w-]+\)|[\d.]+%)$`).FindStringSubmatch(part)
	if match != nil {
		expr := match[2]
		if strings.HasPrefix(expr, "var(") {
			name := strings.TrimSuffix(strings.TrimPrefix(expr, "var("), ")")
			expr = values[name]
		}
		if !strings.HasSuffix(expr, "%") {
			t.Fatalf("invalid mix percentage %q", part)
		}
		weight = themeNumber(t, strings.TrimSuffix(expr, "%")) / 100
		if weight < 0 || weight > 1 {
			t.Fatalf("mix percentage outside 0..100: %s", part)
		}
		part = strings.TrimSpace(match[1])
	}
	return themeValue(t, values, part, trail), weight
}

func themeLiteral(t *testing.T, expr string) themeColor {
	if expr == "transparent" {
		return themeColor{}
	}
	if strings.HasPrefix(expr, "#") {
		hex := expr[1:]
		if len(hex) == 3 {
			hex = strings.Repeat(hex[:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:], 2)
		}
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil || len(hex) != 6 {
			t.Fatalf("invalid hex color %q", expr)
		}
		return themeColor{float64(n>>16) / 255, float64(n>>8&255) / 255, float64(n&255) / 255, 1}
	}
	if strings.HasPrefix(expr, "rgba(") && strings.HasSuffix(expr, ")") {
		parts := themeArguments(expr[5 : len(expr)-1])
		if len(parts) != 4 {
			t.Fatalf("invalid rgba %q", expr)
		}
		return themeColor{themeNumber(t, parts[0]) / 255, themeNumber(t, parts[1]) / 255, themeNumber(t, parts[2]) / 255, themeNumber(t, parts[3])}
	}
	t.Fatalf("unsupported color %q", expr)
	return themeColor{}
}

func themeNumber(t *testing.T, value string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		t.Fatalf("invalid color number %q", value)
	}
	return n
}

func themeOver(ink, base themeColor) themeColor {
	alpha := ink.a + base.a*(1-ink.a)
	if alpha == 0 {
		return themeColor{}
	}
	return themeColor{(ink.r*ink.a + base.r*base.a*(1-ink.a)) / alpha, (ink.g*ink.a + base.g*base.a*(1-ink.a)) / alpha, (ink.b*ink.a + base.b*base.a*(1-ink.a)) / alpha, alpha}
}

func themeRatio(a, b themeColor) float64 {
	lum := func(c themeColor) float64 {
		channel := func(v float64) float64 {
			if v <= .04045 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*channel(c.r) + .7152*channel(c.g) + .0722*channel(c.b)
	}
	x, y := lum(a), lum(b)
	return (math.Max(x, y) + .05) / (math.Min(x, y) + .05)
}
