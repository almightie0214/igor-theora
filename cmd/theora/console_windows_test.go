package main_test

import (
	"bufio"
	"context"
	"crypto/sha256"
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
	"strconv"
	"strings"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func TestConsoleProcess(t *testing.T) {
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
	if err := cli.Command(ctx, []string{"console", "--addr", "127.0.0.1:0"}, client, io.Discard); err != nil {
		t.Fatal(err)
	}
}

type consoleTest struct {
	t         *testing.T
	db        *store.Store
	url, home string
}

func startConsole(t *testing.T) *consoleTest {
	t.Helper()
	return startHomeConsole(t, testdir.Home(t))
}
func startHomeConsole(t *testing.T, home string) *consoleTest {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConsoleProcess$")
	cmd.Env = append(os.Environ(), "THEORA_TEST_CONSOLE=1")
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
	line, err := bufio.NewReader(stderr).ReadString('\n')
	if err != nil {
		t.Fatal(line, err)
	}
	login, ok := strings.CutPrefix(strings.TrimSpace(line), "console: ")
	if !ok {
		t.Fatal(line)
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	base, token, ok := strings.Cut(login, "/login?token=")
	if !ok || token != readConsoleToken(t, home) {
		t.Fatal("잘못된 로그인 주소")
	}
	return &consoleTest{t, db, base, home}
}
func readConsoleToken(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "config", "console-token"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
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
	resp, err := (&http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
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
	c := startConsole(t)
	err := cli.Command(t.Context(), []string{"console", "--addr", "127.0.0.1:0"}, nil, io.Discard)
	if err == nil || err.Error() != "콘솔이 이미 떠 있음: "+c.url {
		t.Fatalf("second console: %v", err)
	}
	if err := cli.Command(t.Context(), []string{"console", "--addr", "0.0.0.0:0"}, nil, io.Discard); err == nil {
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
	if body := c.check("POST", "/api/tasks/T-12/stop", "", "", nil, 409); !strings.Contains(body, "도는 하네스 없음: T-12") {
		t.Fatal(body)
	}
	abs, err := filepath.Abs(c.home)
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(abs))))
	task := sha256.Sum256([]byte("T-12"))
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\theora-stop-%x-%x", key[:6], task[:6]))
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	c.check("POST", "/api/tasks/T-12/stop", "", "", nil, 200)
	if result, err := windows.WaitForSingleObject(h, 0); err != nil || result != windows.WAIT_OBJECT_0 {
		t.Fatal(result, err)
	}
}

func TestConsoleLogin(t *testing.T) {
	c := startConsole(t)
	anon := map[string]string{"Cookie": ""}
	for _, path := range []string{"/", "/sw.js", "/manifest.webmanifest", "/api/health", "/api/events"} {
		resp := c.request("GET", path, "", "", anon)
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 401 || !strings.Contains(string(body), "콘솔 토큰 없음") {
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
	var f frame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		key, val, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch key {
		case "id":
			f.ID, err = strconv.ParseInt(val, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		case "event":
			f.Kind = val
		case "data":
			f.Data = val
		case "":
			return f
		}
	}
}
func TestConsoleEventStreams(t *testing.T) {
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
	cp, err := db.StartSession(id, 1, "", "orchestrator", c.home)
	must(err)
	must(db.Event(id, 1, "", "orchestrator", "function_call", "wait c1", cp.Path))
	must(db.Event(id, 1, "", "orchestrator", "model_response", "provider/model failed, 0 items 실패 원문", cp.Path))
	must(db.StartPiece(id, 1, "p", "설명", false, "start"))
	must(db.StopTask(id, "error", "첫 줄\n둘째 줄"))
	c.check("GET", "/api/tasks/absent", "", "", nil, 404)
	c.check("GET", fmt.Sprintf("/api/tasks/absent/sessions/%d/transcript", cp.ID), "", "", nil, 404)
	for _, path := range []string{"/api/projects", "/api/tasks?project=repo", "/api/tasks/" + id + "/diff", "/api/accounts", "/api/inbox?unread=1"} {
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
