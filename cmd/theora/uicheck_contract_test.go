//theora:reads theora.check.json

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestUICheck(t *testing.T) {
	testHome(t)
	t.Run("ScreensAndQuestions", caseUICheckScreens)
	t.Run("Verdict", caseUICheckVerdict)
	t.Run("JudgeOff", caseUICheckJudgeOff)
	t.Run("UnsupportedJudge", caseUICheckUnsupportedJudge)
	t.Run("CaptureFailure", caseUICheckCaptureFailure)
	t.Run("LateCaptureFailure", caseUICheckLateCaptureFailure)
	t.Run("JudgeError", caseUICheckJudgeError)
	t.Run("Calibrate", caseUICheckCalibrate)
	t.Run("CalibratePlans", caseUICheckCalibratePlans)
	t.Run("HomeSource", caseUICheckHomeSource)
	t.Run("Serve", caseUICheckServe)
	t.Run("ServeArguments", caseUICheckServeArguments)
	t.Run("CheckDefinition", caseUICheckDefinition)
	// Dispatched before settings load, so a gate worktree without settings still runs it (§10.1).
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
	// enabled and threshold are calibration output, so they are not asserted here. Each row needs its own defect stylesheet, or it has no positive sample (§14.2).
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
			for _, removed := range []string{"#title", "#sidebar", ".task-table", ".status-tag", "tr[data-task]", "#filters", "tr.selected"} {
				if strings.Contains(q.Variant, removed) {
					t.Fatalf("production question %s references removed DOM selector %q: %s", q.ID, removed, q.Variant)
				}
			}
		}
	})
}

type uicheckRequest struct {
	model, header, screen, name string
	authorization               string
	assets                      int
	questions                   []string
}

// Capture observations and received requests stay on the harness, not the package.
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
	writeTestFile(t, secretsFileIn("typesafe-auth.json"), `{"api_key":"test-key"}`)
	h.check = uicheck{
		out:       out,
		evidence:  t.TempDir(),
		questions: uicheckTestQuestions(),
		stdout:    h.out,
		judge:     liveJudge{dir: secretsDir(), settings: &config.Judge{Provider: "typesafe", Model: "jev-preview"}, http: judgeTestHTTP(h.serverURL)},
	}
	h.check.capture = h.capture
	audit, err := store.Open(filepath.Join(h.check.evidence, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	designOK(t, audit.Close())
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
		h.requests = append(h.requests, uicheckRequest{model: body.Model, header: r.Header.Get("TypeSafe-Danger-Zone-Images"), authorization: r.Header.Get("Authorization"), assets: len(body.Assets), screen: body.State.Screen, name: body.State.Name, questions: questions})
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

// Reads the served stylesheet so a calibration capture records whether the defect variant reached the page.
func (h *uicheckHarness) capture(ctx context.Context, _, url, png string, _, _ int) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	page, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, page.StatusCode)
	}
	html, err := io.ReadAll(page.Body)
	if err != nil {
		return err
	}
	match := regexp.MustCompile(`<link\b[^>]*\bhref="(/assets/[^"]+\.css)"`).FindSubmatch(html)
	if len(match) != 2 {
		return fmt.Errorf("%s: missing built stylesheet link", url)
	}
	base, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	base.URL.Path, base.URL.RawQuery = string(match[1]), ""
	style, err := http.DefaultClient.Do(base)
	if err != nil {
		return err
	}
	defer style.Body.Close()
	if style.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", base.URL.Path, style.StatusCode)
	}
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

func uicheckTestQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		{ID: "clipped", Instructions: "Is text cut off?", True: "yes", False: "no", Enabled: true, Threshold: 0.5, Variant: ".header-title{max-width:8px!important}"},
		{ID: "selected_row_unclear", Instructions: "Is the selected row unclear?", True: "yes", False: "no", Screens: []string{"task"}, Enabled: true, Threshold: 0.5, Variant: ".data-table tr.table-row[data-selected]{outline:0!important}"},
	}
}

func caseUICheckScreens(t *testing.T) {
	testHome(t)
	h := newUICheckHarness(t, t.TempDir())
	code, err := h.check.run(contractContext(t))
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
	checkUICheckOut(t, h)
}

func caseUICheckVerdict(t *testing.T) {
	testHome(t)
	for _, c := range []struct {
		name         string
		disabled     bool
		score        float64
		code         int
		last         string
		writeFailure bool
	}{{"over threshold", false, 0.9, 1, "uicheck: FAIL", false}, {"below threshold", false, 0.2, 0, "uicheck: PASS", false}, {"disabled question over threshold", true, 0.9, 0, "uicheck: PASS", false}, {"write failure over threshold", false, 0.9, 1, "uicheck: FAIL", true}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUICheckHarness(t, "")
			if c.writeFailure {
				uicheckRefuseUsage(t, h.check.evidence)
			}
			if c.disabled {
				for i := range h.check.questions {
					h.check.questions[i].Enabled = false
				}
			}
			h.score = func(bool) float64 { return c.score }
			code, err := h.check.run(contractContext(t))
			lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
			if code != c.code || err != nil || lines[len(lines)-1] != c.last {
				t.Fatalf("%s: %d %v %q", c.name, code, err, h.out)
			}
			if strings.Contains(h.out.String(), "0.90*!") != (c.code == 1) {
				t.Fatalf("%s marks: %q", c.name, h.out)
			}
			// A disabled question over its threshold is still reported, but it cannot fail the run (§14.2).
			if c.disabled && !strings.Contains(h.out.String(), " 0.90\n") {
				t.Fatalf("%s: disabled answer not reported without a mark: %q", c.name, h.out)
			}
			checkUICheckEvidence(t, h, c.code)
			if c.writeFailure && strings.Count(h.out.String(), "uicheck: 사용량 기록 실패:") != 1 {
				t.Fatal("write failure changed verdict or warning count", h.out.String())
			}
		})
	}
}

func caseUICheckUnsupportedJudge(t *testing.T) {
	for _, mode := range []string{"local", "chat"} {
		for _, calibrate := range []bool{false, true} {
			t.Run(fmt.Sprint(mode, calibrate), func(t *testing.T) {
				testHome(t)
				h := newUICheckHarness(t, t.TempDir())
				h.check.calibrate = calibrate
				h.check.judge.settings = &config.Judge{Provider: "codex", Model: "cheap"}
				if mode == "local" {
					h.check.judge.settings = &config.Judge{Provider: "typesafe", Model: "local", URL: h.serverURL}
				}
				code, err := h.check.run(contractContext(t))
				if code != 0 || err != nil || len(h.seen()) != 0 || h.captured() != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED 판정 방식이 화면 판정을 하지 않음") {
					t.Fatal(code, err, h.out.String(), h.seen())
				}
				uicheckCheckSkipReport(t, h)
			})
		}
	}
}

func caseUICheckJudgeOff(t *testing.T) {
	testHome(t)
	h := newUICheckHarness(t, t.TempDir())
	h.score = func(bool) float64 { return 0.9 }
	writeTestFile(t, settingsFileIn("judge.json"), `{"enabled":false}`)
	code, err := h.check.run(contractContext(t))
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED judge off") {
		t.Fatalf("judge off: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
	uicheckCheckSkipReport(t, h)
}

func caseUICheckCaptureFailure(t *testing.T) {
	testHome(t)
	h := newUICheckHarness(t, "")
	h.check.capture = func(context.Context, string, string, string, int, int) error { return os.ErrNotExist }
	code, err := h.check.run(contractContext(t))
	if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED capture failed") {
		t.Fatalf("capture failure: %d %v %d %q", code, err, len(h.seen()), h.out)
	}
}

// A later capture failure must send no request (§14.2).
func caseUICheckLateCaptureFailure(t *testing.T) {
	testHome(t)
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
			code, err := h.check.run(contractContext(t))
			if code != 0 || err != nil || len(h.seen()) != 0 || !strings.Contains(h.out.String(), "uicheck: SKIPPED capture failed") {
				t.Fatalf("%s: %d %v requests %d %q", c.name, code, err, len(h.seen()), h.out)
			}
		})
	}
}

// A SKIPPED run replaces any earlier --out report, so a previous PASS cannot stand beside this run (§14.2).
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

// A judge error must replace the previous PASS with this run's summary and spent tokens (§14.2).
func caseUICheckJudgeError(t *testing.T) {
	testHome(t)
	for _, c := range []struct {
		name                       string
		failFrom, requests, tokens int
		models                     []string
		bad                        bool
		writeFailure               bool
	}{
		{"all", 1, 2, 0, []string{"jev-preview", "jev-latest"}, false, false},
		{"second screen", 2, 3, 5, []string{"jev-preview", "jev-preview", "jev-latest"}, false, false},
		{"usage write failure", 2, 3, 5, []string{"jev-preview", "jev-preview", "jev-latest"}, false, true},
		// An answer-less response still reports usage, and the jev-latest retry answers the same way, so both spent requests count.
		{"usage without answer", 0, 2, 10, []string{"jev-preview", "jev-latest"}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := t.TempDir()
			writeTestFile(t, filepath.Join(out, "uicheck.txt"), "uicheck: PASS\n")
			h := newUICheckHarness(t, out)
			if c.failFrom == 1 {
				h.status = http.StatusInternalServerError
			}
			h.failFrom, h.badAnswer = c.failFrom, c.bad
			if c.writeFailure {
				uicheckRefuseUsage(t, h.check.evidence)
			}
			code, err := h.check.run(contractContext(t))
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
			// Captures are written before the first request, so the operator sees them beside this run's report.
			if uicheckPNGCount(t, out) != 4 {
				t.Fatalf("captures: %d", uicheckPNGCount(t, out))
			}
			uicheckCheckSkipReport(t, h)
			// A failed request without usage adds nothing; an answered or usage-bearing one counts.
			if want := fmt.Sprintf(", %d tokens", c.tokens); !strings.Contains(h.out.String(), want+"\n") {
				t.Fatalf("summary lacks %q: %q", want, h.out)
			}
			if c.writeFailure && strings.Count(h.out.String(), "uicheck: 사용량 기록 실패:") != 1 {
				t.Fatal("skipped write warning count", h.out.String())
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

func checkUICheckOut(t *testing.T, h *uicheckHarness) {
	out := h.check.out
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

func checkUICheckEvidence(t *testing.T, h *uicheckHarness, kept int) {
	dirs := uicheckEvidenceDirs(t, h.check.evidence)
	if len(dirs) != kept {
		t.Fatalf("evidence dirs: %v", dirs)
	}
	if kept == 0 {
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
}

// A separate variant list could mark a clean capture positive on a screen the question does not judge (§14.2).
func caseUICheckCalibratePlans(t *testing.T) {
	testHome(t)
	fixture := uicheckFixture{taskPath: "/task/g/t", designPath: "/design/1"}
	h := newUICheckHarness(t, "")
	h.check.questions = []uicheckQuestion{
		{ID: "clipped", Enabled: true, Threshold: 0.5, Variant: ".header-title{max-width:8px!important}"},
		{ID: "no_variant", Enabled: true, Threshold: 0.5},
		{ID: "selected_row_unclear", Screens: []string{"task"}, Enabled: true, Threshold: 0.5, Variant: ".data-table tr.table-row[data-selected]{outline:0!important}"},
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
	// One clean capture per width and screen is every question's negative pool.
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

// The fake scores a capture by whether the variant stylesheet reached it, so a variant that never arrives leaves every AUROC at 0.50.
func caseUICheckCalibrate(t *testing.T) {
	testHome(t)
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
			if code, err := h.check.run(contractContext(t)); code != 0 || err != nil {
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

func caseUICheckHomeSource(t *testing.T) {
	for _, row := range []struct {
		name                    string
		calibrate, key, enabled bool
		captures                int
		writeFailure            bool
		disableAfterCapture     bool
	}{
		{"judge", false, true, true, 4, false, false},
		{"calibrate", true, true, true, 18, false, false},
		{"URL without key", false, false, true, 0, false, false},
		{"disabled", false, true, false, 0, false, false},
		{"write failure", false, true, true, 4, true, false},
		{"calibrate write failure", true, true, true, 18, true, false},
		{"disabled during capture", false, true, true, 4, false, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			testHome(t)
			h := newUICheckHarness(t, t.TempDir())
			h.check.browser, h.check.calibrate = "fake-browser", row.calibrate
			project, source := t.TempDir(), settingsDir()
			sourceKey := secretsFileIn("typesafe-auth.json")
			sourceToggle := settingsFileIn("judge.json")
			audit, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			designOK(t, audit.Close())
			if row.writeFailure {
				uicheckRefuseUsage(t, project)
			}
			writeTestFile(t, projectConfigPath(project), `{}`)
			judgeURL := ""
			if !row.key {
				judgeURL = h.serverURL
			}
			writeTestFile(t, settingsPath(), string(mustJSON(t, map[string]any{
				"judge":     map[string]any{"provider": "typesafe", "model": "home-judge", "url": judgeURL},
				"assistant": map[string]any{"name": "HOME-PRIVATE", "mode": "sandbox", "detect_threshold": 0.65},
			})))
			writeTestFile(t, sourceToggle, fmt.Sprintf(`{"enabled":%t}`, row.enabled))
			if row.key {
				writeTestFile(t, sourceKey, `{"api_key":"initial-key"}`)
			} else {
				designOK(t, os.Remove(sourceKey))
			}
			writeTestFile(t, secretsFileIn("coral-auth.json"), `{"provider":"coral","api_key":"HOME-PRIVATE-account"}`)
			registry, err := projectRegistryFile()
			designOK(t, err)
			writeTestFile(t, registry, string(mustJSON(t, []projectEntry{{Name: "HOME-PRIVATE-project", Path: project}})))
			h.check.capture = func(ctx context.Context, browser, address, png string, width, height int) error {
				if settingsDir() == source {
					t.Fatal("capture uses the source home")
				}
				uicheckPrivateHome(t, ctx, address)
				if row.key {
					writeTestFile(t, sourceKey, `{"api_key":"rotated-key"}`)
				}
				if row.disableAfterCapture {
					writeTestFile(t, sourceToggle, `{"enabled":false}`)
				}
				return h.capture(ctx, browser, address, png, width, height)
			}
			metadata := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch strings.Join(args, " ") {
				case "rev-parse --git-common-dir":
					return []byte(filepath.Join(project, ".git")), nil
				case "rev-parse HEAD":
					return []byte(strings.Repeat("a", 40)), nil
				default:
					return nil, fmt.Errorf("unexpected metadata query: %v", args)
				}
			}
			code, err := h.check.command(contractContext(t), arguments{project: t.TempDir()}, metadata)
			requests := row.captures
			if row.disableAfterCapture {
				requests = 0
			}
			if err != nil || code != 0 || h.captured() != row.captures || len(h.seen()) != requests {
				t.Fatal(code, err, h.captured(), h.seen(), h.out.String())
			}
			if settingsDir() != source {
				t.Fatal("command did not restore its caller's home")
			}
			checkUICheckSourceRequests(t, h, row.key)
			if strings.Contains(h.out.String(), "SKIPPED") != (!row.enabled || !row.key || row.disableAfterCapture) {
				t.Fatal(h.out.String())
			}
			checkUICheckUsage(t, project, requests, row.writeFailure, h.out.String())
		})
	}
}

func checkUICheckSourceRequests(t *testing.T, h *uicheckHarness, key bool) {
	t.Helper()
	want := ""
	if key {
		want = "Bearer rotated-key"
	}
	for _, request := range h.seen() {
		if request.model != "home-judge" || request.authorization != want {
			t.Fatal("judge did not use the source configuration and current key", request)
		}
	}
}

func uicheckRefuseUsage(t *testing.T, project string) {
	t.Helper()
	db := compareDB(t, project)
	compareSQL(t, db, `CREATE TRIGGER fail_usage BEFORE INSERT ON usage BEGIN SELECT RAISE(FAIL, 'usage write refused'); END`)
}

func checkUICheckUsage(t *testing.T, project string, requests int, failed bool, output string) {
	t.Helper()
	warnings := 0
	if failed {
		warnings, requests = 1, 0
	}
	if strings.Count(output, "uicheck: 사용량 기록 실패:") != warnings {
		t.Fatal("usage write warning count", output)
	}
	db := compareDB(t, project)
	var count, valid int
	designOK(t, db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(stage='uicheck' AND goal_id IS NULL AND task_id IS NULL AND run_id IS NULL AND owner_run IS NULL AND provider='typesafe' AND model='home-judge' AND status IS NULL AND input=5 AND output IS NULL AND estimated_usd IS NOT NULL),0) FROM usage WHERE kind='judge'`).Scan(&count, &valid))
	if count != requests || valid != requests {
		t.Fatal("main checkout usage rows", count, valid, requests)
	}
	s, err := consoleProjectRead(project)
	designOK(t, err)
	defer s.Close()
	usd, err := s.JudgeMonthUSD(t.Context(), time.Now())
	want := (&config.Judge{}).Cost(int64(requests * 5))
	if err != nil || usd < want-1e-12 || usd > want+1e-12 {
		t.Fatal("uicheck month cost", usd, want, err)
	}
}

func uicheckPrivateHome(t *testing.T, ctx context.Context, address string) {
	for _, path := range []string{"/api/settings", "/api/projects"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		designOK(t, err)
		req.URL.Path, req.URL.RawQuery = path, ""
		response, err := http.DefaultClient.Do(req)
		designOK(t, err)
		data, readErr := io.ReadAll(response.Body)
		designOK(t, response.Body.Close())
		designOK(t, readErr)
		if response.StatusCode != 200 || strings.Contains(string(data), "HOME-PRIVATE") {
			t.Fatal("capture exposed source settings, accounts or registry", path, response.StatusCode, string(data))
		}
		if path == "/api/settings" {
			var settings struct {
				Accounts []json.RawMessage
				Judge    struct{ Key bool }
			}
			designOK(t, json.Unmarshal(data, &settings))
			if len(settings.Accounts) != 0 || settings.Judge.Key {
				t.Fatal("capture exposed source credentials", string(data))
			}
		}
	}
}

// The printed threshold, read back as the question table would, must not let a rounded clean answer cross it.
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

func caseUICheckServe(t *testing.T) {
	testHome(t)
	h := newUICheckHarness(t, "")
	writeTestFile(t, settingsPath(), string(mustJSON(t, map[string]any{
		"judge":     map[string]any{"provider": "typesafe", "model": "home-judge", "url": h.serverURL},
		"assistant": map[string]any{"name": "HOME-PRIVATE", "mode": "sandbox", "detect_threshold": 0.65},
	})))
	registry, err := projectRegistryFile()
	designOK(t, err)
	writeTestFile(t, registry, string(mustJSON(t, []projectEntry{{Name: "HOME-PRIVATE-project", Path: t.TempDir()}})))
	source := settingsDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	designOK(t, err)
	address := "http://" + listener.Addr().String()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	designOK(t, listener.Close())
	ctx, cancel := context.WithCancel(contractContext(t))
	reader, writer := io.Pipe()
	done := make(chan struct{})
	var stderr bytes.Buffer
	code := -1
	project := t.TempDir()
	go func() {
		defer close(done)
		defer writer.Close()
		code = execute(ctx, []string{"uicheck", "--serve", port}, project, writer, &stderr, "")
	}()
	t.Cleanup(func() { cancel(); _ = reader.Close(); awaitSignal(t, done) })
	defer reader.Close()
	ready := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		line, err := bufio.NewReader(reader).ReadString('\n')
		ready <- struct {
			line string
			err  error
		}{line, err}
	}()
	result := awaitSignal(t, ready)
	line, err := result.line, result.err
	if err != nil || line != "uicheck: serving "+address+"/\n" {
		t.Fatalf("serve readiness: %q %v", line, err)
	}
	uicheckPrivateHome(t, ctx, address)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/snapshot", nil)
	designOK(t, err)
	response, err := http.DefaultClient.Do(req)
	designOK(t, err)
	data, err := io.ReadAll(response.Body)
	designOK(t, response.Body.Close())
	designOK(t, err)
	if response.StatusCode != 200 || !strings.Contains(string(data), uicheckGoal) || !strings.Contains(string(data), "board-states") {
		t.Fatalf("fixture snapshot: %d %s", response.StatusCode, data)
	}
	cancel()
	awaitSignal(t, done)
	if code != 0 || stderr.Len() != 0 || len(h.seen()) != 0 || settingsDir() != source {
		t.Fatalf("serve exit: %d %q, requests %v, home %s", code, &stderr, h.seen(), settingsDir())
	}
	req, err = http.NewRequestWithContext(contractContext(t), http.MethodGet, address+"/", nil)
	designOK(t, err)
	if response, err := http.DefaultClient.Do(req); err == nil {
		_ = response.Body.Close()
		t.Fatal("fixture server is still listening after cancellation")
	}
}

func caseUICheckServeArguments(t *testing.T) {
	for _, flags := range [][]string{
		{"--out", "d"}, {"--browser", "b"}, {"--calibrate=false"}, {"--project", "."},
		{"--serve=0"}, {"--serve=-1"}, {"--serve=65536"}, {"--serve=bad"},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			args := append([]string{"uicheck", "--serve", "12345"}, flags...)
			if code := execute(contractContext(t), args, t.TempDir(), &out, &stderr, ""); code != 2 {
				t.Fatalf("%v: exit %d, %s", args, code, &stderr)
			}
		})
	}
}

func caseUICheckDefinition(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(), "theora.check.json"))
	designOK(t, err)
	var definition struct {
		RunAllow [][]string `json:"run_allow"`
		Serve    struct {
			Argv []string `json:"argv"`
			URL  string   `json:"url"`
		} `json:"serve"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	designOK(t, decoder.Decode(&definition))
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing definition: %v", err)
	}
	if !reflect.DeepEqual(definition.RunAllow, [][]string{{"node"}, {"go", "run", "./cmd/theora", "uicheck"}}) ||
		!reflect.DeepEqual(definition.Serve.Argv, []string{"go", "run", "./cmd/theora", "uicheck", "--serve", "{port}"}) ||
		definition.Serve.URL != "http://127.0.0.1:{port}/" {
		t.Fatalf("check definition: %+v", definition)
	}
	args := append([]string(nil), definition.Serve.Argv[3:]...)
	args[len(args)-1] = "12345"
	a, err := parseArguments(args, t.TempDir())
	if err != nil || a.serve != 12345 {
		t.Fatalf("serve command: %+v %v", a, err)
	}
}
