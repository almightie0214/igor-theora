package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
)

func TestLanguageCli(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	t.Run("commands", languageCliCommands)
	t.Run("touches", languageCliTouches)
	t.Run("projects", languageCliProjects)
	t.Run("callback", languageCliCallback)
	t.Run("port", languageCliPort)
	t.Run("warning-toast", languageCliWarningToast)
}

func cliEnglish(t *testing.T, text string) {
	if strings.TrimSpace(text) == "" {
		t.Fatal("expected human-readable output")
	}
	for _, r := range text {
		if unicode.In(r, unicode.Hangul) {
			t.Fatalf("untranslated platform text: %q", text)
		}
	}
}

func languageCliCommands(t *testing.T) {
	testHome(t)
	dir, _ := executionTestProject(t)
	setEndpointContract(t, dir, 0)
	if err := projectRegistryUpdate(func(registry *projectRegistry) error {
		registry.Projects = []projectEntry{{Name: "Example", Path: dir}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"project", "list"}} {
		code, out, stderr := invoke(t, dir, args...)
		if code != 0 || stderr != "" {
			t.Fatal(args, code, out, stderr)
		}
		cliEnglish(t, out)
	}
	setEndpointContract(t, dir, 1)
	code, out, stderr := invoke(t, dir, "status")
	if code != 0 || stderr != "" {
		t.Fatal("contract 1 status", code, out, stderr)
	}
	cliEnglish(t, out)
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[]}`)
	code, out, stderr = invoke(t, dir, "gate")
	if code != 2 || out != "" {
		t.Fatal(code, out, stderr)
	}
	cliEnglish(t, stderr)
	if !strings.Contains(stderr, "theora.gate.json") {
		t.Fatal("gate failure lost its file context", stderr)
	}
}

func languageCliTouches(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"candidates", "head-unavailable"} {
		t.Run(mode, func(t *testing.T) {
			project, s, _, _ := writeConsole(t)
			path := filepath.Join(t.TempDir(), "goal.json")
			writeTestFile(t, path, `{"id":"english-touches","title":"Example","spec":"Change core/graph/spec.go","tasks":[{"id":"first","title":"First","spec":"Change core/graph/spec.go"}]}`)
			metadata := func(_ context.Context, dir string, _ ...string) ([]byte, error) {
				if dir != project {
					t.Fatal("wrong project for touches candidates", dir)
				}
				if mode == "head-unavailable" {
					return nil, errors.New("head unavailable")
				}
				return []byte("core/graph/spec.go\x00unrelated.go\x00"), nil
			}
			code, err := addGoalFromGit(contractContext(t), s, path, project, testIssues(), io.Discard, metadata)
			var invalid *graph.SpecError
			if code != 2 || !errors.As(err, &invalid) || invalid.Rule != "touches_required" {
				t.Fatal(code, err)
			}
			cliEnglish(t, err.Error())
			if mode == "head-unavailable" {
				if !strings.Contains(err.Error(), "cannot list repository head") {
					t.Fatal("missing head lookup failure context", err)
				}
				return
			}
			if !strings.Contains(err.Error(), "core/graph/spec.go") || !strings.Contains(strings.ToLower(err.Error()), "candidate") {
				t.Fatal("missing touches candidate guidance", err)
			}
		})
	}
}

func languageCliProjects(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"duplicate", "warn", "success"} {
		t.Run(mode, func(t *testing.T) {
			home := projectHome(t)
			if err := lang.Save(home, "en"); err != nil {
				t.Fatal(err)
			}
			_, _, c, h := writeConsole(t)
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
			switch mode {
			case "duplicate":
				writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "same", Path: t.TempDir()}})
			case "warn":
				writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "held")
			}
			stub := &projectStub{}
			c.projectAdd = func(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
				return projectAddWithGit(ctx, a, cwd, out, projectStubInspect(t, dir, stub), stubBoundary(stub))
			}
			data, err := json.Marshal(consoleRow{"name": "same", "path": dir})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "duplicate" {
				_, code, err := c.addProject(contractContext(t), data)
				if code != 400 || !errors.Is(err, errProjectExists) {
					t.Fatal("translated duplicate lost its cause", code, err)
				}
			}
			r := consolePost(h, "/project/add", string(data))
			want := 200
			if mode == "duplicate" {
				want = 400
			}
			if r.Code != want {
				t.Fatal(r.Code, r.Body)
			}
			var result struct {
				Output string `json:"output"`
				Error  string `json:"error"`
				Warn   bool   `json:"warn"`
			}
			if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			cliEnglish(t, result.Output+result.Error)
			if result.Warn != (mode == "warn") {
				t.Fatal("warning must be structured independently of output language", r.Body)
			}
			if mode == "warn" {
				checkProjectDatabase(t, dir)
				registry, err := projectRegistryRead()
				if err != nil || len(registry.Projects) != 0 {
					t.Fatal("list failure did not remain a list-only failure", registry, err)
				}
			}
		})
	}
}

func languageCliCallback(t *testing.T) {
	testHome(t)
	for _, success := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "success"}[success], func(t *testing.T) {
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/token" {
					io.WriteString(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3600,"account":{"uuid":"example"}}`)
					return
				}
				io.WriteString(w, `{"tag_name":"0.0.1"}`)
			}))
			defer server.Close()
			urls, done := make(chan string, 1), make(chan error, 1)
			authPath := filepath.Join(t.TempDir(), "auth.json")
			go func() {
				_, err := codex.Login(ctx, codex.LoginOptions{Path: authPath, Listen: "127.0.0.1:0", Config: codex.PKCEConfig{Provider: "claude", CallbackPath: "/callback"}, AuthorizeURL: server.URL + "/authorize", TokenURL: server.URL + "/token", ReleaseBaseURL: server.URL, Out: loginURLWriter{urls}})
				done <- err
			}()
			var address string
			select {
			case address = <-urls:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			authorize, err := url.Parse(address)
			if err != nil {
				t.Fatal(err)
			}
			callback, err := url.Parse(authorize.Query().Get("redirect_uri"))
			if err != nil {
				t.Fatal(err)
			}
			query := url.Values{"state": {authorize.Query().Get("state")}, "error": {"access_denied"}}
			want := 400
			if success {
				query = url.Values{"state": {authorize.Query().Get("state")}, "code": {"accepted"}}
				want = 200
			}
			callback.RawQuery = query.Encode()
			request, err := http.NewRequestWithContext(ctx, "GET", callback.String(), nil)
			if err != nil {
				t.Fatal(err)
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode != want {
				t.Fatal(response.StatusCode, string(body), err)
			}
			cliEnglish(t, string(body))
			select {
			case err := <-done:
				if (err == nil) != success {
					t.Fatal("login outcome", err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}

func languageCliPort(t *testing.T) {
	testHome(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, cause := openWakePort(listener.Addr().String())
	if cause == nil {
		t.Fatal("busy wake port was accepted")
	}
	var stderr bytes.Buffer
	stderr.WriteString(cause.Error())
	cliEnglish(t, stderr.String())
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := lang.Save(home, "ko"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lang.Save(home, "en"); err != nil {
			t.Error(err)
		}
	})
	code, err, reason := parentExit(contractContext(t), t.TempDir(), 1, stderr.Bytes(), cause)
	if code != 1 || err != cause || reason != "port" {
		t.Fatal("English child port signal was not recognized", code, err, reason, stderr.String())
	}
}

func languageCliWarningToast(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "language-cli.mjs"), cliWarningScenario)
	runConsoleBrowser(t, dir, "language-cli.mjs")
}

const cliWarningScenario = `import assert from 'node:assert/strict';
import {run,move,flush,$,document} from './console_dom_fixture.mjs';
await move('/projects');
run("langCode='en'");
run("const originalProjectFetch=fetch;let cliWarn=true;fetch=async(path,options)=>new URL(path,location).pathname==='/project/add'?{ok:true,status:200,text:async()=>JSON.stringify({output:'Registry: WARN locked',warn:cliWarn})}:originalProjectFetch(path,options)");
for(const warning of [true,false]) {
 run('cliWarn='+warning);
 const opener=$('page-create').querySelector('button');assert.equal(opener.checkVisibility(),true);opener.click();await flush();
 $('project-path').value='/isolated/new';$('project-name').value='Example';
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal($('project-dialog'),null);
 const notice=$('toasts').querySelector('[data-toast-key="project-add"]');
 assert.ok(notice.textContent.includes('Registry: WARN locked'));
 if(warning) {
  assert.equal(notice.dataset.toastStay,'true');assert.equal(notice.toastTimer,undefined);
  notice.dispatchEvent({type:'pointerleave'});notice.dispatchEvent({type:'focusout',relatedTarget:document.body});
  assert.equal(notice.toastTimer,undefined);assert.equal(notice.isConnected,true);
 }else assert.equal(notice.dataset.toastStay,undefined);
 notice.querySelector('button').click();assert.equal(notice.isConnected,false);
}
console.log('PASS English project response warn controls persistent toast and explicit dismissal');
`
