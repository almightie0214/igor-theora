package taskloop_test

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A provider that reports no efforts gets the five candidate levels and the effort-free control
// measured once per model. A target whose configured effort fails the measurement hands the
// work to the role's next target, and the progress names the supported levels. A level whose
// probe fails mid-stream stays unknown, so a target configured with it still gets the work.
func TestTaskMeasuresUnknownEfforts(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.opts.Home, "config", "theora.json"), `{"no_progress_minutes":3,"roles":{
"orchestrator":[{"provider":"openai","model":"planner","effort":"low","context_window":1000}],
"implementer":[{"provider":"openai","model":"author","effort":"xhigh","context_window":1000},{"provider":"openai","model":"backup","effort":"medium","context_window":1000}],
"reviewer":[{"provider":"openai","model":"review","effort":"low","context_window":1000}]}}`)
	var mu sync.Mutex
	probes := map[string]int{}
	work := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"planner": func(r *http.Request, q codex.Request) (codex.Response, error) { return f.coord(r, q) },
		"author": func(*http.Request, codex.Request) (codex.Response, error) {
			t.Error("author received work although xhigh failed its measurement")
			return testdir.Text("unexpected"), nil
		},
		"backup": func(r *http.Request, q codex.Request) (codex.Response, error) { return f.impl(r, q) },
		"review": func(r *http.Request, q codex.Request) (codex.Response, error) { return f.review(r, q) },
	}))
	f.server = testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		q, err := testdir.ReadModelRequest(r)
		if err != nil || q.Instructions != codex.ProbeInstructions {
			work(w, r)
			return
		}
		mu.Lock()
		probes[q.Model+"/"+q.Effort]++
		mu.Unlock()
		if q.Model == "author" && (q.Effort == "xhigh" || q.Effort == "max") {
			http.Error(w, `{"error":{"message":"unsupported reasoning effort"}}`, http.StatusBadRequest)
			return
		}
		if q.Model == "backup" && q.Effort == "medium" {
			testdir.WriteModelResponse(t, w, codex.Response{Status: "failed", ErrorCode: "server_error", Error: "temporary failure"})
			return
		}
		testdir.WriteModelResponse(t, w, testdir.Text("OK"))
	})
	f.finish()
	if got := f.file("document.txt"); got != "ready" {
		t.Fatalf("landed document: %q", got)
	}
	for _, model := range []string{"planner", "author", "backup", "review"} {
		for _, effort := range []string{"", "low", "medium", "high", "xhigh", "max"} {
			if n := probes[model+"/"+effort]; n != 1 {
				t.Errorf("%s/%q measured %d times", model, effort, n)
			}
		}
	}
	for _, want := range []string{"openai/author effort 실측: 지원 low, medium, high", "openai/backup effort 실측: 지원 low, high, xhigh, max", "openai/backup effort 실측 중 판정하지 못한 수준: medium",
		`roles.implementer: openai/author: effort "xhigh"를 지원하지 않습니다(지원: low, medium, high)`} {
		if !strings.Contains(f.log.String(), want) {
			t.Errorf("progress lacks %q:\n%s", want, f.log.String())
		}
	}
}

func TestTaskManualWindowUsesCatalogEfforts(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	var catalogs, probes atomic.Int32
	work := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"planner": f.coord, "author": f.impl, "review": f.review,
	}))
	f.server = testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/v1/models" {
			catalogs.Add(1)
			io.WriteString(w, `{"data":[{"id":"planner","aliases":["author","review"],"context_window":872000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
			return
		}
		if q, err := testdir.ReadModelRequest(r); err == nil && q.Instructions == codex.ProbeInstructions {
			probes.Add(1)
		}
		work(w, r)
	})
	f.finish()
	if catalogs.Load() != 1 || probes.Load() != 0 || f.file("document.txt") != "ready" {
		t.Fatalf("catalogs=%d effort probes=%d", catalogs.Load(), probes.Load())
	}
}
