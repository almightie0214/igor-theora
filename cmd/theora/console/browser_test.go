package console

import (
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
 await new Promise(resolve=>setTimeout(resolve,0));
 assert(failures.length===0,failures.join(';'));
 assert(performance.getEntriesByType('resource').every(entry=>new URL(entry.name).origin===location.origin),'external request');
 document.body.dataset.waResult='pass';
} catch(error) { document.body.dataset.waResult=error.message; }
`
