package taskloop_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Stop during the first review read, after the provider has returned both
// the read and a passing report. Retrying the same proposal must ask again.
func TestSRTResumeInterruptedReview(t *testing.T) {
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	f.register()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	// Only the first review sees this private runtime. Its import signals
	// that the launcher has started but cannot have served the read yet.
	dir := testdir.New(t)
	bin := filepath.Join(dir, "dist")
	shim := filepath.Join(bin, "theora-srt")
	pkg := dir
	if runtime.GOOS == "windows" {
		shim += ".cmd"
		pkg = filepath.Join(bin, "node_modules", "@almightie0214", "sandbox-runtime")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.Remove(shim); err != nil {
			t.Error(err)
		}
		stop()
		<-r.Context().Done()
	}))
	defer server.Close()
	testdir.Write(t, filepath.Join(pkg, "package.json"), `{"type":"module"}`)
	testdir.Write(t, filepath.Join(pkg, "dist", "index.js"), fmt.Sprintf("await fetch(%q)", server.URL))
	f.coord = turns(gatePropose(call("propose_done", "reason", "ready")), respond(call("propose_done", "reason", "same candidate")))
	read := call("read", "path", "document.txt")
	retry := call("read", "path", "document.txt")
	f.review = testdir.Steps(testdir.Check(respond(read, call("report", "findings", []session.Finding{})), func(codex.Request) {
		if err := testdir.WriteProgram(shim, nil); err != nil {
			t.Error(err)
		}
	}), testdir.Check(respond(retry), func(q codex.Request) {
		if got := testdir.ToolOutput(q, read.CallID); !strings.Contains(got, "결과를 알 수 없다") {
			t.Errorf("missing interrupted read: %s", got)
		}
	}), testdir.Check(testdir.NoFindings(), func(q codex.Request) {
		if got := testdir.ToolOutput(q, retry.CallID); !strings.Contains(got, "ready") {
			t.Errorf("review after restart: %s", got)
		}
	}))
	requests := gateRecord(&f.review)
	if err := testdir.RunTask(ctx, f.task.ID, f.server, f.opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption during review: %v", err)
	}
	f.finish()
	if got := len(requests()); got != 3 {
		t.Fatalf("review requests: %d, expected the interrupted review, a retry and its read result", got)
	}
}
