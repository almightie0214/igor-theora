package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

// uicheckShot is the asset ref that state and questions point at (§14.2).
const uicheckShot = "shot"

// uicheckWidths returns the gate capture followed by the calibration width that
// keeps the same list and detail layout as the gate capture (rule 3).
func uicheckWidths() [][2]int { return [][2]int{{1440, 900}, {1280, 800}} }

// uicheckQuestion is one Jev noul question about a rendered console screen.
// Screens names the screen kinds whose defects it can see; empty means all.
// Variant is the stylesheet that injects this defect in calibration, and it
// lives in the same row as Screens because judging and calibration read one
// list: a screen whose layout the variant cannot change must not be listed,
// or its clean capture would become a positive sample (§14.2 rule 3).
type uicheckQuestion struct {
	ID, Instructions, True, False string
	Screens                       []string
	Enabled                       bool
	Threshold                     float64
	Variant                       string
}

// uicheckQuestions is the production question table. A question decides the
// verdict only once calibration separates its defect, so each row records the
// measured result of `--calibrate` (§14.2).
//
// Screens and Variant are one decision in two halves: the variant has to inject
// the defect on every screen the row lists, because calibration takes that
// screen's variant capture as a positive and its clean capture as a negative. A
// variant acting only where a screen hides or never renders the element would
// leave that screen's clean capture among the positives (rule 3).
func uicheckQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		// The header title is a one-line clipped text on every screen, so capping it
		// far below one glyph cuts it mid-word with no ellipsis; the list cells
		// truncate the same way on the two list screens.
		{ID: "clipped", Instructions: "Is any text cut off in the middle of a word or hidden without an ellipsis?", True: "Some text stops mid-word or is hidden with no ellipsis.", False: "Every text either fits or ends with an ellipsis.", Enabled: false, Threshold: 0.5, Variant: "#title{max-width:12px!important;text-overflow:clip!important}.task-table td,.task-table td button{text-overflow:clip!important}.task-table td{max-width:64px!important}"},
		// The fixed sidebar is always rendered, so making it wider than the workspace
		// offset makes it cover the header title and the content beneath on every
		// screen, whatever the title length.
		{ID: "overlap", Instructions: "Does any element overlap or sit on top of another element?", True: "Elements overlap each other.", False: "No element covers another element.", Enabled: false, Threshold: 0.5, Variant: "#sidebar{width:340px!important}"},
		// Only the task rows shrink, so the status group rows keep their own height
		// and the list shows rows of two heights on both list screens.
		{ID: "rows_uneven", Instructions: "Do the rows of a list have uneven height or vertically misaligned content?", True: "Row heights or the alignment inside rows differ from row to row.", False: "Every row has the same height and content alignment.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: ".task-table tr[data-task] td{height:14px!important;min-height:0!important;padding-top:0!important;padding-bottom:0!important}"},
		// The board row badge and the detail panel's state tag are the two places a
		// state appears, so on both screens the label text loses its size.
		{ID: "status_no_label", Instructions: "Is any state shown only as a colored dot, without a text label?", True: "A colored dot carries a state with no text label.", False: "Every state has a text label next to any dot.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: ".status-tag,.task-table .badge{font-size:0!important}"},
		{ID: "side_stripe", Instructions: "Does a row, toast or notice have a colored stripe along its left or top edge?", True: "A colored stripe runs along one edge of a row, toast or notice.", False: "No row, toast or notice carries an edge stripe.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: "tr[data-task]{border-left:3px solid var(--blocked)!important}"},
		// The sidebar's and the toolbar's icons render on all four screens, and the
		// replacement glyph is drawn into the same 16px box the icon occupied.
		{ID: "emoji_icon", Instructions: "Is an emoji or symbol character used where an interface icon belongs?", True: "An emoji or symbol character stands in for an icon.", False: "All icons are drawn as plain interface icons.", Enabled: false, Threshold: 0.5, Variant: ".icon svg{display:none!important}.icon::before{content:'\U0001F642'!important}"},
		// The header's two blocks are both always rendered, and stacking them as
		// blocks puts the right block on a second line on every screen. The wrap
		// only allows a second line, so it is not enough: with a short title and the
		// folding fitToolbar() does, the blocks would still fit on one line.
		{ID: "header_two_lines", Instructions: "Does the top header wrap onto two lines?", True: "The header wraps onto a second line.", False: "The header stays on one line.", Enabled: false, Threshold: 0.5, Variant: "#filters{display:block!important}"},
		{ID: "selected_row_unclear", Instructions: "Does the selected row look the same as the other rows?", True: "The selected row cannot be told apart from the others.", False: "The selected row is clearly distinct.", Screens: []string{"task"}, Enabled: false, Threshold: 0.5, Variant: "tr.selected,tr[data-task].selected{background:transparent!important;outline:0!important}"},
	}
}

// uicheckScreen is one console screen. Its name is the address without a query,
// so the same screen is named alike across runs.
type uicheckScreen struct{ path, kind string }

func (s uicheckScreen) name() string { return strings.SplitN(s.path, "?", 2)[0] }

// uicheckScreens captures the board, a selected row with its log, the settings
// screen and an opened design chat, in that order.
func uicheckScreens(fixture uicheckFixture) []uicheckScreen {
	return []uicheckScreen{{"/tasks", "tasks"}, {fixture.taskPath, "task"}, {"/settings", "settings"}, {fixture.designPath, "design"}}
}

// uicheck judges the current tree's console screens with the Jev image judge.
type uicheck struct {
	out, browser, evidence string
	// head names the current tree in a kept FAIL capture directory.
	head      string
	calibrate bool
	questions []uicheckQuestion
	judge     liveJudge
	capture   func(ctx context.Context, browser, url, png string, width, height int) error
	stdout    io.Writer
}

// uicheckCommand runs the gate check against a private project, so the
// operator's home registry and settings never reach the capture (rule 1).
func uicheckCommand(ctx context.Context, a arguments, out io.Writer) (int, error) {
	home, err := os.MkdirTemp("", "theora-uicheck-home-")
	if err != nil {
		return 2, err
	}
	defer os.RemoveAll(home)
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			return 2, err
		}
	}
	u := uicheck{out: a.out, browser: a.browser, calibrate: a.calibrate, questions: uicheckQuestions(), capture: uicheckCapture, stdout: out}
	lines := func() []string { return u.reportLines(nil, 0, 0, 0) }
	checkout, err := uicheckCheckout(ctx, a.project)
	if err != nil {
		return u.skip(lines(), err.Error())
	}
	u.evidence, u.head = checkout, uicheckHead(ctx, a.project)
	cfg, err := config.Load(filepath.Join(checkout, ".theora", "config", "theora.json"))
	if err != nil {
		return u.skip(lines(), err.Error())
	}
	u.judge = liveJudge{project: checkout, settings: judgeSettings(cfg.Judge)}
	if u.browser == "" {
		u.browser = uicheckBrowser()
	}
	if u.browser == "" {
		return u.skip(lines(), "no headless browser")
	}
	return u.run(ctx)
}

func (u uicheck) run(ctx context.Context) (int, error) {
	started := time.Now()
	tmp, err := os.MkdirTemp("", "theora-uicheck-")
	if err != nil {
		return 2, err
	}
	defer os.RemoveAll(tmp)
	s, fixture, err := uicheckProject(tmp)
	if err != nil {
		return 2, err
	}
	defer func() { _ = s.Close() }()
	captures := filepath.Join(tmp, "captures")
	if u.out != "" {
		captures = u.out
	}
	if err := os.MkdirAll(captures, 0700); err != nil {
		return 2, err
	}
	if u.calibrate {
		return u.calibrateRun(ctx, s, tmp, fixture, captures)
	}
	return u.judgeRun(ctx, s, tmp, fixture, captures, started)
}

// judgeRun captures every screen first and only then sends the requests, so a
// capture failure costs none of them (rule 4).
func (u uicheck) judgeRun(ctx context.Context, s *store.Store, project string, fixture uicheckFixture, captures string, started time.Time) (int, error) {
	pngs, values, tokens := []string{}, []uicheckValue{}, 0
	lines := func() []string { return u.reportLines(values, len(pngs), tokens, time.Since(started)) }
	if !u.judge.Ready() {
		return u.skip(lines(), "judge off")
	}
	screens := uicheckScreens(fixture)
	address, stop, err := u.serve(ctx, s, project, "")
	if err != nil {
		return 2, err
	}
	size := uicheckWidths()[0]
	for i, screen := range screens {
		png := filepath.Join(captures, fmt.Sprintf("%d%s.png", i+1, strings.ReplaceAll(screen.name(), "/", "-")))
		pngs = append(pngs, png)
		if err = u.capture(ctx, u.browser, "http://"+address+screen.path, png, size[0], size[1]); err != nil {
			break
		}
	}
	stop()
	if err != nil {
		return u.skip(lines(), "capture failed: "+err.Error())
	}
	for i, screen := range screens {
		asked, usage, err := u.ask(ctx, pngs[i], screen)
		// A failed request was still spent, so its reported usage belongs in
		// the SKIPPED summary (rule 5).
		tokens += usage.InputTokens
		if err != nil {
			return u.skip(lines(), err.Error())
		}
		values = append(values, asked...)
	}
	failed := false
	for _, value := range values {
		failed = failed || value.over
	}
	verdict := "PASS"
	if failed {
		verdict = "FAIL"
	}
	return u.finish(lines(), verdict, pngs)
}

// ask sends one capture as the single asset of one judging request and records
// the answers of the questions that apply to that screen.
func (u uicheck) ask(ctx context.Context, png string, screen uicheckScreen) ([]uicheckValue, codex.JudgeUsage, error) {
	applies := []uicheckQuestion{}
	for _, q := range u.questions {
		if uicheckApplies(q, screen.kind) {
			applies = append(applies, q)
		}
	}
	if len(applies) == 0 {
		return nil, codex.JudgeUsage{}, nil
	}
	data, err := os.ReadFile(png)
	if err != nil {
		return nil, codex.JudgeUsage{}, fmt.Errorf("read capture: %w", err)
	}
	asked := make([]codex.JudgeQuestion, len(applies))
	for i, q := range applies {
		asked[i] = codex.JudgeQuestion{ID: q.ID, Instructions: q.Instructions, True: q.True, False: q.False}
	}
	images := map[string]codex.JudgeImage{uicheckShot: {Format: "png", Data: data}}
	answers, usage, err := u.judge.NoulsImages(ctx, map[string]string{"screen": uicheckShot, "name": screen.name()}, images, asked)
	values := make([]uicheckValue, len(applies))
	for i, q := range applies {
		values[i] = uicheckValue{screen: screen.name(), question: q.ID, value: answers[q.ID], enabled: q.Enabled, over: q.Enabled && answers[q.ID] > q.Threshold}
	}
	return values, usage, err
}

// uicheckApplies keeps a one-screen question on that screen, since a defect the
// screen cannot show is neither judged nor calibrated there.
func uicheckApplies(q uicheckQuestion, kind string) bool {
	return len(q.Screens) == 0 || slices.Contains(q.Screens, kind)
}

type uicheckValue struct {
	screen, question string
	value            float64
	enabled, over    bool
}

func (v uicheckValue) cell() string {
	text := fmt.Sprintf("%.2f", v.value)
	if v.enabled {
		text += "*"
	}
	if v.over {
		text += "!"
	}
	return text
}

func (u uicheck) reportLines(values []uicheckValue, screens, tokens int, elapsed time.Duration) []string {
	lines := []string{
		fmt.Sprintf("uicheck: %d screens, %d questions, %.0fs, %d tokens", screens, len(u.questions), elapsed.Seconds(), tokens),
		fmt.Sprintf("%-40s %-20s %s", "screen", "question", "noul"),
	}
	for _, value := range values {
		lines = append(lines, fmt.Sprintf("%-40s %-20s %s", value.screen, value.question, value.cell()))
	}
	return lines
}

// write prints lines and keeps them under --out when one is given.
func (u uicheck) write(lines []string, verdict string) error {
	table := strings.Join(append(lines, verdict), "\n") + "\n"
	for _, line := range lines {
		if _, err := fmt.Fprintln(u.stdout, line); err != nil {
			return err
		}
	}
	if u.out == "" {
		return nil
	}
	if err := os.MkdirAll(u.out, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(u.out, "uicheck.txt"), []byte(table), 0600)
}

// finish prints the summary and table, keeps them under --out and, for a FAIL
// without --out, copies the captures to the main checkout; PASS keeps nothing
// (§14.2 rule 5).
func (u uicheck) finish(lines []string, verdict string, pngs []string) (int, error) {
	if err := u.write(lines, "uicheck: "+verdict); err != nil {
		return 1, err
	}
	if verdict == "FAIL" && u.out == "" {
		dir, err := u.keep(pngs, strings.Join(append(lines, "uicheck: "+verdict), "\n")+"\n")
		if err != nil {
			return 1, err
		}
		if _, err := fmt.Fprintf(u.stdout, "uicheck: captures %s\n", dir); err != nil {
			return 1, err
		}
	}
	if _, err := fmt.Fprintln(u.stdout, "uicheck: "+verdict); err != nil {
		return 1, err
	}
	if verdict == "FAIL" {
		return 1, nil
	}
	return 0, nil
}

func (u uicheck) keep(pngs []string, table string) (string, error) {
	head := u.head
	if head == "" {
		head = "unknown"
	}
	dir := filepath.Join(u.evidence, ".theora", "evidence", "uicheck", fmt.Sprintf("%s-%d", head, time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	for _, png := range pngs {
		data, err := os.ReadFile(png)
		if err != nil {
			return "", fmt.Errorf("read capture: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(png)), data, 0600); err != nil {
			return "", fmt.Errorf("write capture: %w", err)
		}
	}
	return dir, os.WriteFile(filepath.Join(dir, "uicheck.txt"), []byte(table), 0600)
}

// skip reports a run that could not judge at all. The summary, reason and the
// --out table are still written so an operator sees this run's captures and
// cost; without --out a SKIPPED run keeps nothing (§14.2 rule 5). An upstream
// error may quote a response body across lines, so the reason is folded onto the
// one report line it belongs to.
func (u uicheck) skip(lines []string, reason string) (int, error) {
	return u.finish(lines, "SKIPPED "+strings.Join(strings.Fields(reason), " "), nil)
}

// serve starts the fixture console on a free loopback port and returns its
// address and the function that shuts it down.
func (u uicheck) serve(ctx context.Context, s *store.Store, project, css string) (string, func(), error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	address := listener.Addr().String()
	server := &http.Server{Handler: uicheckStyle(uiHandler(s, project, address, ""), css), ReadHeaderTimeout: 5 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	return address, func() {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
		<-done
	}, nil
}

// uicheckStyle appends one calibration variant to the console stylesheet, the
// only asset a defect injection changes (rule 3).
func uicheckStyle(base http.Handler, css string) http.Handler {
	if css == "" {
		return base
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/static/console.css" {
			base.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		consoleAsset(w, r, "", "console.css", "text/css; charset=utf-8")
		_, _ = fmt.Fprint(w, css)
	})
}

// uicheckSamples holds one question's calibration answers: its own defect
// captures and the clean captures of the screens it applies to (rule 3).
type uicheckSamples struct{ positives, negatives []float64 }

// uicheckPlan is one calibration capture. The empty question is a clean screen;
// otherwise the question names the question whose defect the stylesheet adds.
type uicheckPlan struct {
	question, css string
	screen        uicheckScreen
	size          [2]int
	png           string
}

// calibratePlans lists every calibration capture: each width's clean screens
// and, for each question, its own defect on each screen it applies to. Both
// come from the one question row, so a variant can only ever be a positive on a
// screen the question is also judged on (rule 3).
func (u uicheck) calibratePlans(fixture uicheckFixture, captures string) []uicheckPlan {
	plans := []uicheckPlan{}
	add := func(plan uicheckPlan) {
		plan.png = filepath.Join(captures, fmt.Sprintf("%s%d.png", plan.question, len(plans)+1))
		plans = append(plans, plan)
	}
	for _, size := range uicheckWidths() {
		for _, screen := range uicheckScreens(fixture) {
			add(uicheckPlan{screen: screen, size: size})
		}
		for _, q := range u.questions {
			if q.Variant == "" {
				continue
			}
			for _, screen := range uicheckScreens(fixture) {
				if uicheckApplies(q, screen.kind) {
					add(uicheckPlan{question: q.ID, css: q.Variant, screen: screen, size: size})
				}
			}
		}
	}
	return plans
}

// capturePlans finishes every calibration capture in plan order before any
// request is sent, so a capture failure costs none of them (rule 4). It returns
// the number of captures written.
func (u uicheck) capturePlans(ctx context.Context, s *store.Store, project string, plans []uicheckPlan) (int, error) {
	taken := 0
	for _, plan := range plans {
		address, stop, err := u.serve(ctx, s, project, plan.css)
		if err != nil {
			return taken, err
		}
		if err := u.capture(ctx, u.browser, "http://"+address+plan.screen.path, plan.png, plan.size[0], plan.size[1]); err != nil {
			stop()
			return taken, fmt.Errorf("capture failed: %w", err)
		}
		stop()
		taken++
	}
	return taken, nil
}

// calibrateRun measures every question and prints its sample counts, AUROC and
// split threshold. It judges nothing and exits 0.
func (u uicheck) calibrateRun(ctx context.Context, s *store.Store, project string, fixture uicheckFixture, captures string) (int, error) {
	plans := u.calibratePlans(fixture, captures)
	samples := map[string]*uicheckSamples{}
	for _, q := range u.questions {
		samples[q.ID] = &uicheckSamples{}
	}
	if !u.judge.Ready() {
		return u.skip(u.calibrateLines(samples, 0), "judge off")
	}
	taken, err := u.capturePlans(ctx, s, project, plans)
	if err != nil {
		return u.skip(u.calibrateLines(samples, taken), err.Error())
	}
	for _, plan := range plans {
		values, _, err := u.ask(ctx, plan.png, plan.screen)
		if err != nil {
			return u.skip(u.calibrateLines(samples, taken), err.Error())
		}
		for _, value := range values {
			if plan.question == "" {
				samples[value.question].negatives = append(samples[value.question].negatives, value.value)
			} else if value.question == plan.question {
				samples[value.question].positives = append(samples[value.question].positives, value.value)
			}
		}
	}
	return resultCode(u.write(u.calibrateLines(samples, taken), "")), nil
}

func (u uicheck) calibrateLines(samples map[string]*uicheckSamples, taken int) []string {
	lines := []string{
		fmt.Sprintf("uicheck: calibrate %d widths, %d captures", len(uicheckWidths()), taken),
		fmt.Sprintf("%-20s %-9s %-9s %-6s %s", "question", "positive", "negative", "auroc", "threshold"),
	}
	for _, q := range u.questions {
		sample := samples[q.ID]
		lines = append(lines, fmt.Sprintf("%-20s %-9d %-9d %-6.2f %s", q.ID, len(sample.positives), len(sample.negatives), uicheckAuroc(sample), uicheckSplit(sample)))
	}
	return lines
}

// uicheckAuroc is the probability that a defect capture scores above a clean
// one; a tie counts half.
func uicheckAuroc(sample *uicheckSamples) float64 {
	if len(sample.positives) == 0 || len(sample.negatives) == 0 {
		return 0
	}
	score := 0.0
	for _, positive := range sample.positives {
		for _, negative := range sample.negatives {
			switch {
			case positive > negative:
				score++
			case positive == negative:
				score += 0.5
			}
		}
	}
	return score / float64(len(sample.positives)*len(sample.negatives))
}

// uicheckSplit is the midpoint between the lowest defect answer and the highest
// clean one, or "-" when the two ranges touch. The printed value keeps every
// digit a float64 answer can carry, so writing it back into the question table
// separates the same two sets instead of rounding a clean answer above the
// threshold (§14.2 rule 3).
func uicheckSplit(sample *uicheckSamples) string {
	if len(sample.positives) == 0 || len(sample.negatives) == 0 {
		return "-"
	}
	low, high := slices.Min(sample.positives), slices.Max(sample.negatives)
	if low <= high {
		return "-"
	}
	return strconv.FormatFloat((low+high)/2, 'g', -1, 64)
}

// uicheckCapture runs one headless browser against a captured URL (rule 1).
// The console keeps an EventSource open, so --virtual-time-budget never runs
// out; --timeout bounds the wait instead.
func uicheckCapture(ctx context.Context, browser, url, png string, width, height int) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	profile, err := os.MkdirTemp("", "theora-uicheck-browser-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profile)
	cmd := exec.CommandContext(ctx, browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--user-data-dir="+profile, "--window-size="+strconv.Itoa(width)+","+strconv.Itoa(height),
		"--timeout=3000", "--screenshot="+png, url)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(browser), err, strings.TrimSpace(string(output)))
	}
	if _, err := os.Stat(png); err != nil {
		return fmt.Errorf("read screenshot: %w", err)
	}
	return nil
}

// uicheckBrowser finds the installed Edge, then any Edge or Chrome on PATH.
func uicheckBrowser() string {
	for _, path := range []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	for _, name := range []string{"msedge", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// uicheckCheckout is the main checkout that owns the judge settings and the
// evidence directory the worktree shares (rule 4).
func uicheckCheckout(ctx context.Context, project string) (string, error) {
	gitDir, err := uicheckGit(ctx, project, "rev-parse", "--git-common-dir")
	if err == nil && gitDir == "" {
		err = errors.New("git reported no shared directory")
	}
	if err != nil {
		return "", fmt.Errorf("find main checkout: %w", err)
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(project, gitDir)
	}
	return filepath.Dir(filepath.Clean(gitDir)), nil
}

// uicheckHead names the current tree in a kept capture directory.
func uicheckHead(ctx context.Context, project string) string {
	revision, err := uicheckGit(ctx, project, "rev-parse", "HEAD")
	if err != nil || len(revision) != 40 {
		return "unknown"
	}
	return revision[:12]
}

func uicheckGit(ctx context.Context, project string, args ...string) (string, error) {
	result, err := gate.RunCommand(ctx, project, append([]string{"git"}, args...), gate.Options{})
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(result.Stderr)))
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}
