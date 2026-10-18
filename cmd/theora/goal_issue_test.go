package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const issueSpec = `{"id":"g","title":"Goal","summary":"Summary","spec":"Specification","design":"Design","tasks":[{"id":"t","title":"Task","spec":"work","touches":["core/"]}]}`

type issueHost struct {
	calls      int
	failures   int
	bodies     []string
	closed     []int
	onCreate   func()
	closeFails bool
	onClose    func(context.Context) error
}

func (h *issueHost) CreateIssue(ctx context.Context, title, file string) (int, string, []gitops.CommandResult, error) {
	h.calls++
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, "", nil, err
	}
	h.bodies = append(h.bodies, string(data))
	if h.onCreate != nil {
		h.onCreate()
	}
	if h.calls <= h.failures {
		return 0, "", []gitops.CommandResult{{ExitCode: 7, Stderr: "secret hosting stderr"}}, errors.New("secret hosting error")
	}
	return 42, "https://github.com/org/repo/issues/42", []gitops.CommandResult{{ExitCode: 0}}, nil
}
func (h *issueHost) CloseIssue(ctx context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	h.closed = append(h.closed, n)
	if h.onClose != nil {
		if err := h.onClose(ctx); err != nil {
			return []gitops.CommandResult{{ExitCode: -1}}, err
		}
	}
	if h.closeFails {
		return []gitops.CommandResult{{ExitCode: 8}}, errors.New("secret close error")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}

func testIssues() *goalIssues { return &goalIssues{host: &issueHost{}, wait: (&parentClock{}).Wait} }

func issueSetup(t *testing.T) (string, *store.Store, *goalIssues, *issueHost, *parentClock) {
	dir, s := projectStore(t)
	writeTestFile(t, filepath.Join(dir, "goal.json"), issueSpec)
	host := &issueHost{}
	clock := &parentClock{}
	return dir, s, &goalIssues{host: host, wait: clock.Wait}, host, clock
}

func issueExecute(dir string, service *goalIssues, words ...string) (int, string, string) {
	var out, stderr bytes.Buffer
	code := executeWithIssues(context.Background(), words, dir, &out, &stderr, "127.0.0.1:1", service)
	return code, out.String(), stderr.String()
}

func assertGoalIssue(t *testing.T, s *store.Store, n int) {
	goal, err := s.Goal(context.Background(), "g")
	if err != nil || goal.Issue != n {
		t.Fatalf("goal=%+v err=%v want issue %d", goal, err, n)
	}
}

func TestGoalAddSkipsIssueWhenHostingOff(t *testing.T) {
	for _, mode := range []string{"no-upstream", "gh-failed"} {
		t.Run(mode, func(t *testing.T) { testGoalAddHosting(t, mode) })
	}
}

func TestGoalAddIssueFailureWarnsAndRegisters(t *testing.T) {
	testGoalAddHosting(t, "on")
}

func testGoalAddHosting(t *testing.T, mode string) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := gitProject(t)
	if mode != "no-upstream" {
		gitTest(t, dir, "remote", "add", "fixture", t.TempDir())
		gitTest(t, dir, "update-ref", "refs/remotes/fixture/main", "main")
		gitTest(t, dir, "branch", "--set-upstream-to=fixture/main", "main")
	}
	writeTestFile(t, filepath.Join(dir, "goal.json"), issueSpec)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h := &issueHost{failures: 5}
	clock := &parentClock{}
	service := issueService(dir, nil)
	service.host, service.wait = h, clock.Wait
	checks := 0
	service.checkGh = func(context.Context, string) error {
		checks++
		if mode == "gh-failed" {
			return errors.New("secret auth failure")
		}
		return nil
	}
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	assertGoalIssue(t, s, 0)
	if mode == "on" {
		if h.calls != 5 || len(clock.waits) != 4 || !strings.Contains(stderr, "issue 없이 진행한다. 나중에 `theora goal issue g`로 만든다") || strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, "secret") {
			t.Fatal(h.calls, clock.waits, stderr)
		}
	} else if h.calls != 0 || len(clock.waits) != 0 || stderr != "" {
		t.Fatal(h.calls, clock.waits, stderr)
	}
	wantChecks := 1
	if mode == "no-upstream" {
		wantChecks = 0
	}
	if checks != wantChecks {
		t.Fatal("hosting checks", checks, wantChecks)
	}
}

func TestGoalAddCreatesIssue(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	h.onCreate = func() {
		if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatalf("Goal exists before issue: %v", err)
		}
	}
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 || stderr != "" || h.calls != 1 {
		t.Fatal(code, stderr, h.calls)
	}
	assertGoalIssue(t, s, 42)
	for _, text := range []string{"This is a backup copy; the local Theora Goal card is authoritative.", "## Summary\n\nSummary", "## Specification\n\nSpecification", "## Tasks\n- [ ] t: Task", "## Design\n\nDesign"} {
		if !strings.Contains(h.bodies[0], text) {
			t.Fatal("missing card section", text, h.bodies[0])
		}
	}
	copy, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	assertGoalIssue(t, copy, 42)
}

func TestGoalAddRetriesIssueFiveTimes(t *testing.T) {
	dir, s, service, h, clock := issueSetup(t)
	h.failures = 4
	var times []time.Time
	h.onCreate = func() { times = append(times, clock.Now()) }
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 || stderr != "" || h.calls != 5 {
		t.Fatal(code, stderr, h.calls)
	}
	if !reflect.DeepEqual(clock.waits, []time.Duration{12 * time.Second, 12 * time.Second, 12 * time.Second, 12 * time.Second}) {
		t.Fatal(clock.waits)
	}
	for i := 1; i < len(times); i++ {
		if times[i].Sub(times[i-1]) != 12*time.Second {
			t.Fatal(times)
		}
	}
	assertGoalIssue(t, s, 42)
}

func TestGoalAddClosesIssueWhenAddFails(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	// A cross-Goal dependency passes JSON parsing but fails the store transaction.
	writeTestFile(t, filepath.Join(dir, "goal.json"), strings.Replace(issueSpec, `"touches":["core/"]`, `"touches":["core/"],"deps":["absent/t"]`, 1))
	h.closeFails = true
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 2 || h.calls != 1 || !reflect.DeepEqual(h.closed, []int{42}) {
		t.Fatal(code, stderr, h)
	}
	if !strings.Contains(stderr, "WARN Goal g issue close (exit 8)") || strings.Contains(stderr, "secret") {
		t.Fatal(stderr)
	}
	if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func TestGoalAddIssueFailureKeepsGoal(t *testing.T) {
	dir, s, service, h, clock := issueSetup(t)
	h.failures = 5
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 || h.calls != 5 || len(clock.waits) != 4 || strings.Count(stderr, "\n") != 1 {
		t.Fatal(code, stderr, h.calls, clock.waits)
	}
	if !strings.Contains(stderr, "issue not created (exit 7); issue 없이 진행한다. 나중에 `theora goal issue g`로 만든다") || strings.Contains(stderr, "secret") {
		t.Fatal(stderr)
	}
	assertGoalIssue(t, s, 0)
	tasks, err := s.Tasks(context.Background(), "g")
	if err != nil || len(tasks) != 1 || tasks[0].Status != graph.ReadyStatus {
		t.Fatal(tasks, err)
	}
}

func seedIssueGoal(t *testing.T, s *store.Store) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(issueSpec))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func TestGoalIssueCommandCreatesMissing(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var out, stderr bytes.Buffer
	code := executeWithIssues(context.Background(), []string{"goal", "issue", "g"}, dir, &out, &stderr, listener.Addr().String(), service)
	if code != 0 || out.String() != "42\n" || stderr.Len() != 0 || h.calls != 1 {
		t.Fatal(code, &out, &stderr, h.calls)
	}
	assertGoalIssue(t, s, 42)
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(9 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("no wake after issue", err)
	}
	conn.Close()
}

func TestGoalIssueCommandKeepsExisting(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	if err := s.SetGoalIssue(context.Background(), "g", 9); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Goal(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := issueExecute(dir, service, "goal", "issue", fmt.Sprintf("G-%d", goal.Seq))
	if code != 0 || out != "9\n" || stderr != "" || h.calls != 0 {
		t.Fatal(code, out, stderr, h.calls)
	}
	assertGoalIssue(t, s, 9)
}

func TestGoalIssueCommandClosesDuplicate(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	h.onCreate = func() {
		if ok, err := s.SetGoalIssueIfMissing(context.Background(), "g", 9); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	code, out, stderr := issueExecute(dir, service, "goal", "issue", "g")
	if code != 0 || out != "9\n" || stderr != "" || !reflect.DeepEqual(h.closed, []int{42}) {
		t.Fatal(code, out, stderr, h.closed)
	}
	assertGoalIssue(t, s, 9)
}

func TestGoalIssueCommandRejectsLandedAndMissing(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	if err := completeIssueGoal(t, s); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"g", "absent"} {
		code, _, stderr := issueExecute(dir, service, "goal", "issue", id)
		if code == 0 || h.calls != 0 {
			t.Fatal(code, stderr, h.calls)
		}
	}
	assertGoalIssue(t, s, 0)
}

func TestGoalIssueCommandFailureAndWriteError(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	h.failures = 5
	code, _, stderr := issueExecute(dir, service, "goal", "issue", "g")
	if code != 1 || h.calls != 5 || strings.Count(stderr, "\n") != 1 {
		t.Fatal(code, stderr, h.calls)
	}
	assertGoalIssue(t, s, 0)
	h.failures = 0
	h.onCreate = func() {
		if err := completeIssueGoal(t, s); err != nil {
			t.Fatal(err)
		}
	}
	code, _, stderr = issueExecute(dir, service, "goal", "issue", "g")
	if code == 0 || !reflect.DeepEqual(h.closed, []int{42}) {
		t.Fatal(code, stderr, h.closed)
	}
	assertGoalIssue(t, s, 0)
}

func TestConsoleGoalAddCreatesIssue(t *testing.T) {
	_, s, c, handler := writeConsole(t)
	h := &issueHost{}
	c.issues = &goalIssues{host: h, wait: (&parentClock{}).Wait}
	h.onCreate = func() {
		if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal(err)
		}
	}
	response := consolePost(handler, "/goal/add", issueSpec)
	if response.Code != 200 || h.calls != 1 {
		t.Fatal(response.Code, response.Body.String(), h.calls)
	}
	assertGoalIssue(t, s, 42)
	response = consolePost(handler, "/goal/add", issueSpec)
	if response.Code != 409 || h.calls != 1 {
		t.Fatal(response.Code, h.calls)
	}
}

func TestConsoleGoalAddIssueFailureKeepsGoal(t *testing.T) {
	_, s, c, handler := writeConsole(t)
	h := &issueHost{failures: 5}
	clock := &parentClock{}
	c.issues = &goalIssues{host: h, wait: clock.Wait}
	response := consolePost(handler, "/goal/add", issueSpec)
	if response.Code != 200 || h.calls != 5 || len(clock.waits) != 4 || !strings.Contains(response.Body.String(), "issue not created (exit 7)") || strings.Contains(response.Body.String(), "secret") {
		t.Fatal(response.Code, response.Body.String(), h.calls)
	}
	assertGoalIssue(t, s, 0)
}

func TestConsoleGoalAddClosesIssueWhenAddFails(t *testing.T) {
	_, s, c, handler := writeConsole(t)
	h := &issueHost{closeFails: true}
	c.issues = &goalIssues{host: h, wait: (&parentClock{}).Wait}
	body := strings.Replace(issueSpec, `"touches":["core/"]`, `"touches":["core/"],"deps":["absent/t"]`, 1)
	response := consolePost(handler, "/goal/add", body)
	if response.Code != 400 || !reflect.DeepEqual(h.closed, []int{42}) || !strings.Contains(response.Body.String(), "WARN Goal g issue close (exit 8)") || strings.Contains(response.Body.String(), "secret") {
		t.Fatal(response.Code, response.Body.String(), h.closed)
	}
	if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func TestGoalAddCancelledAfterIssue(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.onCreate = cancel
	service.closeTimeout = 20 * time.Millisecond
	h.onClose = func(cleanup context.Context) error {
		deadline, ok := cleanup.Deadline()
		if !ok || time.Until(deadline) > service.closeTimeout {
			t.Fatal("cleanup lacks a bounded deadline", deadline, ok)
		}
		if errors.Is(cleanup.Err(), context.Canceled) {
			t.Fatal("cleanup inherited request cancellation")
		}
		<-cleanup.Done()
		if !errors.Is(cleanup.Err(), context.DeadlineExceeded) {
			t.Fatal("cleanup did not expire", cleanup.Err())
		}
		return cleanup.Err()
	}
	var warning bytes.Buffer
	started := time.Now()
	code, err := addGoal(ctx, s, filepath.Join(dir, "goal.json"), dir, service, &warning)
	if code != 1 || !errors.Is(err, context.Canceled) || !reflect.DeepEqual(h.closed, []int{42}) {
		t.Fatal(code, err, h.closed)
	}
	if time.Since(started) > 3*time.Second || warning.String() != "WARN Goal g issue close (exit -1)\n" {
		t.Fatal("cleanup did not return promptly with WARN", warning.String())
	}
	if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func TestGoalIssueCloseCancelsContext(t *testing.T) {
	h := &issueHost{}
	var cleanup context.Context
	h.onClose = func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second {
			t.Fatal("missing default cleanup deadline", deadline, ok)
		}
		cleanup = ctx
		return nil
	}
	service := &goalIssues{host: h}
	if err := service.close(context.Background(), "g", 42, io.Discard); err != nil {
		t.Fatal(err)
	}
	if cleanup == nil || !errors.Is(cleanup.Err(), context.Canceled) {
		t.Fatal("cleanup context not released", cleanup)
	}
}

func TestGoalAddSkipsIssueForReservedGoal(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	writeTestFile(t, filepath.Join(dir, "goal.json"), strings.Replace(issueSpec, `"id":"g"`, `"id":"theora-test"`, 1))
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 || stderr != "" || h.calls != 0 {
		t.Fatal(code, stderr, h.calls)
	}
	goal, err := s.Goal(context.Background(), "theora-test")
	if err != nil || goal.Issue != 0 {
		t.Fatal(goal, err)
	}
}

func TestGoalAddRejectsDuplicateBeforeIssue(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	seedIssueGoal(t, s)
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 1 || h.calls != 0 {
		t.Fatal(code, stderr, h.calls)
	}
}

func TestGoalAddCancelledWait(t *testing.T) {
	dir, s, service, h, _ := issueSetup(t)
	h.failures = 5
	ctx, cancel := context.WithCancel(context.Background())
	service.wait = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	code, err := addGoal(ctx, s, filepath.Join(dir, "goal.json"), dir, service, io.Discard)
	if code != 1 || !errors.Is(err, context.Canceled) || h.calls != 1 {
		t.Fatal(code, err, h.calls)
	}
	if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(fmt.Sprint(err))
	}
}
