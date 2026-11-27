package gate

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
)

//go:embed runners/vitest_runner.mjs runners/node_test_runner.mjs runners/pytest_runner.py
var embeddedRunners embed.FS

// TestCase identifies one selectable test declaration in a runner's suite.
type TestCase struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Name string `json:"name"`
}

// TestFailure records one failing test case reported by a structured runner.
type TestFailure struct {
	ID      string `json:"id"`
	File    string `json:"file,omitempty"`
	Package string `json:"package,omitempty"`
	Test    string `json:"test"`
	Excerpt string `json:"excerpt"`
}

// TestReport is the single structured execution outcome reported by every test runner adapter.
type TestReport struct {
	Runner       string        `json:"runner"`
	Selected     []string      `json:"selected,omitempty"`
	Passed       []string      `json:"passed,omitempty"`
	Failed       []TestFailure `json:"failed,omitempty"`
	Completed    bool          `json:"completed"`
	PreTestError bool          `json:"pre_test_error"`
}

// TestOption configures one structured test runner entry executed during gate.Run's test stage.
type TestOption struct {
	Runner  string
	Dir     string
	Args    []string
	Include []string
	Exclude []string
	Cases   []TestCase
	All     bool
	Skip    string
}

type runnerInputPayload struct {
	Runner         string     `json:"runner"`
	RepoRoot       string     `json:"repo_root"`
	Dir            string     `json:"dir"`
	All            bool       `json:"all"`
	FilterFiles    bool       `json:"filter_files,omitempty"`
	IncludeRegexes []string   `json:"include_regexes,omitempty"`
	ExcludeRegexes []string   `json:"exclude_regexes,omitempty"`
	Cases          []TestCase `json:"cases,omitempty"`
	Args           []string   `json:"args,omitempty"`
	CacheDir       string     `json:"cache_dir"`
}

type runnerEventLine struct {
	Event      string `json:"event"`
	ID         string `json:"id,omitempty"`
	File       string `json:"file,omitempty"`
	Test       string `json:"test,omitempty"`
	Excerpt    string `json:"excerpt,omitempty"`
	Message    string `json:"message,omitempty"`
	Incomplete bool   `json:"incomplete,omitempty"`
}

func withTotalSteps(opts Options, totalSteps int) Options {
	if opts.Observe == nil || len(opts.Tests) == 0 {
		return opts
	}
	base := opts.Observe
	opts.Observe = func(p Progress) {
		p.Steps = totalSteps
		base(p)
	}
	return opts
}

func runTestsPhase(ctx context.Context, dir string, opts Options, steps int, units *unitFileSet, report *Report) error {
	for _, testOpt := range opts.Tests {
		res, err := runTestOption(ctx, dir, testOpt, opts, len(report.Commands)+1, steps, units)
		res.Stage, res.DefinitionIndex = "test", -1
		report.Commands = append(report.Commands, res)
		if opts.Observe != nil {
			opts.Observe(Progress{Step: len(report.Commands), Steps: steps, Argv: res.Argv, Result: &report.Commands[len(report.Commands)-1]})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func testDefinitionArgv(opt TestOption) []string {
	if opt.Runner == "go" {
		return append([]string{"go", "test"}, opt.Args...)
	}
	argv := []string{opt.Runner}
	if opt.Dir != "" && opt.Dir != "." {
		argv = append(argv, opt.Dir)
	}
	return append(argv, opt.Args...)
}

func skippedTestResult(opts Options, step, steps int, defArgv []string, runner, reason string) CommandResult {
	if opts.Observe != nil {
		opts.Observe(Progress{Step: step, Steps: steps, Argv: defArgv})
	}
	return CommandResult{
		Argv: slices.Clone(defArgv), DefinitionArgv: slices.Clone(defArgv),
		DefinitionIndex: -1, Skipped: reason, Stage: "test",
		TestReport: &TestReport{Runner: runner, Completed: true},
	}
}

func failedTestOptionResult(defArgv []string, runner string, err error) CommandResult {
	return CommandResult{
		Argv: slices.Clone(defArgv), DefinitionArgv: slices.Clone(defArgv),
		DefinitionIndex: -1, ExitCode: -1, Stderr: []byte(err.Error() + "\n"),
		Stage: "test", TestReport: &TestReport{Runner: runner, PreTestError: true}, executionFailed: true,
	}
}

func resolveTestDir(repoDir, rel string) (string, string, error) {
	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve repository dir: %w", err)
	}
	clean := path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	if rel == "" || clean == "." {
		return absRepo, absRepo, nil
	}
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", "", fmt.Errorf("invalid test runner dir %q", rel)
	}
	return absRepo, filepath.Join(absRepo, filepath.FromSlash(clean)), nil
}

func selectedIDs(cases []TestCase) []string {
	var ids []string
	for _, tc := range cases {
		if tc.ID != "" {
			ids = append(ids, tc.ID)
		}
	}
	sort.Strings(ids)
	return slices.Compact(ids)
}

func runTestOption(ctx context.Context, dir string, opt TestOption, opts Options, step, steps int, units *unitFileSet) (CommandResult, error) {
	defArgv := testDefinitionArgv(opt)
	skip := opt.Skip
	if skip == "" && !opt.All && len(opt.Cases) == 0 {
		skip = "no affected tests"
	}
	if skip != "" {
		return skippedTestResult(opts, step, steps, defArgv, opt.Runner, skip), nil
	}
	absRepo, commandDir, err := resolveTestDir(dir, opt.Dir)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	switch opt.Runner {
	case "go":
		return runGoTestOption(ctx, absRepo, commandDir, opt, opts, step, steps, defArgv)
	case "vitest":
		return runScriptTestOption(ctx, absRepo, commandDir, opt, opts, step, steps, units, defArgv, "runners/vitest_runner.mjs")
	case "node-test":
		return runScriptTestOption(ctx, absRepo, commandDir, opt, opts, step, steps, units, defArgv, "runners/node_test_runner.mjs")
	case "pytest":
		return runPytestOption(ctx, absRepo, commandDir, opt, opts, step, steps, units, defArgv)
	default:
		uErr := fmt.Errorf("unsupported test runner %q", opt.Runner)
		return failedTestOptionResult(defArgv, opt.Runner, uErr), uErr
	}
}

func createRunnerTempDir(base string) (string, error) {
	if base != "" {
		if err := os.MkdirAll(base, 0700); err != nil {
			return "", fmt.Errorf("create runner temp root: %w", err)
		}
	}
	dir, err := os.MkdirTemp(base, "runner-*")
	if err != nil {
		return "", fmt.Errorf("create runner temp dir: %w", err)
	}
	return filepath.Abs(dir)
}

func writeRunnerFiles(runTmp, asset, scriptName string, payload runnerInputPayload) (scriptPath, inputPath, eventsPath string, err error) {
	body, err := embeddedRunners.ReadFile(asset)
	if err != nil {
		return "", "", "", fmt.Errorf("read embedded runner %q: %w", asset, err)
	}
	scriptPath = filepath.Join(runTmp, scriptName)
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0700); err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(scriptPath, body, 0600); err != nil {
		return "", "", "", err
	}
	if err := os.MkdirAll(payload.CacheDir, 0700); err != nil {
		return "", "", "", err
	}
	inputPath = filepath.Join(runTmp, "input.json")
	data, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(inputPath, data, 0600); err != nil {
		return "", "", "", err
	}
	return scriptPath, inputPath, filepath.Join(runTmp, "events.jsonl"), nil
}

func newRunnerPayload(absRepo, cacheDir string, opt TestOption) runnerInputPayload {
	filtered := opt.All && (len(opt.Include) > 0 || len(opt.Exclude) > 0)
	var incRes, excRes []string
	if filtered {
		incRes, excRes = compileGatePathRegexes(opt.Include), compileGatePathRegexes(opt.Exclude)
	}
	return runnerInputPayload{
		Runner: opt.Runner, RepoRoot: absRepo, Dir: opt.Dir, All: opt.All,
		FilterFiles: filtered, IncludeRegexes: incRes, ExcludeRegexes: excRes,
		Cases: opt.Cases, Args: opt.Args, CacheDir: cacheDir,
	}
}

func runScriptTestOption(ctx context.Context, absRepo, commandDir string, opt TestOption, opts Options, step, steps int, units *unitFileSet, defArgv []string, asset string) (res CommandResult, runErr error) {
	runTmp, err := createRunnerTempDir(opts.TempDir)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	defer func() { runErr = errors.Join(runErr, os.RemoveAll(runTmp)) }()
	payload := newRunnerPayload(absRepo, filepath.Join(runTmp, opt.Runner+"-cache"), opt)
	scriptPath, inputPath, eventsPath, err := writeRunnerFiles(runTmp, asset, filepath.Base(asset), payload)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	extraEnv := []string{"THEORA_TEST_INPUT=" + inputPath, "THEORA_TEST_EVENTS=" + eventsPath}
	return execStructuredRunner(ctx, commandDir, []string{"node", scriptPath}, defArgv, opt, opts, step, steps, units, extraEnv, eventsPath)
}

func runPytestOption(ctx context.Context, absRepo, commandDir string, opt TestOption, opts Options, step, steps int, units *unitFileSet, defArgv []string) (res CommandResult, runErr error) {
	pyCmd, err := findPytestCommand(absRepo, commandDir, opts.Env)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	targets, err := pytestTargets(absRepo, commandDir, opt)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	runTmp, err := createRunnerTempDir(opts.TempDir)
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	defer func() { runErr = errors.Join(runErr, os.RemoveAll(runTmp)) }()
	cacheDir := filepath.Join(runTmp, "pytest-cache")
	pluginPath, inputPath, eventsPath, err := writeRunnerFiles(runTmp, "runners/pytest_runner.py", filepath.Join("plugin", "theora_pytest_runner.py"), newRunnerPayload(absRepo, cacheDir, opt))
	if err != nil {
		return failedTestOptionResult(defArgv, opt.Runner, err), err
	}
	argv := append(append(append(slices.Clone(pyCmd), "-o", "cache_dir="+cacheDir, "-p", "theora_pytest_runner"), opt.Args...), targets...)
	extraEnv := []string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONPATH=" + filepath.Dir(pluginPath), "THEORA_TEST_INPUT=" + inputPath, "THEORA_TEST_EVENTS=" + eventsPath}
	return execStructuredRunner(ctx, commandDir, argv, defArgv, opt, opts, step, steps, units, extraEnv, eventsPath)
}

func execStructuredRunner(ctx context.Context, commandDir string, argv, defArgv []string, opt TestOption, opts Options, step, steps int, units *unitFileSet, extraEnv []string, eventsPath string) (CommandResult, error) {
	if opts.Observe != nil {
		opts.Observe(Progress{Step: step, Steps: steps, Argv: argv})
	}
	unitFile := ""
	if units != nil {
		unitFile = units.path(step)
	}
	res, err := runCommandExec(ctx, commandDir, argv, opts, nil, CommandOptions{}, unitFile, extraEnv, nil)
	res.DefinitionArgv, res.DefinitionIndex, res.Stage = slices.Clone(defArgv), -1, "test"
	rep, sawPreError, sawDone, sawIncomplete := parseTestEventsFile(eventsPath, opt)
	err = finalizeTestReport(ctx, opt, &rep, &res, err, sawPreError, sawDone, !sawIncomplete)
	res.TestReport = &rep
	return res, err
}

func parseTestEventsFile(eventsPath string, opt TestOption) (TestReport, bool, bool, bool) {
	rep := TestReport{Runner: opt.Runner}
	if !opt.All {
		rep.Selected = selectedIDs(opt.Cases)
	}
	f, err := os.Open(eventsPath)
	if err != nil {
		return rep, false, false, false
	}
	defer f.Close()
	passedSet, failedIdx := make(map[string]bool), make(map[string]int)
	var sawPreError, sawDone, sawIncomplete bool
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		var ev runnerEventLine
		if line == "" || json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		applyRunnerEvent(&rep, ev, passedSet, failedIdx, &sawPreError, &sawDone, &sawIncomplete)
	}
	for id := range passedSet {
		rep.Passed = append(rep.Passed, id)
	}
	return rep, sawPreError, sawDone, sawIncomplete
}

func applyRunnerEvent(rep *TestReport, ev runnerEventLine, passedSet map[string]bool, failedIdx map[string]int, sawPreError, sawDone, sawIncomplete *bool) {
	switch ev.Event {
	case "pass":
		if ev.ID != "" {
			passedSet[ev.ID] = true
		}
	case "fail":
		key := ev.ID + "\x00" + ev.Test
		if idx, exists := failedIdx[key]; exists {
			if ev.Excerpt != "" {
				rep.Failed[idx].Excerpt = strings.TrimPrefix(rep.Failed[idx].Excerpt+"\n"+ev.Excerpt, "\n")
			}
			return
		}
		failedIdx[key] = len(rep.Failed)
		rep.Failed = append(rep.Failed, TestFailure{ID: ev.ID, File: ev.File, Test: ev.Test, Excerpt: ev.Excerpt})
	case "pre_error":
		*sawPreError = true
	case "done":
		*sawDone, *sawIncomplete = true, *sawIncomplete || ev.Incomplete
	}
}

func normalizeTestReport(rep *TestReport) {
	failedIDs := make(map[string]bool, len(rep.Failed))
	for _, f := range rep.Failed {
		if f.ID != "" {
			failedIDs[f.ID] = true
		}
	}
	if len(rep.Passed) > 0 {
		kept := rep.Passed[:0]
		for _, id := range rep.Passed {
			if id != "" && !failedIDs[id] {
				kept = append(kept, id)
			}
		}
		sort.Strings(kept)
		rep.Passed = slices.Compact(kept)
	}
	if len(rep.Selected) > 0 {
		sort.Strings(rep.Selected)
		rep.Selected = slices.Compact(rep.Selected)
	}
}

func finalizeTestReport(ctx context.Context, opt TestOption, rep *TestReport, res *CommandResult, runErr error, sawPreError, sawDone, runnerAccounted bool) error {
	normalizeTestReport(rep)
	interrupted := res.stopped || (ctx != nil && ctx.Err() != nil)
	allAccounted := runnerAccounted && (opt.All || allSelectedCovered(rep.Selected, rep.Passed, rep.Failed))
	runErr = detectIncompleteZeroExit(opt.Runner, res, runErr, interrupted, sawPreError, sawDone, allAccounted, len(rep.Failed) > 0)
	execFailed := runErr != nil || res.executionFailed || res.ExitCode != 0
	classifyTestOutcome(rep, interrupted, execFailed, sawPreError, sawDone && allAccounted)
	return runErr
}

func detectIncompleteZeroExit(runner string, res *CommandResult, runErr error, interrupted, sawPreError, sawDone, allAccounted, hasFailures bool) error {
	if interrupted || runErr != nil {
		return runErr
	}
	if !sawDone || !allAccounted {
		res.executionFailed = true
		return fmt.Errorf("test runner %s exited 0 without completing all tests (done=%v accounted=%v)", runner, sawDone, allAccounted)
	}
	if sawPreError || hasFailures {
		res.executionFailed = true
		return fmt.Errorf("test runner %s reported failures", runner)
	}
	return nil
}

func classifyTestOutcome(rep *TestReport, interrupted, execFailed, sawPreError, complete bool) {
	switch {
	case interrupted:
		rep.Completed, rep.PreTestError = false, sawPreError
	case execFailed && (sawPreError || len(rep.Failed) == 0):
		rep.Completed, rep.PreTestError = false, true
	case len(rep.Failed) > 0:
		rep.Completed, rep.PreTestError = complete, false
	default:
		rep.Completed, rep.PreTestError = true, false
	}
}

func allSelectedCovered(selected, passed []string, failed []TestFailure) bool {
	covered := make(map[string]bool, len(passed)+len(failed))
	for _, id := range passed {
		covered[id] = true
	}
	for _, f := range failed {
		covered[f.ID] = true
	}
	for _, id := range selected {
		if !covered[id] {
			return false
		}
	}
	return true
}

func findPytestCommand(absRepo, commandDir string, envOverrides map[string]string) ([]string, error) {
	roots := []string{commandDir}
	if !strings.EqualFold(absRepo, commandDir) {
		roots = append(roots, absRepo)
	}
	for _, root := range roots {
		if cmd := findVenvPytest(root); len(cmd) > 0 {
			return cmd, nil
		}
	}
	if p := lookPathWithEnv("pytest", envOverrides); p != "" {
		return []string{p}, nil
	}
	pyNames := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		pyNames = []string{"python", "python3"}
	}
	for _, py := range pyNames {
		if p := lookPathWithEnv(py, envOverrides); p != "" {
			return []string{p, "-m", "pytest"}, nil
		}
	}
	return nil, fmt.Errorf("pytest runner not found in .venv or PATH")
}

func findVenvPytest(root string) []string {
	venv := filepath.Join(root, ".venv")
	pythons := []string{filepath.Join(venv, "bin", "python3"), filepath.Join(venv, "bin", "python")}
	scripts := []string{filepath.Join(venv, "bin", "pytest")}
	if runtime.GOOS == "windows" {
		pythons = []string{filepath.Join(venv, "Scripts", "python.exe")}
		scripts = []string{filepath.Join(venv, "Scripts", "pytest.exe"), filepath.Join(venv, "Scripts", "pytest.cmd")}
	}
	for _, candidate := range pythons {
		if isExecutableFile(candidate) {
			return []string{candidate, "-m", "pytest"}
		}
	}
	for _, candidate := range scripts {
		if isExecutableFile(candidate) {
			return []string{candidate}
		}
	}
	return nil
}

func isExecutableFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0)
}

func lookPathWithEnv(name string, overrides map[string]string) string {
	pathVal, hasOverride := overrides["PATH"]
	if !hasOverride {
		p, _ := exec.LookPath(name)
		return p
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		for ext := range strings.SplitSeq(os.Getenv("PATHEXT"), string(os.PathListSeparator)) {
			if ext != "" {
				exts = append(exts, strings.ToLower(ext))
			}
		}
	}
	for _, dir := range filepath.SplitList(pathVal) {
		for _, ext := range exts {
			if candidate := filepath.Join(dir, name+ext); dir != "" && isExecutableFile(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func pytestTargets(absRepo, commandDir string, opt TestOption) ([]string, error) {
	if opt.All {
		return nil, nil
	}
	seen := make(map[string]bool)
	var files []string
	for _, tc := range opt.Cases {
		rel, err := filepath.Rel(commandDir, filepath.Join(absRepo, filepath.FromSlash(tc.File)))
		if err != nil {
			return nil, fmt.Errorf("resolve pytest file %q: %w", tc.File, err)
		}
		slash := filepath.ToSlash(rel)
		if !seen[slash] {
			seen[slash] = true
			files = append(files, slash)
		}
	}
	sort.Strings(files)
	return files, nil
}

func appendCapped(dst, src []byte, truncated bool, limit int) ([]byte, bool) {
	if limit <= 0 {
		limit = maxOutput
	}
	if avail := limit - len(dst); avail <= 0 {
		return dst, truncated || len(src) > 0
	}
	count := min(len(src), limit-len(dst))
	return append(dst, src[:count]...), truncated || count < len(src)
}

func matchesGateFilters(rel string, include, exclude []string) bool {
	return (len(include) == 0 || MatchPaths(include, rel)) && (len(exclude) == 0 || !MatchPaths(exclude, rel))
}

func compileGatePathRegexes(patterns []string) []string {
	out := make([]string, len(patterns))
	for i, p := range patterns {
		out[i] = compileGatePathRegex(p)
	}
	return out
}

func compileGatePathRegex(pattern string) string {
	clean := strings.TrimPrefix(strings.ReplaceAll(pattern, `\`, "/"), "./")
	if strings.HasSuffix(clean, "/") {
		return "^" + regexp.QuoteMeta(clean)
	}
	pats, consumedSlash := strings.Split(clean, "/"), false
	var b strings.Builder
	b.WriteByte('^')
	for i, seg := range pats {
		if seg == "**" {
			consumedSlash = writeDoubleStarRegex(&b, i, len(pats), consumedSlash)
			continue
		}
		if i > 0 && !consumedSlash {
			b.WriteByte('/')
		}
		writePathMatchSeg(&b, seg)
		consumedSlash = false
	}
	b.WriteByte('$')
	return b.String()
}

func writeDoubleStarRegex(b *strings.Builder, i, n int, consumedSlash bool) bool {
	switch {
	case n == 1:
		b.WriteString(".*")
		return false
	case i == 0:
		b.WriteString("(?:.*/)?")
		return true
	case i == n-1:
		if !consumedSlash {
			b.WriteByte('/')
		}
		b.WriteString(".+")
		return false
	case consumedSlash:
		b.WriteString("(?:.*/)?")
		return true
	default:
		b.WriteString("(?:/.*)?/")
		return true
	}
}

func writePathMatchSeg(b *strings.Builder, seg string) {
	for i := 0; i < len(seg); i++ {
		switch seg[i] {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '\\':
			if i+1 < len(seg) {
				i++
				b.WriteString(regexp.QuoteMeta(seg[i : i+1]))
			}
		case '[':
			if end := writeCharClassRegex(b, seg, i); end > i {
				i = end
			} else {
				b.WriteString(`\[`)
			}
		default:
			b.WriteString(regexp.QuoteMeta(seg[i : i+1]))
		}
	}
}

func writeCharClassRegex(b *strings.Builder, seg string, start int) int {
	i := start + 1
	neg := i < len(seg) && seg[i] == '^'
	if neg {
		i++
	}
	var cls strings.Builder
	for j := i; j < len(seg); j++ {
		if seg[j] == '\\' && j+1 < len(seg) {
			j++
			cls.WriteString(`\` + seg[j:j+1])
			continue
		}
		if seg[j] == ']' && j > i {
			if neg {
				b.WriteString("[^/" + cls.String() + "]")
			} else {
				b.WriteString("(?!/)" + "[" + cls.String() + "]")
			}
			return j
		}
		cls.WriteByte(seg[j])
	}
	return start
}
