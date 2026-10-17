package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestConsoleProviderKey(t *testing.T) {
	t.Parallel()
	project, s, c, h := writeConsole(t)
	var status atomic.Int32
	var hits atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v1/models" || r.URL.RawQuery != "limit=1" || r.Method != "GET" || r.Header.Get("x-api-key") != testClaudeKey || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Error("wrong key verification", r.URL, r.Header)
		}
		if status.Load() == 302 {
			w.Header().Set("Location", "/redirect")
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, testClaudeKey)
	}))
	defer srv.Close()
	c.claudeModels = srv.URL + "/v1/models?limit=1"
	checkInvalidClaudeKeys(t, h, &hits)
	body := `{"provider":"claude","key":"  ` + testClaudeKey + `  "}`
	checkRefusedClaudeKeys(t, h, &hits, &status, body)
	checkSavedClaudeKey(t, project, c, h, &status, body)
	quotas, err := consoleQuotas(context.Background(), s, project)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, q := range quotas {
		if q["key"] == "claude-2" {
			found = q["kind"] == "api_key"
		}
	}
	if !found {
		t.Fatal("quota row missing key kind", quotas)
	}
	srv.Close()
	if r := consolePost(h, "/provider/key", body); r.Code != 502 || strings.Contains(r.Body.String(), testClaudeKey) {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"claude","account":"claude-2"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(filepath.Join(project, ".theora", "config", "claude-auth-2.json")); !os.IsNotExist(err) {
		t.Fatal("key not deleted", err)
	}
}

func checkInvalidClaudeKeys(t *testing.T, h http.Handler, hits *atomic.Int32) {
	for _, body := range []string{`{"provider":"codex","key":"` + testClaudeKey + `"}`, `{"provider":"claude","key":""}`, `{"provider":"claude","key":"1234567890123456789"}`, `{"provider":"claude","key":"1234567890 1234567890"}`, `{"provider":"claude","key":"` + strings.Repeat("a", 513) + `"}`, `{"provider":"claude","key":"` + testClaudeKey + `","extra":1}`} {
		if r := consolePost(h, "/provider/key", body); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid input sent", hits.Load())
	}
}

func checkRefusedClaudeKeys(t *testing.T, h http.Handler, hits, status *atomic.Int32, body string) {
	for code, want := range map[int]int{401: 400, 403: 400, 500: 502, 302: 502} {
		status.Store(int32(code))
		before := hits.Load()
		r := consolePost(h, "/provider/key", body)
		if r.Code != want || strings.Contains(r.Body.String(), testClaudeKey) {
			t.Fatal(code, r.Code, r.Body)
		}
		if code == 401 && !strings.Contains(r.Body.String(), "키가 거부됐습니다") {
			t.Fatal(r.Body)
		}
		if want == 502 && !strings.Contains(r.Body.String(), fmt.Sprint(code)) {
			t.Fatal(r.Body)
		}
		if hits.Load() != before+1 {
			t.Fatal("followed redirect")
		}
	}
}

func checkSavedClaudeKey(t *testing.T, project string, c *consoleControl, h http.Handler, status *atomic.Int32, body string) {
	dir := filepath.Join(project, ".theora", "config")
	if got := accountFiles(dir, "claude"); len(got) != 0 {
		t.Fatal("failed check wrote account", got)
	}
	// An existing OAuth account stays first; API keys append, never replace it.
	writeProviderLogin(t, filepath.Join(dir, "claude-auth.json"), "claude", "subscription", time.Now().Add(time.Hour), time.Now())
	status.Store(200)
	for range 2 {
		r := consolePost(h, "/provider/key", body)
		if r.Code != 200 || strings.Contains(r.Body.String(), testClaudeKey) {
			t.Fatal(r.Code, r.Body)
		}
	}
	path := filepath.Join(dir, "claude-auth-2.json")
	auth, err := codex.LoadAuth(path)
	if err != nil || auth.APIKey != testClaudeKey {
		t.Fatal("key not stored correctly", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666 {
		t.Fatal(info, err)
	}
	if got := readAccountOrder(dir, "claude", nil); !reflect.DeepEqual(got, []string{"claude", "claude-2"}) {
		t.Fatal(got)
	}
	if files := accountFiles(dir, "claude"); len(files) != 2 {
		t.Fatal("duplicate key added file", files)
	}
	if temps, _ := filepath.Glob(filepath.Join(dir, "login-*.tmp")); len(temps) != 0 {
		t.Fatal("left key temporary files", temps)
	}
	checkClaudeKeyMetadata(t, project, h)
}

func checkClaudeKeyMetadata(t *testing.T, project string, h http.Handler) {
	row := consoleAccount(project, "claude", "claude-2", 2, accountState{})
	raw, _ := json.Marshal(row)
	if row["kind"] != "api_key" || row["name"] != "API 키 …abcd" || row["plan"] != "API 크레딧" || row["expires_at"] != nil || strings.Contains(string(raw), testClaudeKey) {
		t.Fatal("key metadata", string(raw))
	}
	for _, path := range []string{"/api/settings", "/api/snapshot"} {
		if text := servedConsoleText(t, h, path); strings.Contains(text, testClaudeKey) {
			t.Fatal("key in public response", path)
		}
	}
}

func TestConsoleModelsUseKeyAccount(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	path := writeClaudeKey(t, project, 2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := consoleModels(ctx, project, "claude"); !errors.Is(err, context.Canceled) {
		t.Fatal("consoleModels did not reach the numbered key account", err)
	}
	// Selection is shared by consoleModels, savedToken and engineRefreshed.
	auth, selected, err := consoleModelAuth(project, "claude")
	if err != nil || selected != path || !auth.IsAPIKey() {
		t.Fatal(selected, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != testClaudeKey || r.Header.Get("Authorization") != "" {
			t.Error("model headers", r.Header)
		}
		fmt.Fprint(w, `{"data":[{"id":"claude-test"}]}`)
	}))
	defer srv.Close()
	opts := claude.Options(auth)
	opts.ModelsURL = srv.URL
	list, err := consoleModelNames(context.Background(), "claude", auth, opts)
	if err != nil || !reflect.DeepEqual(list.IDs, []string{"claude-test"}) {
		t.Fatal(list, err)
	}
	c := &consoleControl{project: project}
	if c.savedToken("claude") != "" || c.engineRefreshed(context.Background(), "claude", "") {
		t.Fatal("key tried OAuth refresh")
	}
	// Unreadable leading accounts are skipped, and explicit priority beats numbering.
	writeTestFile(t, filepath.Join(project, ".theora", "config", "claude-auth.json"), `{}`)
	if _, selected, err = consoleModelAuth(project, "claude"); err != nil || selected != path {
		t.Fatal(selected, err)
	}
}

func TestConsoleClaudeKeyAssets(t *testing.T) {
	t.Parallel()
	views, err := os.ReadFile("console/views.js")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := json.Marshal(string(views))
	j, _ := json.Marshal(string(js))
	runDesignJS(t, `import assert from 'node:assert/strict';
 const source=`+string(v)+`, js=`+string(j)+`;
 const V=await import('data:text/javascript;base64,'+Buffer.from(source.replace(/^import .*;$/gm,'').replace('export {columnCount};','')).toString('base64'));
 const a={provider:'claude',key:'claude-2',rank:1,name:'API 키 …abcd',kind:'api_key',plan:'API 크레딧',connected:true,state:'exhausted',reason:'credit: low',until:'2030-01-01T01:00:00Z',windows:[{label:'5h',used_percent:100}]};
 const groups=V.accountGroups({accounts:[a]});
 assert.equal((groups.match(/<tbody data-provider=/g)||[]).length,3);
 const dialog=V.accountDialog();assert.ok(dialog.includes('Claude API 키'));assert.ok(dialog.includes('type="password"'));assert.ok(dialog.includes('워크스페이스 ID (선택)'));assert.ok(dialog.includes('id="claude-workspace-input"'));
 const row=V.accountRow(a);assert.ok(row.includes('API 크레딧'));assert.ok(row.includes('크레딧 소진'));assert.ok(!row.includes('토큰 만료'));assert.ok(!row.includes('5h'));
 assert.deepEqual(V.quotaCells(a,{claude:true}),V.quotaCells(a,{claude:false}));assert.ok(!V.quotaCells(a).includes('quota-line'));
 assert.ok(!V.quotaDetails(a,a.key).includes('quota-window'));
 const input={value:'secret'}, workspace={value:' wrkspc_test '}, form={hidden:true,querySelector(){return this;}};input.focus=()=>input.focused=true;
 const $=id=>id==='claude-key-input'?input:id==='claude-workspace-input'?workspace:form;let sent,failPost=false;
 const post=async(path,body)=>{assert.equal(input.value,body.key);sent={path,body};if(failPost)throw new Error('rejected key');};
 const send=new Function('$','post',js.slice(js.indexOf('async function sendAction('),js.indexOf('const tableSizing='))+';return sendAction;')($,post);
 await send('provider-key',{});assert.deepEqual(sent,{path:'/provider/key',body:{provider:'claude',key:'secret',workspace_id:'wrkspc_test'}});
 assert.equal(input.value,'');
 input.value='secret';workspace.value='';await send('provider-key',{});assert.deepEqual(sent,{path:'/provider/key',body:{provider:'claude',key:'secret',workspace_id:''}});assert.equal(input.value,'');
 failPost=true;input.value='unsaved-secret';workspace.value=' wrkspc_keep ';
 await assert.rejects(send('provider-key',{}),/rejected key/);
 assert.deepEqual(sent,{path:'/provider/key',body:{provider:'claude',key:'unsaved-secret',workspace_id:'wrkspc_keep'}});
 assert.equal(input.value,'unsaved-secret');assert.equal(workspace.value,' wrkspc_keep ');
 const open=js.slice(js.indexOf("if(action==='provider-key-open')"),js.indexOf("if(action==='models-refresh')"));
 new Function('$','action',open)($,'provider-key-open');assert.equal(form.hidden,false);assert.equal(input.focused,true);
 const state={quotaPending:1,quotaTimer:4,quotas:[a,{connected:false,provider:'codex'}]};let cleared=0;
 const functions=js.slice(js.indexOf('function quotaProgress()'),js.indexOf('async function refreshQuota()'));
 new Function('state','clearTimeout',functions+';quotaProgress();')(state,()=>cleared++);
 assert.equal(state.quotaPending,0);assert.equal(cleared,1);
 state.quotaPending=1;state.quotas.push({connected:true,observed_at:'0001-01-01'});
 new Function('state','clearTimeout',functions+';quotaProgress();')(state,()=>cleared++);assert.equal(state.quotaPending,1);
 console.log('Claude key controls, rows, quota cells and refresh progress passed');`)
}
