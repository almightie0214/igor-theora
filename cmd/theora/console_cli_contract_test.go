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
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCLIConsole(t *testing.T) {
	t.Run("Server", checkCLIConsoleServer)
	t.Run("DOM", checkCLIConsoleDOM)
}

const cliNoEffortModel = "gpt-oss-120b-medium"

type cliConsoleFixture struct {
	project, binDir     string
	store               *store.Store
	http                http.Handler
	starts, httpLookups int
}

func newCLIConsoleFixture(t *testing.T) *cliConsoleFixture {
	t.Helper()
	testHome(t)
	project, s, c, h := writeConsole(t)
	f := &cliConsoleFixture{project: project, binDir: cliRoutePATH(t, false), store: s, http: h}
	c.agy = fakeAgyBoundary(t, secretsDir()).slot
	writeTestFile(t, settingsPath(), `{
		"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}},
		"models":{"shown":["agy:gemini-4-carbon","claudecode:sonnet","claudecode:manual-model"],"capabilities":{
			"agy:gemini-4-carbon":{"context_tokens":200000,"reasoning_efforts":["low","high"]},
			"claudecode:sonnet":{"context_tokens":200000,"reasoning_efforts":["low","medium","high","xhigh","max"]}
		}}
	}`)
	c.modelAgent = func(_ context.Context, _ string, args, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		f.starts++
		if !reflect.DeepEqual(args, []string{"agy", "acp", "--disable-telemetry"}) {
			t.Errorf("unexpected catalog process: %v", args)
		}
		return cliConsoleACP(t, f.starts == 2)
	}
	c.models = func(_ context.Context, _, provider string) (consoleModelList, error) {
		if !containsAccount(accountProviders, provider) {
			t.Errorf("HTTP model lookup received %q", provider)
		}
		f.httpLookups++
		return consoleModelList{}, nil
	}
	return f
}

func checkCLIConsoleServer(t *testing.T) {
	f := newCLIConsoleFixture(t)
	h := f.http
	checkCLIConsoleConnection(t, designRead(t, h, "/api/snapshot")["providers"], false)
	checkCLIConsoleDisconnected(t, readCLIConsoleModels(t, h))
	compareEqual(t, f.starts, 0)
	cliRouteInstall(t, f.binDir)
	checkCLIConsoleConnection(t, designRead(t, h, "/api/snapshot")["providers"], true)
	models := readCLIConsoleModels(t, h)
	checkCLIConsoleModels(t, models, true)
	checkCLIConsoleModels(t, readCLIConsoleModels(t, h), false)
	t.Setenv("PATH", t.TempDir())
	checkCLIConsoleDisconnected(t, readCLIConsoleModels(t, h))
	compareEqual(t, f.starts, 2)
	compareEqual(t, f.httpLookups, 4*len(accountProviders))
	checkCLIConsoleSaves(t, h)
	t.Setenv("PATH", f.binDir)
	checkCLIConsoleDesignSave(t, f, models["agy"])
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
		checkCLIConsoleModel(t, models["agy"], cliNoEffortModel, true, []string{})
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

func checkCLIConsoleDesignSave(t *testing.T, f *cliConsoleFixture, agyCatalog json.RawMessage) {
	t.Helper()
	cfg, err := config.Load(projectConfigPath(f.project))
	designOK(t, err)
	var items []consoleModelItem
	designOK(t, json.Unmarshal(agyCatalog, &items))
	const window = 128000
	key := "agy:" + cliNoEffortModel
	cfg.Models.Shown = append(cfg.Models.Shown, key)
	for _, item := range items {
		if item.ID == cliNoEffortModel {
			cfg.Models.Capabilities[key] = config.ModelCapability{ContextTokens: window, ReasoningEfforts: item.ReasoningEfforts}
		}
	}
	revision := designRead(t, f.http, "/api/settings")["revision"]
	body := mustJSON(t, consoleRow{"revision": revision, "shown": cfg.Models.Shown, "capabilities": cfg.Models.Capabilities})
	designStatus(t, consolePost(f.http, "/settings/models", string(body)), 200, "")
	chat, err := f.store.AddDesignChat(t.Context(), "sandbox", nil, time.Now())
	designOK(t, err)
	// The picker inherits the previous effort when the new model has no slider choice.
	pick := fmt.Sprintf(`{"chat":%d,"model":{"provider":"agy","model":%q,"effort":"high"}}`, chat, cliNoEffortModel)
	out := consolePost(f.http, "/design/model", pick)
	designStatus(t, out, 200, "")
	var response struct{ Model config.RoleWindow }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
	want := config.RoleWindow{Provider: "agy", Model: cliNoEffortModel, Effort: "none", ContextTokens: window}
	compareEqual(t, response.Model, want)
	room, _, err := f.store.DesignChat(t.Context(), chat)
	designOK(t, err)
	var saved, initial config.RoleWindow
	designOK(t, json.Unmarshal([]byte(room.Model), &saved))
	compareEqual(t, saved, want)
	settings := designRead(t, f.http, "/api/settings")
	designOK(t, json.Unmarshal(mustJSON(t, settings["design_model"]), &initial))
	compareEqual(t, initial, want)
	designStatus(t, consolePost(f.http, "/design/model", fmt.Sprintf(`{"chat":%d,"model":{"provider":"agy","model":"gemini-4-carbon","effort":"max"}}`, chat)), 400, "effort")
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
	for _, step := range []struct{ method, model, result string }{
		{"initialize", "", `{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}`},
		{"session/new", "", `{"sessionId":"console-catalog","configOptions":[{"id":"model","currentValue":"gemini-4-carbon","options":[{"value":"gemini-4-carbon"},{"value":"` + cliNoEffortModel + `"}]}]}`},
		{"session/set_config_option", "gemini-4-carbon", `{"configOptions":[{"id":"model","currentValue":"gemini-4-carbon"},{"id":"thought_level","options":[{"value":"low"},{"value":"high"}]}]}`},
		{"session/set_config_option", cliNoEffortModel, `{"configOptions":[{"id":"model","currentValue":"` + cliNoEffortModel + `"}]}`},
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
		if step.method == "session/set_config_option" && (call.Params["sessionId"] != "console-catalog" || call.Params["configId"] != "model" || call.Params["value"] != step.model) {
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

func cliConsoleDOMFixture(t *testing.T) consoleRow {
	t.Helper()
	// PATH is isolated only for fixture API reads, not for the Node launcher.
	for _, name := range []string{"PATH", "PATHEXT"} {
		value, set := os.LookupEnv(name)
		defer func() {
			if set {
				designOK(t, os.Setenv(name, value))
			} else {
				designOK(t, os.Unsetenv(name))
			}
		}()
	}
	f := newCLIConsoleFixture(t)
	cliRouteInstall(t, f.binDir)
	return consoleRow{
		"providers": designRead(t, f.http, "/api/snapshot")["providers"],
		"settings":  designRead(t, f.http, "/api/settings"),
		"models":    readCLIConsoleModels(t, f.http),
	}
}

func checkCLIConsoleDOM(t *testing.T) {
	fixture := cliConsoleDOMFixture(t)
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
