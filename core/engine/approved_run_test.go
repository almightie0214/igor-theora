package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func approvedFixture(t *testing.T, consult bool) *fixture {
	var f *fixture
	if consult {
		f = newConsultFixture(t)
	} else {
		f = newFixture(t, oneTask(), nil)
	}
	// The general fixture predates this slot; explicitly join it before its DB
	// cleanup, including when an assertion fails while a command is running.
	t.Cleanup(func() {
		if err := f.e.stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Run a host command?"})), nil
	})
	return f
}

func requestApproved(t *testing.T, f *fixture, argv []string) store.RunRequest {
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("request_run", map[string]any{"argv": argv, "reason": "Unblock the implementer"}),
			toolCall("escalate", map[string]any{"reason": "Approve this command", "to": "human"})), nil
	})
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 1 && runs[0].Status == "succeeded"
	})
	f.waitJobs()
	requests, err := f.db.RunRequests(f.ctx, ref(f.task("t1")))
	if err != nil || len(requests) != 1 || requests[0].Result != nil || requests[0].Approval != nil {
		t.Fatalf("requests: %+v %v", requests, err)
	}
	checkConsultHandover(t, f, true)
	for range 2 {
		f.tick()
	}
	if f.e.approved != nil || len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("unapproved request started work")
	}
	return requests[0]
}

func decideApproved(t *testing.T, f *fixture, r store.RunRequest, approve bool) {
	if err := f.db.ApproveRun(f.ctx, r.Task, r.Seq, approve, "human"); err != nil {
		t.Fatal(err)
	}
}

func awaitApproved(t *testing.T, f *fixture) {
	if f.e.approved == nil {
		t.Fatal("approved job not started")
	}
	select {
	case err := <-f.e.approved.done:
		f.e.approved.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(waitWindow):
		t.Fatal("approved job did not finish")
	}
}

func approvedResult(t *testing.T, f *fixture, r store.RunRequest) store.RunResult {
	requests, err := f.db.RunRequests(f.ctx, r.Task)
	if err != nil || len(requests) != 1 || requests[0].Result == nil || requests[0].RunID != r.RunID {
		t.Fatalf("completed requests: %+v %v", requests, err)
	}
	messages, err := f.db.OperatorMessages(f.ctx, r.Task)
	runs := f.runs("t1")
	if err != nil || len(messages) == 0 {
		t.Fatalf("messages: %+v %v", messages, err)
	}
	message := messages[len(messages)-1]
	if message.RunID != runs[len(runs)-1].ID {
		t.Fatalf("message on run %d, latest=%d", message.RunID, runs[len(runs)-1].ID)
	}
	requireText(t, message.Payload, `"by":"engine"`, "# Approved run")
	events, err := f.db.Events(f.ctx, r.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, event := range events {
		for _, key := range []string{"run_request", "run_approval", "run_result"} {
			if strings.Contains(event.Payload, `"`+key+`":`) {
				order = append(order, key)
			}
		}
	}
	if strings.Join(order, ",") != "run_request,run_approval,run_result" {
		t.Fatalf("note order on blocking run: %v", order)
	}
	return *requests[0].Result
}

func TestE2EApprovedRunFeedsMaestro(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	r := requestApproved(t, f, []string{"go", "env", "GOOS"})
	decideApproved(t, f, r, true)
	checkConsultHandover(t, f, true)
	f.tick()
	awaitApproved(t, f)
	result := approvedResult(t, f, r)
	// The same actual Go invocation supplies the platform-independent expected
	// GOOS, without branching on the host OS or replacing command execution.
	command, err := gate.RunCommand(f.ctx, r.Worktree, []string{"go", "env", "GOOS"}, gate.Options{})
	if err != nil || result.Exit != 0 || result.Error != "" || result.Output != strings.TrimSpace(string(command.Stdout))+"\n[exit 0]" {
		t.Fatalf("result=%+v expected stdout=%q err=%v", result, command.Stdout, err)
	}
	checkConsultHandover(t, f, false)
	messages, err := f.db.OperatorMessages(f.ctx, r.Task)
	if err != nil {
		t.Fatal(err)
	}
	raw := messages[len(messages)-1].Payload
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Operator messages", raw, `"by":"engine"`, strings.TrimSpace(string(command.Stdout)))
		return response(toolCall("answer", map[string]any{"text": "Use the approved output"})), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Operator answer", "Use the approved output")
		return writeSubmit("t1.txt", "done\n"), nil
	})
	f.done()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 2 {
		t.Fatalf("Maestro runs: %+v", runs)
	}
	checkConsultTrigger(t, f, runs[1], "message", 0)
	count, err := f.db.CountAutomaticMaestroRuns(f.ctx, r.Task)
	if err != nil || count != 1 {
		t.Fatalf("automatic count=%d err=%v", count, err)
	}
	if strings.Count(f.log.String(), "approved run g1/t1 exit=0 duration=") != 1 {
		t.Fatal("missing or duplicated approved run log", f.log.String())
	}
}

func approvedArgs(args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^TestApprovedRunProcess$", "--"}, args...)
}

// A real subprocess exercises cwd, argument boundaries, temp env, failures,
// output limits and cancellation without a shell, network, or OS branch.
func TestApprovedRunProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" {
			continue
		}
		args := os.Args[i+1:]
		if err := os.WriteFile(args[1], []byte("ran"), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
		switch args[0] {
		case "wait":
			ticker := time.NewTicker(5 * time.Millisecond)
			for range ticker.C {
				if _, err := os.Stat(args[2]); err == nil {
					os.Exit(0)
				}
			}
		case "large":
			fmt.Print(strings.Repeat("한", 800000))
			os.Exit(7)
		case "env":
			dir, err := os.Getwd()
			if err != nil {
				os.Exit(8)
			}
			data, _ := json.Marshal([]string{dir, os.Getenv("TMP"), os.Getenv("TEMP"), os.Getenv("TMPDIR"), args[2]})
			fmt.Print(string(data))
		}
		os.Exit(0)
	}
	t.Parallel()
}

func TestApprovedRunWorktreeMissing(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	marker := filepath.Join(t.TempDir(), "not-executed")
	r := requestApproved(t, f, approvedArgs("write", marker))
	decideApproved(t, f, r, true)
	if err := os.RemoveAll(r.Worktree); err != nil {
		t.Fatal(err)
	}
	f.tick()
	awaitApproved(t, f)
	result := approvedResult(t, f, r)
	if result.Error != "worktree missing" || result.Exit != -1 {
		t.Fatalf("result=%+v", result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("command ran: %v", err)
	}
}

func TestApprovedRunExpired(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"retry", "close", "new-attempt"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := approvedFixture(t, false)
			marker := filepath.Join(t.TempDir(), "not-executed")
			r := requestApproved(t, f, approvedArgs("write", marker))
			decideApproved(t, f, r, true)
			if mode == "close" {
				if _, err := f.db.CloseGoal(f.ctx, "g1", "finished", "human"); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := f.db.Retry(f.ctx, r.Task, "human"); err != nil {
					t.Fatal(err)
				}
				if mode == "new-attempt" {
					// Advance the actual attempt while holding command admission.
					f.e.approved = &backgroundJob{done: make(chan error, 1), cancel: func() {}}
					f.tick()
					f.waitJobs()
					f.e.approved = nil
				}
			}
			// Keep lifecycle admission still while inspecting publication on the
			// latest run; approved commands do not depend on model backoff.
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			pending, err := f.db.PendingRunRequests(f.ctx)
			if err != nil || len(pending) != 1 || pending[0].Seq != r.Seq {
				t.Fatalf("expired pending=%+v %v", pending, err)
			}
			f.tick()
			awaitApproved(t, f)
			f.waitJobs()
			result := approvedResult(t, f, r)
			if result.Error != "expired" || result.Exit != -1 {
				t.Fatalf("result=%+v", result)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("expired command ran: %v", err)
			}
		})
	}
}

func TestApprovedRunDenyTellsMaestro(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	r := requestApproved(t, f, []string{"go", "env", "GOOS"})
	decideApproved(t, f, r, false)
	checkConsultHandover(t, f, false)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Operator messages", "명령 승인 거부", `"by":"human"`)
		return response(toolCall("reply", map[string]any{"text": "Command denied"})), nil
	})
	consultStep(t, f, "message")
	pending, err := f.db.PendingRunRequests(f.ctx)
	if err != nil || len(pending) != 0 || f.e.approved != nil {
		t.Fatalf("denied request started job: %+v %v", pending, err)
	}
}

func waitApprovedFile(t *testing.T, f *fixture, path string) {
	if err := waitProgress(func() bool {
		_, err := os.Stat(path)
		return err == nil
	}, f.progress, func() {}, nil, waitWindow, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestApprovedRunHoldsDuringRebuild(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	dir := t.TempDir()
	entered, release := filepath.Join(dir, "entered"), filepath.Join(dir, "release")
	r := requestApproved(t, f, approvedArgs("wait", entered, release))
	decideApproved(t, f, r, true)
	f.e.switching = &buildReady{binary: "next", head: f.base, since: f.clock.Now()}
	if err := f.e.startApprovedRun(f.ctx); err != nil || f.e.approved != nil {
		t.Fatalf("started during switch: %v", err)
	}
	if _, err := os.Stat(entered); !os.IsNotExist(err) {
		t.Fatalf("held command ran: %v", err)
	}
	f.e.switching = nil
	f.tick()
	waitApprovedFile(t, f, entered)
	job := f.e.approved
	if err := f.e.startApprovedRun(f.ctx); err != nil || f.e.approved != job {
		t.Fatalf("started a second approved job: %v", err)
	}
	f.e.switching = &buildReady{binary: "next", head: f.base, since: f.clock.Now()}
	if !f.e.readWorkersActive() {
		t.Fatal("approved run not tracked")
	}
	if err := f.e.checkRebuild(f.ctx); err != nil {
		t.Fatalf("switch did not wait for command: %v", err)
	}
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	awaitApproved(t, f)
	approvedResult(t, f, r)
	if err := f.e.collectCompleted(f.ctx); err != nil {
		t.Fatal(err)
	}
	var next *ErrRestartInto
	if err := f.e.checkRebuild(f.ctx); !errors.As(err, &next) {
		t.Fatalf("did not switch after command: %v", err)
	}
}

func TestApprovedRunRedoAfterRestart(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	dir := t.TempDir()
	entered, release := filepath.Join(dir, "entered"), filepath.Join(dir, "release")
	r := requestApproved(t, f, approvedArgs("wait", entered, release))
	decideApproved(t, f, r, true)
	f.tick()
	waitApprovedFile(t, f, entered)
	if err := f.e.stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	pending, err := f.db.PendingRunRequests(f.ctx)
	if err != nil || len(pending) != 1 || pending[0].Result != nil {
		t.Fatalf("interruption wrote a result: %+v %v", pending, err)
	}
	if err := os.Remove(entered); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.e = New(f.deps)
	f.tick()
	waitApprovedFile(t, f, entered)
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	awaitApproved(t, f)
	if result := approvedResult(t, f, r); result.Exit != 0 || result.Error != "" {
		t.Fatalf("second execution: %+v", result)
	}
}

func TestApprovedRunCanceledBeforeStart(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, false)
	marker := filepath.Join(t.TempDir(), "not-executed")
	r := requestApproved(t, f, approvedArgs("write", marker))
	decideApproved(t, f, r, true)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if err := f.e.runApproved(ctx, r, time.Minute); err != nil {
		t.Fatalf("canceled job failed shutdown: %v", err)
	}
	pending, err := f.db.PendingRunRequests(f.ctx)
	if err != nil || len(pending) != 1 || pending[0].Result != nil {
		t.Fatalf("canceled job consumed request: %+v %v", pending, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("canceled command ran: %v", err)
	}
}

func TestApprovedRunBlocksConsult(t *testing.T) {
	t.Parallel()
	f := approvedFixture(t, true)
	r := requestApproved(t, f, []string{"go", "env", "GOOS"})
	if err := f.db.Tell(f.ctx, r.Task, "Ask the designer while approval is pending", "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("escalate", map[string]any{"reason": "Need design guidance", "to": "designer"})), nil
	})
	consultStep(t, f, "message")
	for range 2 {
		f.tick()
	}
	if len(runsAt(f.runs("t1"), "maestro")) != 2 || f.provider.count("t1/designer") != 0 {
		t.Fatal("consultation started with an open request")
	}
	decideApproved(t, f, r, true)
	f.tick()
	awaitApproved(t, f)
	approvedResult(t, f, r)
	consult := consultStep(t, f, "consult")
	if f.provider.count("t1/designer") != 1 || !strings.Contains(consult.Result, `"action":"reply"`) {
		t.Fatalf("consult did not start after result: %+v", consult)
	}
}

func TestApprovedRunOutputAndEnvironment(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"env", "large", "missing-program", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := approvedFixture(t, false)
			marker := "marker with spaces"
			argv := approvedArgs(mode, marker, "literal ; & argument")
			if mode == "missing-program" {
				argv = []string{"theora-test-program-does-not-exist"}
			}
			if mode == "timeout" {
				f.deps.Limits.RunTimeout = 50 * time.Millisecond
				f.e = New(f.deps)
				argv = approvedArgs("wait", marker, filepath.Join(t.TempDir(), "never"))
			}
			r := requestApproved(t, f, argv)
			decideApproved(t, f, r, true)
			f.tick()
			awaitApproved(t, f)
			result := approvedResult(t, f, r)
			if len(result.Output) > 64<<10 || !utf8.ValidString(result.Output) || !strings.HasSuffix(result.Output, fmt.Sprintf("[exit %d]", result.Exit)) {
				t.Fatalf("output len=%d exit=%d", len(result.Output), result.Exit)
			}
			switch mode {
			case "env":
				checkApprovedEnv(t, f, r, result)
			case "large":
				if result.Exit != 7 || result.Error == "" || !strings.Contains(result.Output, "[truncated at least ") {
					t.Fatalf("large failed command: %+v", result)
				}
			default:
				if result.Exit == 0 || result.Error == "" {
					t.Fatalf("command failure lost: %+v", result)
				}
			}
		})
	}
}

func checkApprovedEnv(t *testing.T, f *fixture, r store.RunRequest, result store.RunResult) {
	var values []string
	if err := json.Unmarshal([]byte(strings.TrimSuffix(result.Output, "\n[exit 0]")), &values); err != nil || len(values) != 5 {
		t.Fatalf("command env: %+v %v", result, err)
	}
	temp := f.e.runTemp(r.RunID, "approved")
	want := []string{r.Worktree, temp, temp, temp, "literal ; & argument"}
	for i := range want {
		if !strings.EqualFold(values[i], want[i]) {
			t.Fatalf("env/argv[%d]=%q want=%q", i, values[i], want[i])
		}
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "marker with spaces")); err != nil {
		t.Fatalf("command did not run in worktree: %v", err)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("command temp remains: %v", err)
	}
}
