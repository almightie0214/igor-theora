package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

type appLaunchCase struct {
	name, binary, state, failure, message       string
	observation                                 string
	browser, localState, installed, wantProfile string
	vacant, empty, terminal, chromeInstall      bool
	status, code, launches, starts, windows     int
}

func TestAppLaunch(t *testing.T) {
	for _, tc := range []appLaunchCase{
		{name: "new UI", vacant: true, launches: 1, starts: 1, windows: 1},
		{name: "UI becoming ready", vacant: true, failure: "starting", launches: 1, starts: 1, windows: 1},
		{name: "running UI", state: "running", windows: 1},
		{name: "restarting engine", state: "restarting", windows: 1},
		{name: "stopped engine", state: "stopped", starts: 1, windows: 1},
		{name: "already started", status: 409, starts: 1, windows: 1},
		{name: "different startup project", binary: "same", state: "running", windows: 1},
		{name: "different binary", binary: "other", code: 1, message: "other.exe"},
		{name: "same binary case", binary: "case", state: "running", windows: 1},
		{name: "unknown service", failure: "service", code: 1, message: "7470"},
		{name: "unresponsive service", failure: "connection", code: 1, message: "7470"},
		{name: "UI timeout", vacant: true, failure: "timeout", code: 1, launches: 1, message: "ui.log"},
		{name: "git missing", failure: "git", code: 1, message: "Git"},
		{name: "empty registry", empty: true, vacant: true, launches: 1, starts: 1, windows: 1},
		{name: "add failure", empty: true, failure: "add", code: 1, message: "project diagnostic"},
		{name: "registry write failure", empty: true, failure: "registry write", code: 1, message: "registry diagnostic"},
		{name: "browser missing", failure: "browser", state: "running", code: 1, message: "Chrome"},
		{name: "terminal console", terminal: true, state: "running", windows: 1},
		{name: "unsupported desktop", failure: "platform", code: 2, message: "Windows"},
		{name: "UI start failure", vacant: true, failure: "launch", code: 1, launches: 1, message: "launch failed"},
		{name: "engine failure", status: 500, starts: 1, code: 1, message: "engine failed"},
		{name: "engine observation failure", failure: "observation", code: 1, message: "503"},
		{name: "engine state read error", observation: `{"engines":{"source":{"error":"run.state diagnostic"}}}`, code: 1, message: "run.state diagnostic"},
		{name: "unreadable source", observation: `{"engines":{},"projects":[{"path":"source","error":"DB diagnostic"}],"partial":true}`, code: 1, message: "DB diagnostic"},
		{name: "no engine observation", observation: `{"engines":{}}`, code: 1, message: "no engine observation"},
		{name: "invalid engine observation", observation: `{"engines":{"source":{"state":""}}}`, code: 1, message: "invalid state"},
		{name: "window start failure", failure: "window", state: "running", windows: 1, code: 1, message: "window failed"},
		{name: "installed current profile", browser: "MSEDGE.EXE", localState: `{"profile":{"last_used":"Profile 2"}}`, installed: "Profile 2", wantProfile: "Profile 2", state: "running", windows: 1},
		{name: "installed other profile", browser: "msedge.exe", localState: `{"profile":{"last_used":"Profile 2"}}`, installed: "Default", state: "running", windows: 1},
		{name: "installed default profile", browser: "msedge.exe", installed: "Default", wantProfile: "Default", state: "running", windows: 1},
		{name: "installed other browser", browser: "chrome.exe", installed: "Default", state: "running", windows: 1},
		{name: "installed Chrome profile", browser: "chrome.exe", installed: "Default", chromeInstall: true, wantProfile: "Default", state: "running", windows: 1},
		{name: "missing profile key", browser: "msedge.exe", localState: `{}`, installed: "Default", wantProfile: "Default", state: "running", windows: 1},
		{name: "empty current profile", browser: "msedge.exe", localState: `{"profile":{"last_used":""}}`, installed: "Default", wantProfile: "Default", state: "running", windows: 1},
		{name: "invalid browser state", browser: "msedge.exe", localState: `{`, state: "running", code: 1, message: "read installed app"},
		{name: "unreadable browser state", browser: "msedge.exe", failure: "local state", state: "running", code: 1, message: "read installed app"},
		{name: "installation path error", browser: "msedge.exe", localState: `{"profile":{"last_used":"\u0000"}}`, state: "running", code: 1, message: "read installed app"},
		{name: "installation is not directory", browser: "msedge.exe", installed: "Default", failure: "app file", state: "running", windows: 1},
	} {
		t.Run(tc.name, func(t *testing.T) { checkAppLaunch(t, tc) })
	}
	for _, tc := range []appGitCase{
		{name: "git wait then installed", action: "tick", foundAt: 2, guides: 1},
		{name: "git confirm checks immediately", action: "confirm", foundAt: 2, guides: 1},
		{name: "git confirm still missing", action: "confirm", foundAt: 3, guides: 2},
		{name: "git cancel", action: "cancel", code: 1, guides: 1},
		{name: "git appears on cancel", action: "cancel", foundAt: 2, guides: 1},
		{name: "git quit queued before display", action: "early", foundAt: 2, guides: 1},
		{name: "git wait interrupted", action: "interrupt", code: 1, guides: 1, diagnostic: "context canceled"},
		{name: "git dialog failure", action: "error", code: 1, guides: 1, diagnostic: "dialog diagnostic"},
		{name: "git dialog close failure", action: "close error", foundAt: 2, code: 1, guides: 1, diagnostic: "close diagnostic"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkAppGitGuide(t, tc) })
	}
	t.Run("fixed app id", func(t *testing.T) {
		if got := consoleAppID(); got != "hmjjpkfofnkhbfeohihlbakllidmblpm" {
			t.Fatalf("app id: %q", got)
		}
	})
	t.Run("fixed UI binary header", checkAppBinaryHeader)
	t.Run("inherited consoles", checkAppInheritedConsole)
}

type appGitCase struct {
	name, action, diagnostic string
	foundAt, code, guides    int
}

func checkAppGitGuide(t *testing.T, tc appGitCase) {
	f := newAppLaunchFixture(t, appLaunchCase{state: "running"})
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	checks, guides, exits := 0, 0, 0
	missing := errors.New("Git: winget install --id Git.Git -e --source winget\nhttps://git-scm.com/download/win")
	f.opts.git = func(context.Context) error {
		checks++
		if tc.foundAt > 0 && checks >= tc.foundAt {
			return nil
		}
		return missing
	}
	f.opts.gitGuide = func(text string, ready chan<- func() error) (bool, error) {
		guides++
		defer func() { exits++ }()
		if !strings.Contains(text, "winget install --id Git.Git -e --source winget") || !strings.Contains(text, "https://git-scm.com/download/win") {
			t.Error("missing Git installation instructions")
		}
		if tc.action == "error" {
			return false, errors.New("dialog diagnostic")
		}
		quit, display := make(chan struct{}, 1), make(chan struct{})
		ready <- func() error {
			quit <- struct{}{}
			close(display)
			if tc.action == "close error" {
				return errors.New("close diagnostic")
			}
			return nil
		}
		if tc.action == "confirm" || tc.action == "cancel" {
			return tc.action == "confirm", nil
		}
		if tc.action == "early" {
			// Display cannot begin until the close request is already queued.
			<-display
		}
		<-quit
		return false, nil
	}
	f.opts.gitTicks = func() (<-chan time.Time, func()) {
		ticks := make(chan time.Time, 1)
		if tc.action == "interrupt" {
			cancel()
		} else if tc.action != "confirm" && tc.action != "cancel" {
			ticks <- time.Time{}
		}
		return ticks, func() {}
	}
	f.opts.install = func(_ context.Context, binary string) (string, error) {
		if exits != guides || exits == 0 {
			t.Error("installation continued before the Git dialog returned")
		}
		return binary, nil
	}
	var stderr bytes.Buffer
	code := appLaunch(ctx, "unused cwd", &stderr, f.opts)
	wantWindows := 1
	if tc.code != 0 {
		wantWindows = 0
	}
	if code != tc.code || f.windows != wantWindows || guides != tc.guides || exits != guides {
		t.Fatalf("code=%d windows=%d guides=%d exits=%d stderr=%s", code, f.windows, guides, exits, stderr.String())
	}
	if tc.diagnostic != "" && !strings.Contains(stderr.String(), tc.diagnostic) {
		t.Fatalf("lost dialog diagnostic %q: %s", tc.diagnostic, stderr.String())
	}
	if tc.action == "cancel" && tc.code == 1 && (!strings.Contains(stderr.String(), "winget install --id Git.Git -e --source winget") || !strings.Contains(stderr.String(), "https://git-scm.com/download/win")) {
		t.Fatalf("cancel lost installation instructions: %s", stderr.String())
	}
}

type appLaunchFixture struct {
	opts                                                  appLaunchOptions
	project, binary                                       string
	launches, starts, windows, hides, adds, reads, probes int
	notices                                               []string
	ready                                                 bool
}

func newAppLaunchFixture(t *testing.T, tc appLaunchCase) *appLaunchFixture {
	if tc.state == "" {
		tc.state = "stopped"
	}
	testHome(t)
	project := t.TempDir()
	binary := filepath.Join(project, "theora.exe")
	f := &appLaunchFixture{project: project, binary: binary}
	opts := appLaunchSettings()
	opts.console = func() (uint32, error) {
		if tc.failure == "platform" {
			return 0, errBrowserPlatform
		}
		if tc.terminal {
			return 2, nil
		}
		return 1, nil
	}
	opts.hide = func() error { f.hides++; return nil }
	opts.notice = func(text string) error { f.notices = append(f.notices, text); return nil }
	opts.git = func(context.Context) error {
		if tc.failure == "git" {
			return errors.New("Git missing")
		}
		return nil
	}
	opts.gitGuide = func(_ string, ready chan<- func() error) (bool, error) {
		ready <- func() error { return nil }
		return false, nil
	}
	opts.gitTicks = func() (<-chan time.Time, func()) { return nil, func() {} }
	opts.registry = func() (projectRegistry, error) {
		if tc.empty {
			return projectRegistry{}, nil
		}
		return projectRegistry{Projects: []projectEntry{{Name: "first", Path: project}, {Name: "second", Path: "unused"}}}, nil
	}
	opts.add = func(_ context.Context, a arguments, _ string, out io.Writer) (int, error) {
		f.adds++
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		if a.project != filepath.Join(home, "Theora") || a.name != "Theora" {
			t.Fatalf("project add: %+v", a)
		}
		if tc.failure == "add" {
			fmt.Fprint(out, "project diagnostic")
			return 2, errors.New("add failed")
		}
		if tc.failure == "registry write" {
			out.(*projectWriteOutput).projectWarning()
			fmt.Fprint(out, "registry diagnostic")
			return 0, nil
		}
		f.project = a.project
		return 0, os.MkdirAll(a.project, 0700)
	}
	opts.binary = func() (string, error) { return binary, nil }
	opts.install = func(_ context.Context, binary string) (string, error) { return binary, nil }
	opts.vacant = func() (bool, error) { return tc.vacant, nil }
	opts.do = func(r *http.Request) (*http.Response, error) { return f.response(t, tc, r) }
	opts.wait = func(ctx context.Context, delay time.Duration) error {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 15*time.Second {
			t.Fatal("missing UI deadline")
		}
		if tc.failure == "starting" {
			return nil
		}
		return context.DeadlineExceeded
	}
	opts.launch = func(binary string, args []string, project, log string, hidden ...bool) (int, func() error, error) {
		f.launches++
		if tc.failure == "launch" {
			return 0, nil, errors.New("launch failed")
		}
		if project != f.project || binary != f.binary {
			t.Fatalf("UI target: %s %s", binary, project)
		}
		checkAppConsole(t, binary, args, project, log, hidden)
		return 10, func() error { t.Error("launcher must not wait for UI exit"); return nil }, nil
	}
	f.setBrowser(t, tc, &opts)
	f.opts = opts
	return f
}

func (f *appLaunchFixture) setBrowser(t *testing.T, tc appLaunchCase, opts *appLaunchOptions) {
	root := t.TempDir()
	data := filepath.Join(root, "Microsoft", "Edge", "User Data")
	if tc.chromeInstall {
		data = filepath.Join(root, "Google", "Chrome", "User Data")
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(data, "Local State")
	if tc.localState != "" {
		if err := os.WriteFile(statePath, []byte(tc.localState), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if tc.failure == "local state" {
		if err := os.Mkdir(statePath, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if tc.installed != "" {
		path := filepath.Join(data, tc.installed, "Web Applications", "Manifest Resources", "hmjjpkfofnkhbfeohihlbakllidmblpm")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		var err error
		if tc.failure == "app file" {
			err = os.WriteFile(path, nil, 0600)
		} else {
			err = os.Mkdir(path, 0700)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	browser := tc.browser
	if browser == "" {
		browser = "browser.exe"
	}
	browser = filepath.Join(root, browser)
	opts.browser = func() (string, error) {
		if tc.failure == "browser" {
			return "", errBrowserMissing
		}
		return browser, nil
	}
	opts.profile = func(binary string) (string, error) { return installedAppProfile(root, binary) }
	opts.window = func(binary string, args []string) error {
		f.windows++
		want := []string{"--app=" + appAddress + "/"}
		if tc.wantProfile != "" {
			want = []string{"--profile-directory=" + tc.wantProfile, "--app-id=hmjjpkfofnkhbfeohihlbakllidmblpm"}
		}
		if binary != browser || !reflect.DeepEqual(args, want) {
			t.Fatalf("window: %s %q, want %s %q", binary, args, browser, want)
		}
		if tc.failure == "window" {
			return errors.New("window failed")
		}
		return nil
	}
}

func (f *appLaunchFixture) response(t *testing.T, tc appLaunchCase, r *http.Request) (*http.Response, error) {
	if r.URL.Host != "127.0.0.1:7470" {
		t.Fatalf("request URL: %s", r.URL)
	}
	body, status := "", 200
	switch r.URL.Path {
	case "/run":
		return f.uiResponse(t, tc, r)
	case "/api/projects":
		if !f.ready {
			t.Fatal("engine observation before supported UI")
		}
		f.reads++
		if r.Method != http.MethodGet {
			t.Fatal("engine observation must be GET")
		}
		body = fmt.Sprintf(`{"engines":{"different-startup-project":{"state":%q}}}`, tc.state)
		if tc.observation != "" {
			body = tc.observation
		}
		if tc.failure == "observation" {
			status = 503
		}
	case "/engine/start":
		return f.startResponse(t, tc, r)
	default:
		t.Fatalf("unexpected request: %s", r.URL)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (f *appLaunchFixture) startResponse(t *testing.T, tc appLaunchCase, r *http.Request) (*http.Response, error) {
	f.starts++
	data, err := io.ReadAll(r.Body)
	if err != nil || r.Method != http.MethodPost || string(data) != "{}" || r.Header.Get("Origin") != appAddress || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("engine request: %s %s %v %v", r.Method, data, r.Header, err)
	}
	if tc.vacant && f.launches != 1 {
		t.Fatal("engine requested before UI launch")
	}
	status := tc.status
	if status == 0 {
		status = 200
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"error":"engine failed"}`))}, nil
}

func (f *appLaunchFixture) uiResponse(t *testing.T, tc appLaunchCase, r *http.Request) (*http.Response, error) {
	f.probes++
	if tc.failure == "starting" && f.probes == 1 {
		return nil, errors.New("starting")
	}
	if r.Method != http.MethodGet {
		t.Fatal("UI probe must be GET")
	}
	if tc.failure == "connection" || tc.failure == "timeout" {
		return nil, errors.New("no response")
	}
	header := make(http.Header)
	if tc.failure != "service" {
		header.Set("Theora-Execution-Control", "1")
		f.ready = true
	}
	switch tc.binary {
	case "same":
		header.Set("Theora-Binary", f.binary)
	case "case":
		header.Set("Theora-Binary", strings.ToUpper(f.binary))
	case "other":
		header.Set("Theora-Binary", filepath.Join(f.project, "other.exe"))
	}
	return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader("stopped"))}, nil
}

func checkAppLaunch(t *testing.T, tc appLaunchCase) {
	f := newAppLaunchFixture(t, tc)
	var stderr bytes.Buffer
	code := appLaunch(contractContext(t), "unused cwd", &stderr, f.opts)
	if code != tc.code || f.launches != tc.launches || f.starts != tc.starts || f.windows != tc.windows {
		t.Fatalf("code=%d launches=%d starts=%d windows=%d stderr=%s", code, f.launches, f.starts, f.windows, stderr.String())
	}
	wantHides := 1
	if tc.terminal || tc.failure == "platform" {
		wantHides = 0
	}
	if f.hides != wantHides {
		t.Fatalf("console hides: %d", f.hides)
	}
	if tc.failure == "timeout" {
		tc.message = runtimePath(f.project, "ui.log")
	}
	checkAppNotices(t, tc, f.notices, stderr.String())
	if tc.empty && f.adds != 1 {
		t.Fatalf("project adds: %d", f.adds)
	}
	if tc.binary == "other" && f.reads != 0 {
		t.Fatal("other binary's engine was inspected")
	}
}

func checkAppNotices(t *testing.T, tc appLaunchCase, notices []string, stderr string) {
	if tc.code == 1 {
		if len(notices) != 1 || !strings.Contains(notices[0], tc.message) {
			t.Fatalf("notices: %q", notices)
		}
	} else if len(notices) != 0 {
		t.Fatalf("unexpected notice: %q", notices)
	}
	if tc.code == 0 && stderr != "" {
		t.Fatal(stderr)
	}
	if tc.code == 2 && !strings.Contains(stderr, tc.message) {
		t.Fatal(stderr)
	}
}

func checkAppConsole(t *testing.T, binary string, args []string, project, log string, hidden []bool) {
	if len(hidden) != 1 || !hidden[0] || !reflect.DeepEqual(args, []string{"ui"}) || log != "ui.log" {
		t.Fatalf("UI launch: %q %s %v", args, log, hidden)
	}
	cmd, file, err := prepareConsoleCommand(binary, args, project, log, hidden...)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if cmd.Path != binary || !reflect.DeepEqual(cmd.Args, []string{binary, "ui", "--project", project}) || cmd.Dir != project {
		t.Fatalf("command: %+v", cmd)
	}
	if file.Name() != runtimePath(project, "ui.log") || cmd.Stdout != file || cmd.Stderr != file {
		t.Fatal("wrong UI log")
	}
	checkAppEnvironment(t, project, cmd.Env)
	plain, plainFile, err := prepareConsoleCommand(binary, args, project, log)
	if err != nil {
		t.Fatal(err)
	}
	defer plainFile.Close()
	gate.HiddenConsole(plain)
	if !reflect.DeepEqual(cmd.SysProcAttr, plain.SysProcAttr) {
		t.Fatal("hidden console not applied")
	}
}

func checkAppEnvironment(t *testing.T, project string, env []string) {
	for _, key := range []string{"TMP", "TEMP", "GOCACHE"} {
		dir := filepath.Join(project, ".theora", "tmp")
		if key == "GOCACHE" {
			dir = filepath.Join(project, ".theora", "gocache")
		}
		if !strings.Contains(strings.Join(env, "\n"), key+"="+dir) {
			t.Fatalf("missing %s environment", key)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Fatalf("missing directory: %s (%v)", dir, err)
		}
	}
}

func checkAppBinaryHeader(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := contractContext(t)
	control := newConsoleControl(ctx, dir, "", newConsoleSignals(ctx))
	control.binary = filepath.Join(dir, "fixed.exe")
	control.binaryError = nil
	h := uiHandlerControl(s, dir, "127.0.0.1:7470", "", control.signals, control)
	for _, host := range []string{"127.0.0.1:7470", "foreign.example"} {
		r := httptest.NewRequest("GET", appAddress+"/run", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if host == "foreign.example" {
			if w.Code != 403 || w.Header().Get("Theora-Binary") != "" {
				t.Fatal("binary exposed before Host check")
			}
		} else if w.Code != 200 || w.Header().Get("Theora-Binary") != control.binary || w.Header().Get("Theora-Execution-Control") != "1" {
			t.Fatalf("/run headers: %d %v", w.Code, w.Header())
		}
	}
}

func checkAppInheritedConsole(t *testing.T) {
	for _, name := range []string{"run", "ui"} {
		project := t.TempDir()
		cmd, file, err := prepareConsoleCommand("theora.exe", []string{name}, project, name+".log")
		if err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if cmd.SysProcAttr != nil || cmd.Env != nil || cmd.Dir != "" {
			t.Fatalf("%s must inherit console and environment", name)
		}
	}
}
