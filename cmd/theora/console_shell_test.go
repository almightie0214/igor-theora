package main

import (
	"strings"
	"testing"
)

func readConsoleAsset(name string) (string, error) {
	data, err := consoleFiles.ReadFile("console/" + name)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func mustConsoleAsset(t *testing.T, name string) string {
	text, err := readConsoleAsset(name)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestConsoleAssetsOffline(t *testing.T) {
	t.Parallel()
	entries, err := consoleFiles.ReadDir("console")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no console assets")
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		text, err := readConsoleAsset(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		assertConsoleAssetOffline(t, entry.Name(), text)
	}
}

func assertConsoleAssetOffline(t *testing.T, name, text string) {
	lower := strings.ToLower(text)
	for _, banned := range []string{"http://", "https://", "@import"} {
		if strings.Contains(lower, banned) {
			t.Fatalf("%s contains %s", name, banned)
		}
	}
	if externalURLRef(name, text) {
		t.Fatalf("%s contains external url(", name)
	}
}

func externalURLRef(name, text string) bool {
	rest := strings.ToLower(text)
	// A script's URL constructor parses addresses; it is not a CSS resource
	// reference. Keep checking every other url( occurrence, including CSS
	// strings in scripts and URL( in stylesheets or HTML.
	if strings.HasSuffix(name, ".js") {
		rest = strings.ReplaceAll(rest, "new url(", "new url (")
	}
	for {
		at := strings.Index(rest, "url(")
		if at < 0 {
			return false
		}
		body := strings.TrimLeft(rest[at+4:], " \t\"'")
		if !strings.HasPrefix(body, "none") && !strings.HasPrefix(body, "#") {
			return true
		}
		rest = rest[at+4:]
	}
}

func TestConsoleAssetURLReferences(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		external   bool
	}{
		{"console.js", "const address=new URL(link.href,location.href);", false},
		{"console.js", "const address=new URL(link.href,location.href); const css='url(//example.test/font)';", true},
		{"console.css", "background:URL(//example.test/image)", true},
		{"console.css", "background:new URL(//example.test/image)", true},
		{"index.html", "<style>body{background:url(//example.test/image)}</style>", true},
		{"console.css", "fill:url(#icon)", false},
	} {
		if got := externalURLRef(tc.name, tc.text); got != tc.external {
			t.Fatalf("%s %q: external=%t, want %t", tc.name, tc.text, got, tc.external)
		}
	}
}

func TestConsoleThemeTokens(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	light := cssVars(cssDeclBlock(t, css, ":root{"))
	dark := cssVars(cssDeclBlock(t, css, ":root[data-theme=dark]{"))
	assertThemeValues(t, light, lightThemeTokens())
	assertThemeRedefined(t, light, dark)
	assertThemeValues(t, dark, darkThemeTokens())
	if !strings.Contains(css, `"Pretendard","Inter","Segoe UI","Malgun Gothic",system-ui`) {
		t.Fatal("missing body font stack")
	}
	if !strings.Contains(css, `"JetBrains Mono","Cascadia Mono",Consolas`) {
		t.Fatal("missing mono font stack")
	}
}

func cssDeclBlock(t *testing.T, css, start string) string {
	at := strings.Index(css, start)
	if at < 0 {
		t.Fatal("missing", start)
	}
	body := css[at+len(start):]
	end := strings.Index(body, "}")
	if end < 0 {
		t.Fatal("unclosed", start)
	}
	return body[:end]
}

func cssVars(block string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(block, ";") {
		name, value, ok := strings.Cut(part, ":")
		name = strings.TrimSpace(name)
		if !ok || !strings.HasPrefix(name, "--") {
			continue
		}
		out[name] = strings.TrimSpace(value)
	}
	return out
}

func lightThemeTokens() map[string]string {
	return map[string]string{
		"--bg": "#ffffff", "--bg-sub": "#f7f7f8", "--line": "#e6e6ea", "--text": "#1c1c1f",
		"--muted": "#8b8d98", "--accent": "#5b5bd6", "--select": "#eeeefc",
		"--pending-bg": "#f1f1f3", "--pending": "#8b8d98", "--ready-bg": "#e8f0fe", "--ready": "#3b7cf0",
		"--running-bg": "#efedfd", "--running": "#6e56cf", "--blocked-bg": "#fdeced", "--blocked": "#e5484d",
		"--done-bg": "#e8f6ee", "--done": "#2f9e5e", "--warn": "#f5a524",
	}
}

func darkThemeTokens() map[string]string {
	return map[string]string{
		"--bg": "#111113", "--bg-sub": "#18181b", "--line": "#2a2a30",
		"--text": "#ededef", "--muted": "#8b8d98", "--accent": "#7c7cf0",
	}
}

func assertThemeValues(t *testing.T, got, want map[string]string) {
	for name, value := range want {
		if got[name] != value {
			t.Fatalf("%s=%q want %q", name, got[name], value)
		}
	}
}

func assertThemeRedefined(t *testing.T, light, dark map[string]string) {
	for name := range light {
		if _, ok := dark[name]; !ok {
			t.Fatalf("dark theme does not redefine %s", name)
		}
	}
}

func TestConsoleShellMarkup(t *testing.T) {
	t.Parallel()
	html := mustConsoleAsset(t, "index.html")
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	js := mustConsoleAsset(t, "console.js")
	assertShellNav(t, html)
	assertShellChrome(t, html)
	assertShellIcons(t, html+views+css+js, views)
	assertShellMeasures(t, css, js)
	if !strings.Contains(js, `n.goal+'/'+n.task`) || !strings.Contains(js, `V.goalLabel(g,true)`) {
		t.Fatal("shell task address or goal label missing")
	}
}

func assertShellNav(t *testing.T, html string) {
	for _, menu := range []string{"프로젝트", "Task 보드", "완료", "사용량", "비교", "운영", "설정"} {
		if !strings.Contains(html, menu) {
			t.Fatal("missing menu", menu)
		}
	}
	for _, href := range []string{`href="/projects"`, `href="/tasks"`, `href="/done"`, `href="/usage">`, `href="/compare"`, `href="/ops"`, `href="/settings"`} {
		if !strings.Contains(html, href) {
			t.Fatal("missing", href)
		}
	}
}

func assertShellChrome(t *testing.T, html string) {
	if !strings.Contains(html, `id="collapse"`) || !strings.Contains(html, "사이드바 접기") {
		t.Fatal("collapse button")
	}
	if !strings.Contains(html, `id="quota-card"`) || !strings.Contains(html, "한도") {
		t.Fatal("quota card")
	}
	for _, name := range []string{"Blocked", "Running", "Ready", "Pending"} {
		if !strings.Contains(html, name) {
			t.Fatal("counter", name)
		}
	}
	if !strings.Contains(html, `href="/status"`) || !strings.Contains(html, "CLI status") || !strings.Contains(html, `target="_blank"`) {
		t.Fatal("CLI status")
	}
	if !strings.Contains(html, `id="bell"`) || !strings.Contains(html, "받은편지함") {
		t.Fatal("bell")
	}
	if strings.Contains(html, `id="release-chip"`) || !strings.Contains(html, `id="engine"`) {
		t.Fatal("release chip remains or engine is missing")
	}
}

func assertShellIcons(t *testing.T, assets, views string) {
	for _, icon := range []string{"◈", "▤", "▥", "⚙", "◐"} {
		if strings.Contains(assets, icon) {
			t.Fatal("character icon", icon)
		}
	}
	for _, name := range []string{"folder", "board", "check", "chart", "gear", "collapse", "moon", "bell", "expand", "close", "refresh"} {
		if !strings.Contains(views, name+":") {
			t.Fatal("missing icon", name)
		}
	}
	if !strings.Contains(views, `stroke="currentColor"`) || !strings.Contains(views, `width="16"`) || !strings.Contains(views, `stroke-width="1.5"`) {
		t.Fatal("icon stroke")
	}
}

func assertShellMeasures(t *testing.T, css, js string) {
	for _, part := range []string{"240px", "56px", "46px", "48%", "520px", "380px", "60vh", "1100px", "900px"} {
		if !strings.Contains(css, part) {
			t.Fatal("missing measure", part)
		}
	}
	if !strings.Contains(js, "볼 것이 없습니다") {
		t.Fatal("empty inbox")
	}
}

func TestConsoleShellFitsViewport(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	js := mustConsoleAsset(t, "console.js")
	assertHeaderKeepsInputs(t, css)
	assertCountsShrinkFirst(t, css)
	assertDetailStaysInView(t, css, js)
}

func assertHeaderKeepsInputs(t *testing.T, css string) {
	header := cssDeclBlock(t, css, "header{")
	if !strings.Contains(header, "height:46px") || !strings.Contains(header, "flex-wrap:nowrap") || !strings.Contains(header, "overflow-x:auto") {
		t.Fatal("header is not a single scrolling line")
	}
	if strings.Contains(header, "overflow:hidden") {
		t.Fatal("header clips goal select or search")
	}
	filters := cssDeclBlock(t, css, "#filters{")
	if strings.Contains(filters, "display:none") || !strings.Contains(filters, "flex:0 0 auto") {
		t.Fatal("filters can shrink away")
	}
	inputs := cssDeclBlock(t, css, "#goal-filter,#search{")
	if !strings.Contains(inputs, "min-width:8em") || !strings.Contains(inputs, "flex:0 0 auto") {
		t.Fatal("goal select or search can shrink to nothing")
	}
	for _, id := range []string{"#filters", "#goal-filter", "#search", "#bell", "#theme", "#engine-actions"} {
		assertControlStaysShown(t, css, id)
	}
	if !strings.Contains(css, `#theme,#bell,#engine-actions,header a[href="/status"]{flex:0 0 auto}`) {
		t.Fatal("theme, bell, engine actions, or CLI status can shrink away")
	}
}

func assertCountsShrinkFirst(t *testing.T, css string) {
	counts := cssDeclBlock(t, css, "#counts{")
	if !strings.Contains(counts, "min-width:0") || !strings.Contains(counts, "overflow:hidden") || !strings.Contains(counts, "flex:1 1 auto") {
		t.Fatal("counts are not the first shrink target")
	}
	if strings.Contains(css, "#counts{display:none") {
		t.Fatal("counts are removed instead of shrunk")
	}
	if !strings.Contains(css, "@container (max-width: 1040px){#counts .name{display:none}}") {
		t.Fatal("counter names do not drop before other controls")
	}
}

func assertControlStaysShown(t *testing.T, css, id string) {
	rest := css
	for {
		at := strings.Index(rest, id)
		if at < 0 {
			return
		}
		after := rest[at+len(id):]
		if after == "" {
			return
		}
		if after[0] == '{' || after[0] == ',' {
			end := strings.Index(after, "}")
			if end < 0 {
				t.Fatal("unclosed", id)
			}
			if strings.Contains(after[:end], "display:none") {
				t.Fatalf("narrow rule hides %s: %s", id, after[:end])
			}
		}
		rest = after
	}
}

func assertDetailStaysInView(t *testing.T, css, js string) {
	workspace := cssDeclBlock(t, css, "#workspace{")
	if !strings.Contains(workspace, "height:100vh") || !strings.Contains(workspace, "overflow:hidden") {
		t.Fatal("workspace grows with the table")
	}
	for _, start := range []string{"#stage{", "#content-wrap{", "#detail{"} {
		rule := cssDeclBlock(t, css, start)
		if !strings.Contains(rule, "min-height:0") || !strings.Contains(rule, "overflow:") {
			t.Fatal(start, "does not scroll inside the viewport")
		}
	}
	detail := cssDeclBlock(t, css, "#detail{")
	if strings.Contains(detail, "position:fixed") || strings.Contains(detail, "position:absolute") || !strings.Contains(detail, "width:48%") || !strings.Contains(detail, "min-width:520px") {
		t.Fatal("desktop detail is not a split panel")
	}
	narrow := cssDeclBlock(t, css, "@media (width < 900px){#detail,#page-detail{")
	if !strings.Contains(narrow, "position:absolute") || !strings.Contains(narrow, "min-width:0") {
		t.Fatal("narrow detail does not cover the body")
	}
	if !strings.Contains(js, "scrollTop=0") {
		t.Fatal("opening a task leaves the detail head above the viewport")
	}
}
