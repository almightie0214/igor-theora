package console

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain owns this immutable tree. Each scenario has its own Node process.
var consoleReadRoot string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "theora-console-modules-")
	if err != nil {
		panic(err)
	}
	consoleReadRoot = dir
	if err := PrepareModules(dir, "."); err != nil {
		_ = os.RemoveAll(dir)
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func runConsoleBrowser(t *testing.T, dir, script string) {
	t.Helper()
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		child, cancel := context.WithDeadline(ctx, deadline.Add(-time.Until(deadline)/10))
		t.Cleanup(cancel)
		ctx = child
	}
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}

func writeTestFile(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleTables(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"console_table_test.mjs", "console_table_views_test.mjs"} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			runConsoleBrowser(t, consoleReadRoot, script)
		})
	}
}

func TestConsoleNavigation(t *testing.T) {
	t.Parallel()
	runConsoleScenarios(t, consoleReadRoot, "console_route_", "console_panel_head_test.mjs", "console_toolbar_test.mjs")
}

func TestConsoleSettings(t *testing.T) {
	t.Parallel()
	runConsoleScenarios(t, consoleReadRoot, "console_account_")
}

func TestConsoleExecution(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_board_columns_test.mjs")
}

func TestConsoleGraph(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_graph_interaction_test.mjs")
}

func TestConsoleScreen(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_rows_test.mjs")
}

func TestConsoleChatDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_chat_test.mjs")
}

func TestConsoleEngineMenuJS(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_engine_menu_test.mjs")
}

func TestConsoleTaskQuestionDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_task_question_test.mjs")
}

func TestConsoleHumanQuestionDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_human_question_test.mjs")
}

func TestConsoleRetroStart(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_retro_start_test.mjs")
}

func TestConsoleDesignChoiceMarkDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_choice_mark_test.mjs")
}

func TestConsoleDesignUnreadDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_unread_test.mjs")
}

func TestConsoleCycleNoticeDOM(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "console_cycle_notice_test.mjs")
}

func TestPortalLoginAccountActions(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "hive_login_test.mjs")
}

func TestConsoleDesignContinuedLog(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "continued_log_test.mjs")
}

func TestGoalRevertButton(t *testing.T) {
	t.Parallel()
	runConsoleBrowser(t, consoleReadRoot, "goal_revert_test.mjs")
}

func consoleScenarioFiles(dir, prefix string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, "_test.mjs") {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no %s scenarios prepared in %s", prefix, dir)
	}
	return names, nil
}

func consoleScenarioList(dir, prefix string, extra ...string) ([]string, error) {
	names, err := consoleScenarioFiles(dir, prefix)
	if err != nil {
		return nil, err
	}
	names = append(names, extra...)
	seen := make(map[string]bool)
	for _, name := range names {
		key := filepath.Clean(name)
		if seen[key] {
			return nil, fmt.Errorf("duplicate console scenario: %s", name)
		}
		seen[key] = true
	}
	return names, nil
}

func runConsoleScenarios(t *testing.T, dir, prefix string, extra ...string) {
	t.Helper()
	names, err := consoleScenarioList(dir, prefix, extra...)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runConsoleBrowser(t, dir, name)
		})
	}
}

func TestConsoleScenarioFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"console_route_b_test.mjs", "console_route_a_test.mjs", "console_route_setup.mjs", "other_test.mjs"} {
		writeTestFile(t, filepath.Join(dir, name), "")
	}
	if err := os.Mkdir(filepath.Join(dir, "console_route_dir_test.mjs"), 0700); err != nil {
		t.Fatal(err)
	}
	want := []string{"console_route_a_test.mjs", "console_route_b_test.mjs", "panel_test.mjs"}
	names, err := consoleScenarioList(dir, "console_route_", "panel_test.mjs")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatal(names, err)
	}
	for _, extra := range [][]string{{"./console_route_a_test.mjs"}, {"panel_test.mjs", "panel_test.mjs"}} {
		if names, err := consoleScenarioList(dir, "console_route_", extra...); err == nil || names != nil || !strings.Contains(err.Error(), "duplicate console scenario") {
			t.Fatal("duplicate execution list accepted", names, err)
		}
	}
	for _, input := range []struct{ dir, prefix string }{{dir, "missing_"}, {filepath.Join(dir, "absent"), "console_route_"}} {
		if names, err := consoleScenarioList(input.dir, input.prefix); err == nil || names != nil {
			t.Fatal("missing scenarios accepted", names, err)
		}
	}
}

// TestConsoleWebAwesome exercises shipped modules and shadow DOM, not the fixture.
func TestConsoleWebAwesome(t *testing.T) {
	browser := consoleBrowserExecutable()
	if browser == "" {
		t.Skip("headless Chromium/Edge unavailable")
	}
	var requests []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Security-Policy", IndexCSP())
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<!doctype html><html lang="ko" data-theme="light" data-scheme="light"><head><script type="module" src="/probe.js"></script><link rel="stylesheet" href="/static/webawesome/3.14.0/styles/themes/default.css"><link rel="stylesheet" href="/static/console.css"></head><body></body></html>`)
		case "/probe.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, consoleWebAwesomeProbe)
		case "/toast.js":
			w.Header().Set("Content-Type", "text/javascript")
			data, err := Files.ReadFile("console.js.d/18-toast.js")
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprint(w, "import * as V from '/static/views.js';const t=id=>id,$=id=>document.getElementById(id);\n"+string(data)+"\nexport {toast};")
		case "/assistant.js":
			w.Header().Set("Content-Type", "text/javascript")
			data, err := Files.ReadFile("design.js.d/18-assistant.js")
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprint(w, "import * as V from '/static/views.js';export function bind(root,post,reload,fail){let fileError='';const paintFiles=()=>{};\n"+string(data)+"\nbindAssistant(root);}")
		case "/static/views.js":
			data, _ := AssetBytes(Files, "views.js")
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(data)
		case "/static/lang.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(LanguageModule("ko"))
		default:
			ServeStatic(w, r, Files)
		}
	}))
	defer server.Close()
	for _, reduced := range []bool{false, true} {
		args := []string{"--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--user-data-dir=" + t.TempDir(), "--dump-dom", "--virtual-time-budget=5000"}
		if reduced {
			args = append(args, "--force-prefers-reduced-motion")
		}
		args = append(args, fmt.Sprintf("%s/?reduced=%t", server.URL, reduced))
		output, err := exec.CommandContext(t.Context(), browser, args...).CombinedOutput()
		if err != nil || !strings.Contains(string(output), `data-wa-result="pass"`) {
			result := string(output)
			if at := strings.Index(result, "data-wa-result="); at >= 0 {
				result = result[at:]
			}
			t.Fatalf("browser reduced=%t: %v\n%.500s", reduced, err, result)
		}
	}
	runConsoleStateInteractions(t, browser, server.URL)
	mu.Lock()
	defer mu.Unlock()
	for _, name := range []string{"/static/wa.js", "/static/webawesome/3.14.0/components/button/button.js"} {
		if !slices.Contains(requests, name) {
			t.Fatalf("module not requested: %s", name)
		}
	}
	t.Log("wa-button/shadow DOM, themes, Lucide SVG, five languages, CSP and local requests: pass")
}

func consoleBrowserExecutable() string {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "msedge", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		for _, rel := range []string{"Microsoft/Edge/Application/msedge.exe", "Google/Chrome/Application/chrome.exe"} {
			path := filepath.Join(root, filepath.FromSlash(rel))
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
	}
	return ""
}

func runConsoleStateInteractions(t *testing.T, browser, address string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), browser, "--headless=new", "--disable-gpu", "--no-first-run", "--remote-debugging-port=0", "--user-data-dir="+t.TempDir(), "about:blank")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var endpoint string
	scanner := bufio.NewScanner(stderr)
	for scanner.Scan() {
		if _, value, found := strings.Cut(scanner.Text(), "DevTools listening on "); found {
			endpoint = strings.TrimSpace(value)
			break
		}
	}
	if endpoint == "" {
		t.Fatalf("no DevTools endpoint: %v", scanner.Err())
	}
	output, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", consoleWebAwesomeStates, endpoint, address).CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("Web Awesome pointer states: %v", err)
	}
}

// Node's built-in WebSocket transports CDP; no Web Awesome internals or fake
// pseudo-classes are used. Chrome receives real mouse move/down/up commands.
const consoleWebAwesomeStates = `
import assert from 'node:assert/strict';
import {once} from 'node:events';
const ws=new WebSocket(process.argv[1]);await once(ws,'open');
let sequence=0,session,loaded;
const waiting=new Map();
ws.addEventListener('message',event=>{
 const message=JSON.parse(event.data);
 if(message.id){const pending=waiting.get(message.id);waiting.delete(message.id);message.error?pending.reject(Error(JSON.stringify(message.error))):pending.resolve(message.result);}
 if(message.method==='Page.loadEventFired'&&message.sessionId===session)loaded?.();
});
const call=(method,params={})=>new Promise((resolve,reject)=>{const id=++sequence;waiting.set(id,{resolve,reject});ws.send(JSON.stringify({id,method,params,...(session?{sessionId:session}:{})}));});
const evaluate=async expression=>{
 const reply=await call('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true});
 assert.ok(!reply.exceptionDetails,JSON.stringify(reply.exceptionDetails));return reply.result.value;
};
try {
 const target=await call('Target.createTarget',{url:'about:blank'});
 session=(await call('Target.attachToTarget',{targetId:target.targetId,flatten:true})).sessionId;
 await call('Page.enable');
 await call('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
 const load=new Promise(resolve=>loaded=resolve);
 await call('Page.navigate',{url:process.argv[2]+'/?reduced=true'});await load;
 assert.equal(await evaluate("new Promise(resolve=>{const check=()=>{if(document.body.dataset.waResult){observer.disconnect();resolve(document.body.dataset.waResult);}};const observer=new MutationObserver(check);observer.observe(document.body,{attributes:true});check();})"),'pass');
 await evaluate("document.documentElement.dataset.theme='light';document.documentElement.dataset.scheme='light';const card=document.createElement('div');card.id='wa-state-card';card.dataset.theme='dark';card.dataset.scheme='dark';const button=document.createElement('wa-button');button.id='wa-state-button';button.textContent='Task';card.append(button);document.body.append(card);window.stateButton=button;window.stateCard=card;window.stateColor=(token)=>{const probe=document.createElement('span');probe.style.backgroundColor='var('+token+')';card.append(probe);const color=getComputedStyle(probe).backgroundColor;probe.remove();return color;};");
 const check=async(token,state)=>{
  const colors=await evaluate("(()=>{const inner=stateButton.shadowRoot.querySelector('button');return {actual:getComputedStyle(inner).backgroundColor,expected:stateColor("+JSON.stringify(token)+"),surface:getComputedStyle(stateCard).backgroundColor,expectedSurface:stateColor('--bg'),active:inner.matches(':active'),hover:inner.matches(':hover')};})()");
  assert.equal(colors[state],true,'real '+state+' state');assert.equal(colors.surface,colors.expectedSurface,'rendered child theme surface');assert.equal(colors.actual,colors.expected,token+' '+state+' '+JSON.stringify(colors));
 };
 for(const variant of ['neutral','brand','danger'])for(const appearance of ['plain','outlined','filled','filled-outlined','accent']) {
  await call('Input.dispatchMouseEvent',{type:'mouseMoved',x:900,y:700});
  const point=await evaluate("(async()=>{stateCard.style.cssText='background:var(--bg)';stateButton.variant="+JSON.stringify(variant)+";stateButton.appearance="+JSON.stringify(appearance)+";await stateButton.updateComplete;const rect=stateButton.getBoundingClientRect();return {x:rect.x+rect.width/2,y:rect.y+rect.height/2};})()");
  const loud=variant==='brand'?'--accent-fill':variant==='danger'?'--danger-fill':'--text';
  await call('Input.dispatchMouseEvent',{type:'mouseMoved',...point});
  await check(appearance==='accent'?loud:'--p-button-hover-bg','hover');
  if(variant==='neutral'&&appearance!=='accent')assert.equal(await evaluate("getComputedStyle(stateButton.shadowRoot.querySelector('button')).color"),await evaluate("stateColor('--p-button-hover-text')"),'neutral hover foreground');
  await evaluate("stateCard.style.setProperty('--text','#aabbcc');stateCard.style.setProperty('--mix-hover','35%');stateCard.style.setProperty('--bg','#123456');");
  await check(appearance==='accent'?loud:'--p-button-hover-bg','hover');
  await call('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...point});
  await check(appearance==='accent'?loud:'--bg-active','active');
  await evaluate("stateCard.style.setProperty('--mix-active','25%');stateCard.style.setProperty('--text','#fedcba');");
  await check(appearance==='accent'?loud:'--bg-active','active');
  const mixes=await evaluate("({hover:getComputedStyle(stateButton).getPropertyValue('--wa-color-mix-hover').trim(),active:getComputedStyle(stateButton).getPropertyValue('--wa-color-mix-active').trim()})");
  assert.deepEqual(mixes,{hover:'#fedcba 35%',active:'#fedcba 25%'},'nested live mix derivation');
  await call('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,...point});
 }
 for(const property of ['disabled','loading']) {
  await call('Input.dispatchMouseEvent',{type:'mouseMoved',x:900,y:700});
  const point=await evaluate("(async()=>{stateButton.variant='neutral';stateButton.appearance='plain';stateButton["+JSON.stringify(property)+"]=true;await stateButton.updateComplete;const rect=stateButton.getBoundingClientRect();return {x:rect.x+rect.width/2,y:rect.y+rect.height/2};})()");
  const normal=await evaluate("getComputedStyle(stateButton.shadowRoot.querySelector('button')).backgroundColor");
  await call('Input.dispatchMouseEvent',{type:'mouseMoved',...point});await call('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...point});
  assert.equal(await evaluate("getComputedStyle(stateButton.shadowRoot.querySelector('button')).backgroundColor"),normal,property+' must not receive interaction paint');
  await call('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,...point});
  await evaluate("(async()=>{stateButton["+JSON.stringify(property)+"]=false;await stateButton.updateComplete;})()");
 }
 await evaluate("document.getElementById('parts-label').focus()");
 await call('Input.dispatchKeyEvent',{type:'keyDown',key:'End',code:'End',windowsVirtualKeyCode:35});
 assert.equal(await evaluate("document.activeElement.id"),'parts-danger','real key traverses to WA host');
 await evaluate("document.getElementById('parts-label').disabled=true");
 await call('Input.dispatchKeyEvent',{type:'keyDown',key:'Home',code:'Home',windowsVirtualKeyCode:36});
 assert.equal(await evaluate("document.activeElement.id"),'parts-danger','real key skips disabled WA host');
 await evaluate("document.getElementById('parts-label').disabled=false");
 await call('Input.dispatchKeyEvent',{type:'keyDown',key:'Home',code:'Home',windowsVirtualKeyCode:36});
 assert.equal(await evaluate("document.activeElement.id"),'parts-label','real key restores first WA host');
 for(const [id,name] of [['a11y-accounts-refresh','계정 정보 새로고침'],['a11y-provider-disconnect','연결 해제'],['a11y-judge-delete','키 삭제'],['a11y-role-add','모델 추가'],['a11y-models-refresh','새 모델 갱신'],['a11y-toast-close','알림 닫기'],['a11y-account-codex-provider-connect','Codex 로그인'],['a11y-account-claude-provider-connect','Claude 로그인'],['a11y-account-claude-provider-key-open','Claude API 키'],['a11y-account-xai-provider-connect','xAI 로그인'],['a11y-account-coral-provider-key-open','Coral API 키'],['a11y-text-action','호출자 "이름" & <키>']]){
  await evaluate("document.getElementById("+JSON.stringify(id)+").focus()");
  const focused=await call('Runtime.evaluate',{expression:'document.activeElement.shadowRoot.activeElement'});
  const {nodes}=await call('Accessibility.getPartialAXTree',{objectId:focused.result.objectId,fetchRelatives:false});
  assert.equal(nodes[0]?.role?.value,'button',id+' real focus target');assert.equal(nodes[0]?.name?.value,name,id+' accessible name of focused shadow button');
 }
 await evaluate("document.getElementById('a11y-toast-close').click()");
 const approvalPoint=async index=>evaluate("(()=>{const b=document.querySelectorAll('#browser-approval [data-assistant-decision]')["+index+"];const r=b.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2};})()");
 const press=async point=>{await call('Input.dispatchMouseEvent',{type:'mouseMoved',...point});await call('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...point});await call('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,...point});};
 await press(await approvalPoint(0));
 assert.equal(await evaluate("approvalCalls"),1);
 assert.equal(await evaluate("[...document.querySelectorAll('#browser-approval [data-assistant-decision]')].every(b=>b.disabled&&b.shadowRoot.querySelector('button').disabled)"),true,'both approval hosts and real shadow buttons lock');
 for(const index of [0,1]){
  await press(await approvalPoint(index));
  await evaluate("document.querySelectorAll('#browser-approval [data-assistant-decision]')["+index+"].focus()");
  await call('Input.dispatchKeyEvent',{type:'keyDown',key:'Enter',code:'Enter',windowsVirtualKeyCode:13});await call('Input.dispatchKeyEvent',{type:'keyUp',key:'Enter',code:'Enter',windowsVirtualKeyCode:13});
 }
 assert.equal(await evaluate("approvalCalls"),1,'disabled pointer and keyboard cannot repeat the approval request');
 await evaluate("rejectApproval(new Error('browser approval unavailable'))");
 assert.equal(await evaluate("document.querySelector('#browser-approval .error-text').textContent"),'browser approval unavailable');
 assert.equal(await evaluate("[...document.querySelectorAll('#browser-approval [data-assistant-decision]')].every(b=>!b.disabled)"),true,'failure unlocks both approval hosts');
 await press(await approvalPoint(0));assert.equal(await evaluate("approvalCalls"),2,'failure permits retry');
 await evaluate("document.getElementById('browser-approval').remove()");
 const confirmPoint=await evaluate("(()=>{const b=document.getElementById('parts-confirm');b.style.setProperty('--p-danger-bg','#123456');b.style.setProperty('--p-danger-text','#ffffff');const r=b.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2};})()");
 for(const type of ['mouseMoved','mousePressed']){
  await call('Input.dispatchMouseEvent',{type,...confirmPoint,...(type==='mousePressed'?{button:'left',clickCount:1}:{})});
  assert.equal(await evaluate("getComputedStyle(document.getElementById('parts-confirm').shadowRoot.querySelector('[part~=base]')).backgroundColor"),'rgb(18, 52, 86)','final danger fill retains its part token through '+type);
 }
 await call('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,...confirmPoint});
 console.log('PASS real mouse/keyboard: five appearances, live themes, disabled/loading, Web Awesome host traversal, disabled exclusion and final danger part tokens');
} finally {ws.close();}
`

const consoleWebAwesomeProbe = `
const failures=[];
addEventListener('securitypolicyviolation',event=>failures.push('CSP '+event.violatedDirective));
const assert=(ok,message)=>{if(!ok)throw Error(message);};
try {
 await import('/static/wa.js');
 assert(customElements.get('wa-button'),'wa-button not defined');
 const button=document.createElement('wa-button');button.variant='brand';button.textContent='Task';button.withCaret=true;document.body.append(button);await button.updateComplete;
 const inner=button.shadowRoot.querySelector('[part~=base]');
 const color=(node,key)=>getComputedStyle(node).getPropertyValue(key).trim();
 const rgb=value=>{const p=document.createElement('span');p.style.color=value;document.body.append(p);const result=getComputedStyle(p).color;p.remove();return result;};
 for(const [theme,scheme] of [['light','light'],['dark','dark']]) {
  document.documentElement.dataset.theme=theme;document.documentElement.dataset.scheme=scheme;
  assert(color(inner,'background-color')===rgb(color(button,'--accent-fill')),theme+' brand color');
  assert(color(inner,'color')===rgb(color(button,'--on-accent')),theme+' foreground');
  assert(color(button,'--wa-color-surface-default')===color(button,'--bg'),theme+' surface');
 }
 document.documentElement.dataset.theme='light';document.documentElement.dataset.scheme='light';
 const card=document.createElement('div');card.dataset.theme='light';card.dataset.scheme='light';card.style.setProperty('--accent-fill','#123456');card.style.setProperty('--bg','#fedcba');card.append(button);document.body.append(card);
 assert(color(inner,'background-color')==='rgb(18, 52, 86)','custom boundary brand color');
 assert(color(button,'--wa-color-surface-default')==='#fedcba','custom boundary surface');
 card.style.setProperty('--accent-ring','#ff0000');
 assert(rgb(color(document.documentElement,'--accent-ring'))!=='rgb(255, 0, 0)','focus fixture needs a different parent color');
 button.focus();assert(inner.matches(':focus-visible'),'keyboard focus must activate the real shadow button outline');
 assert(color(inner,'outline-color')==='rgb(255, 0, 0)','nested theme focus outline: '+color(inner,'outline-color'));
 card.style.setProperty('--accent-ring','#00ff00');
 assert(color(inner,'outline-color')==='rgb(0, 255, 0)','live nested theme focus outline: '+color(inner,'outline-color'));
 card.style.setProperty('--accent-fill','#654321');color(inner,'background-color');for(const animation of inner.getAnimations())animation.finish();assert(color(inner,'background-color')==='rgb(101, 67, 33)','live custom edit: '+color(inner,'background-color'));
 button.loading=true;await button.updateComplete;
 const spinner=button.shadowRoot.querySelector('wa-spinner');await spinner.updateComplete;
 const reduced=new URL(location).searchParams.get('reduced')==='true';
 assert(matchMedia('(prefers-reduced-motion:reduce)').matches===reduced,'motion environment');
 if(reduced)for(const animated of spinner.shadowRoot.querySelectorAll('svg,.indicator'))assert(color(animated,'animation-name')==='none','reduced spinner animation');
 Object.defineProperty(document,'hidden',{configurable:true,value:true});document.dispatchEvent(new Event('visibilitychange'));
 for(const animated of spinner.shadowRoot.querySelectorAll('svg,.indicator'))assert(color(animated,'animation-name')==='none'||color(animated,'animation-play-state')==='paused','hidden spinner animation');
 delete document.hidden;document.dispatchEvent(new Event('visibilitychange'));
 for(const [lang,label] of [['ko','불러오는 중…'],['en','Loading'],['ja','読み込み中'],['zh-Hans','加载中'],['zh-Hant','載入中']]) {
  document.documentElement.lang=lang;await new Promise(resolve=>setTimeout(resolve,0));await spinner.updateComplete;
  assert(spinner.shadowRoot.querySelector('[role=progressbar]').getAttribute('aria-label')===label,lang+' loading translation');
 }
 button.loading=false;await button.updateComplete;
 const caret=button.shadowRoot.querySelector('wa-icon');await caret.updateComplete;await new Promise(resolve=>setTimeout(resolve,0));await caret.updateComplete;
 assert(caret.shadowRoot.querySelector('path').getAttribute('d')==='m6 9 6 6 6-6','system Lucide');
 const icon=document.createElement('wa-icon');icon.name='plus';document.body.append(icon);await icon.updateComplete;await new Promise(resolve=>setTimeout(resolve,0));await icon.updateComplete;
 const shape=icon.shadowRoot.querySelector('path');
 assert(shape&&shape.getBBox().width>0,'default Lucide is rendered in shadow DOM');
 assert(shape.getAttribute('d')==='M5 12h14M12 5v14'&&shape.namespaceURI==='http://www.w3.org/2000/svg','renderable original Lucide path');
 button.focus();assert(document.activeElement===button,'focus');let clicks=0;button.addEventListener('click',()=>clicks++);button.click();assert(clicks===1,'click');button.disabled=true;await button.updateComplete;button.click();assert(clicks===1,'disabled click');
 const V=await import('/static/views.js'),parts=document.createElement('section');
 parts.innerHTML=V.smallButton('작은 동작','id="parts-label"')+V.actionButton('연결 해제','provider-disconnect','class="btn-danger" id="parts-danger"')+V.badge('done');
 document.body.append(parts);V.bindTips(document);
 parts.addEventListener('keydown',event=>V.menuKeys(event,parts,document.getElementById('parts-danger'),()=>{}));
 const danger=parts.querySelector('#parts-danger');await danger.updateComplete;
 assert(danger.localName==='wa-button'&&danger.variant==='danger'&&danger.appearance==='plain','first danger stage');
 assert(parts.querySelector('#parts-label').localName==='wa-button'&&parts.querySelector('wa-badge'),'shared assemblies');
 await new Promise(resolve=>setTimeout(resolve,0));danger.focus();
 const tip=document.getElementById('control-tip');await tip.updateComplete;
 assert(tip.localName==='wa-tooltip'&&tip.open&&tip.anchor===danger,'host focus opens anchored WA tooltip');
 await new Promise(resolve=>setTimeout(resolve,0));await tip.updateComplete;
 assert(tip.shadowRoot.querySelector('[part=body]').getBoundingClientRect().width>0,'focus tooltip is actually rendered');
 assert(danger.getAttribute('aria-describedby').split(' ').includes(tip.id),'tooltip description');
 const shell=document.createElement('div');shell.innerHTML=V.dialogShell({title:'확인',confirm:'해제'});document.body.append(shell);
 const final=shell.querySelector('[data-action="dialog-confirm"]');final.id='parts-confirm';final.classList.remove('btn-accent');final.classList.add('btn-danger');final.setAttribute('variant','danger');final.setAttribute('appearance','accent');await final.updateComplete;
 assert(color(final.shadowRoot.querySelector('[part~=base]'),'background-color')===rgb(color(final,'--p-danger-bg')),'final danger fill');
 assert(color(final.shadowRoot.querySelector('[part~=base]'),'color')===rgb(color(final,'--p-danger-text')),'final danger foreground');
 const stack=document.createElement('div');stack.id='toasts';document.body.append(stack);
 const {toast}=await import('/toast.js');toast('완료','success');
 const accessible=document.createElement('section');accessible.innerHTML=[['accounts-refresh','계정 정보 새로고침'],['provider-disconnect','연결 해제'],['judge-delete','키 삭제'],['role-add','모델 추가'],['models-refresh','새 모델 갱신']].map(([action,name])=>V.actionButton(name,action,'id="a11y-'+action+'"')).join('');document.body.append(accessible);
 V.setProviderSource(()=>[{id:'codex',name:'Codex',login:true},{id:'claude',name:'Claude',login:true,key:true},{id:'xai',name:'xAI',login:true},{id:'coral',name:'Coral',key:true}]);
 const account=document.createElement('section');account.innerHTML=V.accountDialog();document.body.append(account);
 for(const control of account.querySelectorAll('#account-choices wa-button'))control.id='a11y-account-'+control.dataset.provider+'-'+control.dataset.action;
 const textAction=document.createElement('section');textAction.innerHTML=V.actionButton('저장','provider-key','id="a11y-text-action" aria-label="'+V.esc('호출자 "이름" & <키>')+'"');document.body.append(textAction);
 const notice=stack.firstElementChild;await notice.updateComplete;
 assert(notice.localName==='wa-callout'&&notice.getAttribute('role')==='status','shipped toast callout');
 const toastIcon=notice.querySelector('.toast-icon');await toastIcon.updateComplete;await new Promise(resolve=>setTimeout(resolve,0));await toastIcon.updateComplete;
 assert(toastIcon.shadowRoot.querySelector('svg').getBoundingClientRect().width>0,'toast status icon must render through its named slot');
 assert(color(notice,'background-color')===rgb(color(notice,'--p-toast-bg')),'neutral toast surface');
 const close=notice.querySelector('.toast-close');await close.updateComplete;close.click();assert(!notice.isConnected,'toast close');
 toast('접근성 확인','info','a11y',null,true);stack.lastElementChild.querySelector('.toast-close').id='a11y-toast-close';
 await new Promise(resolve=>setTimeout(resolve,0));
 const approvalRoot=document.createElement('section');approvalRoot.id='browser-approval';approvalRoot.style.cssText='position:fixed;top:100px;right:20px;z-index:10000';approvalRoot.innerHTML=V.assistantApprovals({asks:[{run:7,status:'pending',request:{kind:'run',seq:1,argv:['echo','approval'],reason:'reason'}}]});document.body.append(approvalRoot);
 const {bind}=await import('/assistant.js');window.approvalCalls=0;
 bind(approvalRoot,async()=>{window.approvalCalls++;return await new Promise((resolve,reject)=>window.rejectApproval=reject);},async()=>{},()=>{});
 assert(failures.length===0,failures.join(';'));
 assert(performance.getEntriesByType('resource').every(entry=>new URL(entry.name).origin===location.origin),'external request');
 document.body.dataset.waResult='pass';
} catch(error) { document.body.dataset.waResult=error.message; }
`
