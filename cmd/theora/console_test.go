package main_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestConsoleProcess(t *testing.T) {
	// The same entry serves conversation tests as a stdio MCP server.
	if os.Getenv("THEORA_TEST_MCP") == "1" {
		chatMCPProcess()
		return
	}
	if os.Getenv("THEORA_TEST_CONSOLE") != "1" {
		return
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { io.Copy(io.Discard, os.Stdin); cancel() }()
	var client *http.Client
	if encoded := os.Getenv("THEORA_TEST_PUSH_CERT"); encoded != "" {
		der, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AddCert(cert)
		client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	}
	args := []string{"console", "--addr", "127.0.0.1:0"}
	home, profile, err := cli.Locate(args)
	if err == nil {
		err = cli.Command(ctx, args, home, profile, client, io.Discard)
	}
	if err != nil {
		t.Fatal(err)
	}
}

type consoleTest struct {
	t                  *testing.T
	db                 *store.Store
	url, home, profile string
}

func startConsole(t *testing.T) *consoleTest {
	t.Helper()
	home, profile := testdir.Home(t)
	return startHomeConsole(t, home, profile)
}

// startHomeConsole runs `theora console` for home and profile in a child process; env adds to its environment.
func startHomeConsole(t *testing.T, home, profile string, env ...string) *consoleTest {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConsoleProcess$")
	cmd.Env = slices.Concat(os.Environ(), placeEnv(home, profile), env, []string{"THEORA_TEST_CONSOLE=1"})
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	login := consoleLine(t, bufio.NewReader(stderr), func() { cmd.Process.Kill() })
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	base, token, ok := strings.Cut(login, "/login?token=")
	if !ok || token != readConsoleToken(t, home) {
		t.Fatal("잘못된 로그인 주소")
	}
	return &consoleTest{t, db, base, home, profile}
}
func readConsoleToken(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "config", "console-token"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Bound the wait for a response to start. An SSE body stays open across tool calls.
var consoleClient = &http.Client{
	Transport:     &http.Transport{ResponseHeaderTimeout: 8 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c *consoleTest) request(method, path, body, host string, headers map[string]string) *http.Response {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.url+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "theora_console", Value: readConsoleToken(c.t, c.home)})
	if method != "GET" {
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if host != "" {
		req.Host = host
	}
	for k, v := range headers {
		if v == "" && (k == "Cookie" || k == "Sec-Fetch-Site") {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := consoleClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp
}
func (c *consoleTest) check(method, path, body, host string, h map[string]string, status int) string {
	c.t.Helper()
	resp := c.request(method, path, body, host, h)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		c.t.Fatalf("%s %s: %d %s %v", method, path, resp.StatusCode, data, err)
	}
	return string(data)
}

func TestConsoleBoundaries(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	err := cli.Command(t.Context(), []string{"console", "--addr", "127.0.0.1:0"}, c.home, c.profile, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), c.url) {
		t.Fatalf("second console: %v", err)
	}
	if err := cli.Command(t.Context(), []string{"console", "--addr", "0.0.0.0:0"}, c.home, c.profile, nil, io.Discard); err == nil {
		t.Fatal("wildcard listener accepted")
	}
	c.check("GET", "/task/t", "", "attacker.invalid", nil, 403)
	c.check("GET", "/sw.js", "", "node.ts.net", map[string]string{"Tailscale-Funnel-Request": ""}, 403)
	c.check("GET", "/api/missing", "", "", nil, 404)
	c.check("GET", "/api/health", "", "attacker.invalid", nil, 403)
	c.check("GET", "/api/health", "", "node.ts.net", map[string]string{"Tailscale-Funnel-Request": ""}, 403)
	c.check("GET", "/api/health", "", "node.ts.net", nil, 200)
	const read = "/api/inbox/read"
	c.check("POST", read, `{"all":true}`, "", map[string]string{"Origin": "http://elsewhere"}, 403)
	c.check("POST", read, `{"all":true}`, "", map[string]string{"Origin": c.url}, 200)
	c.check("POST", read, `{"all":true}`, "node.ts.net", map[string]string{"Origin": "https://node.ts.net"}, 200)
	c.check("POST", read, `{"ids":[1],"all":true}`, "", nil, 400)
}

func TestConsoleLogin(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	anon := map[string]string{"Cookie": ""}
	for _, path := range []string{"/", "/sw.js", "/manifest.webmanifest", "/api/health", "/api/events"} {
		resp := c.request("GET", path, "", "", anon)
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 401 || !strings.Contains(string(body), "theora console") {
			t.Fatal(path, resp.StatusCode, err)
		}
		if strings.HasPrefix(path, "/api/") && !json.Valid(body) {
			t.Fatal(path, "JSON 필요")
		}
	}
	c.check("GET", "/api/health", "", "", map[string]string{"Cookie": "theora_console=invalid"}, 401)
	c.check("GET", "/login?token=wrong", "", "", anon, 401)
	token := readConsoleToken(t, c.home)
	for _, host := range []string{"", "node.ts.net"} {
		c.checkLoginCookie(token, host)
	}
	c.check("GET", "/login?token="+token, "", "bad.invalid", anon, 403)
	c.check("POST", "/api/inbox/read", `{"all":true}`, "", map[string]string{"Sec-Fetch-Site": ""}, 403)
	c.check("POST", "/api/inbox/read", `{"all":true}`, "node.ts.net", map[string]string{"Origin": c.url}, 403)
}

func (c *consoleTest) checkLoginCookie(token, host string) {
	t := c.t
	t.Helper()
	resp := c.request("GET", "/login?token="+token, "", host, map[string]string{"Cookie": ""})
	resp.Body.Close()
	cookies := resp.Cookies()
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" || len(cookies) != 1 {
		t.Fatal("로그인 응답", resp.StatusCode)
	}
	k := cookies[0]
	if k.Name != "theora_console" || k.Value != token || !k.HttpOnly || k.Path != "/" || k.SameSite != http.SameSiteStrictMode || k.Secure != (host != "") || time.Until(k.Expires) < 364*24*time.Hour || time.Until(k.Expires) > 367*24*time.Hour {
		t.Fatal("로그인 쿠키 속성")
	}
	c.check("GET", "/api/health", "", host, map[string]string{"Cookie": k.Name + "=" + k.Value}, 200)
}

type frame struct {
	ID         int64
	Kind, Data string
}

func readFrame(t *testing.T, r *bufio.Reader) frame {
	t.Helper()
	f, err := nextFrame(r)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func nextFrame(r *bufio.Reader) (frame, error) {
	var f frame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return f, err
		}
		key, val, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch key {
		case "id":
			f.ID, err = strconv.ParseInt(val, 10, 64)
			if err != nil {
				return f, err
			}
		case "event":
			f.Kind = val
		case "data":
			f.Data = val
		case "":
			return f, nil
		}
	}
}

type consoleChange struct {
	targetEvent bool
	err         error
}

// Ready and reset request a fresh view but do not themselves report target activity.
func (c *consoleTest) changesFor(id string) (<-chan consoleChange, func()) {
	c.t.Helper()
	resp := c.request("GET", "/api/events", "", "", nil)
	changes := make(chan consoleChange)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(resp.Body)
		for {
			f, err := nextFrame(reader)
			targetEvent := f.Kind != "ready" && f.Kind != "reset"
			if err == nil && targetEvent {
				if f.Kind == "" { // SSE keepalive
					continue
				}
				var e struct{ Conversation, Task string }
				err = json.Unmarshal([]byte(f.Data), &e)
				if err == nil && e.Conversation != id && e.Task != id {
					continue
				}
			}
			select {
			case changes <- consoleChange{targetEvent: targetEvent, err: err}:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return changes, func() {
		close(stop)
		resp.Body.Close()
		<-done
	}
}

func TestConsoleEventStreams(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	id, err := c.db.AddTask("repo", "base", nil)
	if err != nil {
		t.Fatal(err)
	}
	emit := func() {
		t.Helper()
		if err := c.db.Event(id, 1, "", "harness", "tick", "fact", ""); err != nil {
			t.Fatal(err)
		}
	}
	emit()
	resp := c.request("GET", "/api/events?after=0", "", "", map[string]string{"Last-Event-ID": "1"})
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	f := readFrame(t, r)
	if f.ID != 2 || f.Kind != "tick" {
		t.Fatal(f)
	}
	if f = readFrame(t, r); f != (frame{ID: 2, Kind: "ready", Data: "1"}) {
		t.Fatal(f)
	}
	other := c.request("GET", "/api/events", "", "", nil)
	defer other.Body.Close()
	tip := bufio.NewReader(other.Body)
	if f = readFrame(t, tip); f != (frame{ID: 2, Kind: "ready", Data: "0"}) {
		t.Fatal(f)
	}
	emit()
	second := readFrame(t, tip)
	if next := readFrame(t, r); next != second || next.ID != 3 {
		t.Fatal(next, second)
	}
	other.Body.Close()
	resp.Body.Close()
	for range 499 {
		emit()
	}
	reset := c.request("GET", "/api/events?after=1", "", "", nil)
	defer reset.Body.Close()
	reader := bufio.NewReader(reset.Body)
	f = readFrame(t, reader)
	if f.Kind != "reset" || f.ID != 502 || f.Data != "502" {
		t.Fatal(f)
	}
	if f = readFrame(t, reader); f != (frame{ID: 502, Kind: "ready", Data: "0"}) {
		t.Fatal(f)
	}
	emit()
	if f = readFrame(t, reader); f.Kind != "tick" || f.ID != 503 {
		t.Fatal(f)
	}
}

func TestConsoleTaskFacts(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	db := c.db
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id, err := db.AddTask("repo", "main", map[string]string{"outcome": "제목\n둘째 줄"})
	must(err)
	must(db.StartTask(id, "dir", "ref", "workspace"))
	must(db.StartRound(id, 1))
	cp, err := db.StartSession(id, "", "orchestrator", c.home)
	must(err)
	must(db.Event(id, 1, "", "orchestrator", "function_call", "wait c1", cp.Path))
	must(db.Event(id, 1, "", "orchestrator", "model_response", "provider/model failed, 0 items 실패 원문", cp.Path))
	must(db.StartPiece(id, 1, "p", "설명", false, "start"))
	must(db.StopTask(id, "error", "첫 줄\n둘째 줄", nil))
	c.check("GET", "/api/tasks/absent", "", "", nil, 404)
	c.check("GET", fmt.Sprintf("/api/tasks/absent/sessions/%d/transcript", cp.ID), "", "", nil, 404)
	for _, path := range []string{"/api/projects", "/api/tasks/" + id + "/diff", "/api/accounts", "/api/inbox?unread=1"} {
		body := c.check("GET", path, "", "", nil, 200)
		if !json.Valid([]byte(body)) {
			t.Fatal(body)
		}
	}
	if body := c.check("GET", "/api/tasks", "", "", nil, 200); !strings.Contains(body, `"stop_reason":"첫 줄\n둘째 줄"`) {
		t.Fatal(body)
	}
	body := c.check("GET", "/api/tasks/"+id, "", "", nil, 200)
	for _, want := range []string{`"title":"제목"`, `"kind":"stop"`, `"reason":"첫 줄\n둘째 줄"`, `"name":"wait"`, "실패 원문", `"context_usage":null`} {
		if !strings.Contains(body, want) {
			t.Fatalf("%s missing from %s", want, body)
		}
	}
	must(db.Event(id, 1, "", "orchestrator", "model_response", "provider/model completed, 1 items", cp.Path))
	if !strings.Contains(c.check("GET", "/api/tasks/"+id, "", "", nil, 200), `"provider_error":null`) {
		t.Fatal("resolved error still visible")
	}
	c.check("POST", "/api/inbox/read", `{"ids":[1]}`, "", nil, 200)
	if got := strings.TrimSpace(c.check("GET", "/api/inbox?unread=1", "", "", nil, 200)); got != "[]" {
		t.Fatal(got)
	}
}
