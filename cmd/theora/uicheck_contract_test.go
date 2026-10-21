package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

// TestUICheck covers the capture-judged console check: one request per screen
// with one asset and that screen's own questions, FAIL only for an enabled
// question over its threshold, SKIPPED without a request when judging is off or
// a capture fails and after the request when Jev errors, the kept captures, and
// the calibration counts and AUROC (§14.2).
func TestUICheck(t *testing.T) {
	t.Run("ScreensAndQuestions", caseUICheckScreens)
	t.Run("Verdict", caseUICheckVerdict)
	t.Run("JudgeOff", caseUICheckJudgeOff)
	t.Run("CaptureFailure", caseUICheckCaptureFailure)
	t.Run("JudgeError", caseUICheckJudgeError)
	t.Run("OutDirectory", caseUICheckOut)
	t.Run("FailEvidence", caseUICheckEvidence)
	t.Run("Calibrate", caseUICheckCalibrate)
	// uicheck is dispatched before the project settings load, so a gate
	// worktree without settings still runs it (§10.1).
	t.Run("CommandLine", func(t *testing.T) {
		dir := t.TempDir()
		a, err := parseArguments([]string{"uicheck", "--out", "d", "--browser", "b", "--calibrate", "--project", "p"}, dir)
		if err != nil || a.command != "uicheck" || a.out != "d" || a.browser != "b" || !a.calibrate || a.project != filepath.Join(dir, "p") {
			t.Fatalf("uicheck arguments: %+v %v", a, err)
		}
		for _, args := range [][]string{{"uicheck", "--branch", "main"}, {"uicheck", "--raw"}, {"uicheck", "extra"}} {
			if _, err := parseArguments(args, dir); err == nil {
				t.Fatalf("%q accepted", args)
			}
		}
	})
	// The production table starts every question disabled at the same
	// threshold, so an uncalibrated question never decides the verdict.
	t.Run("ProductionQuestions", func(t *testing.T) {
		questions := uicheckQuestions()
		if len(questions) != 8 {
			t.Fatalf("production questions: %d", len(questions))
		}
		for _, q := range questions {
			if q.Enabled || q.Threshold != 0.5 || q.Instructions == "" || q.True == "" || q.False == "" {
				t.Fatalf("production question %+v", q)
			}
		}
	})
}

// uicheckRequest is one judging request the fake Jev received.
type uicheckRequest struct {
	model, header, screen, name string
	assets                      int
	questions                   []string
}

// uicheckHarness owns one fake Jev, the uicheck under test and its output. The
// capture observations and the received requests belong to the harness, not the
// package.
type uicheckHarness struct {
	mu        sync.Mutex
	requests  []uicheckRequest
	styled    []bool
	status    int
	check     uicheck
	out       *bytes.Buffer
	score     func(styled bool) float64
	serverURL string
}

func newUICheckHarness(t *testing.T, out string) *uicheckHarness {
	h := &uicheckHarness{out: &bytes.Buffer{}, score: func(bool) float64 { return 0.1 }}
	h.serverURL = h.serve(t)
	h.check = uicheck{
		out:       out,
		evidence:  t.TempDir(),
		questions: uicheckTestQuestions(),
		stdout:    h.out,
		judge:     liveJudge{project: t.TempDir(), settings: &config.Judge{Provider: "typesafe", Model: "jev-preview", URL: h.serverURL}},
	}
	h.check.capture = h.capture
	return h
}

func (h *uicheckHarness) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model     string                        `json:"model"`
			Assets    map[string]json.RawMessage    `json:"assets"`
			Questions map[string]json.RawMessage    `json:"questions"`
			State     struct{ Screen, Name string } `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		questions := []string{}
		for id := range body.Questions {
			questions = append(questions, id)
		}
		sort.Strings(questions)
		h.mu.Lock()
		h.requests = append(h.requests, uicheckRequest{model: body.Model, header: r.Header.Get("TypeSafe-Danger-Zone-Images"), assets: len(body.Assets), screen: body.State.Screen, name: body.State.Name, questions: questions})
		n, status, score := len(h.requests), h.status, h.score
		styled := len(h.styled) >= n && h.styled[n-1]
		h.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		answers := map[string]map[string]float64{}
		for id := range body.Questions {
			answers[id] = map[string]float64{"noul": score(styled)}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": 5}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// capture fetches the screen the way a browser would and writes its PNG. It also
// reads the served stylesheet, so a calibration capture records whether a defect
// variant reached the page.
func (h *uicheckHarness) capture(ctx context.Context, _, url, png string, _, _ int) error {
	page, err := http.Get(url)
	if err != nil {
		return err
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, page.StatusCode)
	}
	base, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	base.URL.Path, base.URL.RawQuery = "/static/console.css", ""
	style, err := http.DefaultClient.Do(base)
	if err != nil {
		return err
	}
	defer style.Body.Close()
	css, err := io.ReadAll(style.Body)
	if err != nil {
		return err
	}
	variant := false
	for _, v := range uicheckVariants() {
		variant = variant || strings.HasSuffix(string(css), v.css)
	}
	h.mu.Lock()
	h.styled = append(h.styled, variant)
	h.mu.Unlock()
	return os.WriteFile(png, []byte("\x89PNG\r\n\x1a\n"), 0600)
}

func (h *uicheckHarness) seen() []uicheckRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]uicheckRequest(nil), h.requests...)
}

func (h *uicheckHarness) captured() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.styled)
}

// uicheckTestQuestions is the test's own table: one question on every screen
// and one only on the selected-row screen, both enabled at the 0.5 threshold.
func uicheckTestQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		{ID: "clipped", Instructions: "Is text cut off?", True: "yes", False: "no", Enabled: true, Threshold: 0.5},
		{ID: "selected_row_unclear", Instructions: "Is the selected row unclear?", True: "yes", False: "no", Screens: []string{"task"}, Enabled: true, Threshold: 0.5},
	}
}

func caseUICheckScreens(t *testing.T) {
	h := newUICheckHarness(t, "")
	code, err := h.check.run(context.Background())
	if code != 0 || err != nil {
		t.Fatalf("run: %d %v %q", code, err, h.out)
	}
	seen := h.seen()
	if len(seen) != 4 {
		t.Fatalf("requests: %+v", seen)
	}
	for i, want := range []struct {
		name      string
		questions []string
	}{
		{"/tasks", []string{"clipped"}},
		{"/task/theora-uicheck-board/board-states", []string{"clipped", "selected_row_unclear"}},
		{"/settings", []string{"clipped"}},
		{"/design/", []string{"clipped"}},
	} {
		request := seen[i]
		if request.assets != 1 || request.header != "true" || request.screen != "shot" || !strings.HasPrefix(request.name, want.name) {
			t.Fatalf("request %d: %+v", i, request)
		}
		if !reflect.DeepEqual(request.questions, want.questions) {
			t.Fatalf("%s questions: %v; want %v", request.name, request.questions, want.questions)
		}
	}
	if !strings.Contains(h.out.String(), "uicheck: 4 screens, 2 questions,") {
		t.Fatalf("header: %q", h.out)
	}
}

func caseUICheckVerdict(t *testing.T) {
	for _, c := range []struct {
		name  string
		score float64
		code  int
		last  string
	}{{"over threshold", 0.9, 1, "uicheck: FAIL"}, {"below threshold", 0.2, 0, "uicheck: PASS"}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			h.score = func(bool) float64 { return c.score }
			code, err := h.check.run(context.Background())
			lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
			if code != c.code || err != nil || lines[len(lines)-1] != c.last {
				t.Fatalf("%s: %d %v %q", c.name, code, err, h.out)
			}
			if strings.Contains(h.out.String(), "0.90*!") != (c.code == 1) {
				t.Fatalf("%s marks: %q", c.name, h.out)
			}
		})
	}
}

func caseUICheckJudgeOff(t *testing.T) {
	h := newUICheckHarness(t, "")
	h.score = func(bool) float64 { return 0.9 }
	writeTestFile(t, filepath.Join(h.check.judge.project, ".theora", "config", "judge.json"), `{"enabled":false}`)
	code, err := h.check.run(context.Background())
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED") {
		t.Fatalf("judge off: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
}

func caseUICheckCaptureFailure(t *testing.T) {
	h := newUICheckHarness(t, "")
	h.check.capture = func(context.Context, string, string, string, int, int) error { return os.ErrNotExist }
	code, err := h.check.run(context.Background())
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED capture failed") {
		t.Fatalf("capture failure: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
}

func caseUICheckJudgeError(t *testing.T) {
	h := newUICheckHarness(t, "")
	h.status = http.StatusInternalServerError
	code, err := h.check.run(context.Background())
	seen := h.seen()
	if code != 0 || err != nil || len(seen) != 2 || !strings.Contains(h.out.String(), "uicheck: SKIPPED") {
		t.Fatalf("judge error: %d %v %d %q", code, err, len(seen), h.out)
	}
	if seen[0].model != "jev-preview" || seen[1].model != "jev-latest" {
		t.Fatalf("models: %+v", seen)
	}
}

func uicheckPNGCount(t *testing.T, dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".png") {
			count++
		}
	}
	return count
}

func caseUICheckOut(t *testing.T) {
	out := t.TempDir()
	h := newUICheckHarness(t, out)
	if code, err := h.check.run(context.Background()); code != 0 || err != nil {
		t.Fatalf("run: %d %v %q", code, err, h.out)
	}
	if uicheckPNGCount(t, out) != 4 {
		t.Fatalf("captures: %d", uicheckPNGCount(t, out))
	}
	table, err := os.ReadFile(filepath.Join(out, "uicheck.txt"))
	if err != nil || !strings.Contains(string(table), "clipped") || !strings.HasSuffix(string(table), "uicheck: PASS\n") {
		t.Fatalf("table: %q %v", table, err)
	}
}

func uicheckEvidenceDirs(t *testing.T, evidence string) []string {
	root := filepath.Join(evidence, ".theora", "evidence", "uicheck")
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	dirs := []string{}
	for _, entry := range entries {
		dirs = append(dirs, filepath.Join(root, entry.Name()))
	}
	return dirs
}

func caseUICheckEvidence(t *testing.T) {
	for _, c := range []struct {
		name  string
		score float64
		kept  int
	}{{"fail", 0.9, 1}, {"pass", 0.2, 0}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			h.score = func(bool) float64 { return c.score }
			if code, err := h.check.run(context.Background()); err != nil {
				t.Fatal(code, err)
			}
			dirs := uicheckEvidenceDirs(t, h.check.evidence)
			if len(dirs) != c.kept {
				t.Fatalf("evidence dirs: %v", dirs)
			}
			if c.kept == 0 {
				return
			}
			if uicheckPNGCount(t, dirs[0]) != 4 {
				t.Fatalf("kept captures: %v", dirs[0])
			}
			if _, err := os.Stat(filepath.Join(dirs[0], "uicheck.txt")); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(h.out.String(), "uicheck: captures "+dirs[0]) {
				t.Fatalf("kept path not reported: %q", h.out)
			}
		})
	}
}

// caseUICheckCalibrate runs both widths over the four clean screens and one
// defect capture per question and applicable screen: 2×(4+4+1)=18. The fake Jev
// scores a capture by whether the variant stylesheet reached it, so a variant
// that never arrives would leave every AUROC at 0.50.
func caseUICheckCalibrate(t *testing.T) {
	for _, c := range []struct {
		name  string
		score func(styled bool) float64
		auroc string
	}{{"separated", func(styled bool) float64 {
		if styled {
			return 0.95
		}
		return 0.05
	}, "1.00"}, {"tie", func(bool) float64 { return 0.5 }, "0.50"}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			h.score = c.score
			h.check.calibrate = true
			if code, err := h.check.run(context.Background()); code != 0 || err != nil {
				t.Fatalf("calibrate: %d %v %q", code, err, h.out)
			}
			if h.captured() != 18 || len(h.seen()) != 18 {
				t.Fatalf("captures %d requests %d", h.captured(), len(h.seen()))
			}
			h.mu.Lock()
			styled := 0
			for _, variant := range h.styled {
				if variant {
					styled++
				}
			}
			h.mu.Unlock()
			if styled != 10 {
				t.Fatalf("variant stylesheet reached %d of 18 captures; want the 10 defect captures", styled)
			}
			lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
			if !strings.HasPrefix(lines[0], "uicheck: calibrate 2 widths, 18 captures") {
				t.Fatalf("header: %q", lines[0])
			}
			for i, want := range []struct{ question, counts string }{{"clipped", "8 8"}, {"selected_row_unclear", "2 2"}} {
				fields := strings.Fields(lines[2+i])
				if len(fields) != 5 || fields[0] != want.question || fields[1]+" "+fields[2] != want.counts || fields[3] != c.auroc {
					t.Fatalf("row %q; want %s %s %s", lines[2+i], want.question, want.counts, c.auroc)
				}
			}
		})
	}
}
