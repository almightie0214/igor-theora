package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

func TestConsolePush(t *testing.T) {
	testHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	handler := uiHandler(nil, "", "127.0.0.1:7470", "")
	var worker string
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := httptest.NewRequest(method, "http://localhost:7470/push-worker.js", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if method == http.MethodGet {
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
				t.Fatalf("worker response: %d %s", w.Code, w.Header().Get("Content-Type"))
			}
			worker = w.Body.String()
		}
		if method == http.MethodPost && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("worker POST: %d", w.Code)
		}
	}
	dir := consoleModuleDir(t, "console_push_test.mjs", "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "console", "push-worker.js"), worker)
	runConsoleBrowser(t, dir, "console_push_test.mjs")
}

func TestConsoleTaskQuestion(t *testing.T) {
	testHome(t)
	consoleQuestionDelete(t)
	consoleQuestionAnswerStatus(t)
	runConsoleBrowser(t, consoleReadRoot, "console_task_question_test.mjs")
}

func runConsoleBrowser(t *testing.T, dir, script string, args ...string) {
	cmd := exec.CommandContext(contractContext(t), "node", append([]string{script}, args...)...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}
