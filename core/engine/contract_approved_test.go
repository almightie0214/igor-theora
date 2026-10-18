package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestApprovedRun(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "nonzero", "executor error", "deny", "stale approval", "expired", "missing worktree", "restart before result"} {
		t.Run(mode, func(t *testing.T) { checkApproved(t, mode) })
	}
}

type approvedCommand struct {
	f         *fixture
	request   store.RunRequest
	command   gate.CommandResult
	err       error
	stopFirst bool
	calls     int
	temp      string
}

func (c *approvedCommand) run(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
	c.calls++
	f, r := c.f, c.request
	if dir != r.Worktree || !reflect.DeepEqual(argv, r.Argv) || opts.Timeout != f.deps.Limits.RunTimeout || opts.OutputLimit != 1<<20 {
		f.t.Errorf("command arguments: dir=%s argv=%v options=%+v", dir, argv, opts)
	}
	c.temp = filepath.Join(f.dir, ".theora", "tmp", "run-"+strconv.FormatInt(r.RunID, 10)+"-approved")
	if !reflect.DeepEqual(opts.Env, map[string]string{"TMP": c.temp, "TEMP": c.temp, "TMPDIR": c.temp}) {
		f.t.Errorf("environment=%v", opts.Env)
	}
	if info, err := os.Stat(c.temp); err != nil || !info.IsDir() {
		f.t.Errorf("command temporary directory: %v", err)
	}
	if c.stopFirst && c.calls == 1 {
		f.cancel()
		return gate.CommandResult{}, ctx.Err()
	}
	return c.command, c.err
}

func checkApproved(t *testing.T, mode string) {
	t.Parallel()
	f := approvedFixture(t)
	r := requestApproved(t, f, []string{"approved-tool", "literal argument", "{affected}"})
	c := &approvedCommand{f: f, request: r, stopFirst: mode == "restart before result", command: gate.CommandResult{Stdout: []byte("command stdout\n"), Stderr: []byte("command stderr\n"), Duration: 1234 * time.Millisecond}}
	if mode == "nonzero" {
		c.command.ExitCode = 7
	}
	if mode == "executor error" {
		c.err = errors.New("executor failed")
	}
	f.e.deps.ApprovedCommand = c.run
	f.deps.ApprovedCommand = c.run
	if mode == "stale approval" {
		checkApprovedStale(t, c)
		return
	}
	decideApproved(t, f, r, mode != "deny")
	if mode == "deny" {
		checkApprovedDenied(t, c)
		return
	}
	if mode == "expired" {
		if err := f.db.Retry(f.ctx, r.Task, "human"); err != nil {
			t.Fatal(err)
		}
		f.e.startAfter = f.clock.Now().Add(time.Hour)
	}
	if mode == "missing worktree" {
		if err := os.RemoveAll(r.Worktree); err != nil {
			t.Fatal(err)
		}
	}
	f.tick()
	awaitApproved(t, f)
	if c.stopFirst {
		checkApprovedRestart(t, f)
		f.tick()
		awaitApproved(t, f)
	}
	checkApprovedResult(t, c, mode)
}

func checkApprovedStale(t *testing.T, c *approvedCommand) {
	f, r := c.f, c.request
	if err := f.db.ApproveRun(f.ctx, r.Task, r.Seq-1, true, "human"); err == nil {
		t.Fatal("stale request approved")
	}
	f.tick()
	requests, err := f.db.RunRequests(f.ctx, r.Task)
	if err != nil || len(requests) != 1 || requests[0].Approval != nil || requests[0].Result != nil || c.calls != 0 {
		t.Fatal(requests, err, c.calls)
	}
}

func checkApprovedDenied(t *testing.T, c *approvedCommand) {
	f := c.f
	f.tick()
	requests, err := f.db.RunRequests(f.ctx, c.request.Task)
	if err != nil || len(requests) != 1 || requests[0].Approval == nil || *requests[0].Approval || requests[0].Result != nil || c.calls != 0 {
		t.Fatal(requests, err, c.calls)
	}
	messages, err := f.db.OperatorMessages(f.ctx, c.request.Task)
	if err != nil || len(messages) == 0 || !strings.Contains(messages[len(messages)-1].Payload, "명령 승인 거부") {
		t.Fatal(messages, err)
	}
}

func checkApprovedResult(t *testing.T, c *approvedCommand, mode string) {
	result := approvedResult(t, c.f, c.request)
	if mode == "expired" || mode == "missing worktree" {
		want := "expired"
		if mode == "missing worktree" {
			want = "worktree missing"
		}
		if c.calls != 0 || result.Exit != -1 || result.Error != want {
			t.Fatal(c.calls, result)
		}
		return
	}
	expectedCalls := 1
	if c.stopFirst {
		expectedCalls = 2
	}
	wantError := ""
	if c.err != nil {
		wantError = c.err.Error()
	}
	output := "command stdout\ncommand stderr\n[exit " + strconv.Itoa(c.command.ExitCode) + "]"
	if c.calls != expectedCalls || result.Exit != c.command.ExitCode || result.DurationMS != 1234 || result.Output != output || result.Error != wantError {
		t.Fatalf("calls=%d result=%+v", c.calls, result)
	}
	if _, err := os.Stat(c.temp); !os.IsNotExist(err) {
		t.Fatal("command temporary directory remains", err)
	}
}

func checkApprovedRestart(t *testing.T, f *fixture) {
	requests, err := f.db.RunRequests(context.Background(), ref(f.task("t1")))
	if err != nil || len(requests) != 1 || requests[0].Result != nil {
		t.Fatal("canceled execution recorded a result", requests, err)
	}
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
}
