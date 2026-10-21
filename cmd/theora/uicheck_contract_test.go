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
	"slices"
	"sort"
	"strconv"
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
	t.Run("LateCaptureFailure", caseUICheckLateCaptureFailure)
	t.Run("JudgeError", caseUICheckJudgeError)
	t.Run("OutDirectory", caseUICheckOut)
	t.Run("FailEvidence", caseUICheckEvidence)
	t.Run("Calibrate", caseUICheckCalibrate)
	t.Run("CalibratePlans", caseUICheckCalibratePlans)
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
	t.Run("GateDefinition", caseUICheckGateDefinition)
	// The production table stays the eight questions §0 rule 2 asks for with
	// their instructions and screens. enabled/threshold are calibration output
	// (§0 rule 3), so they are not asserted here: Task 3 changes them, and the
	// verdict tests use the injected table below. Each row must carry its own
	// defect stylesheet, because a question without one has no positive sample
	// and can never be calibrated (§0 rule 3).
	t.Run("ProductionQuestions", func(t *testing.T) {
		want := map[string][]string{
			"clipped": nil, "overlap": nil, "emoji_icon": nil, "header_two_lines": nil,
			"rows_uneven": {"tasks", "task"}, "status_no_label": {"tasks", "task"},
			"side_stripe": {"tasks", "task"}, "selected_row_unclear": {"task"},
		}
		questions := uicheckQuestions()
		if len(questions) != len(want) {
			t.Fatalf("production questions: %d; want %d", len(questions), len(want))
		}
		for _, q := range questions {
			screens, listed := want[q.ID]
			if !listed || !slices.Equal(q.Screens, screens) || q.Instructions == "" || q.True == "" || q.False == "" || q.Variant == "" {
				t.Fatalf("production question %+v; want screens %v and a defect stylesheet", q, screens)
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
	failFrom  int
	badAnswer bool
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
		n, status, score, bad := len(h.requests), h.status, h.score, h.badAnswer
		if h.failFrom > 0 && n >= h.failFrom {
			status = http.StatusInternalServerError
		}
		styled := len(h.styled) >= n && h.styled[n-1]
		h.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		answers := map[string]map[string]float64{}
		if !bad {
			for id := range body.Questions {
				answers[id] = map[string]float64{"noul": score(styled)}
			}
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
	variant := ""
	h.mu.Lock()
	for _, q := range h.check.questions {
		if q.Variant != "" && strings.HasSuffix(string(css), q.Variant) {
			variant = q.Variant
		}
	}
	h.styled = append(h.styled, variant != "")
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
// and one only on the selected-row screen, both enabled at the 0.5 threshold and
// each with its own defect stylesheet.
func uicheckTestQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		{ID: "clipped", Instructions: "Is text cut off?", True: "yes", False: "no", Enabled: true, Threshold: 0.5, Variant: "#title{max-width:8px!important}"},
		{ID: "selected_row_unclear", Instructions: "Is the selected row unclear?", True: "yes", False: "no", Screens: []string{"task"}, Enabled: true, Threshold: 0.5, Variant: "tr.selected{outline:0!important}"},
	}
}

// caseUICheckGateDefinition confirms the repository's own gate runs this check
// last, so a merge reads the console of the tree it is about to land (§6.3).
func caseUICheckGateDefinition(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "theora.gate.json"))
	if err != nil {
		t.Fatal(err)
	}
	var definition struct {
		Commands [][]string `json:"commands"`
	}
	if err := json.Unmarshal(data, &definition); err != nil {
		t.Fatal(err)
	}
	if len(definition.Commands) == 0 {
		t.Fatal("gate has no commands")
	}
	last := definition.Commands[len(definition.Commands)-1]
	if want := []string{"go", "run", "./cmd/theora", "uicheck"}; !reflect.DeepEqual(last, want) {
		t.Fatalf("last gate command: %v; want %v", last, want)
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
		name     string
		disabled bool
		score    float64
		code     int
		last     string
	}{{"over threshold", false, 0.9, 1, "uicheck: FAIL"}, {"below threshold", false, 0.2, 0, "uicheck: PASS"}, {"disabled question over threshold", true, 0.9, 0, "uicheck: PASS"}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			if c.disabled {
				for i := range h.check.questions {
					h.check.questions[i].Enabled = false
				}
			}
			h.score = func(bool) float64 { return c.score }
			code, err := h.check.run(context.Background())
			lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
			if code != c.code || err != nil || lines[len(lines)-1] != c.last {
				t.Fatalf("%s: %d %v %q", c.name, code, err, h.out)
			}
			if strings.Contains(h.out.String(), "0.90*!") != (c.code == 1) {
				t.Fatalf("%s marks: %q", c.name, h.out)
			}
			// A disabled question over its threshold is still reported, but it
			// cannot fail the run, so it carries no mark (rule 2).
			if c.disabled && !strings.Contains(h.out.String(), " 0.90\n") {
				t.Fatalf("%s: disabled answer not reported without a mark: %q", c.name, h.out)
			}
		})
	}
}

func caseUICheckJudgeOff(t *testing.T) {
	h := newUICheckHarness(t, t.TempDir())
	h.score = func(bool) float64 { return 0.9 }
	writeTestFile(t, filepath.Join(h.check.judge.project, ".theora", "config", "judge.json"), `{"enabled":false}`)
	code, err := h.check.run(context.Background())
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED judge off") {
		t.Fatalf("judge off: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
	uicheckCheckSkipReport(t, h)
}

func caseUICheckCaptureFailure(t *testing.T) {
	h := newUICheckHarness(t, "")
	h.check.capture = func(context.Context, string, string, string, int, int) error { return os.ErrNotExist }
	code, err := h.check.run(context.Background())
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED capture failed") {
		t.Fatalf("capture failure: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
}

// caseUICheckLateCaptureFailure fails the fourth capture and, in calibration,
// the tenth. No capture may be followed by a request, and no request may be
// sent at all when a later capture fails (rule 4).
func caseUICheckLateCaptureFailure(t *testing.T) {
	for _, c := range []struct {
		name      string
		calibrate bool
		skipAt    int
	}{
		{"judge", false, 4}, {"calibrate", true, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			h.check.calibrate = c.calibrate
			inner := h.capture
			h.check.capture = func(ctx context.Context, browser, url, png string, width, height int) error {
				if h.captured()+1 == c.skipAt {
					return os.ErrNotExist
				}
				return inner(ctx, browser, url, png, width, height)
			}
			code, err := h.check.run(context.Background())
			if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED capture failed") {
				t.Fatalf("%s: %d %v requests %d %q", c.name, code, err, len(h.seen()), h.out)
			}
		})
	}
}

// uicheckCheckSkipReport asserts a SKIPPED run still writes this run's summary
// and reason to --out, replacing any earlier report there (rule 5).
func uicheckCheckSkipReport(t *testing.T, h *uicheckHarness) {
	lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "uicheck: ") || !strings.HasPrefix(lines[len(lines)-1], "uicheck: SKIPPED ") {
		t.Fatalf("skipped output: %q", h.out)
	}
	table, err := os.ReadFile(filepath.Join(h.check.out, "uicheck.txt"))
	if err != nil || !strings.HasSuffix(strings.TrimSuffix(string(table), "\n"), lines[len(lines)-1]) {
		t.Fatalf("skipped table: %q %v; want it to end with %q", table, err, lines[len(lines)-1])
	}
}

// caseUICheckJudgeError spends the requests three ways: no valid answer, only
// the second screen failing, and a response with usage but no answer. Each
// keeps this run's summary, first line and tokens in the --out report instead of
// leaving the previous PASS standing (rule 5).
func caseUICheckJudgeError(t *testing.T) {
	for _, c := range []struct {
		name                       string
		failFrom, requests, tokens int
		models                     []string
		bad                        bool
	}{
		{"all", 1, 2, 0, []string{"jev-preview", "jev-latest"}, false},
		{"second screen", 2, 3, 5, []string{"jev-preview", "jev-preview", "jev-latest"}, false},
		// An answer-less response still reports usage, and the single jev-latest
		// retry answers the same way, so both spent requests count.
		{"usage without answer", 0, 2, 10, []string{"jev-preview", "jev-latest"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := t.TempDir()
			writeTestFile(t, filepath.Join(out, "uicheck.txt"), "uicheck: PASS\n")
			h := newUICheckHarness(t, out)
			if c.failFrom == 1 {
				h.status = http.StatusInternalServerError
			}
			h.failFrom, h.badAnswer = c.failFrom, c.bad
			code, err := h.check.run(context.Background())
			seen := h.seen()
			if code != 0 || err != nil || len(seen) != c.requests || !strings.Contains(h.out.String(), "uicheck: SKIPPED") {
				t.Fatalf("judge error: %d %v %d %q", code, err, len(seen), h.out)
			}
			models := []string{}
			for _, request := range seen {
				models = append(models, request.model)
			}
			if !reflect.DeepEqual(models, c.models) {
				t.Fatalf("models: %v; want %v", models, c.models)
			}
			// The four captures were written before the first request, so the
			// operator sees them beside this run's own report.
			if uicheckPNGCount(t, out) != 4 {
				t.Fatalf("captures: %d", uicheckPNGCount(t, out))
			}
			uicheckCheckSkipReport(t, h)
			// The summary reports what the run spent: a failed request without
			// usage adds nothing, an answered or usage-bearing one counts.
			if want := fmt.Sprintf(", %d tokens", c.tokens); !strings.Contains(strings.SplitN(h.out.String(), "\n", 2)[0], want) {
				t.Fatalf("summary lacks %q: %q", want, h.out)
			}
		})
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

// caseUICheckCalibratePlans confirms the calibration sample set comes from each
// question's own row: a question's defect capture exists only on the screens
// that row lists and carries that row's own stylesheet, and the clean captures
// of those same screens and widths are its negatives. A separate variant list
// could inject a defect on a screen the question does not judge there, leaving
// that screen's clean capture among the positives (§14.2 rule 3).
func caseUICheckCalibratePlans(t *testing.T) {
	fixture := uicheckFixture{taskPath: "/task/g/t", designPath: "/design/1"}
	h := newUICheckHarness(t, "")
	h.check.questions = []uicheckQuestion{
		{ID: "clipped", Enabled: true, Threshold: 0.5, Variant: "#title{max-width:8px!important}"},
		{ID: "no_variant", Enabled: true, Threshold: 0.5},
		{ID: "selected_row_unclear", Screens: []string{"task"}, Enabled: true, Threshold: 0.5, Variant: "tr.selected{outline:0!important}"},
	}
	plans := h.check.calibratePlans(fixture, t.TempDir())
	positives := map[string][]uicheckPlan{}
	clean := 0
	for _, plan := range plans {
		if plan.question == "" {
			if plan.css != "" {
				t.Fatalf("clean capture carries %q", plan.css)
			}
			clean++
			continue
		}
		positives[plan.question] = append(positives[plan.question], plan)
	}
	// One clean capture per width and screen is the negative pool of every
	// question, all four screens wide.
	if want := 2 * len(uicheckScreens(fixture)); clean != want {
		t.Fatalf("clean captures: %d; want %d", clean, want)
	}
	for _, q := range h.check.questions {
		want := 0
		if q.Variant != "" {
			for _, screen := range uicheckScreens(fixture) {
				if uicheckApplies(q, screen.kind) {
					want += len(uicheckWidths())
				}
			}
		}
		captured := positives[q.ID]
		if len(captured) != want {
			t.Fatalf("%s defect captures: %d; want %d", q.ID, len(captured), want)
		}
		for _, plan := range captured {
			if plan.css != q.Variant || !uicheckApplies(q, plan.screen.kind) {
				t.Fatalf("%s capture %+v; want its own variant on an applied screen", q.ID, plan)
			}
		}
	}
}

// caseUICheckCalibrate runs both widths over the four clean screens and one
// defect capture per question and applicable screen: 2×(4+4+1)=18. The fake Jev
// scores a capture by whether the variant stylesheet reached it, so a variant
// that never arrives would leave every AUROC at 0.50.
func caseUICheckCalibrate(t *testing.T) {
	for _, c := range []struct {
		name, auroc, threshold string
		score                  func(styled bool) float64
	}{{"separated", "1.00", "0.5", func(styled bool) float64 {
		if styled {
			return 0.95
		}
		return 0.05
	}}, {"narrow", "1.00", "0.5025", func(styled bool) float64 {
		if styled {
			return 0.504
		}
		return 0.501
	}}, {"tie", "0.50", "-", func(bool) float64 { return 0.5 }}} {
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
				if len(fields) != 5 || fields[0] != want.question || fields[1]+" "+fields[2] != want.counts || fields[3] != c.auroc || fields[4] != c.threshold {
					t.Fatalf("row %q; want %s %s auroc %s threshold %s", lines[2+i], want.question, want.counts, c.auroc, c.threshold)
				}
				uicheckCheckSplitSeparates(t, fields[4], c.score)
			}
		})
	}
}

// uicheckCheckSplitSeparates reads the printed threshold back the way Task 3
// writes it into the question table and confirms it separates the same two
// answer sets, so a rounded clean answer never crosses above it.
func uicheckCheckSplitSeparates(t *testing.T, threshold string, score func(styled bool) float64) {
	if threshold == "-" {
		return
	}
	value, err := strconv.ParseFloat(threshold, 64)
	if err != nil {
		t.Fatalf("threshold %q: %v", threshold, err)
	}
	if score(false) > value || value > score(true) {
		t.Fatalf("threshold %s does not separate clean %v from defect %v", threshold, score(false), score(true))
	}
}
