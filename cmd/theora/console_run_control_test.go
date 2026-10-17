package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRunControl(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	seedTask(t, s)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	wake, accepted := quotaListener(t)
	c.wake = wake
	for _, tc := range []struct {
		path, body string
		want       store.RunControl
		child      int
	}{
		{"/run/control", `{"action":"start"}`, store.RunControl{Mode: store.ControlRunning}, 0},
		{"/run/control", `{"action":"until","target":"g/t"}`, store.RunControl{Mode: store.ControlUntil, Target: "g/t"}, 0},
		{"/run/control", `{"action":"stop"}`, store.RunControl{Mode: store.ControlDraining}, 0},
		{"/run/control", `{"action":"halt"}`, store.RunControl{Mode: store.ControlStopped}, os.Getpid()},
		{"/engine/start", `{}`, store.RunControl{Mode: store.ControlRunning}, 0},
	} {
		r := consolePost(h, tc.path, tc.body)
		var result controlResult
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.Control != tc.want || result.Child != tc.child {
			t.Fatal(tc.body, r.Code, r.Body)
		}
		got, err := s.RunControl(context.Background())
		if err != nil || got != tc.want {
			t.Fatal(got, err)
		}
		awaitSignal(t, accepted)
		if tc.child > 0 {
			if _, err := os.Stat(runtimePath(dir, "halt")); err != nil {
				t.Fatal(err)
			}
		}
	}
	checkConsoleControlErrors(t, s, h)
}

func checkConsoleControlErrors(t *testing.T, s *store.Store, h http.Handler) {
	before, err := s.RunControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"action":"bad"}`, `{"action":"until"}`, `{"action":"until","target":"g/missing"}`, `{"action":"until","target":"missing"}`, `{"action":"until","target":"g/"}`, `{"action":"start","target":"g"}`, `{"action":"stop","extra":1}`} {
		if r := consolePost(h, "/run/control", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	got, err := s.RunControl(context.Background())
	if err != nil || got != before {
		t.Fatal(got, err)
	}
	if _, err := s.CloseGoal(context.Background(), "g", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/run/control", `{"action":"until","target":"g/t"}`); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	got, err = s.RunControl(context.Background())
	if err != nil || got != before {
		t.Fatal(got, err)
	}
}

func TestConsoleRunControlEngineOff(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"start", "until", "alias", "stop", "halt", "failed"} {
		t.Run(action, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			seedTask(t, s)
			calls := 0
			c.executable = func() (string, error) { return "current.exe", nil }
			waited := make(chan struct{})
			defer close(waited)
			c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
				command := args[0]
				calls++
				if binary != "current.exe" || command != "run" || project != dir || log != "run.log" {
					t.Error(binary, command, project, log)
				}
				got, err := s.RunControl(context.Background())
				mode, target := store.ControlRunning, ""
				if action == "until" {
					mode, target = store.ControlUntil, "g/t"
				}
				if err != nil || got != (store.RunControl{Mode: mode, Target: target}) {
					t.Error("launch before control saved", got, err)
				}
				if action == "failed" {
					return 0, nil, errors.New("launch failed")
				}
				return os.Getpid(), func() error { <-waited; return nil }, nil
			}
			path, body, want := "/run/control", fmt.Sprintf(`{"action":%q}`, action), 200
			if action == "until" {
				body = `{"action":"until","target":"g/t"}`
			}
			if action == "alias" {
				path, body = "/engine/start", `{}`
			}
			if action == "failed" {
				body = `{"action":"start"}`
				want = 500
			}
			if action == "stop" || action == "halt" {
				want = 409
			}
			r := consolePost(h, path, body)
			if r.Code != want {
				t.Fatal(action, r.Code, r.Body)
			}
			wantCalls := 1
			if want == 409 {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatal("launch count", calls, wantCalls)
			}
			if _, err := os.Stat(runtimePath(dir, "halt")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

func newConsoleScope(t *testing.T) (string, *store.Store, int) {
	dir, s := projectStore(t)
	ctx := context.Background()
	addSeqGoal(t, s, `{"id":"q","title":"Closed","spec":"s","tasks":[{"id":"old","title":"Old","spec":"s","touches":["q"]}]}`)
	if _, err := s.CloseGoal(ctx, "q", "ended", "human"); err != nil {
		t.Fatal(err)
	}
	text := `{"id":"z","title":"Z","spec":"s","tasks":[{"id":"done","title":"Done","spec":"s","touches":["d"]},{"id":"a","title":"A","spec":"s","touches":["a"]},{"id":"b","title":"B","spec":"s","touches":["b"]},{"id":"later","title":"Later","spec":"s","touches":["l"]},{"id":"goal-review","title":"Review","spec":"s","touches":["review"],"deps":["done","a","b","later"]}]}`
	addSeqGoal(t, s, text)
	addSeqGoal(t, s, `{"id":"a","title":"Other","spec":"s","tasks":[{"id":"x","title":"Prerequisite","spec":"s","touches":["x"]},{"id":"y","title":"Outside","spec":"s","touches":["y"]}]}`)
	// Imported graph fixture: a prerequisite registered after the target boundary.
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES ('z','a','x','b')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "z", ID: "done"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	target, err := s.Task(ctx, graph.TaskRef{GoalID: "z", ID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	return dir, s, target.Seq
}

func TestConsoleSnapshotRunControl(t *testing.T) {
	t.Parallel()
	dir, s, seq := newConsoleScope(t)
	ctx := context.Background()
	for _, ctl := range []store.RunControl{{Mode: store.ControlStopped}, {Mode: store.ControlRunning}, {Mode: store.ControlDraining}, {Mode: store.ControlUntil, Target: "z/b"}, {Mode: store.ControlUntil, Target: "z"}} {
		if _, err := s.SetRunControl(ctx, ctl, nil); err != nil {
			t.Fatal(err)
		}
		var d struct {
			Control struct {
				Mode, Target string
				Boundary     int
				Scope        []string
			}
			Tasks []struct {
				Goal, ID string
				Seq      int
			}
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
			t.Fatal(err)
		}
		if d.Control.Mode != ctl.Mode || d.Control.Target != ctl.Target {
			t.Fatal(d.Control, ctl)
		}
		for i := 1; i < len(d.Tasks); i++ {
			if d.Tasks[i-1].Seq >= d.Tasks[i].Seq {
				t.Fatal("not seq ordered", d.Tasks)
			}
		}
		boundary := 0
		scope := []string{}
		if ctl.Mode == store.ControlUntil {
			boundary = seq
			scope = []string{"a/x", "z/a", "z/b"}
			if ctl.Target == "z" {
				boundary += 2
				scope = append(scope, "z/goal-review", "z/later")
			}
		}
		if d.Control.Boundary != boundary || !reflect.DeepEqual(d.Control.Scope, scope) {
			t.Fatal(d.Control, boundary, scope)
		}
	}
}

func TestConsoleRunControlOutsideScopeStage(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"A","spec":"s","touches":["a"]},{"id":"b","title":"B","spec":"s","touches":["b"]},{"id":"c","title":"C","spec":"s","touches":["c"]}]}`)
	ctx := context.Background()
	for _, id := range []string{"a", "c"} {
		transitionTask(t, s, graph.TaskRef{GoalID: "g", ID: id}, graph.Event{Kind: graph.AttemptStarted})
	}
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlUntil, Target: "g/b"}, nil); err != nil {
		t.Fatal(err)
	}
	check := func(stage string, round int) {
		var d struct {
			Control struct {
				Mode  string
				Scope []string
			}
			Tasks []struct {
				Goal, ID, Status, Stage string
				Attempt, Round          int
			}
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
			t.Fatal(err)
		}
		if d.Control.Mode != store.ControlUntil || !reflect.DeepEqual(d.Control.Scope, []string{"g/a", "g/b"}) {
			t.Fatal("range must exclude active C", d.Control)
		}
		for _, row := range d.Tasks {
			if row.Goal == "g" && row.ID == "c" {
				if row.Status != "running" || row.Attempt != 1 || row.Stage != stage || row.Round != round {
					t.Fatalf("C stage: %+v, want %q r%d in same running attempt", row, stage, round)
				}
				return
			}
		}
		t.Fatal("C missing from snapshot")
	}
	for _, stage := range []string{"implement", "gate", "merge"} {
		id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "c", Attempt: 1, Round: 2, Stage: stage, StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		check(stage, 2)
		// A child replacement closes its open run without changing the Task's
		// running status or attempt. This is now suspended, not active outside scope.
		if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		check("", 0)
	}
	views := mustConsoleAsset(t, "views.js")
	held := consoleTextSection(t, views, "function heldRun(", "\nfunction ")
	requireConsoleText(t, held, "engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t)))")
	hint := consoleTextSection(t, views, "function taskHint(", "export function detailFacts(")
	requireConsoleSequence(t, hint, "if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감'", "if (t.status==='running') hint = `${stageName(t.stage) || '단계 대기'} · ${processText(t.attempt,t.round)}`")
	// The board keeps progress hints; the Goal table now has a status-only column.
	requireConsoleText(t, views, "const hint=taskHint(t,tasks,control,engine)", "${clipped(hint,'subtext',t.status==='blocked')}", "${badge(t.status)}")
}

func TestConsoleRunControlScript(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, js, "const HOLD_MS=600", "state.holding={button,timer:setTimeout", "},HOLD_MS)", "clearTimeout(hold.timer)", "if(!event.repeat)beginHalt(button)", "['pointerup','pointerleave','pointercancel','keyup','blur']", "event.button===0", "state.holding=null;button.classList.remove('holding');writeAction(button)")
	requireConsoleSequence(t, js, "if(!state.holding && state.engineHTML!==html)", "$('engine-actions').innerHTML=html;state.engineHTML=html;bindHalt()")
	click := consoleTextSection(t, js, "document.addEventListener('click'", "document.addEventListener('keydown'")
	requireConsoleText(t, click, "if(action.dataset.action==='run-halt'){event.preventDefault();return;}")
	if strings.Contains(js, "confirm(") {
		t.Fatal("confirmation dialog remains")
	}
	requireConsoleText(t, js, "post('/run/control',{action:action.slice(4),target:button.dataset.target||''})", "engine.pid!==pending.child", "control.mode==='stopped'", "engine.state==='running' && !engine.restarting", "action==='run-halt'?60000:30000", "긴급종료가 아직 끝나지 않았습니다 (자식 pid ${pending.child})")
	button := consoleTextSection(t, views, "function untilButton(", "export function taskRow(")
	requireConsoleSequence(t, button, "if(taskEnded(t))return '';", "aria-label=\"${label}\"")
	requireConsoleText(t, views, "t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '))", "return untilButton(t,control,engine)", "aria-pressed=\"${pressed}\"", "이 Goal까지 실행", "g.tasks.some(t=>!taskEnded(t))", "멈춤 · 시작하면 이어 감")
	requireConsoleText(t, js, "stopped?'엔진 켜기':'엔진 끄기'", "V.actionButton('UI 재시작','ui-restart'")
	requireConsoleText(t, js, "classList.toggle('in-scope'", "classList.toggle('scope-preview'", "task.seq<=state.preview")
	requireConsoleText(t, css, ".halt.holding::before{animation:halt-fill 600ms linear forwards}", "tr.in-scope", "tr.scope-preview")
}

func TestConsoleRunControlButtonWait(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	// Goal request buttons survive snapshot updates outside the header; process
	// controls now live in the engine popover.
	requireConsoleText(t, views, "actionButton('이 Goal까지 실행','run-until'")
	requireConsoleText(t, js, "stopped?'engine-start':'engine-stop'")
	wait := consoleTextSection(t, js, "function waitEngine(", "function header(")
	requireConsoleSequence(t, wait, "state.enginePending={action,target,button,sent:false", "state.engineTimer=setInterval", "if(Date.now()>=state.enginePending.until){header(state.snapshot);return;}")
	write := consoleTextSection(t, js, "async function writeAction(", "async function sendAction(")
	requireConsoleSequence(t, write, "state.writeBusy=true;button.disabled=true", "waitEngine(action,button.dataset.target||'',button)", "await sendAction(action,button)", "state.enginePending.sent=true", "await refresh(", "catch(error){if(engineAction){clearEngineWait();header(state.snapshot);}", "finally{state.writeBusy=false;button.disabled=engineAction && !!state.enginePending;")
	progress := consoleTextSection(t, js, "function engineProgress(", "function waitEngine(")
	// Both target arrival and timeout must release the exact original button,
	// not just remove the header's pending markup or stop its polling timer.
	requireConsoleSequence(t, progress, "const reached=engineReached(pending,d)", "if(!reached && Date.now()<pending.until)return;", "clearEngineWait();", "if(!reached){const message=", "toast(message,'error','engine');leaveError(message,'engine');")
	cleanup := consoleTextSection(t, js, "function clearEngineWait(", "function engineReached(")
	requireConsoleSequence(t, cleanup, "const pending=state.enginePending", "clearInterval(state.engineTimer);state.engineTimer=null;state.enginePending=null;", "if(pending?.button)pending.button.disabled=false;")
	header := consoleTextSection(t, js, "function header(", "function paintInbox(")
	requireConsoleText(t, header, "engineProgress(d)")
}
