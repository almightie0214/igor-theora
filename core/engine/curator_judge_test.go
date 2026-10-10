package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

type choiceJudge struct {
	testJudge
	states  []string
	choices []codex.JudgeChoice
	choose  func(context.Context) (string, float64, error)
}

func (j *choiceJudge) Choice(ctx context.Context, state string, q codex.JudgeChoice) (string, float64, codex.JudgeUsage, error) {
	j.states = append(j.states, state)
	j.choices = append(j.choices, q)
	choice, p, err := "first_type", .91, error(nil)
	if j.choose != nil {
		choice, p, err = j.choose(ctx)
	}
	return choice, p, codex.JudgeUsage{Requests: 1, InputTokens: 123}, err
}

func TestCuratorSpecShowsCandidateTypes(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "none", "error", "off", "empty types"} {
		t.Run(mode, func(t *testing.T) {
			f := newCurator(t)
			if mode != "empty types" {
				commitLessons(f, strings.Replace(lessonsAtPrepare, "10.0", "0.0", 1), "Candidate types")
			}
			j := &choiceJudge{}
			if mode == "none" || mode == "empty types" {
				j.choose = func(context.Context) (string, float64, error) { return "none", .8, nil }
			}
			if mode == "error" {
				j.choose = func(context.Context) (string, float64, error) { return "", 0, fmt.Errorf("classifier offline") }
			}
			if mode != "off" {
				f.e.deps.Judge = j
				f.e.deps.JudgeSettings = &config.Judge{Model: "test-jev"}
			}
			finding := batchFinding
			finding.Reason = strings.Repeat("文", 1201)
			run := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{finding, batchFinding}, false)
			checkCurator(t, f)
			closeCuratorGoal(t, f, "g1")
			checkCurator(t, f)
			waitCurator(t, f)
			tasks := curatorTasks(t, f)
			if len(tasks) != 1 {
				t.Fatalf("tasks=%+v logs=%s", tasks, f.log.String())
			}
			checkCandidateSpec(t, f, j, mode, tasks[0].Spec)
			totals, err := f.db.JudgeUsageBy(f.ctx, fmt.Sprintf("theora-lessons-%d-1", run))
			if err != nil {
				t.Fatal(err)
			}
			want := int64(2)
			if mode == "off" {
				want = 0
			}
			if mode == "error" {
				want = 1
			}
			if totals["lessons"].Requests != want || totals["lessons"].InputTokens != want*123 {
				t.Fatalf("usage=%+v", totals)
			}
		})
	}
}

func checkCandidateSpec(t *testing.T, f *fixture, j *choiceJudge, mode, spec string) {
	for _, letter := range []string{"(a)", "(b)", "(c)", "(d)", "(e)"} {
		if !strings.Contains(spec, letter) {
			t.Errorf("missing %s", letter)
		}
	}
	if mode == "off" || mode == "error" {
		if strings.Contains(spec, "후보 유형:") {
			t.Fatal("candidate on failure or disabled judge")
		}
	} else {
		want := "후보 유형: first_type (p=0.91)"
		if mode != "success" {
			want = "후보 유형: 없음 (p=0.80)"
		}
		if strings.Count(spec, want) != 2 {
			t.Fatalf("candidate lines: %s", spec)
		}
	}
	if mode == "error" && !strings.Contains(f.log.String(), "classifier offline") {
		t.Fatal("no failure WARN")
	}
	if mode == "success" {
		checkChoiceQuestion(t, j)
	}
}

// checkChoiceQuestion verifies the options and the transmitted state of the
// first choice request.
func checkChoiceQuestion(t *testing.T, j *choiceJudge) {
	q := j.choices[0]
	if len(q.Options) != 3 || q.Options["first_type"] != "prepare base marker a" || q.Options["none"] != "None of the listed failure modes fits this finding" || q.Instructions != "Which failure mode does this review finding show?" {
		t.Fatalf("choice question: %+v", q)
	}
	if j.states[0] != "# Review finding\nsrc/a.go\nCheck behavior\n"+strings.Repeat("文", 1200) {
		t.Fatalf("wrong transmission: %s", j.states[0])
	}
}

func awaitCuratorSignal(t *testing.T, signal <-chan struct{}) {
	select {
	case <-signal:
	case <-time.After(30 * time.Second):
		t.Fatal("curator signal timed out")
	}
}

func TestCuratorJudgeOutsideTick(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"reply", "timeout", "stop", "open before register"} {
		t.Run(mode, func(t *testing.T) {
			f := newCurator(t)
			commitLessons(f, strings.Replace(lessonsAtPrepare, "10.0", "0.0", 1), "Candidate types")
			entered, answer := make(chan struct{}), make(chan struct{})
			j := &choiceJudge{choose: func(ctx context.Context) (string, float64, error) {
				close(entered)
				select {
				case <-answer:
					return "first_type", .91, nil
				case <-ctx.Done():
					return "", 0, ctx.Err()
				}
			}}
			f.e.deps.Judge = j
			// Block admission for the first observation, then close the Goal.
			f.e.reset = true
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			f.tick()
			curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding}, false)
			closeCuratorGoal(t, f, "g1")
			f.tick()
			awaitCuratorSignal(t, entered)
			f.e.mu.Lock()
			original := f.e.curator
			f.e.mu.Unlock()
			// A real second attempt completes while the choice request is blocked.
			curatorGoal(t, f, "other")
			f.e.providerMu.Lock()
			f.e.startAfter = time.Time{}
			f.e.providerMu.Unlock()
			f.until(func() bool {
				task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "lessons"})
				return err == nil && task.Status == graph.Done
			})
			f.e.mu.Lock()
			same := f.e.curator == original
			f.e.mu.Unlock()
			if !same {
				t.Fatal("parallel curator workers")
			}
			switch mode {
			case "reply":
				close(answer)
			case "timeout":
				f.clock.advance(121 * time.Second)
			case "stop":
				if err := f.e.stop(context.Background()); err != nil {
					t.Fatal(err)
				}
			case "open before register":
				curatorGoal(t, f, "theora-lessons-999-0")
				close(answer)
			}
			if mode != "stop" {
				waitCurator(t, f)
			}
			checkCuratorAsyncResult(t, f, mode)
		})
	}
}

func checkCuratorAsyncResult(t *testing.T, f *fixture, mode string) {
	tasks := curatorTasks(t, f)
	if mode == "stop" {
		if len(tasks) != 0 {
			t.Fatal("registered after cancellation")
		}
		return
	}
	if mode == "open before register" {
		if len(tasks) != 1 || tasks[0].GoalID != "theora-lessons-999-0" {
			t.Fatalf("did not recheck open Goal: %+v", tasks)
		}
		return
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks=%+v logs=%s", tasks, f.log.String())
	}
	if mode == "timeout" && (strings.Contains(tasks[0].Spec, "후보 유형:") || !strings.Contains(f.log.String(), "120 seconds")) {
		t.Fatal("timeout did not fail open")
	}
}

func TestCuratorStageUsesCuratorRole(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	commitLessons(f, lessonsAtPrepare, "Existing lessons")
	id := "theora-lessons-10-0"
	curatorGoal(t, f, id)
	j := &choiceJudge{}
	f.e.deps.Judge = j
	f.provider.set("lessons/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if strings.Contains(req.Instructions, "# Lessons") || strings.Contains(req.Items[0].Text, "# Relevant files") || !strings.Contains(req.Instructions, "Update the lessons file only.") {
			t.Error("wrong curator context")
		}
		return writeSubmit(lessonsFile, strings.Replace(lessonsAtPrepare, "first_type (1)", "first_type (2)", 1)), nil
	})
	// The fixture's ordinary Task continues to use implementer; only the batch uses curator.
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: id, ID: "lessons"})
		return err == nil && task.Status == graph.Done
	})
	f.waitJobs()
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: id, ID: "lessons"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsAt(runs, "implement")) != 1 || len(runsAt(runs, "review")) != 1 || f.provider.count("lessons/curator") != 1 || f.provider.count("lessons/reviewer") != 1 {
		t.Fatalf("curator lifecycle: %+v", runs)
	}
	// Prepare for this task never performs relevant-file judging.
	for _, run := range runsAt(runs, "prepare") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if strings.Contains(event.Payload, "relevant_files") {
				t.Fatal("curator selected relevant files")
			}
		}
	}
}

// TestCuratorJudgeOffMidBatch: Jev switched off after the first finding leaves
// the rest without candidates and logs no WARN (§17.44).
func TestCuratorJudgeOffMidBatch(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	commitLessons(f, strings.Replace(lessonsAtPrepare, "10.0", "0.0", 1), "Candidate types")
	calls := 0
	j := &choiceJudge{choose: func(context.Context) (string, float64, error) {
		calls++
		if calls > 1 {
			return "", 0, ErrJudgeOff
		}
		return "first_type", .91, nil
	}}
	f.e.deps.Judge = j
	f.e.deps.JudgeSettings = &config.Judge{Model: "test-jev"}
	run := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding, batchFinding}, false)
	checkCurator(t, f)
	closeCuratorGoal(t, f, "g1")
	checkCurator(t, f)
	waitCurator(t, f)
	tasks := curatorTasks(t, f)
	if len(tasks) != 1 || strings.Count(tasks[0].Spec, "후보 유형:") != 1 || strings.Contains(f.log.String(), "curator candidate types stopped") {
		t.Fatalf("tasks=%+v logs=%s", tasks, f.log.String())
	}
	totals, err := f.db.JudgeUsageBy(f.ctx, fmt.Sprintf("theora-lessons-%d-1", run))
	if err != nil || totals["lessons"].Requests != 1 {
		t.Fatalf("usage=%+v %v", totals, err)
	}
}
