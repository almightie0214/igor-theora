package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGateOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"capture", checkOutputCapture}, {"failure summary", checkSummaryFailures}, {"build summary", checkSummaryBuild}, {"summary caps", checkSummaryCaps}, {"summary order", checkSummaryOrder},
		{"Go failure items", checkGoFailureItems}, {"Go failure grammar", checkGoFailureGrammar}, {"Go package failure items", checkGoPackageFailureItems}, {"Go JSON fingerprint", checkGoJSONFailures},
		{"JUnit failure items", checkJUnitFailureItems}, {"JUnit run lifecycle", checkJUnitRunLifecycle},
		{"truncated failure items", checkTruncatedFailureItems}, {"base failure items", checkBaseFailureItems},
		{"command failure identity", checkCommandFailureIdentity}, {"failure text normalization", checkFailureTextNormalization},
		{"execution failure with exit zero", checkExitZeroFailureItem},
	} {
		t.Run(tc.name, tc.run)
	}
	var observed []Progress
	p := newCommandProgress(Options{Observe: func(p Progress) { observed = append(observed, p) }}, []string{"go", "test", "{affected}"}, 1, 1, []string{"m/a", "m/b", "m/c"}, false)
	out := cappedOutput{limit: 1, progress: p}
	// Fragmented and duplicate lines count each package once even after the raw output cap.
	for _, text := range []string{"o", "k\tm/a\t0.1s\nFAIL\tm/b\t0.2s\nok\tm/a\t0.1s\n", "? m/c [no test files]\n"} {
		if _, err := out.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	p.deliver()
	p.emit(&CommandResult{ExitCode: 1})
	last := observed[len(observed)-1]
	if last.Done != 3 || last.Failed != 1 || last.Next != "" || last.Result == nil || !out.truncated {
		t.Fatalf("progress=%+v", observed)
	}
	if len(observed) != 5 || observed[0].Next != "m/a" || observed[1].Next != "m/b" {
		t.Fatalf("progress sequence=%+v", observed)
	}
}

func checkExitZeroFailureItem(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := processContext(t)
	defer cancel()
	// The launcher exits normally, but its descendant holds the output pipes
	// open while waiting for the peer to close the connection.
	commands := [][]string{childArgs("args"), childArgs("open-tree", listener.Addr().String())}
	report, err := Run(ctx, t.TempDir(), commands, Options{})
	if ctx.Err() != nil || err == nil || report.Passed || len(report.Commands) != len(commands) {
		t.Fatalf("want command execution failure: report=%+v err=%v ctx=%v", report, err, ctx.Err())
	}
	for _, command := range report.Commands {
		if command.ExitCode != 0 || command.StdoutTruncated || command.StderrTruncated {
			t.Fatalf("want an exit-zero command with untruncated output, got %+v", command)
		}
	}
	items := FailureItems(report)
	if len(items) != 1 || items[0].Kind != FailureCommand || items[0].Key == "" || items[0].ExitCode != 0 || !reflect.DeepEqual(items[0].Argv, commands[1]) {
		t.Fatalf("want one fingerprint for the failed exit-zero command, got %+v", items)
	}
}

func checkExpectedReport(t *testing.T, report Report, observed []CommandResult, passed bool) {
	count := 1
	if passed {
		count = 2
	}
	if report.Passed != passed || len(report.Commands) != count || len(observed) != count {
		t.Fatalf("report=%+v observed=%+v", report, observed)
	}
	first := report.Commands[0]
	if first.Label != "[base]" || !first.ExpectFailure || observed[0].Label != "[base]" || !observed[0].ExpectFailure {
		t.Fatalf("lost metadata: %+v %+v", first, observed)
	}
	if passed && (report.Commands[1].Label != "" || report.Commands[1].ExpectFailure || first.ExitCode == 0) {
		t.Fatalf("metadata shifted or exit changed: %+v", report)
	}
}

func checkAffectedResult(t *testing.T, report Report, trace, selected string, all bool) {
	last := report.Commands[len(report.Commands)-1]
	if last.Label != "[candidate]" || (!all && report.Commands[0].Label != "") {
		t.Fatalf("metadata shifted by selector: %+v", report)
	}
	if all {
		if string(last.Stdout) != "before\n./...\nafter" {
			t.Fatal(string(last.Stdout))
		}
		return
	}
	data, err := os.ReadFile(trace)
	if err != nil || string(data) != "old.go\nnew.go\n" {
		t.Fatalf("stdin=%q err=%v", data, err)
	}
	if selected == "" {
		if last.Skipped != "no affected packages" {
			t.Fatal(last)
		}
		return
	}
	if !reflect.DeepEqual(report.Affected, []string{"./one", "./two"}) || string(last.Stdout) != "before\n./one\n./two\nafter" {
		t.Fatal(report)
	}
}

func contractDeadline(t *testing.T) (time.Time, bool) {
	t.Helper()
	deadline, ok := t.Deadline()
	if ok {
		deadline = deadline.Add(-time.Until(deadline) / 10)
	}
	return deadline, ok
}

func processContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	if deadline, ok := contractDeadline(t); ok {
		return context.WithDeadline(context.Background(), deadline)
	}
	return context.WithCancel(context.Background())
}

func awaitSignal[T any](t *testing.T, ctx context.Context, ch <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatalf("waiting for %s: %v", what, ctx.Err())
		var zero T
		return zero
	}
}

type testClock struct {
	mu    sync.Mutex
	now   time.Time
	calls chan time.Duration
	wakes chan context.CancelFunc
	reads chan struct{}
	ended chan struct{}
}

func newTestClock() *testClock {
	return &testClock{now: time.Unix(1, 0), calls: make(chan time.Duration, 8), wakes: make(chan context.CancelFunc, 8), reads: make(chan struct{}, 8), ended: make(chan struct{}, 8)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case c.reads <- struct{}{}:
	default:
	}
	return c.now
}

func (c *testClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	c.wakes <- cancel
	c.calls <- d
	return ctx, func() { cancel(); c.ended <- struct{}{} }
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func checkEmptyIdleWrite(t *testing.T) {
	testCtx, stop := processContext(t)
	defer stop()
	ctx, cancel := context.WithCancelCause(testCtx)
	defer cancel(nil)
	clock := newTestClock()
	watch := startIdle(ctx, 10*time.Second, clock, cancel)
	defer watch.close()
	awaitSignal(t, testCtx, clock.calls, "idle timer setup")
	fire := awaitSignal(t, testCtx, clock.wakes, "idle timer wake")
	clock.advance(9 * time.Second)
	out := cappedOutput{limit: 1, idle: watch}
	if n, err := out.Write(nil); n != 0 || err != nil {
		t.Fatalf("empty write = %d, %v", n, err)
	}
	clock.advance(time.Second)
	fire()
	awaitSignal(t, testCtx, ctx.Done(), "idle cancellation")
	if testCtx.Err() != nil {
		t.Fatalf("test deadline reached waiting for idle cancellation: %v", testCtx.Err())
	}
	if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) || !strings.Contains(cause.Error(), "no output for 10s") {
		t.Fatalf("cause=%v", cause)
	}
}

func checkIdleActivity(t *testing.T, ctx context.Context, conn net.Conn, clock *testClock, fire context.CancelFunc, mode string) {
	t.Helper()
	stream, count := mode, 1
	if mode == "capped" {
		stream, count = "stdout", 2
		clock.advance(time.Second)
	} else {
		clock.advance(9 * time.Second)
	}
	for i := 0; i < count; i++ {
		if i == 1 {
			clock.advance(8 * time.Second)
		}
		if _, err := fmt.Fprintln(conn, stream); err != nil {
			t.Fatal(err)
		}
		select {
		case <-clock.reads:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	clock.advance(time.Second)
	fire()
	select {
	case d := <-clock.calls:
		if d != 9*time.Second {
			t.Fatalf("remaining=%v", d)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	awaitSignal(t, ctx, clock.wakes, "replacement idle timer wake")
	awaitSignal(t, ctx, clock.ended, "previous idle timer shutdown")
}

func checkIdleResult(t *testing.T, ctx context.Context, mode string, err error) {
	t.Helper()
	if mode == "silent" {
		if ctx.Err() != nil {
			t.Fatalf("test deadline reached waiting for idle command: %v", ctx.Err())
		}
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "no output for 10s") {
			t.Fatalf("idle error=%v", err)
		}
	} else if mode == "cancel" {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error=%v", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
}

func checkTaskValues(t *testing.T, data []byte, root, mode string) {
	var entries []string
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, entry := range entries {
		k, v, _ := strings.Cut(entry, "=")
		values[strings.ToUpper(k)] = v
	}
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if _, ok := values[key]; ok {
			t.Errorf("%s inherited", key)
		}
	}
	if mode == "normal" {
		if _, ok := values["GIT_CONFIG_COUNT"]; ok {
			t.Fatal("unexpected task environment")
		}
		return
	}
	for key, want := range map[string]string{"GIT_TERMINAL_PROMPT": "0", "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "credential.helper", "GIT_CONFIG_VALUE_0": ""} {
		if v, ok := values[key]; !ok || v != want {
			t.Errorf("%s=%q present=%v", key, v, ok)
		}
	}
	dir := values["GH_CONFIG_DIR"]
	if filepath.Dir(dir) != root {
		t.Errorf("gh directory %q outside %q", dir, root)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("gh directory not removed: %v", err)
	}
}

func TestGateEnvironment(t *testing.T) {
	t.Run("task command", checkTaskEnvironment)
	t.Run("GOFLAGS default", checkGoFlagsDefault)
	for _, tc := range []struct {
		name, names string
		allowed     bool
		overrides   map[string]string
	}{
		{"windows", "SystemDrive APPDATA ProgramData ALLUSERSPROFILE ProgramFiles(x86) HOMEDRIVE HOMEPATH ComSpec PATHEXT LOCALAPPDATA", true, nil},
		{"locale", "LANG LANGUAGE NLSPATH LC_CTYPE LC_MESSAGES LC_PAPER", true, nil},
		{"xdg", "XDG_CONFIG_HOME XDG_CACHE_HOME", true, nil},
		{"excluded", "SECRET THEORA_LIVE TERM SSH_AUTH_SOCK DOTNET_ROOT LC_PROJECT_TOKEN", false, map[string]string{"SECRET": "also-secret", "LC_PROJECT_TOKEN": "also-secret"}},
		{"overrides", "TMP TEMP TMPDIR GOFLAGS LOCALAPPDATA", true, map[string]string{
			"TMP": "run-temp", "TEMP": "run-temp", "TMPDIR": "run-temp",
			"GOFLAGS": "-mod=readonly", "LOCALAPPDATA": "cache-root",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := strings.Fields(tc.names)
			for _, name := range names {
				t.Setenv(name, "host-"+name)
			}
			values := environmentValues(t, tc.overrides)
			for _, name := range names {
				value, exists := values[strings.ToUpper(name)]
				if exists != tc.allowed {
					t.Errorf("%s present = %v; want %v", name, exists, tc.allowed)
				}
				want := "host-" + name
				if override, ok := tc.overrides[name]; ok {
					want = override
				}
				if tc.allowed && value != want {
					t.Errorf("%s = %q; want %q", name, value, want)
				}
			}
		})
	}
}

// The shared -trimpath default applies only when neither the caller nor the host set GOFLAGS.
func checkGoFlagsDefault(t *testing.T) {
	for _, tc := range []struct {
		name      string
		host      string
		absent    bool
		overrides map[string]string
		want      string
	}{
		{"absent", "", true, nil, "-trimpath"},
		{"host value", "-race", false, nil, "-race"},
		{"empty host value", "", false, nil, ""},
		{"caller value", "", true, map[string]string{"GOFLAGS": "-mod=readonly"}, "-mod=readonly"},
		{"empty caller value", "", true, map[string]string{"GOFLAGS": ""}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOFLAGS", tc.host)
			if tc.absent {
				if err := os.Unsetenv("GOFLAGS"); err != nil {
					t.Fatal(err)
				}
			}
			if got := environmentValues(t, tc.overrides)["GOFLAGS"]; got != tc.want {
				t.Fatalf("GOFLAGS = %q; want %q", got, tc.want)
			}
		})
	}
}

func environmentValues(t *testing.T, overrides map[string]string) map[string]string {
	t.Helper()
	values := make(map[string]string)
	for _, entry := range Environment(overrides) {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("invalid environment entry %q", entry)
		}
		key := strings.ToUpper(name)
		if _, exists := values[key]; exists {
			t.Fatalf("duplicate environment name %q", name)
		}
		values[key] = value
	}
	return values
}

func checkGateMatchPaths(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns []string
		file     string
		want     bool
	}{
		{"dir prefix match", []string{"web/"}, "web/src/a.ts", true},
		{"dir prefix boundary", []string{"web/"}, "web2/a.ts", false},
		{"doublestar match", []string{"web/**"}, "web/src/a.ts", true},
		{"doublestar bare name", []string{"web/**"}, "web", false},
		{"doublestar middle zero", []string{"web/**/*.css"}, "web/app.css", true},
		{"doublestar middle deep", []string{"web/**/*.css"}, "web/src/styles/app.css", true},
		{"doublestar leading", []string{"**/*.go"}, "main.go", true},
		{"negation excludes", []string{"web/**", "!web/**/*.md"}, "web/docs/README.md", false},
		{"negation keeps other", []string{"web/**", "!web/**/*.md"}, "web/src/app.ts", true},
		{"reinclusion after negation", []string{"web/**", "!web/docs/**", "web/docs/keep.ts"}, "web/docs/keep.ts", true},
		{"negation only excludes", []string{"!docs/**"}, "docs/a.md", false},
		{"negation only includes", []string{"!docs/**"}, "core/a.go", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchPaths(tc.patterns, tc.file); got != tc.want {
				t.Fatalf("MatchPaths(%v, %q) = %v; want %v", tc.patterns, tc.file, got, tc.want)
			}
		})
	}
}

func splitReadFileOutput(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	path, body, ok := strings.Cut(string(raw), "\n---\n")
	if !ok {
		t.Fatalf("missing read-file separator in %q", raw)
	}
	return path, body
}

func assertChangedFileBody(t *testing.T, cmd CommandResult, wantBody string) string {
	t.Helper()
	if cmd.Skipped != "" {
		t.Fatalf("unexpected skip on command: %+v", cmd)
	}
	path, body := splitReadFileOutput(t, cmd.Stdout)
	if body != wantBody {
		t.Fatalf("changed-file = %q; want %q", body, wantBody)
	}
	return path
}

func checkGateChangedFile(t *testing.T) {
	tempDir := t.TempDir()
	changes := []FileChange{
		{Status: "M", Path: "web/src/app.ts"},
		{Status: "D", Path: "web/src/old.ts"},
		{Status: "M", Path: "web/README.md"},
		{Status: "M", Path: "core/a.go"},
	}
	commands := [][]string{
		childArgs("read-file", "{changed-file}"),
		childArgs("read-file", "{changed-file}"),
		childArgs("read-file", "{changed-file}"),
		childArgs("read-file", "{changed-file}"),
		childArgs("args", "{changed-file}"),
	}
	opts := Options{
		TempDir: tempDir,
		Changes: changes,
		CommandOptions: []CommandOptions{
			{Paths: []string{"web/**", "!web/**/*.md"}},
			{Paths: []string{"web/**", "!web/**/*.md"}},
			{Paths: []string{"docs/**"}},
			{Paths: []string{"docs/**"}, Input: &CommandInput{Changes: changes, Units: []string{"other/unit.test.ts"}}},
			{Paths: []string{"docs/**"}, LiteralArgs: true},
		},
	}
	report, err := Run(context.Background(), t.TempDir(), commands, opts)
	if err != nil || !report.Passed || len(report.Commands) != 5 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	wantFiltered := "M\tweb/src/app.ts\nD\tweb/src/old.ts\n"
	path0 := assertChangedFileBody(t, report.Commands[0], wantFiltered)
	path1 := assertChangedFileBody(t, report.Commands[1], wantFiltered)
	if !filepath.IsAbs(path0) || filepath.Dir(path0) != tempDir || path0 != path1 {
		t.Fatalf("identical inputs must share one absolute temp file: %q vs %q", path0, path1)
	}
	if report.Commands[2].Skipped != "no matching changes" {
		t.Fatalf("unmatched paths not skipped: %+v", report.Commands[2])
	}
	path3 := assertChangedFileBody(t, report.Commands[3], "U\tother/unit.test.ts\n")
	if path3 == path0 {
		t.Fatalf("distinct inputs must not share temp file: %q", path3)
	}
	if string(report.Commands[4].Stdout) != "{changed-file}" || report.Commands[4].Skipped != "" {
		t.Fatalf("literal args expanded or skipped: %+v", report.Commands[4])
	}
	if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
		t.Fatalf("changed-file temp files left behind: %v %v", entries, err)
	}
	t.Run("all", checkGateChangedFileAll)
}

func checkGateChangedFileAll(t *testing.T) {
	report, err := Run(context.Background(), t.TempDir(), [][]string{childArgs("read-file", "{changed-file}")}, Options{
		All:            true,
		Changes:        []FileChange{{Status: "M", Path: "core/a.go"}, {Status: "M", Path: "web/src/app.ts"}},
		CommandOptions: []CommandOptions{{Paths: []string{"docs/**"}}},
	})
	if err != nil || !report.Passed || len(report.Commands) != 1 || report.Commands[0].Skipped != "" {
		t.Fatalf("all report=%+v err=%v", report, err)
	}
	_, allBody := splitReadFileOutput(t, report.Commands[0].Stdout)
	if want := "M\tcore/a.go\nM\tweb/src/app.ts\n"; allBody != want {
		t.Fatalf("all changed-file = %q; want %q", allBody, want)
	}
}

func checkPerCommandAffected(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "selector.log")
	commands := [][]string{
		childArgs("args", "{affected}"),
		childArgs("args", "{affected}"),
		childArgs("args", "{affected}"),
	}
	opts := Options{
		Affected: childArgs("mark", trace, "call", "0"),
		CommandOptions: []CommandOptions{
			{Input: &CommandInput{Changes: []FileChange{{Status: "M", Path: "a.go"}}, Packages: []string{"./u1"}}},
			{Input: &CommandInput{Changes: []FileChange{{Status: "M", Path: "b.go"}}, Packages: []string{"./u2"}}},
			{Input: &CommandInput{Changes: []FileChange{{Status: "M", Path: "a.go"}}, Packages: []string{"./u3"}}},
		},
	}
	report, err := Run(context.Background(), dir, commands, opts)
	if err != nil || !report.Passed {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	// Two distinct change inputs ([a.go] and [b.go]) invoke the selector exactly twice.
	calls, err := os.ReadFile(trace)
	if err != nil || string(calls) != "call\ncall\n" {
		t.Fatalf("selector invocations = %q, %v; want 2", calls, err)
	}
	if len(report.Commands) != 5 || !report.Commands[0].Selector || !report.Commands[1].Selector || report.Commands[2].Selector {
		t.Fatalf("unexpected selector results: %+v", report.Commands)
	}
	for i, want := range []string{"./u1", "./u2", "./u3"} {
		if got := string(report.Commands[i+2].Stdout); got != want {
			t.Fatalf("command %d packages = %q; want %q", i, got, want)
		}
	}
	if !reflect.DeepEqual(report.Affected, []string{"./u1", "./u2", "./u3"}) {
		t.Fatalf("report.Affected = %v", report.Affected)
	}
}
