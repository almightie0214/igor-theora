package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkUIResponse(t *testing.T, server *httptest.Server, method, path string, code int, want string) string {
	req, err := http.NewRequest(method, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "127.0.0.1:7470"
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != code || !strings.Contains(string(body), want) {
		t.Fatalf("%s %s: %d %q %v", method, path, resp.StatusCode, body, err)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s lacks no-store: %v", path, resp.Header)
	}
	if path == "/" {
		if resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatal(resp.Header)
		}
	} else if resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal(resp.Header)
	}
	return string(body)
}

func TestUIServesStatusLogAndRunState(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(context.Background(), id, "note", `{"message":"hello"}`, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{}`, store.Usage{Input: 10, CachedInput: 6, Output: 3}, time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	seedRun(t, s, "review", 1)
	server := httptest.NewServer(uiHandler(s, dir))
	defer server.Close()
	check := func(method, path string, code int, want string) string {
		return checkUIResponse(t, server, method, path, code, want)
	}
	page := check("GET", "/", 200, "<title>Theora status</title>")
	if strings.Count(page, `href="/usage"`) != 1 {
		t.Fatal("page must have one usage link")
	}
	for _, goal := range []string{"", "g"} {
		t.Run("tables/"+goal, func(t *testing.T) {
			var want bytes.Buffer
			var args []string
			if goal != "" {
				args = []string{goal}
			}
			if err := statusOutput(context.Background(), s, args, &want); err != nil {
				t.Fatal(err)
			}
			path := "/status"
			if goal != "" {
				path += "/" + goal
			}
			if got := checkUIResponse(t, server, "GET", path, 200, "g/t"); got != want.String() {
				t.Fatalf("status differs: %q != %q", got, want.String())
			}
			want.Reset()
			if err := usageOutput(context.Background(), s, args, &want); err != nil {
				t.Fatal(err)
			}
			path = "/usage"
			if goal != "" {
				path += "/" + goal
			}
			if got := checkUIResponse(t, server, "GET", path, 200, "TOTAL"); got != want.String() {
				t.Fatalf("usage differs: %q != %q", got, want.String())
			}
		})
	}
	for _, tc := range []struct {
		query   string
		attempt int
		run     int64
	}{
		{"", 0, 0}, {"?attempt=1", 1, 0},
		{fmt.Sprintf("?attempt=1&run=%d", id), 1, id}, {"?attempt=2", 2, 0},
	} {
		a := arguments{values: []string{"g/t"}, attempt: tc.attempt, run: tc.run}
		var want bytes.Buffer
		if code, err := logOutput(context.Background(), s, a, &want); code != 0 || err != nil {
			t.Fatalf("logOutput: %d %v", code, err)
		}
		if got := check("GET", "/log/g/t"+tc.query, 200, ""); got != want.String() {
			t.Fatalf("log differs: %q != %q", got, want.String())
		}
	}
	check("GET", "/log/g/t", 200, "g/t/a1/implement-r1")
	for _, path := range []string{
		"/log/g/t?attempt=0", "/log/g/t?attempt=-1", "/log/g/t?attempt=bad",
		"/log/g/t?run=0", "/log/g/t?run=-1", "/log/g/t?run=bad", "/log/g/t?run=999",
		"/log/g/t?run=9223372036854775808", "/log/g/t?attempt=", "/log/g/t?run=1&run=2",
		"/log/g/t?raw=true", "/log/g/t?attempt=%ZZ", "/log/g/", "/status/missing", "/log/g/missing", "/usage/missing",
	} {
		check("GET", path, 400, "")
	}
	check("POST", "/status", 405, "")
	check("PUT", "/run", 405, "")
	check("GET", "/nope", 404, "")
	check("POST", "/usage", 405, "")
	check("GET", "/usage/", 404, "")
	check("GET", "/usage/g/extra", 404, "")
	check("GET", "/status/g/extra", 404, "")
	check("GET", "/log/g/t/extra", 404, "")
	check("GET", "/run", 200, "stopped")
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, lock, fmt.Sprint(os.Getpid()))
	check("GET", "/run", 200, fmt.Sprintf("running %d", os.Getpid()))
	writeTestFile(t, lock, "unreadable pid")
	check("GET", "/run", 200, "stopped")
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, lock, fmt.Sprint(child.Process.Pid))
	check("GET", "/run", 200, "stopped")
}

func TestUIRejectsForeignHost(t *testing.T) {
	dir, s := projectStore(t)
	handler := uiHandler(s, dir)
	for _, host := range []string{"evil.example:7470", "127.0.0.1:8080", "", "127.0.0.1:7470", "localhost:7470"} {
		for _, tc := range []struct {
			method, path string
			code         int
			body         string
		}{
			{"GET", "/", http.StatusOK, uiPage},
			{"GET", "/run", http.StatusOK, "stopped"},
			{"POST", "/status", http.StatusMethodNotAllowed, "GET only\n"},
			{"GET", "/nope", http.StatusNotFound, "404 page not found\n"},
			{"GET", "/log/g/t?attempt=0", http.StatusBadRequest, "attempt must be a positive integer\n"},
		} {
			t.Run(host+"/"+tc.method+tc.path, func(t *testing.T) {
				req := httptest.NewRequest(tc.method, "http://127.0.0.1:7470"+tc.path, nil)
				req.Host = host
				resp := httptest.NewRecorder()
				handler.ServeHTTP(resp, req)
				code, body := tc.code, tc.body
				if host != "127.0.0.1:7470" && host != "localhost:7470" {
					code, body = http.StatusForbidden, "forbidden host\n"
				}
				if resp.Code != code || resp.Body.String() != body {
					t.Fatalf("response: %d %q; want %d %q", resp.Code, resp.Body.String(), code, body)
				}
				if got := resp.Header().Get("Cache-Control"); got != "no-store" {
					t.Fatalf("Cache-Control = %q; want no-store", got)
				}
			})
		}
	}
}

func TestUICancellationStopsServer(t *testing.T) {
	dir, _ := projectStore(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	pid := fmt.Sprint(os.Getpid())
	writeTestFile(t, lock, pid)
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		code   int
		stderr string
	}
	done := make(chan result, 1)
	go func() {
		err := uiAtAddress(ctx, dir, address)
		var stderr string
		if err != nil {
			stderr = err.Error()
		}
		done <- result{resultCode(err), stderr}
	}()
	defer cancel()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("UI did not stop")
		}
	})
	client := &http.Client{Timeout: time.Second}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		req, err := http.NewRequest(http.MethodGet, "http://"+address+"/run", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "127.0.0.1:7470"
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if readErr != nil || string(body) != "running "+pid {
				t.Fatalf("run state: %q %v", body, readErr)
			}
			break
		}
		select {
		case res := <-done:
			done <- res
			t.Fatalf("UI exited before ready: %+v", res)
		case <-timer.C:
			t.Fatal("UI did not start")
		case <-ticker.C:
		}
	}
	cancel()
	select {
	case res := <-done:
		done <- res
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("UI cancellation: %+v", res)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("UI did not return after cancellation")
	}
	listener, err = net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("port not released: %v", err)
	}
	listener.Close()
	if data, err := os.ReadFile(lock); err != nil || string(data) != pid {
		t.Fatalf("UI modified run.lock: %q %v", data, err)
	}
}

func TestUIRefusesBusyPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := projectStore(t)
	err = uiAtAddress(context.Background(), dir, address)
	code := resultCode(err)
	if code != 1 || err == nil || !strings.Contains(err.Error(), port+" 포트를 쓰는 프로세스를 종료하라") {
		t.Fatalf("busy port: %d %v", code, err)
	}
}

func TestUITestsIgnoreRealPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:7470")
	if err == nil {
		defer listener.Close()
	} else {
		// An already running UI (or other process) also supplies the busy-port condition.
		conn, dialErr := net.DialTimeout("tcp", "127.0.0.1:7470", time.Second)
		if dialErr != nil {
			t.Fatalf("cannot occupy real port: listen: %v; dial: %v", err, dialErr)
		}
		conn.Close()
	}
	t.Run("cancellation", TestUICancellationStopsServer)
	t.Run("busy", TestUIRefusesBusyPort)
}
