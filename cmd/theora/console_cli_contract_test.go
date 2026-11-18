package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestCLIConsole(t *testing.T) {
	var fixture consoleRow
	if !t.Run("Server", func(t *testing.T) { fixture = checkCLIConsoleServer(t) }) {
		return
	}
	t.Run("DOM", func(t *testing.T) { checkCLIConsoleDOM(t, fixture) })
}

func checkCLIConsoleServer(t *testing.T) consoleRow {
	testHome(t)
	_, _, c, h := writeConsole(t)
	dir := cliRoutePATH(t, false)
	checkCLIConsoleConnection(t, designRead(t, h, "/api/snapshot")["providers"], false)
	writeTestFile(t, settingsPath(), `{
		"models":{"shown":["agy:gemini-4-carbon","claudecode:sonnet","claudecode:manual-model"],"capabilities":{
			"agy:gemini-4-carbon":{"context_tokens":200000,"reasoning_efforts":["low","high"]},
			"claudecode:sonnet":{"context_tokens":200000,"reasoning_efforts":["low","medium","high","xhigh","max"]}
		}}
	}`)
	starts := 0
	c.modelAgent = func(_ context.Context, _ string, args, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		starts++
		if !reflect.DeepEqual(args, []string{"agy", "acp", "--disable-telemetry"}) {
			t.Errorf("unexpected catalog process: %v", args)
		}
		return cliConsoleACP(t, starts == 2)
	}
	httpLookups := 0
	c.models = func(_ context.Context, _, provider string) (consoleModelList, error) {
		if !containsAccount(accountProviders, provider) {
			t.Errorf("HTTP model lookup received %q", provider)
		}
		httpLookups++
		return consoleModelList{}, nil
	}
	checkCLIConsoleDisconnected(t, readCLIConsoleModels(t, h))
	compareEqual(t, starts, 0)
	cliRouteInstall(t, dir)
	rows := designRead(t, h, "/api/snapshot")["providers"]
	checkCLIConsoleConnection(t, rows, true)
	models := readCLIConsoleModels(t, h)
	checkCLIConsoleModels(t, models, true)
	checkCLIConsoleModels(t, readCLIConsoleModels(t, h), false)
	t.Setenv("PATH", t.TempDir())
	checkCLIConsoleDisconnected(t, readCLIConsoleModels(t, h))
	compareEqual(t, starts, 2)
	compareEqual(t, httpLookups, 4*len(accountProviders))
	checkCLIConsoleSaves(t, h)
	return consoleRow{"providers": rows, "settings": designRead(t, h, "/api/settings"), "models": models}
}

func checkCLIConsoleConnection(t *testing.T, providers any, connected bool) {
	t.Helper()
	rows := map[string]map[string]any{}
	for _, value := range providers.([]any) {
		row := value.(map[string]any)
		rows[row["id"].(string)] = row
	}
	for _, provider := range []string{"agy", "claudecode"} {
		row := rows[provider]
		if row["cli"] != true || row["connected"] != connected || row["login"] == true || row["key"] == true {
			t.Fatalf("bad %s connection row: %v", provider, row)
		}
	}
}

func readCLIConsoleModels(t *testing.T, h http.Handler) map[string]json.RawMessage {
	t.Helper()
	var models map[string]json.RawMessage
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings/models")), &models))
	return models
}

func checkCLIConsoleDisconnected(t *testing.T, models map[string]json.RawMessage) {
	t.Helper()
	var status map[string]consoleModelStatus
	designOK(t, json.Unmarshal(models["status"], &status))
	if len(status) != len(accountProviders) || !status["codex"].OK {
		t.Fatal("disconnected CLI changed HTTP catalog status", status)
	}
	for provider, saved := range map[string]map[string]int{
		"agy":        {"gemini-4-carbon": 200000},
		"claudecode": {"sonnet": 200000, "manual-model": 0},
	} {
		var items []consoleModelItem
		designOK(t, json.Unmarshal(models[provider], &items))
		if len(items) != len(saved) {
			t.Fatal("live or saved model list incorrect after disconnect", provider, items)
		}
		for _, item := range items {
			if window, ok := saved[item.ID]; !ok || item.ContextTokens != window || item.Listed || item.CapabilityLookupFailed {
				t.Fatal("saved model not preserved across disconnect", provider, item)
			}
		}
	}
}

func checkCLIConsoleModels(t *testing.T, models map[string]json.RawMessage, agyOK bool) {
	t.Helper()
	var status map[string]consoleModelStatus
	designOK(t, json.Unmarshal(models["status"], &status))
	if !status["claudecode"].OK || status["agy"].OK != agyOK || !agyOK && !strings.Contains(status["agy"].Error, "fixture catalog unavailable") {
		t.Fatal(status)
	}
	checkCLIConsoleModel(t, models["claudecode"], "sonnet", true, []string{"low", "medium", "high", "xhigh", "max"})
	if agyOK {
		checkCLIConsoleModel(t, models["agy"], "gemini-4-carbon", true, []string{"low", "high"})
	} else {
		checkCLIConsoleModel(t, models["agy"], "gemini-4-carbon", false, nil)
	}
}

func checkCLIConsoleModel(t *testing.T, raw json.RawMessage, id string, listed bool, efforts []string) {
	t.Helper()
	var items []consoleModelItem
	designOK(t, json.Unmarshal(raw, &items))
	for _, item := range items {
		if item.ID == id && item.Listed == listed && reflect.DeepEqual(item.ReasoningEfforts, efforts) && item.CapabilityLookupFailed == !listed {
			return
		}
	}
	t.Fatalf("wanted %s listed=%t efforts=%v, got %s", id, listed, efforts, raw)
}

func checkCLIConsoleSaves(t *testing.T, h http.Handler) {
	t.Helper()
	var settings consoleRolesSnapshot
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings))
	entries := []config.Role{{Provider: "claudecode", Model: "sonnet", Effort: "high"}, {Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}}
	post := func(before, entries []config.Role) {
		body := mustJSON(t, consoleRow{"role": "reviewer", "before": before, "entries": entries})
		designStatus(t, consolePost(h, "/settings/roles", string(body)), 200, "")
	}
	post(settings.Roles["reviewer"], entries)
	var saved consoleRolesSnapshot
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &saved))
	if !reflect.DeepEqual(saved.Roles["reviewer"], entries) {
		t.Fatal("mixed chain not persisted", saved.Roles["reviewer"])
	}
	unknown := append(append([]config.Role(nil), entries...), config.Role{Provider: "claudecode", Model: "manual-model", Effort: "high"})
	body := mustJSON(t, consoleRow{"role": "reviewer", "before": entries, "entries": unknown})
	designStatus(t, consolePost(h, "/settings/roles", string(body)), 400, "roles.reviewer[2]: manual-model의 창을 모른다. 사용 모델에서 창을 적어라")
	designStatus(t, consolePost(h, "/settings/models/measure", `{"provider":"claudecode","model":"manual-model","window":true}`), 400, "")
	revision := designRead(t, h, "/api/settings")["revision"]
	judge := mustJSON(t, consoleRow{"mode": "chat", "provider": "claudecode", "model": "sonnet", "revision": revision})
	designStatus(t, consolePost(h, "/judge/settings", string(judge)), 400, "judge.provider")
}

func cliConsoleACP(t *testing.T, fail bool) (io.WriteCloser, io.ReadCloser, func() error, error) {
	in, stdin := io.Pipe()
	stdout, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		defer out.Close()
		done <- cliConsoleCatalogPeer(json.NewDecoder(in), json.NewEncoder(out), fail)
	}()
	return stdin, stdout, func() error {
		in.Close()
		out.Close()
		if err := <-done; err != nil {
			t.Errorf("fake ACP: %v", err)
		}
		return nil
	}, nil
}

func cliConsoleCatalogPeer(in *json.Decoder, out *json.Encoder, fail bool) error {
	for _, step := range []struct{ method, result string }{
		{"initialize", `{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}`},
		{"session/new", `{"sessionId":"console-catalog","configOptions":[{"id":"model","currentValue":"gemini-4-carbon","options":[{"value":"gemini-4-carbon"}]}]}`},
		{"session/set_config_option", `{"configOptions":[{"id":"model","currentValue":"gemini-4-carbon"},{"id":"thought_level","options":[{"value":"low"},{"value":"high"}]}]}`},
	} {
		var call struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if err := in.Decode(&call); err != nil {
			return err
		}
		if call.Method != step.method || len(call.ID) == 0 {
			return fmt.Errorf("expected %s, got %+v", step.method, call)
		}
		if step.method == "session/set_config_option" && (call.Params["sessionId"] != "console-catalog" || call.Params["configId"] != "model" || call.Params["value"] != "gemini-4-carbon") {
			return fmt.Errorf("bad model catalog selection: %v", call.Params)
		}
		if fail && step.method == "session/new" {
			return out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "error": consoleRow{"code": -32603, "message": "fixture catalog unavailable"}})
		}
		if err := out.Encode(consoleRow{"jsonrpc": "2.0", "id": call.ID, "result": json.RawMessage(step.result)}); err != nil {
			return err
		}
	}
	return nil
}

func checkCLIConsoleDOM(t *testing.T, fixture consoleRow) {
	t.Helper()
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	designOK(t, os.WriteFile(filepath.Join(dir, "cli-fixture.json"), mustJSON(t, fixture), 0600))
	writeTestFile(t, filepath.Join(dir, "cli-console.mjs"), cliConsoleDOM)
	runConsoleBrowser(t, dir, "cli-console.mjs")
}

const cliConsoleDOM = `
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {boot,run,flush,move,dispatch,V,document,$,Element,apiOverrides,baseFor} from './console_dom_fixture.mjs';
const {providers,settings,models}=JSON.parse(await readFile('cli-fixture.json','utf8'));
const cli=providers.filter(p=>p.cli);
const codex=providers.find(p=>p.id==='codex');codex.connected=true;
const codexModel={id:'gpt-6.1-sol',listed:true,context_tokens:1050000};
models.codex=[codexModel];
settings.accounts=[{provider:'codex',key:'codex',name:'test HTTP account',rank:1,connected:true}];
settings.judge={...settings.judge,mode:'chat',provider:'codex',model:codexModel.id};
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/models',models);apiOverrides.set('/api/quotas',[]);
apiOverrides.set('/api/design',{chats:[]});
Object.defineProperties(Element.prototype,{
 outerHTML:{set(html){const box=document.createElement('div');box.innerHTML=html;for(const child of [...box.children])this.before(child);this.remove();}},
 previousElementSibling:{get(){const items=this.parentElement?.children||[];return items[items.indexOf(this)-1];}}
});
globalThis.document=document;globalThis.designViews=V;
globalThis.window={matchMedia:()=>({matches:false}),addEventListener(){},innerWidth:1440};
globalThis.ResizeObserver=class{observe(){}disconnect(){}};
globalThis.MutationObserver=class{observe(){}disconnect(){}};
const source=(await readFile('./console/design.js','utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.designViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
boot('http://fixture.invalid/settings/accounts',undefined,false,D,null,false);
run('globalThis.CSS={escape:value=>value};window.innerWidth=1440;window.innerHeight=900;');
const base=baseFor('A');
base.snapshot.providers=providers.map(p=>p.id==='claudecode'?{...p,connected:false}:p);
await run('events.handlers.base({data:'+JSON.stringify(JSON.stringify({sources:[base]}))+'})');await flush();
for(const provider of cli){
 const group=document.querySelector('table.provider-table').querySelector('tbody[data-provider="'+provider.id+'"]');
 assert.ok(group,provider.name+' account row missing');
 assert.ok(group.textContent.includes(provider.name));
 assert.ok(group.textContent.includes(provider.command));
 assert.match(group.textContent,/터미널.*로그인/);
 assert.ok(group.textContent.includes(provider.id==='agy'?'연결됨':'연결 안 됨'));
 assert.equal(group.querySelectorAll('button').length,0);
}
document.querySelector('[data-action="account-add"]').click();
const add=$('account-choices');assert.ok(add.textContent.includes(codex.name));
for(const provider of cli)assert.ok(!add.textContent.includes(provider.name));
$('account-dialog').querySelector('[data-action="account-cancel"]').click();
await run('screenRows('+JSON.stringify({source:'A',providers})+')');await flush();
const mode=$('judge-mode');mode.value='chat';dispatch('change',{target:mode});await flush();
const judge=$('judge-chat-model');
const values=select=>select.options.map(option=>option.getAttribute('value'));
assert.deepEqual(values(judge),['','codex:gpt-6.1-sol']);
// Even when another surface reports a connected account, the provider kind excludes it from this picker.
const judgeFixture=document.createElement('select');
judgeFixture.innerHTML=V.judgeModels(models,[...settings.accounts,...cli.map(p=>({provider:p.id,connected:true}))],'');
assert.deepEqual(values(judgeFixture),['','codex:gpt-6.1-sol']);
await move('/settings/roles');
const keys=['agy:gemini-4-carbon','claudecode:sonnet'];
for(const role of ['implementer','reviewer']){
 const row=document.querySelector('tbody[data-role="'+role+'"]').querySelector('[data-role-row]');
 row.querySelector('.model-name').click();
 const menu=row.querySelector('.role-menu');assert.equal(menu.hidden,false);
 for(const key of keys)assert.ok(menu.querySelector('[data-pick="'+key+'"]'),role+' missing '+key);
 row.querySelector('.model-name').click();
}
$('models-card').querySelector('[data-action="models-fold"]').click();
const key='claudecode:manual-model', row=$('models-card').querySelector('[data-key="'+key+'"]');
assert.equal(row.hidden,false);
row.querySelector('[data-edit-part="window"]').click();
const panel=document.querySelector('.model-panel');
assert.ok(panel.matches(':popover-open'));
assert.ok(panel.querySelector('input[data-window="'+key+'"]'));
assert.ok(panel.querySelector('input[data-effort="'+key+'"]'),'exercise unavailable effort measurement as well');
assert.equal(panel.querySelectorAll('[data-action="models-measure"]').length,0);
await move('/design');
$('design-model').click();$('design-model-name').click();
const list=$('design-model-list');
for(const key of keys)assert.ok(list.querySelector('[data-value="'+key+'"]'),'design missing '+key);
console.log('PASS CLI accounts, role/design menus, judge exclusion and manual-only model editing');
`
