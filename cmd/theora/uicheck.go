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

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

const uicheckShot = "shot"

// 1280 keeps the gate capture's list and detail layout; 1024 would cover the list with the detail panel (§14.2).
func uicheckWidths() [][2]int { return [][2]int{{1440, 900}, {1280, 800}} }

// Empty Screens means every screen. A listed screen must be one the variant can actually defect, or its clean capture becomes a positive (§14.2).
type uicheckQuestion struct {
	ID, Instructions, True, False string
	Screens                       []string
	Enabled                       bool
	Threshold                     float64
	Variant                       string
}

func uicheckQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		// Cap below one glyph: a one-line clip then cuts mid-word, and list cells truncate the same way.
		{ID: "clipped", Instructions: "Is any text cut off in the middle of a word or hidden without an ellipsis?", True: "Some text stops mid-word or is hidden with no ellipsis.", False: "Every text either fits or ends with an ellipsis.", Enabled: false, Threshold: 0.5, Variant: ".header-title{max-width:12px!important;text-overflow:clip!important}.data-table td,.table-cell-content,.board-task>a,.board-goal>span,.board-progress>span,.workspace-choice-title{text-overflow:clip!important}.data-table td{max-width:64px!important}"},
		// Fixing the sidebar past the workspace edge overlaps the header and screen content on every screen.
		{ID: "overlap", Instructions: "Does any element overlap or sit on top of another element?", True: "Elements overlap each other.", False: "No element covers another element.", Enabled: false, Threshold: 0.5, Variant: ".shell-sidebar{position:fixed!important;inset:0 auto 0 0!important;width:340px!important;z-index:5!important}"},
		// Only item rows shrink, so group rows keep their height and the list shows two heights.
		{ID: "rows_uneven", Instructions: "Do the rows of a list have uneven height or vertically misaligned content?", True: "Row heights or the alignment inside rows differ from row to row.", False: "Every row has the same height and content alignment.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: ".data-table tr.table-row td,.data-table tr.table-row .table-cell-content,.workspace-choice.control-button{display:block!important;height:14px!important;max-height:14px!important;min-height:0!important;padding-top:0!important;padding-bottom:0!important;line-height:14px!important;overflow:hidden!important}.data-table tr.table-row td{display:table-cell!important}"},
		// Both board status-group labels and workspace/detail status indicators lose text, leaving colored dots alone.
		{ID: "status_no_label", Instructions: "Is any state shown only as a colored dot, without a text label?", True: "A colored dot carries a state with no text label.", False: "Every state has a text label next to any dot.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: ".control-status,.table-group-label{font-size:0!important}"},
		{ID: "side_stripe", Instructions: "Does a row, toast or notice have a colored stripe along its left or top edge?", True: "A colored stripe runs along one edge of a row, toast or notice.", False: "No row, toast or notice carries an edge stripe.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5, Variant: ".data-table tr.table-row,.data-table tr.table-row td:first-child,.workspace-choice.control-button{border-left:3px solid var(--blocked)!important}"},
		// Sidebar and toolbar icons render on every screen; the glyph replaces the icon in the same box.
		{ID: "emoji_icon", Instructions: "Is an emoji or symbol character used where an interface icon belongs?", True: "An emoji or symbol character stands in for an icon.", False: "All icons are drawn as plain interface icons.", Enabled: false, Threshold: 0.5, Variant: ".shell-nav-icon svg,.control-icon-button svg{display:none!important}.shell-nav-icon::before,.control-icon-button .control-button-content::before{content:'\U0001F642'!important;font-size:14px!important;line-height:1!important}"},
		// display:block forces header items onto separate lines even when the title is short.
		{ID: "header_two_lines", Instructions: "Does the top header wrap onto two lines?", True: "The header wraps onto a second line.", False: "The header stays on one line.", Enabled: false, Threshold: 0.5, Variant: ".console-header{display:block!important;white-space:normal!important}.header-title,.header-right{display:block!important}"},
		{ID: "selected_row_unclear", Instructions: "Does the selected row look the same as the other rows?", True: "The selected row cannot be told apart from the others.", False: "The selected row is clearly distinct.", Screens: []string{"task"}, Enabled: false, Threshold: 0.5, Variant: ".data-table tr.table-row[data-selected],.workspace-choice[aria-current=true]{background:transparent!important;outline:0!important;transition:none!important}"},
	}
}

// The name drops the query, so the same screen is named alike across runs.
type uicheckScreen struct{ path, kind string }

func (s uicheckScreen) name() string { return strings.SplitN(s.path, "?", 2)[0] }

func uicheckScreens(fixture uicheckFixture) []uicheckScreen {
	return []uicheckScreen{{"/tasks", "tasks"}, {fixture.taskPath, "task"}, {"/settings", "settings"}, {fixture.designPath, "design"}}
}

type uicheck struct {
	out, browser, evidence string
	head                   string // names the current tree in a kept FAIL capture directory
	calibrate              bool
	port                   int
	questions              []uicheckQuestion
	judge                  liveJudge
	capture                func(ctx context.Context, browser, url, png string, width, height int) error
	stdout                 io.Writer
	usage                  *store.Store
	usageWarned            bool
}

func uicheckCommand(ctx context.Context, a arguments, out io.Writer) (int, error) {
	u := uicheck{out: a.out, browser: a.browser, calibrate: a.calibrate, questions: uicheckQuestions(), capture: uicheckCapture, stdout: out}
	return u.command(ctx, a, uicheckGit)
}

// The judge keeps its original settings source; only the captured console uses a private home.
func (u uicheck) command(ctx context.Context, a arguments, metadata gitMetadata) (code int, err error) {
	u.port = a.serve
	if u.port == 0 {
		lines := func() []string { return u.reportLines(nil, 0, 0, 0) }
		checkout, err := uicheckCheckout(ctx, a.project, metadata)
		if err != nil {
			return u.skip(lines(), err.Error())
		}
		u.evidence, u.head = checkout, uicheckHead(ctx, a.project, metadata)
		cfg, err := config.Load(filepath.Join(checkout, ".theora", "config", "theora.json"))
		if err != nil {
			return u.skip(lines(), err.Error())
		}
		home, err := config.HomeDir()
		if err != nil {
			return u.skip(lines(), err.Error())
		}
		toggle := settingsFileIn("judge.json")
		u.judge = liveJudge{dir: secretsDir(), settings: judgeSettings(cfg.Judge), http: u.judge.http, home: home, now: u.judge.now,
			enabled: func() bool { return judgeEnabledFile(toggle) }}
		if !u.judge.Supports("uicheck") {
			return u.skip(lines(), "판정 방식이 화면 판정을 하지 않음")
		}
		if u.browser == "" {
			u.browser = uicheckBrowser()
		}
		if u.browser == "" {
			return u.skip(lines(), "no headless browser")
		}
	}
	home, err := os.MkdirTemp("", "theora-uicheck-home-")
	if err != nil {
		return 2, err
	}
	defer os.RemoveAll(home)
	for _, key := range []string{"HOME", "USERPROFILE"} {
		value, exists := os.LookupEnv(key)
		defer func() {
			if exists {
				err = errors.Join(err, os.Setenv(key, value))
			} else {
				err = errors.Join(err, os.Unsetenv(key))
			}
		}()
		if err := os.Setenv(key, home); err != nil {
			return 2, err
		}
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
	if u.port != 0 {
		address, stop, err := u.serve(ctx, s, tmp, "")
		if err != nil {
			return 2, err
		}
		defer stop()
		if _, err := fmt.Fprintln(u.stdout, "uicheck: serving http://"+address+"/"); err != nil {
			return 2, err
		}
		<-ctx.Done()
		return 0, nil
	}
	captures := filepath.Join(tmp, "captures")
	if u.out != "" {
		captures = u.out
	}
	if err := os.MkdirAll(captures, 0700); err != nil {
		return 2, err
	}
	u.openUsage()
	if u.usage != nil {
		defer u.usage.Close()
	}
	if u.calibrate {
		return u.calibrateRun(ctx, s, tmp, fixture, captures)
	}
	return u.judgeRun(ctx, s, tmp, fixture, captures, started)
}

// Every capture finishes before any request, so a capture failure costs none (§14.2).
func (u uicheck) judgeRun(ctx context.Context, s *store.Store, project string, fixture uicheckFixture, captures string, started time.Time) (int, error) {
	pngs, values, tokens := []string{}, []uicheckValue{}, 0
	lines := func() []string { return u.reportLines(values, len(pngs), tokens, time.Since(started)) }
	if !u.judge.Supports("uicheck") {
		return u.skip(lines(), "판정 방식이 화면 판정을 하지 않음")
	}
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
		// A failed request was still spent, so its reported usage belongs in the SKIPPED summary (§14.2).
		tokens += codex.ReportedInput(usage)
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

func (u *uicheck) ask(ctx context.Context, png string, screen uicheckScreen) ([]uicheckValue, []codex.RequestUsage, error) {
	applies := []uicheckQuestion{}
	for _, q := range u.questions {
		if uicheckApplies(q, screen.kind) {
			applies = append(applies, q)
		}
	}
	if len(applies) == 0 {
		return nil, nil, nil
	}
	data, err := os.ReadFile(png)
	if err != nil {
		return nil, nil, fmt.Errorf("read capture: %w", err)
	}
	asked := make([]codex.JudgeQuestion, len(applies))
	for i, q := range applies {
		asked[i] = codex.JudgeQuestion{ID: q.ID, Instructions: q.Instructions, True: q.True, False: q.False}
	}
	images := map[string]codex.JudgeImage{uicheckShot: {Format: "png", Data: data}}
	frozen, settings := u.judge.Snapshot()
	answers, usage, err := frozen.(judgeSnapshot).NoulsImages(ctx, map[string]string{"screen": uicheckShot, "name": screen.name()}, images, asked)
	u.recordUsage(ctx, settings, usage)
	values := make([]uicheckValue, len(applies))
	for i, q := range applies {
		values[i] = uicheckValue{screen: screen.name(), question: q.ID, value: answers[q.ID], enabled: q.Enabled, over: q.Enabled && answers[q.ID] > q.Threshold}
	}
	return values, usage, err
}

func (u *uicheck) openUsage() {
	path, err := consoleProjectDatabase(u.evidence)
	if err == nil {
		u.usage, err = store.Open(path)
	}
	u.warnUsage(err)
}

func (u *uicheck) warnUsage(err error) {
	if err != nil && !u.usageWarned {
		fmt.Fprintln(u.stdout, "uicheck: 사용량 기록 실패:", err)
		u.usageWarned = true
	}
}

func (u *uicheck) recordUsage(ctx context.Context, settings *config.Judge, items []codex.RequestUsage) {
	if u.usage == nil {
		return
	}
	var cost func(int64) float64
	if settings.IsJev() {
		cost = settings.Cost
	}
	provider, _, _ := strings.Cut(settings.ModelID(), ":")
	common := store.JudgeCall{At: time.Now(), Purpose: "uicheck", Provider: provider}
	for _, row := range engine.JudgeRows(common, items, cost) {
		u.warnUsage(u.usage.AddJudgeCall(context.WithoutCancel(ctx), row))
	}
}

// A defect the screen cannot show is neither judged nor calibrated there.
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

// FAIL without --out keeps captures on the main checkout; PASS keeps nothing (§14.2).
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

// SKIPPED still writes this run's summary, and folds a multi-line upstream body onto one reason line (§14.2).
func (u uicheck) skip(lines []string, reason string) (int, error) {
	return u.finish(lines, "SKIPPED "+strings.Join(strings.Fields(reason), " "), nil)
}

func (u uicheck) serve(ctx context.Context, s *store.Store, project, css string) (string, func(), error) {
	if err := console.CheckBuild(consoleFiles); err != nil {
		return "", nil, err
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(u.port)))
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

// The stylesheet is the only asset a defect injection changes (§14.2).
func uicheckStyle(base http.Handler, css string) http.Handler {
	if css == "" {
		return base
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/assets/") || !strings.HasSuffix(r.URL.Path, ".css") || !console.AssetKnown(consoleFiles, r.URL.Path) {
			base.ServeHTTP(w, r)
			return
		}
		data, err := console.DistFile(consoleFiles, strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(data)
		_, _ = fmt.Fprint(w, css)
	})
}

type uicheckSamples struct{ positives, negatives []float64 }

// An empty question is a clean screen; otherwise it names the defect the stylesheet adds.
type uicheckPlan struct {
	question, css string
	screen        uicheckScreen
	size          [2]int
	png           string
}

// Positives and negatives both come from the question row, so a variant is never a positive on a screen the question does not judge (§14.2).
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

// Every calibration capture finishes before any request, so a capture failure costs none (§14.2).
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

// Measures and prints; it does not judge, and exits 0.
func (u uicheck) calibrateRun(ctx context.Context, s *store.Store, project string, fixture uicheckFixture, captures string) (int, error) {
	plans := u.calibratePlans(fixture, captures)
	samples := map[string]*uicheckSamples{}
	for _, q := range u.questions {
		samples[q.ID] = &uicheckSamples{}
	}
	if !u.judge.Supports("uicheck") {
		return u.skip(u.calibrateLines(samples, 0), "판정 방식이 화면 판정을 하지 않음")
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

// A tie counts half.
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

// Full float64 digits, so writing the split back does not round a clean answer above the threshold (§14.2).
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

// The console keeps an EventSource open, so --virtual-time-budget never runs out; --timeout bounds the wait.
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

// A worktree shares the main checkout's evidence directory (§14.2).
func uicheckCheckout(ctx context.Context, project string, metadata gitMetadata) (string, error) {
	data, err := metadata(ctx, project, "rev-parse", "--git-common-dir")
	gitDir := strings.TrimSpace(string(data))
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

func uicheckHead(ctx context.Context, project string, metadata gitMetadata) string {
	data, err := metadata(ctx, project, "rev-parse", "HEAD")
	revision := strings.TrimSpace(string(data))
	if err != nil || len(revision) != 40 {
		return "unknown"
	}
	return revision[:12]
}

func uicheckGit(ctx context.Context, project string, args ...string) ([]byte, error) {
	result, err := gate.RunCommand(ctx, project, append([]string{"git"}, args...), gate.Options{})
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(result.Stderr)))
	}
	return result.Stdout, nil
}
