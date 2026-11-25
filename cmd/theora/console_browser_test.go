//theora:reads web/public/push-worker.js web/vite.config.ts web/package-lock.json

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

type screenGitBoundaryWriter struct {
	http.ResponseWriter
	calls *atomic.Int64
	base  chan int64
}

func (w screenGitBoundaryWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w screenGitBoundaryWriter) Flush() {
	select {
	case w.base <- w.calls.Load():
	default:
	}
	w.ResponseWriter.(http.Flusher).Flush()
}

func checkScreenBaseGit(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	h, _ := consoleSourceHost(t)
	publishConsoleSource(t, h, "source")
	writeTestFile(t, filepath.Join(project, ".git"), "fixture")
	signals := screenSignals(t.Context(), project)
	registry := consoleProjectSources(project)
	src, err := signals.screenSource(t.Context(), registry, registry.Sources[0])
	designOK(t, err)
	feed := newScreenFeed()
	t.Cleanup(func() { signals.screenRemove([]*screenSource{src}, feed) })
	var calls atomic.Int64
	src.metadata = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls.Add(1)
		if args[0] == "for-each-ref" {
			return []byte("origin"), nil
		}
		if strings.Join(args, " ") != "config --local --get remote.origin.url" {
			return nil, fmt.Errorf("unexpected metadata call: %v", args)
		}
		return []byte("https://github.com/team/repo.git"), nil
	}
	baseCalls := make(chan int64, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signals.projectStream(screenGitBoundaryWriter{w, &calls, baseCalls}, r, project)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	designOK(t, err)
	response, err := server.Client().Do(req)
	designOK(t, err)
	defer response.Body.Close()
	compareEqual(t, awaitSignal(t, baseCalls), int64(0))
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			var data consoleRow
			designOK(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data))
			if sources, ok := data["sources"].([]any); ok {
				engine := sources[0].(map[string]any)["snapshot"].(map[string]any)["engine"].(map[string]any)
				_, exists := engine["next_ready"]
				compareEqual(t, exists, false)
			} else if project, ok := data["project"].(map[string]any); ok {
				compareEqual(t, project["repo"], "https://github.com/team/repo")
				compareEqual(t, calls.Load(), int64(2))
				return
			}
		}
	}
	t.Fatal("missing repo delta", scanner.Err())
}

func TestConsolePushWorker(t *testing.T) {
	testHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	handler := uiHandler(nil, "", "127.0.0.1:7470", "")
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := httptest.NewRequest(method, "http://localhost:7470/push-worker.js", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if method == http.MethodGet {
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
				t.Fatalf("worker response: %d %s", w.Code, w.Header().Get("Content-Type"))
			}
			want := lang.Text("en", "Theora에 새 알림이 있습니다")
			if !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "Theora에 새 알림이 있습니다") {
				t.Fatalf("worker fallback not localized: %s", w.Body.String())
			}
		}
		if method == http.MethodPost && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("worker POST: %d", w.Code)
		}
	}
}

func TestConsoleTaskQuestion(t *testing.T) {
	testHome(t)
	consoleQuestionDelete(t)
	consoleQuestionAnswerStatus(t)
}
