package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Packet fixtures need actual execution links, rather than run-less UI replies.
func seedDesignPosition(t *testing.T, f *fixture, turn store.DesignTurn) int64 {
	delivery := readDesignDelivery(t, f, turn)
	stage := "design"
	if turn.Kind == "review" {
		stage = "design_review"
	}
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: stage, Round: 1, BaseCommit: f.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, delivery.EditVersion, run, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err = f.db.FinishRun(f.ctx, run, "succeeded", "", "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return run
}

func queueRequests(t *testing.T, f *fixture) <-chan codex.Request {
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		call := toolCall("reply", map[string]any{"text": "new answer"})
		call.CallID = fmt.Sprintf("reply-%s", req.RunID)
		r := response(call)
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	return requests
}

func waitingDesign(t *testing.T, f *fixture, chat int64, text string, files []store.DesignAttachment) store.DesignTurn {
	return queueDesignInput(t, f, chat, store.DesignTurnInput{Text: text, Mode: "queue", RequestID: text, Attachments: files})
}

func readDesignDelivery(t *testing.T, f *fixture, turn store.DesignTurn) store.DesignDelivery {
	rows, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == turn.ID {
			return row
		}
	}
	t.Fatal("delivery absent", turn)
	return store.DesignDelivery{}
}

func promoteDesign(t *testing.T, f *fixture, turn store.DesignTurn) {
	delivery := readDesignDelivery(t, f, turn)
	if _, err := f.db.PromoteDesignQueue(f.ctx, turn.ChatID, turn.ID, delivery.EditVersion, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkDesignPredecessor(t *testing.T, f *fixture, turn store.DesignTurn, previous int64) {
	row := readDesignDelivery(t, f, turn)
	if row.PreviousTurnID == nil || *row.PreviousTurnID != previous || row.Answer == "" || row.RunID == 0 {
		t.Fatal("wrong execution link or missing answer", row, previous)
	}
}

func TestDesignerQueueOrder(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := queueRequests(t, f)
	first := queueDesign(t, f, 0, "first executed")
	older := waitingDesign(t, f, first.ChatID, "older queued", nil)
	newer := waitingDesign(t, f, first.ChatID, "newer promoted", nil)
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	readDesignRequest(t, requests)
	// The newer creation is explicitly promoted ahead of the FIFO head.
	promoteDesign(t, f, newer)
	f.tick()
	finishDesigner(t, f)
	newer = readDesignTurn(t, f, newer)
	checkDesignPredecessor(t, f, newer, first.ID)
	req := readDesignRequest(t, requests)
	if strings.Contains(briefJSON(req.Items), older.Text) {
		t.Fatal("unexecuted queue input leaked into continuation")
	}
	f.tick()
	finishDesigner(t, f)
	older = readDesignTurn(t, f, older)
	checkDesignPredecessor(t, f, older, newer.ID)
	events, err := f.db.Events(f.ctx, older.RunID)
	if err != nil || continuedNote(events) != newer.RunID {
		t.Fatal("continued creation predecessor instead of execution predecessor", continuedNote(events), newer.RunID, err, f.log.String())
	}
	last := readDesignRequest(t, requests)
	requireText(t, last.Items[len(last.Items)-1].Text, "# Turn", "## Message\n"+older.Text)
}

func TestDesignerQueueStop(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{"stop", "failure"} {
		for _, explicit := range []string{"send", "promote"} {
			t.Run(ending+"/"+explicit, func(t *testing.T) {
				t.Parallel()
				f := newDesignFixture(t, nil)
				entered := make(chan struct{})
				finish := make(chan struct{})
				f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
					close(entered)
					select {
					case <-ctx.Done():
						return codex.Response{}, ctx.Err()
					case <-finish:
						return codex.Response{}, &agent.RunError{Failure: "internal_error", Cause: errors.New("failed input")}
					}
				})
				first := queueDesign(t, f, 0, "active")
				f.tick()
				<-entered
				queued := waitingDesign(t, f, first.ChatID, "waiting after end", nil)
				steer := queueDesignInput(t, f, first.ChatID, store.DesignTurnInput{Text: "unconsumed steer", Mode: "steer", RequestID: "steer"})
				if ending == "stop" {
					if err := f.db.StopDesignTurn(f.ctx, first.ChatID, first.ID, f.clock.Now()); err != nil {
						t.Fatal(err)
					}
					f.tick()
				} else {
					close(finish)
				}
				finishDesigner(t, f)
				assertWaitingDesign(t, f, queued, steer)
				reopenDesignQueue(t, f)
				assertWaitingDesign(t, f, queued, steer)
				requests := queueRequests(t, f)
				next := queued
				if explicit == "send" {
					next = queueDesign(t, f, first.ChatID, "explicit send")
				} else {
					promoteDesign(t, f, queued)
				}
				f.tick()
				finishDesigner(t, f)
				readDesignRequest(t, requests)
				checkDesignPredecessor(t, f, next, first.ID)
				if explicit == "send" && readDesignTurn(t, f, queued).RunID != 0 {
					t.Fatal("old queue ran before explicit input")
				}
			})
		}
	}
}

func assertWaitingDesign(t *testing.T, f *fixture, turns ...store.DesignTurn) {
	before := f.provider.requestCount()
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.requestCount() != before || len(f.e.designers) != 0 {
		t.Fatal("queue automatically dispatched after stop/failure")
	}
	for _, turn := range turns {
		row := readDesignDelivery(t, f, turn)
		if row.RunID != 0 || row.Delivery != "queued" || row.Error != "" || row.Answer != "" || row.PreviousTurnID != nil {
			t.Fatal("accepted queue was lost or executed", row)
		}
	}
}

func TestDesignerQueueAttachments(t *testing.T) {
	t.Parallel()
	for _, fresh := range []bool{false, true} {
		t.Run(briefJSON(fresh), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			first := queueDesign(t, f, 0, "root executed")
			files := []store.DesignAttachment{{Name: "hidden.txt", Mime: "text/plain", Data: []byte("hidden attachment body")}, {Name: "hidden.png", Mime: "image/png", Data: designPNG(t, 0, 9)}}
			waitingDesign(t, f, first.ChatID, "hidden unsent input", files)
			cancelled := waitingDesign(t, f, first.ChatID, "cancelled input", files)
			if _, err := f.db.CancelDesignQueue(f.ctx, first.ChatID, cancelled.ID, 0, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			current := waitingDesign(t, f, first.ChatID, "visible current input", []store.DesignAttachment{{Name: "visible.txt", Mime: "text/plain", Data: []byte("visible attachment body")}, {Name: "visible.png", Mime: "image/png", Data: designPNG(t, 0, 8)}})
			requests := queueRequests(t, f)
			f.tick()
			finishDesigner(t, f)
			readDesignRequest(t, requests)
			if fresh {
				first = readDesignTurn(t, f, first)
				// Use an oversized protected prior so the continuation cannot fit.
				designEvent(t, f, first.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: strings.Repeat("x", 400001)}}})
			}
			promoteDesign(t, f, current)
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			text := briefJSON(req.Items)
			for _, absent := range []string{"hidden unsent input", "cancelled input", "hidden.txt", "hidden.png", "hidden attachment body"} {
				if strings.Contains(text, absent) {
					t.Fatalf("%q leaked into provider request", absent)
				}
			}
			last := req.Items[len(req.Items)-1]
			requireText(t, last.Text, "visible current input", "visible attachment body")
			images := 0
			for _, item := range req.Items {
				images += len(item.Images)
			}
			if images != 1 || len(last.Images) != 1 || string(last.Images[0].Data) != string(designPNG(t, 0, 8)) {
				t.Fatal("unexecuted image included or current image lost")
			}
			if fresh && len(req.Items) != 1 || !fresh && !strings.HasPrefix(last.Text, "# Turn\n") {
				t.Fatal("wrong fresh/continued request path")
			}
			checkDesignPredecessor(t, f, current, first.ID)
		})
	}
}

func TestDesignerQueueClaimRace(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := make(chan codex.Request, 2)
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		close(entered)
		select {
		case <-release:
			r := response(toolCall("reply", map[string]any{"text": "claimed once"}))
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	turn := queueDesign(t, f, 0, "accepted once")
	engines := []*Engine{f.e, New(f.deps)}
	start, results := make(chan struct{}), make(chan error, 2)
	for _, e := range engines {
		go func(e *Engine) {
			<-start
			results <- e.startDesignTurn(f.ctx, turn)
		}(e)
	}
	close(start)
	for range engines {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if len(engines[0].designers)+len(engines[1].designers) != 1 {
		t.Fatal("two dispatchers acquired one chat")
	}
	for _, e := range engines {
		if len(e.designers) != 0 {
			f.e = e
		}
	}
	awaitSignal(t, entered)
	req := readDesignRequest(t, requests)
	requireText(t, req.Items[0].Text, "# Message\naccepted once")
	release <- struct{}{}
	finishDesigner(t, f)
	if f.provider.requestCount() != 1 || len(requests) != 0 {
		t.Fatal("accepted input was dispatched twice")
	}
	row := readDesignDelivery(t, f, turn)
	if row.EditVersion != 1 || row.PreviousTurnID != nil || row.Answer != "claimed once" {
		t.Fatal("duplicate claim changed durable input", row)
	}
}

func TestDesignerQueueAttachmentOrder(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := queueRequests(t, f)
	root := queueDesign(t, f, 0, "root")
	older := waitingDesign(t, f, root.ChatID, "created earlier", []store.DesignAttachment{{Name: "current.txt", Mime: "text/plain", Data: []byte(strings.Repeat("current ", 5000))}})
	newer := waitingDesign(t, f, root.ChatID, "executed earlier", []store.DesignAttachment{{Name: "previous.txt", Mime: "text/plain", Data: []byte(strings.Repeat("previous ", 4444))}})
	f.tick()
	finishDesigner(t, f)
	readDesignRequest(t, requests)
	promoteDesign(t, f, newer)
	f.tick()
	finishDesigner(t, f)
	readDesignRequest(t, requests)
	newer = readDesignTurn(t, f, newer)
	designEvent(t, f, newer.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: strings.Repeat("x", 400001)}}})
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	if len(req.Items) != 1 {
		t.Fatal("expected fresh packet")
	}
	packet := req.Items[0].Text
	requireText(t, packet, "created earlier", "executed earlier", "previous.txt (본문은 이번 요청에 없음)", "current.txt\n```\n"+strings.Repeat("current ", 5000))
	if strings.Contains(packet, strings.Repeat("previous ", 4444)) {
		t.Fatal("attachment budget favored creation id over actual execution order")
	}
	checkDesignPredecessor(t, f, older, newer.ID)
}

func reopenDesignQueue(t *testing.T, f *fixture) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.e = New(f.deps)
	if err = f.e.resetDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDesignerQueueClosedRestart(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := queueRequests(t, f)
	root := queueDesign(t, f, 0, "completed predecessor")
	f.tick()
	finishDesigner(t, f)
	readDesignRequest(t, requests)
	turn := queueDesign(t, f, root.ChatID, "interrupted input")
	entered := make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	turn = readDesignTurn(t, f, turn)
	queued := waitingDesign(t, f, root.ChatID, "queued after interruption", nil)
	steer := queueDesignInput(t, f, root.ChatID, store.DesignTurnInput{Text: "steer after interruption", Mode: "steer", RequestID: "restart-steer"})
	// Gracefully stop the worker: the run closes before the database is reopened.
	f.e.designers[turn.ChatID].cancel()
	finishDesigner(t, f)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.ID != turn.RunID || run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatal("worker did not close interrupted run", run, err)
	}
	reopenDesignQueue(t, f)
	row := readDesignDelivery(t, f, turn)
	if row.Delivery != "ready" || row.RunID != turn.RunID || row.PreviousTurnID == nil || *row.PreviousTurnID != root.ID {
		t.Fatal("unexpected reopened execution snapshot", row)
	}
	requests = queueRequests(t, f)
	f.tick()
	finishDesigner(t, f)
	checkDesignPredecessor(t, f, turn, root.ID)
	if readDesignTurn(t, f, turn).RunID == turn.RunID || readDesignTurn(t, f, steer).RunID != 0 {
		t.Fatal("steer overtook the interrupted input or old run was reused")
	}
	req := readDesignRequest(t, requests)
	requireText(t, req.Items[len(req.Items)-1].Text, "interrupted input")
	if strings.Contains(briefJSON(req.Items), steer.Text) || strings.Contains(briefJSON(req.Items), queued.Text) {
		t.Fatal("waiting inputs reached interrupted input's new run")
	}
	f.tick()
	finishDesigner(t, f)
	checkDesignPredecessor(t, f, steer, turn.ID)
	readDesignRequest(t, requests)
	steer = readDesignTurn(t, f, steer)
	// Check the final tail and fresh history, not merely the first retry's answer.
	designEvent(t, f, steer.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: strings.Repeat("x", 400001)}}})
	f.tick()
	finishDesigner(t, f)
	checkDesignPredecessor(t, f, queued, steer.ID)
	req = readDesignRequest(t, requests)
	if len(req.Items) != 1 {
		t.Fatal("expected fresh history after restart")
	}
	requireText(t, req.Items[0].Text, root.Text, "\n"+turn.Text+"\n", "\n"+steer.Text+"\n", queued.Text)
	if strings.Index(req.Items[0].Text, "\n"+turn.Text+"\n") > strings.Index(req.Items[0].Text, "\n"+steer.Text+"\n") {
		t.Fatal("fresh history is not in execution order")
	}
}

func TestDesignerQueueProviderRestart(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "retry provider input")
			queued := waitingDesign(t, f, turn.ChatID, "paused queued input", nil)
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				if kind == graph.ProviderUnavailable {
					return codex.Response{}, codex.ErrProviderUnavailable
				}
				return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
			})
			f.tick()
			finishDesigner(t, f)
			turn = readDesignTurn(t, f, turn)
			run, err := f.db.LastRun(f.ctx, designRef(), "design")
			if err != nil || run.Status != "failed" || run.Failure != kind || turn.Answer != "" || turn.Error != "" {
				t.Fatal("wrong provider failure boundary", run, turn, err)
			}
			reopenDesignQueue(t, f)
			row := readDesignDelivery(t, f, turn)
			pending, err := f.db.PendingDesignTurn(f.ctx)
			if err != nil || row.Delivery != "ready" || pending == nil || pending.ID != turn.ID {
				t.Fatal("reopen stranded an accepted provider retry", row, pending, err)
			}
			requests := queueRequests(t, f)
			f.tick()
			finishDesigner(t, f)
			row = readDesignDelivery(t, f, turn)
			if row.RunID == turn.RunID || row.Answer == "" || row.PreviousTurnID != nil {
				t.Fatal("retry lost the original execution position", row)
			}
			req := readDesignRequest(t, requests)
			requireText(t, req.Items[0].Text, "# Message\n"+turn.Text)
			if strings.Contains(briefJSON(req.Items), queued.Text) {
				t.Fatal("paused queue leaked into retry")
			}
			assertWaitingDesign(t, f, queued)
			promoteDesign(t, f, queued)
			f.tick()
			finishDesigner(t, f)
			checkDesignPredecessor(t, f, queued, turn.ID)
			req = readDesignRequest(t, requests)
			requireText(t, req.Items[len(req.Items)-1].Text, queued.Text)
		})
	}
}

func TestDesignerQueueRestart(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := queueRequests(t, f)
	root := queueDesign(t, f, 0, "completed predecessor")
	f.tick()
	finishDesigner(t, f)
	readDesignRequest(t, requests)
	firstInput := store.DesignTurnInput{Text: "interrupted accepted input", RequestID: "accepted-first"}
	first := queueDesignInput(t, f, root.ChatID, firstInput)
	queued := waitingDesign(t, f, first.ChatID, "accepted queued input", nil)
	// Cut off after durable claim, before the worker's first request.
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: 1, BaseCommit: f.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ClaimDesignQueue(f.ctx, first.ChatID, first.ID, 0, run, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	reopenDesignQueue(t, f)
	again, err := f.db.AcceptDesignTurn(f.ctx, first.ChatID, firstInput, f.clock.Now())
	if err != nil || again.ID != first.ID || again.PreviousTurnID == nil || *again.PreviousTurnID != root.ID {
		t.Fatal("restart changed admission or predecessor", again, err)
	}
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	checkDesignPredecessor(t, f, first, root.ID)
	if first.RunID == run || first.Answer == "" {
		t.Fatal("restart lost or duplicated claimed input", first)
	}
	readDesignRequest(t, requests)
	f.tick()
	finishDesigner(t, f)
	readDesignRequest(t, requests)
	checkDesignPredecessor(t, f, queued, first.ID)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 4 || runs[1].Status != "interrupted" || runs[1].Failure != graph.Interrupted {
		t.Fatal(runs, err)
	}
}
