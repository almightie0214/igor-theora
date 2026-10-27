package main

import (
	"bytes"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleMCPAddPreset(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	if rows := mcpRows(t, h); len(rows) != 0 {
		t.Fatal("missing file is not empty")
	}
	path := settingsFileIn("mcp.json")
	for _, body := range []string{`{"preset":"fetch"}`, `{"preset":"search"}`, `{"preset":"github","token":"saved-pat-unique"}`} {
		out := consolePost(h, "/mcp/add", body)
		if out.Code != 200 || strings.Contains(out.Body.String(), "saved-pat-unique") {
			t.Fatal("preset add failed or disclosed credentials", out.Code)
		}
	}
	servers, invalid, err := config.LoadMCP(path)
	if err != nil || len(invalid) != 0 || len(servers) != 3 {
		t.Fatal("preset file invalid")
	}
	want := map[string]config.MCPServer{
		"fetch":  {Command: []string{"uvx", "mcp-server-fetch"}, Tools: []string{"fetch"}},
		"search": {Command: []string{"uvx", "duckduckgo-mcp-server"}, Tools: []string{"search", "fetch_content"}},
		"github": {URL: "https://api.githubcopilot.com/mcp/", Token: "saved-pat-unique"},
	}
	if !reflect.DeepEqual(servers, want) {
		t.Fatal("preset definitions differ")
	}
	rows := mcpRows(t, h)
	if len(rows) != 3 || rows[1]["token_configured"] != true || rows[1]["kind"] != "url" {
		t.Fatal("preset public list differs")
	}
	checkMCPAddRejected(t, h, path)
}

func caseConsoleMCPDirect(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	defer server.Close()
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "mcp_direct_test.mjs"), `
import assert from 'node:assert/strict';
import {document,run,flush,move} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id), calls=[], waiting=[];
const next=path=>new Promise(resolve=>waiting.push({path,resolve}));
run('globalThis').mcpNetwork=async(path,options={})=>{
 const reply=await fetch(new URL(path,process.argv[2]),{...options,headers:{...options.headers,Origin:'http://localhost:1234'}});
 const text=await reply.text();
 calls.push({path,method:options.method||'GET',...(options.body?{body:JSON.parse(options.body)}:{})});
 const index=waiting.findIndex(w=>w.path===path);if(index>=0)waiting.splice(index,1)[0].resolve();
 return {ok:reply.ok,status:reply.status,text:async()=>text,json:async()=>JSON.parse(text)};
};
run("const baseFetch=fetch;fetch=(path,options={})=>{const url=new URL(path,location);if(url.pathname==='/api/mcp'||url.pathname.startsWith('/mcp/'))return mcpNetwork(url.pathname,options);if(url.pathname==='/api/settings')return Promise.resolve({ok:true,status:200,json:async()=>({accounts:[],roles:{},models:{},telegram:{},judge:{}})});return baseFetch(path,options);};");
const initial=next('/api/mcp');await move('/settings/mcp');await initial;await flush();
const section=$('mcp-section'),field=$('mcp-tools');
assert.ok(field,'missing read-only tools input');
assert.equal(field.parentElement.textContent,'읽기 도구 (공백으로 구분)');
assert.match(section.textContent,/대화/);assert.match(section.textContent,/구현·리뷰/);assert.match(section.textContent,/\{worktree\}.*command 서버의 읽기 도구만/);
assert.equal(run('settingsFormDirty("mcp")'),false,'a newly loaded form must be clean');
const pat=$('mcp-pat');pat.value='draft-pat';assert.equal(run('settingsFormDirty("mcp")'),true);run('paintSettings(state.settings)');
assert.equal($('mcp-pat'),pat);assert.equal(pat.value,'draft-pat');pat.value='';
const tools='definition \t references  diagnostics hover';field.value=tools;field.focus();
assert.equal(run('settingsFormDirty("mcp")'),true,'tool edit must make the form dirty');
run('paintSettings(state.settings)');await flush();
assert.equal($('mcp-tools'),field);assert.equal(field.value,tools);assert.equal(document.activeElement,field);
field.value='';assert.equal(run('settingsFormDirty("mcp")'),false,'clearing the edit must restore the baseline');field.value=tools;
$('mcp-name').value='language';$('mcp-command').value='runner --workspace {worktree}';$('mcp-token').value='direct-token-private';
const loaded=next('/api/mcp');section.querySelectorAll('[data-action="mcp-add"]').at(-1).click();await loaded;await flush();
assert.deepEqual(calls.filter(c=>c.path==='/mcp/add').at(-1).body,{name:'language',command:'runner --workspace {worktree}',url:'',token:'direct-token-private',tools});
assert.match($('mcp-section').textContent,/definition, references, diagnostics, hover/);
assert.equal(run('settingsFormDirty("mcp")'),false,'the saved form must start clean');
`)
	runConsoleBrowser(t, dir, "mcp_direct_test.mjs", server.URL)
	servers, invalid, err := config.LoadMCP(settingsFileIn("mcp.json"))
	want := config.MCPServer{Command: []string{"runner", "--workspace", "{worktree}"}, Token: "direct-token-private", Tools: []string{"definition", "references", "diagnostics", "hover"}}
	if err != nil || len(invalid) != 0 || !reflect.DeepEqual(servers["language"], want) {
		t.Fatalf("direct add = %+v, invalid=%v, err=%v", servers, invalid, err)
	}
	out := consolePost(h, "/mcp/add", `{"name":"remote","url":"https://example.invalid/mcp","tools":"list  inspect"}`)
	servers, invalid, err = config.LoadMCP(settingsFileIn("mcp.json"))
	if out.Code != 200 || err != nil || len(invalid) != 0 || !reflect.DeepEqual(servers["remote"], config.MCPServer{URL: "https://example.invalid/mcp", Tools: []string{"list", "inspect"}}) {
		t.Fatalf("direct URL add = %+v, status=%d, invalid=%v, err=%v", servers, out.Code, invalid, err)
	}
}

func caseConsoleMCPCredentialSnapshot(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	known := map[string]config.MCPServer{"old": {Token: "saved-pat-unique", Env: map[string]string{"KEY": "saved-env-unique"}}}

	clean := consoleMCPMask(dir, known)
	if clean("saved-pat-unique saved-env-unique") != "[redacted] [redacted]" {
		t.Fatal("credential snapshot was not masked")
	}
}

func caseConsoleMCPDOM(t *testing.T) {
	testHome(t)
	dir, _, _, h := writeConsole(t)
	seedConsoleMCP(t, dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	defer server.Close()
	runConsoleBrowser(t, consoleModuleDir(t, "console_mcp_test.mjs", "console_dom_fixture.mjs"), "console_mcp_test.mjs", server.URL)
}

func caseConsoleMCPDamaged(t *testing.T) {
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := settingsFileIn("mcp.json")
	for _, raw := range []string{`{"servers":{"good":{"command":["a"],"token":"saved-pat-unique"},"bad":{"url":"http://example.com","token":"saved-env-unique"}}}`, `{"servers":`} {
		mcpFile(t, dir, raw)
		for _, request := range [][2]string{{"/mcp/add", `{"preset":"fetch"}`}, {"/mcp/delete", `{"name":"good"}`}} {
			out := consolePost(h, request[0], request[1])
			if out.Code != 409 || !bytes.Equal([]byte(raw), mcpBytes(t, path)) {
				t.Fatal("damaged settings were changed", out.Code)
			}
			if strings.Contains(out.Body.String(), "saved-pat-unique") || strings.Contains(out.Body.String(), "saved-env-unique") {
				t.Fatal("error disclosed credentials")
			}
			if strings.Contains(raw, `"bad"`) && !strings.Contains(out.Body.String(), "mcp.json에 고칠 서버가 있습니다: bad") {
				t.Fatal("invalid server not identified")
			}
		}
	}
}

func checkMCPAddRejected(t *testing.T, h http.Handler, path string) {
	before := mcpBytes(t, path)
	for _, body := range []string{`{"preset":"github"}`, `{"name":"BAD","command":"uvx x"}`, `{"name":"both","command":"uvx x","url":"https://example.com"}`, `{"name":"http","url":"http://example.com"}`, `{"name":"empty","command":"  "}`, `{"preset":"other"}`, `{"preset":"fetch","name":"x"}`, `{"preset":"fetch","tools":"other"}`, `{"name":"x","command":"x","tools":[]}`, `{"name":"x","command":[]}`, `{"name":"x","command":"x","extra":"saved-pat-unique"}`} {
		if out := consolePost(h, "/mcp/add", body); out.Code != 400 || strings.Contains(out.Body.String(), "saved-pat-unique") {
			t.Fatal("invalid input accepted or disclosed", out.Code)
		}
		if !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("invalid add changed file")
		}
	}
	if out := consolePost(h, "/mcp/add", `{"preset":"fetch"}`); out.Code != 409 {
		t.Fatal("duplicate status", out.Code)
	}
	if !bytes.Equal(before, mcpBytes(t, path)) {
		t.Fatal("duplicate changed file")
	}
	for _, route := range []string{"/mcp/add", "/mcp/delete"} {
		req := httptest.NewRequest("POST", "http://localhost:1234"+route, strings.NewReader(`{"name":"fetch"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 403 || !bytes.Equal(before, mcpBytes(t, path)) {
			t.Fatal("foreign Origin changed MCP file", out.Code)
		}
	}
}

func mcpBytes(t *testing.T, path string) []byte {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mcpFile(t *testing.T, project, raw string) string {
	path := settingsFileIn("mcp.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mcpRows(t *testing.T, h http.Handler) []consoleRow {
	req := httptest.NewRequest("GET", "http://localhost:1234/api/mcp", nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatal("MCP GET status", out.Code)
	}
	for _, secret := range []string{"saved-pat-unique", "saved-env-unique"} {
		if strings.Contains(out.Body.String(), secret) {
			t.Fatal("MCP response disclosed credentials")
		}
	}
	var data struct {
		Servers []consoleRow `json:"servers"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	return data.Servers
}

func seedConsoleMCP(t *testing.T, dir string) {
	mcpFile(t, dir, `{"servers":{"online":{"command":["runner","saved-env-unique"],"tools":["look"],"env":{"KEY":"saved-env-unique"}},"broken":{"url":"https://example.com/mcp","token":"saved-pat-unique"},"waiting":{"command":["runner"]}}}`)
	raw := `{"at":"2026-10-18T00:00:00Z","servers":{"online":{"state":"connected","tools":7},"broken":{"state":"error","tools":0,"error":"connection failed saved-pat-unique saved-env-unique <img src=x>"}}}`
	if err := os.WriteFile(filepath.Join(dir, ".theora", "data", "mcp-status.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}
