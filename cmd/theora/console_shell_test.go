package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
		// The fixed vendor bytes and license contain attribution URLs, not
		// console loading references. TestConsoleGraphRouteAsset pins both assets.
		if entry.IsDir() || entry.Name() == "elk.bundled.js" || entry.Name() == "elk-license.txt" {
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
	if !strings.Contains(css, `Pretendard,system-ui,"Malgun Gothic",sans-serif`) {
		t.Fatal("missing body font stack")
	}
	if !strings.Contains(css, `"JetBrains Mono",Consolas`) {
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
		"--muted": "#6f717c", "--accent": "#5b5bd6", "--accent-soft": "#eeeefc",
		"--pending-bg": "#f1f1f3", "--pending": "#8b8d98", "--ready-bg": "#e8f0fe", "--ready": "#3b7cf0",
		"--running-bg": "#e2f5f7", "--running": "#0e9bb0", "--blocked-bg": "#fdeced", "--blocked": "#e5484d",
		"--done-bg": "#e8f6ee", "--done": "#2f9e5e", "--warn": "#d98a0b",
	}
}

func darkThemeTokens() map[string]string {
	return map[string]string{
		"--bg": "#0f1011", "--bg-sub": "#151618", "--line": "#23252a",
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
	for name := range lightThemeTokens() {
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
	if !strings.Contains(js, `n.goal+'/'+n.task`) || !strings.Contains(views, `goalLabel(g,true)`) {
		t.Fatal("shell task address or goal label missing")
	}
}

func assertShellNav(t *testing.T, html string) {
	for _, menu := range []string{"프로젝트", "Task 보드", "완료", "사용량", "비교", "설정"} {
		if !strings.Contains(html, menu) {
			t.Fatal("missing menu", menu)
		}
	}
	for _, href := range []string{`href="/projects"`, `href="/tasks"`, `href="/done"`, `href="/usage">`, `href="/compare"`, `href="/settings"`} {
		if !strings.Contains(html, href) {
			t.Fatal("missing", href)
		}
	}
}

func TestConsolePanelHead(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("panel navigation JS requires node:", err)
	}
	cmd := exec.Command(node, "console_panel_head_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_panel_head_test.mjs", "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConsolePanelNavStyles(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, cssDeclBlock(t, css, "#page-detail>.detail-toolbar{"), "float:right")
	requireConsoleText(t, cssDeclBlock(t, css, ".detail-toolbar{"), "display:flex", "justify-content:flex-end", "gap:6px")
	requireConsoleText(t, cssDeclBlock(t, css, "#detail{"), "display:flex", "flex-direction:column")
	wide := consoleTextSection(t, css, "@media (width >= 900px){", "}}")
	requireConsoleText(t, wide, ".settings-nav{position:sticky;top:0;align-self:start")
	narrow := consoleTextSection(t, css, "@media (width < 900px){", ".settings-body{")
	requireConsoleText(t, narrow, ".settings-nav{flex-direction:row", "flex-wrap:wrap")
	requireConsoleText(t, cssDeclBlock(t, css, ".project-table td:first-child>small{"), "display:block", "color:var(--muted)")
	requireConsoleText(t, cssDeclBlock(t, css, ".goal-title{"), "border:0", "background:transparent", "text-decoration:none")
}

func assertShellChrome(t *testing.T, html string) {
	requireConsoleText(t, html, `id="collapse"`, "사이드바 접기")
	requireConsoleText(t, html, `aria-expanded="true" aria-controls="sidebar"`)
	if strings.Contains(html, `id="user"`) || strings.Contains(html, "로컬 사용자") {
		t.Fatal("local user footer remains")
	}
	if !strings.Contains(html, `id="quota-card"`) || !strings.Contains(html, "한도") {
		t.Fatal("quota card")
	}
	for _, name := range []string{"Blocked", "Running", "Ready", "Pending"} {
		if !strings.Contains(html, name) {
			t.Fatal("counter", name)
		}
	}
	if strings.Contains(html, `href="/status"`) || strings.Contains(html, "CLI status") {
		t.Fatal("CLI status remains")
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
	for _, name := range []string{"folder", "board", "check", "chart", "settings", "panel", "collapse", "moon", "bell", "expand", "x", "refresh"} {
		if !strings.Contains(views, name+":") {
			t.Fatal("missing icon", name)
		}
	}
	if !strings.Contains(views, `stroke="currentColor"`) || !strings.Contains(views, `width="16"`) || !strings.Contains(views, `stroke-width="2.25"`) {
		t.Fatal("icon stroke")
	}
}

func assertShellMeasures(t *testing.T, css, js string) {
	for _, part := range []string{"240px", "56px", "46px", "48%", "520px", "380px", "60vh", "900px"} {
		if !strings.Contains(css, part) {
			t.Fatal("missing measure", part)
		}
	}
	if !strings.Contains(js, "(width < 1100px)") {
		t.Fatal("missing automatic sidebar fold breakpoint")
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
	if !strings.Contains(header, "min-height:46px") || !strings.Contains(header, "flex-wrap:wrap") || !strings.Contains(header, "overflow:auto") {
		t.Fatal("header must grow with wrapped inputs and scroll on short viewports")
	}
	for _, clipped := range []string{";height:46px", "max-height:46px", "overflow-y:hidden", "overflow:hidden"} {
		if strings.Contains(header, clipped) {
			t.Fatal("header clips wrapped controls", clipped)
		}
	}
	filters := cssDeclBlock(t, css, "#filters{")
	requireConsoleText(t, filters, "position:sticky", "top:0", "z-index:2", "background:var(--bg)", "padding:16px 16px 8px", "flex-wrap:wrap", "min-width:0", "max-width:100%")
	if strings.Contains(filters, "flex:1 1 900px") || strings.Contains(css, "#goal-filter") {
		t.Fatal("obsolete header or Goal filter style")
	}
	requireConsoleText(t, css, "#filters{padding-left:12px;padding-right:12px}", "#filters:not([hidden])+#content{padding-top:0}")
	requireConsoleText(t, cssDeclBlock(t, css, "\n#toolbar-right{"), "margin-left:auto")
	requireConsoleText(t, cssDeclBlock(t, css, "#project-filter,#search,#filters .segments,#filters .btn,#filters button{"), "height:28px", "border-color:var(--line)", "border-radius:6px")
	search := cssDeclBlock(t, css, "#search{")
	requireConsoleText(t, search, "width:320px", "flex:0 1 320px", "max-width:100%")
	for _, id := range []string{"#filters", "#search", "#bell", "#theme", "#engine-actions"} {
		assertControlStaysShown(t, css, id)
	}
	if !strings.Contains(css, `#theme,#bell,#engine-actions{flex:0 0 auto}`) {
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

// Real browser DOM against the shipped controller, CSS and isolated HTTP APIs.
// No copied layout implementation or browser automation protocol is involved.
func TestConsoleShellDOM(t *testing.T) {
	projectHome(t)
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Layout Goal","spec":"s","tasks":[{"id":"done","title":"Done task","spec":"s","touches":["a"]},{"id":"open","title":"Open task","spec":"s","touches":["b"]}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "done"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	reports := make(chan string, 1)
	server := httptest.NewUnstartedServer(nil)
	app := uiHandler(s, dir, server.Listener.Addr().String(), "127.0.0.1:1")
	server.Config.Handler = shellDOMHandler(app, reports)
	server.Start()
	defer server.Close()
	browser := shellBrowser(t)
	t.Logf("Browser executable: %s; temporary HOME/project DB/profile; ephemeral HTTP %s", browser, server.URL)
	for _, width := range []int{1440, 1024, 390} {
		runShellBrowser(t, browser, server.URL, width, reports)
	}
}

func shellBrowser(t *testing.T) string {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "chrome", "C:/Program Files/Google/Chrome/Application/chrome.exe", "msedge", "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Fatal("actual shell DOM check requires Chromium/Edge")
	return ""
}

func shellDOMHandler(app http.Handler, reports chan<- string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/layout-host":
			width := r.URL.Query().Get("width")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<iframe title="Console viewport" width="%s" height="900" src="/tasks?view=status"></iframe><script type="module" src="/layout-check.js"></script>`, width)
		case "/layout-check.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, shellDOMScript)
		case "/layout-result":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			reports <- string(body)
			w.WriteHeader(http.StatusNoContent)
		default:
			app.ServeHTTP(w, r)
		}
	})
}

func runShellBrowser(t *testing.T, browser, origin string, width int, reports <-chan string) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--no-sandbox", "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-sync", "--force-device-scale-factor=1", "--window-size=1600,1100", "--user-data-dir="+t.TempDir(), fmt.Sprintf("%s/layout-host?width=%d", origin, width))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var raw string
	select {
	case raw = <-reports:
	case <-ctx.Done():
	}
	cancel()
	err := cmd.Wait() // The browser stays open until its DOM report; terminate it.
	if raw == "" {
		t.Fatalf("no DOM report: %v\n%s", err, output.String())
	}
	t.Logf("Actual DOM report: %s (browser terminated after report: %v)", raw, err)
	var report struct {
		Status   string `json:"status"`
		Viewport int    `json:"viewport"`
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil || report.Status != "pass" || report.Viewport != width {
		t.Fatalf("DOM check failed: %v %s", err, raw)
	}
}

const shellDOMScript = `
const frame=document.querySelector('iframe'), w=()=>frame.contentWindow, d=()=>frame.contentDocument;
const $=s=>d().querySelector(s), all=s=>[...d().querySelectorAll(s)];
const check=(ok,message)=>{if(!ok)throw new Error(message);};
const wait=async fn=>{for(let n=0;n<400;n++){if(fn())return;await new Promise(r=>setTimeout(r,20));}throw new Error('DOM wait: '+fn);};
const visible=el=>!!el&&el.checkVisibility({visibilityProperty:true,contentVisibilityAuto:true});
const rect=el=>el.getBoundingClientRect();
const metrics=[];
function focusable(el){return visible(el)&&el.tabIndex>=0&&!el.disabled;}
function reach(el) {
 check(focusable(el),'not focusable: '+el.outerHTML);
 el.focus();check(d().activeElement===el,'focus failed: '+el.outerHTML);
 el.scrollIntoView({block:'nearest',inline:'nearest'});
 const r=rect(el);check(r.left>=-1&&r.right<=w().innerWidth+1&&r.top>=0&&r.bottom<=w().innerHeight,'unreachable: '+el.outerHTML);
}
function order(selector) {
 const controls=all('#filters select,#filters input,#filters button').filter(focusable);
 const expected=[$('#project-filter'),...all(selector),$('#search')];
 check(expected.every((el,i)=>controls[i]===el),'DOM sequential tab order differs');
 check(!all('[tabindex]').some(el=>el.tabIndex>0),'positive tabindex overrides DOM order');
 for(const el of expected)reach(el);
 return expected.map(el=>el.id||el.textContent);
}
function sidebar(folded) {
 const button=$('#collapse');
 check(d().body.classList.contains('collapsed')===folded,'wrong sidebar state');
 check(button.getAttribute('aria-expanded')===String(!folded),'sidebar aria-expanded');
 check(button.getAttribute('aria-controls')==='sidebar','sidebar aria-controls');
 check(button.getAttribute('aria-label')===(folded?'사이드바 펼치기':'사이드바 접기'),'sidebar accessible name');
 reach(button);
 check(visible($('.brand-text'))===!folded,'brand text hidden state');
 check(visible($('#project-list'))===!folded,'project links hidden state');
 if(!folded)check(rect($('.brand')).right<=rect(button).left,'collapse not right of brand');
 check(!$('#user')&&!$('.user-badge'),'user footer remains');
 check(Math.abs(rect($('#sidebar')).bottom-rect($('#quota-card')).bottom-12)<=1,'quota card not at sidebar bottom');
}
function header(page,tabOrder) {
 const search=$('#search'),filters=$('#filters'),h=$('header');
 check(visible(search)&&search.parentElement===$('#toolbar-left')&&filters.contains(search),'search hidden or outside filters');
 check(rect(search).height===28 && rect($('#project-filter')).height===28 && rect($('#page-tools .segments')).height===28,'toolbar controls must share 28px height');
 check(filters.parentElement===$('#content-wrap')&&filters.nextElementSibling===$('#content')&&!h.contains(filters),'filter parent or sibling');
 const r=rect(search),f=rect(filters),style=w().getComputedStyle(filters);
 const left=f.left+parseFloat(style.paddingLeft),right=f.right-parseFloat(style.paddingRight);
 check(r.left>=left-1&&r.right<=right+1,'search outside filter inner bounds');
 check(Math.round(r.width)===Math.min(320,Math.round(right-left)),'search not default 320px or filter inner width');
 check(f.top>=rect(h).bottom-1&&f.bottom<=rect($('#content')).top+1,'filters not below header and above table');
 if(w().innerWidth===390)check(r.top>=rect($('#page-tools')).bottom-1,'narrow search did not wrap');
 reach(search);
 check(rect(search).bottom<=f.bottom+1,'filter bar clips search');
 for(const el of all('#top-right button,#top-right a'))reach(el);
 if(w().innerWidth>=1440)check(rect($('#title')).top<rect($('#top-right')).bottom&&rect($('#top-right')).top<rect($('#title')).bottom,'wide header is not one row');
 const wrap=$('#content-wrap'),spacer=d().createElement('div');spacer.style.height='2000px';$('#content').append(spacer);
 wrap.scrollTop=100;check(Math.abs(rect(filters).top-rect(wrap).top)<=1,'filter bar not sticky while scrolling');
 spacer.remove();wrap.scrollTop=0;
 metrics.push({page,tabOrder,searchWidth:r.width,headerHeight:rect(h).height,searchWrapped:r.top>=rect($('#page-tools')).bottom-1});
}
async function go(path,ready) {
 const link=d().createElement('a');link.href=path;d().body.append(link);link.click();link.remove();await wait(ready);
}
let result;
try {
 await wait(()=>$('#board tr[data-task]')&&$('#quota-card summary'));
 const width=w().innerWidth;
 sidebar(width<1100);$('#collapse').click();sidebar(width>=1100);$('#collapse').click();sidebar(width<1100);
 check(!visible($('#detail'))&&!visible($('#page-detail'))&&!visible($('#inbox')),'closed panels are visible');
 header('tasks',order('[data-board-view]'));
 const engine=$('#engine'),menu=$('#engine-menu');reach(engine);
 check(engine.getAttribute('aria-haspopup')==='menu'&&!$('header').contains(menu),'engine menu boundary');
 check(!$('#top-right a[href="/status"]')&&visible(engine),'engine button or removed CLI link');
 engine.click();await wait(()=>menu.matches(':popover-open')&&engine.getAttribute('aria-expanded')==='true');
 const m=rect(menu),e=rect(engine);
 check(w().getComputedStyle(menu).position==='fixed'&&Math.abs(m.top-e.bottom-4)<=1,'engine menu position');
 check(Math.abs(m.right-e.right)<=1&&m.left>=0&&m.right<=width+1&&m.bottom<=900,'engine menu outside viewport');
 check(d().elementFromPoint(m.left+8,m.top+8)?.closest('#engine-menu'),'engine menu clipped by header');
 check(all('#engine-menu [role="menuitem"]').length===2,'engine menu items');
 for(const item of all('#engine-menu button'))reach(item);
 engine.click();await wait(()=>!menu.matches(':popover-open')&&engine.getAttribute('aria-expanded')==='false');
 engine.click();await wait(()=>menu.matches(':popover-open'));
 menu.hidePopover();await wait(()=>engine.getAttribute('aria-expanded')==='false');
 metrics.push({engineMenu:{position:'fixed',top:m.top,right:m.right,headerBottom:rect($('header')).bottom}});
 const summary=$('#quota-card summary');reach(summary);summary.click();await wait(()=>$('#quota-card details').open&&visible($('#quota-list')));
 const q=rect($('#quota-list'));check(q.left>=0&&q.right<=width+1&&q.top>=0&&q.bottom<=900,'quota popover clipped');
 summary.click();await wait(()=>!$('#quota-card details').open&&!visible($('#quota-list')));
 $('#bell').click();check(visible($('#inbox'))&&$('#bell').getAttribute('aria-expanded')==='true','inbox open');
 $('#bell').click();check(!visible($('#inbox'))&&$('#bell').getAttribute('aria-expanded')==='false','inbox close');
 const run=$('#engine-actions [data-action="run-start"]');reach(run);
 check($('#engine-actions').getAttribute('aria-label').includes('실행 제어'),'operating project label absent');
 await go('/done',()=>$('[data-done-goal]')&&$('[data-done-view]'));
 $('[data-done-goal]').click();await wait(()=>$('#content tr[data-task]'));
 check(!$('#goal-filter'),'Goal filter remains');header('done',order('[data-done-view]'));
 $('#content tr[data-task]').click();await wait(()=>visible($('#detail'))&&$('#detail-facts h2'));
 if(width>=900)header('done detail',order('[data-done-view]'));
 else check(d().elementFromPoint(rect($('#search')).left+1,rect($('#search')).top+1)?.closest('#detail'),'narrow detail does not cover filters');
 reach($('#close-detail'));$('#close-detail').click();
 check(!visible($('#detail')),'closed detail visible');header('done detail closed',order('[data-done-view]'));
 await go('/projects',()=>d().body.dataset.screen==='projects'&&$('#page-tools button'));
 check(visible($('#filters'))&&!visible($('#project-filter'))&&!visible($('#search')),'project toolbar or board control visibility');
 check(visible($('#page-tools'))&&$('#page-tools').parentElement===$('#toolbar-right'),'project tools lost');
 function toolbarSides(page,left,right) {
  const f=rect($('#filters')),style=w().getComputedStyle($('#filters'));
  check(left.parentElement===$('#toolbar-left')&&right.parentElement===$('#toolbar-right'),page+' toolbar parents');
  check(Math.abs(rect(left).left-f.left-parseFloat(style.paddingLeft))<=1,page+' left alignment');
  check(Math.abs(f.right-parseFloat(style.paddingRight)-rect(right).right)<=1,page+' right alignment');
  metrics.push({page,toolbarLeft:rect(left).left,toolbarRight:rect(right).right});
 }
 toolbarSides('projects',$('#page-summary'),$('#page-tools'));check(rect($('#page-tools button')).height===24,'Goal add height');
 await go('/usage',()=>d().body.dataset.screen==='usage'&&$('#page-tools .segments'));
 toolbarSides('usage',$('#page-tools'),$('#page-summary'));check(rect($('#page-tools .segments')).height===28,'usage view height');
 await go('/compare',()=>d().body.dataset.screen==='compare'&&$('#page-tools button'));
 check(visible($('#filters'))&&$('#page-tools').parentElement===$('#toolbar-right')&&rect($('#page-tools button')).height===24,'compare toolbar action');
 await go('/tasks',()=>$('#board tr[data-task]')&&$('[data-board-view]'));
 header('tasks return',order('[data-board-view]'));
 result={status:'pass',browser:navigator.userAgent,viewport:width,metrics,checks:'DOM sequential tab order and actual focus; sidebar toggle/aria/hidden panels; quota popover; native engine menu fixed coordinates/top layer/ARIA; inbox; operating controls; done detail; project route round-trip'};
} catch(error) {result={status:'fail',viewport:w().innerWidth,error:error.stack};}
await fetch('/layout-result',{method:'POST',body:JSON.stringify(result)});
`
