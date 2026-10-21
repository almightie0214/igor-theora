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
type uicheckQuestion struct {
	ID, Instructions, True, False string
	Screens                       []string
	Enabled                       bool
	Threshold                     float64
}

// uicheckQuestions is the production question table. A question decides the
// verdict only once calibration separates its defect, so each row records the
// measured result of `--calibrate` (§14.2).
func uicheckQuestions() []uicheckQuestion {
	return []uicheckQuestion{
		{ID: "clipped", Instructions: "Is any text cut off in the middle of a word or hidden without an ellipsis?", True: "Some text stops mid-word or is hidden with no ellipsis.", False: "Every text either fits or ends with an ellipsis.", Enabled: false, Threshold: 0.5},
		{ID: "overlap", Instructions: "Does any element overlap or sit on top of another element?", True: "Elements overlap each other.", False: "No element covers another element.", Enabled: false, Threshold: 0.5},
		{ID: "rows_uneven", Instructions: "Do the rows of a list have uneven height or vertically misaligned content?", True: "Row heights or the alignment inside rows differ from row to row.", False: "Every row has the same height and content alignment.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5},
		{ID: "status_no_label", Instructions: "Is any state shown only as a colored dot, without a text label?", True: "A colored dot carries a state with no text label.", False: "Every state has a text label next to any dot.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5},
		{ID: "side_stripe", Instructions: "Does a row, toast or notice have a colored stripe along its left or top edge?", True: "A colored stripe runs along one edge of a row, toast or notice.", False: "No row, toast or notice carries an edge stripe.", Screens: []string{"tasks", "task"}, Enabled: false, Threshold: 0.5},
		{ID: "emoji_icon", Instructions: "Is an emoji or symbol character used where an interface icon belongs?", True: "An emoji or symbol character stands in for an icon.", False: "All icons are drawn as plain interface icons.", Enabled: false, Threshold: 0.5},
		{ID: "header_two_lines", Instructions: "Does the top header wrap onto two lines?", True: "The header wraps onto a second line.", False: "The header stays on one line.", Enabled: false, Threshold: 0.5},
		{ID: "selected_row_unclear", Instructions: "Does the selected row look the same as the other rows?", True: "The selected row cannot be told apart from the others.", False: "The selected row is clearly distinct.", Screens: []string{"task"}, Enabled: false, Threshold: 0.5},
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
	checkout, err := uicheckCheckout(ctx, a.project)
	if err != nil {
		return u.skip(err.Error())
	}
	u.evidence, u.head = checkout, uicheckHead(ctx, a.project)
	cfg, err := config.Load(filepath.Join(checkout, ".theora", "config", "theora.json"))
	if err != nil {
		return u.skip(err.Error())
	}
	u.judge = liveJudge{project: checkout, settings: judgeSettings(cfg.Judge)}
	if u.browser == "" {
		u.browser = uicheckBrowser()
	}
	if u.browser == "" {
		return u.skip("no headless browser")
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
	if !u.judge.Ready() {
		return u.skip("judge off")
	}
	screens := uicheckScreens(fixture)
	address, stop, err := u.serve(ctx, s, project, "")
	if err != nil {
		return 2, err
	}
	pngs := make([]string, len(screens))
	size := uicheckWidths()[0]
	for i, screen := range screens {
		pngs[i] = filepath.Join(captures, fmt.Sprintf("%d%s.png", i+1, strings.ReplaceAll(screen.name(), "/", "-")))
		if err = u.capture(ctx, u.browser, "http://"+address+screen.path, pngs[i], size[0], size[1]); err != nil {
			break
		}
	}
	stop()
	if err != nil {
		return u.skip("capture failed: " + err.Error())
	}
	values, tokens := []uicheckValue{}, 0
	for i, screen := range screens {
		asked, usage, err := u.ask(ctx, pngs[i], screen)
		if err != nil {
			return u.skip(err.Error())
		}
		tokens += usage.InputTokens
		values = append(values, asked...)
	}
	failed := false
	for _, value := range values {
		failed = failed || value.over
	}
	return u.writeReport(pngs, values, tokens, failed, time.Since(started))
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

// writeReport prints the table, keeps it under --out and, for a FAIL without
// --out, copies the captures to the main checkout; PASS keeps nothing (§14.2).
func (u uicheck) writeReport(pngs []string, values []uicheckValue, tokens int, failed bool, elapsed time.Duration) (int, error) {
	verdict := "PASS"
	if failed {
		verdict = "FAIL"
	}
	lines := u.reportLines(values, len(pngs), tokens, elapsed)
	table := strings.Join(append(lines, "uicheck: "+verdict), "\n") + "\n"
	for _, line := range lines {
		if _, err := fmt.Fprintln(u.stdout, line); err != nil {
			return 1, err
		}
	}
	if u.out != "" {
		if err := os.WriteFile(filepath.Join(u.out, "uicheck.txt"), []byte(table), 0600); err != nil {
			return 1, err
		}
	}
	if failed && u.out == "" {
		dir, err := u.keep(pngs, table)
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
	if failed {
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

func (u uicheck) skip(reason string) (int, error) {
	_, err := fmt.Fprintln(u.stdout, "uicheck: SKIPPED "+reason)
	return resultCode(err), err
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

// uicheckVariant is the CSS one calibration capture injects for a question.
type uicheckVariant struct{ question, css string }

func uicheckVariants() []uicheckVariant {
	return []uicheckVariant{
		{"clipped", ".task-table td,.task-table td button{text-overflow:clip!important}.task-table td{max-width:64px!important}"},
		{"overlap", "#page-detail,#detail{margin-left:-40px!important}"},
		{"rows_uneven", ".task-table tr,.task-table td{height:20px!important;min-height:0!important;padding-top:0!important;padding-bottom:0!important}"},
		{"status_no_label", ".status-tag{font-size:0!important}.status-tag::after{content:''!important}"},
		{"side_stripe", "tr[data-task]{border-left:3px solid var(--blocked)!important}"},
		{"emoji_icon", ".icon::before{content:'🙂'!important}"},
		{"header_two_lines", "#filters{flex-wrap:wrap!important;max-width:360px!important}"},
		{"selected_row_unclear", "tr.selected,tr[data-task].selected{background:transparent!important;outline:0!important}"},
	}
}

// uicheckSamples holds one question's calibration answers: its own defect
// captures and the clean captures of the screens it applies to (rule 3).
type uicheckSamples struct{ positives, negatives []float64 }

// calibrateRun measures every question and prints its sample counts, AUROC and
// split threshold. It judges nothing and exits 0.
func (u uicheck) calibrateRun(ctx context.Context, s *store.Store, project string, fixture uicheckFixture, captures string) (int, error) {
	if !u.judge.Ready() {
		return u.skip("judge off")
	}
	samples := map[string]*uicheckSamples{}
	for _, q := range u.questions {
		samples[q.ID] = &uicheckSamples{}
	}
	taken := 0
	for _, size := range uicheckWidths() {
		if err := u.calibrateWidth(ctx, s, project, uicheckScreens(fixture), size, captures, samples, &taken); err != nil {
			return u.skip(err.Error())
		}
	}
	lines := []string{fmt.Sprintf("uicheck: calibrate %d widths, %d captures", len(uicheckWidths()), taken)}
	lines = append(lines, fmt.Sprintf("%-20s %-9s %-9s %-6s %s", "question", "positive", "negative", "auroc", "threshold"))
	for _, q := range u.questions {
		sample := samples[q.ID]
		lines = append(lines, fmt.Sprintf("%-20s %-9d %-9d %-6.2f %s", q.ID, len(sample.positives), len(sample.negatives), uicheckAuroc(sample), uicheckSplit(sample)))
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(u.stdout, line); err != nil {
			return 1, err
		}
	}
	if u.out != "" {
		return resultCode(os.WriteFile(filepath.Join(u.out, "uicheck.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0600)), nil
	}
	return 0, nil
}

// calibrateWidth records one width's clean captures as negatives and, for each
// question on each screen whose defect it can create, that variant's capture as
// a positive (rule 3).
func (u uicheck) calibrateWidth(ctx context.Context, s *store.Store, project string, screens []uicheckScreen, size [2]int, captures string, samples map[string]*uicheckSamples, taken *int) error {
	variants := map[string]string{}
	for _, variant := range uicheckVariants() {
		variants[variant.question] = variant.css
	}
	for _, screen := range screens {
		values, err := u.calibrateCapture(ctx, s, project, "", screen, size, filepath.Join(captures, fmt.Sprintf("clean-%d", *taken+1)))
		if err != nil {
			return err
		}
		*taken++
		for _, value := range values {
			samples[value.question].negatives = append(samples[value.question].negatives, value.value)
		}
	}
	for _, q := range u.questions {
		css, injected := variants[q.ID]
		if !injected {
			continue
		}
		for _, screen := range screens {
			if !uicheckApplies(q, screen.kind) {
				continue
			}
			values, err := u.calibrateCapture(ctx, s, project, css, screen, size, filepath.Join(captures, fmt.Sprintf("%s-%d", q.ID, *taken+1)))
			if err != nil {
				return err
			}
			*taken++
			for _, value := range values {
				if value.question == q.ID {
					samples[q.ID].positives = append(samples[q.ID].positives, value.value)
				}
			}
		}
	}
	return nil
}

func (u uicheck) calibrateCapture(ctx context.Context, s *store.Store, project, css string, screen uicheckScreen, size [2]int, png string) ([]uicheckValue, error) {
	address, stop, err := u.serve(ctx, s, project, css)
	if err != nil {
		return nil, err
	}
	defer stop()
	png += ".png"
	if err := u.capture(ctx, u.browser, "http://"+address+screen.path, png, size[0], size[1]); err != nil {
		return nil, fmt.Errorf("capture failed: %w", err)
	}
	values, _, err := u.ask(ctx, png, screen)
	return values, err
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
// clean one, or "-" when the two ranges touch.
func uicheckSplit(sample *uicheckSamples) string {
	if len(sample.positives) == 0 || len(sample.negatives) == 0 {
		return "-"
	}
	low, high := slices.Min(sample.positives), slices.Max(sample.negatives)
	if low <= high {
		return "-"
	}
	return fmt.Sprintf("%.2f", (low+high)/2)
}

// uicheckCapture runs one headless browser against a captured URL (rule 1).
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
		"--virtual-time-budget=3000", "--screenshot="+png, url)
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
