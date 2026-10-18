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
	ctx, cancel := context.WithTimeout(context.Background(), 135*time.Second)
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
const wait=async fn=>{for(let n=0;n<1200;n++){if(fn())return;await new Promise(r=>setTimeout(r,20));}throw new Error('DOM wait: '+fn);};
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
 const expected=[$('#project-filter'),...all(selector),$('#search')].filter(focusable);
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
 check(rect($('#sidebar')).width===(folded?48:220),'sidebar width');
  check(rect(button).top>rect($('#sidebar nav')).bottom,'collapse not below navigation');
 check(!$('#user')&&!$('.user-badge'),'user footer remains');
 check(Math.abs(rect($('#sidebar')).bottom-rect($('#quota-card')).bottom-12)<=1,'quota card not at sidebar bottom');
}
function showTools() {
 if(visible($('#toolbar-more'))&&!$('#toolbar-menu').matches(':popover-open'))$('#toolbar-more').click();
}
function header(page,tabOrder) {
 const search=$('#search'),h=$('header');
 check(h===$('#filters')&&h.parentElement===$('#workspace'),'unified toolbar parent');
 check(search.parentElement===$('#toolbar-left'),'search parent');
 const boxes=[...h.children].filter(visible).map(rect);
 check(rect(h).height===40&&Math.max(...boxes.map(r=>r.top))<Math.min(...boxes.map(r=>r.bottom)),'toolbar must be 40px, one row');
 for(const box of boxes)check(box.left>=rect(h).left&&box.right<=rect(h).right+1,'toolbar child outside bounds');
 if(!visible(search))$('#search-toggle').click();
 reach(search);check(rect(search).height===28,'search height');
 search.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));
 showTools();check(visible($('#theme')),'theme control unavailable');for(const el of all('#top-right button,#engine-actions button'))if(visible(el))reach(el);
 if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();
 const wrap=$('#content-wrap'),spacer=d().createElement('div');spacer.style.height='2000px';$('#content').append(spacer);
 const top=rect(h).top;wrap.scrollTop=100;check(rect(h).top===top,'toolbar moved while scrolling');spacer.remove();wrap.scrollTop=0;
 metrics.push({page,tabOrder,headerHeight:rect(h).height,searchFolded:h.classList.contains('search-folded')});
}
async function go(path,ready) {
 const link=d().createElement('a');link.href=path;d().body.append(link);link.click();link.remove();await wait(ready);
}
let result;
try {
 await wait(()=>$('#board tr[data-task]')&&$('#quota-card summary'));
 const width=w().innerWidth;
 check(JSON.stringify(all('#sidebar nav a').map(a=>new URL(a.href).pathname).sort())===JSON.stringify(['/projects','/tasks','/done','/design','/usage','/compare','/settings'].sort()),'sidebar menu paths');
 if(width>=1024){sidebar(false);$('#collapse').click();sidebar(true);$('#collapse').click();sidebar(false);}
  else {check(!visible($('#sidebar'))&&rect($('#bottom-tabs')).height===56,'phone navigation');check($('#collapse').disabled,'phone expansion enabled');}
  await new Promise(r=>setTimeout(r,50));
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
 if(width<689){$('#bottom-more').click();await wait(()=>$('#bottom-menu').matches(':popover-open'));}
  const summary=$('#quota-card summary');reach(summary);summary.click();await wait(()=>$('#quota-card details').open&&visible($('#quota-list')));
 const q=rect($('#quota-list'));check(q.left>=0&&q.right<=width+1&&q.top>=0&&q.bottom<=900,'quota popover clipped');
 summary.click();await wait(()=>!$('#quota-card details').open&&!visible($('#quota-list')));
  if(width<689)$('#bottom-menu').hidePopover();
 $('#bell').click();check(visible($('#inbox'))&&$('#bell').getAttribute('aria-expanded')==='true','inbox open');
 $('#bell').click();check(!visible($('#inbox'))&&$('#bell').getAttribute('aria-expanded')==='false','inbox close');
 showTools();const run=$('#engine-actions [data-action="run-start"]');reach(run);
  if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();
 check($('#engine-actions').getAttribute('aria-label').includes('실행 제어'),'operating project label absent');
 await go('/done',()=>$('[data-done-goal]')&&$('[data-done-view]'));
 $('[data-done-goal]').click();await wait(()=>$('#content tr[data-task]'));
 check(!$('#goal-filter'),'Goal filter remains');header('done',order('[data-done-view]'));
 $('#content tr[data-task]').click();await wait(()=>visible($('#detail'))&&$('#detail-facts h2'));
 check($('#detail nav').getAttribute('role')==='tablist'&&$('#detail nav').getAttribute('aria-label')==='Task 상세','detail tablist');
 check(all('#detail nav [data-detail-tab]').map(tab=>tab.dataset.detailTab).join(',')==='log,task,goal'&&$('#detail nav').contains($('#raw')),'detail tabs and raw control');
 for(const tab of all('#detail [data-detail-tab]'))check(tab.getAttribute('role')==='tab','detail tab role');
 if(width>=900)header('done detail',order('[data-done-view]'));
 else check(rect($('#detail')).top>=rect($('header')).bottom,'narrow detail covers toolbar');
 reach($('#close-detail'));$('#close-detail').click();
 check(!visible($('#detail')),'closed detail visible');header('done detail closed',order('[data-done-view]'));
 await go('/projects',()=>d().body.dataset.screen==='projects'&&$('#page-tools button'));
  check(visible($('#filters'))&&!visible($('#project-filter'))&&!visible($('#search')),'project toolbar visibility');
  showTools();check(visible($('#page-tools'))&&rect($('#page-tools button')).height===28,'Goal add unavailable');
  check($('#page-tools').closest('#toolbar-right,#toolbar-menu'),'project action parent');
  if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();
  await go('/usage',()=>d().body.dataset.screen==='usage'&&$('#page-tools .segments'));
  showTools();check(visible($('#page-tools .segments'))&&rect($('#page-tools .segments')).height===28,'usage view height');
  check(visible($('#page-summary')),'usage summary unavailable');
  if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();
  await go('/compare',()=>d().body.dataset.screen==='compare'&&$('#page-tools button'));
  showTools();check(visible($('#page-tools button'))&&rect($('#page-tools button')).height===28,'compare toolbar action');
  if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();

 await go('/tasks',()=>$('#board tr[data-task]')&&$('[data-board-view]'));
 header('tasks return',order('[data-board-view]'));
 result={status:'pass',browser:navigator.userAgent,viewport:width,metrics,checks:'DOM sequential tab order and actual focus; sidebar toggle/aria/hidden panels; quota popover; native engine menu fixed coordinates/top layer/ARIA; inbox; operating controls; done detail; project route round-trip'};
} catch(error) {result={status:'fail',viewport:w().innerWidth,error:error.stack};}
await fetch('/layout-result',{method:'POST',body:JSON.stringify(result)});
`
