package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Use the actual HTTP terminal writer, not a detail DTO disguised as SSE.
// Include an older steered turn and a versioned queued input in every snapshot.
func designTerminalAssets(t *testing.T, stopped bool) string {
	f := newStreamFixture(t)
	ctx, at := context.Background(), time.Now()
	active, err := f.writer.AcceptDesignTurn(ctx, f.chat, store.DesignTurnInput{Text: "direction", Mode: "steer", RequestID: "direction"}, at)
	if err != nil {
		t.Fatal(err)
	}
	meta := store.DesignTurnMeta{AnsweredModel: "codex/actual", ContextUsed: 150, ContextWindow: 1000}
	if err := f.writer.AnswerDesignTurn(ctx, f.turn, f.run, "ignored", meta, at); !errors.Is(err, store.ErrDesignSteered) {
		t.Fatal(err)
	}
	if err := f.writer.FinishRun(ctx, f.run, "succeeded", "", "{}", store.Usage{Input: 120, CachedInput: 30, Output: 9}, at); err != nil {
		t.Fatal(err)
	}
	f.turn = active.ID
	f.run, err = f.writer.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.writer.ClaimDesignQueue(ctx, f.chat, f.turn, 0, f.run, at); err != nil {
		t.Fatal(err)
	}
	queued, err := f.writer.AcceptDesignTurn(ctx, f.chat, store.DesignTurnInput{Text: "queue", Mode: "queue", RequestID: "queue"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.writer.EditDesignQueue(ctx, f.chat, queued.ID, 0, store.DesignTurnInput{Text: "edited queue"}, at); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/design/%d", f.chat)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = strings.TrimPrefix(f.server.URL, "http://")
		f.server.Config.Handler.ServeHTTP(w, r)
	})
	initial := designRead(t, h, path)
	if stopped {
		err = f.writer.StopDesignTurn(ctx, f.chat, f.turn, at)
	} else {
		err = f.writer.AnswerDesignTurn(ctx, f.turn, f.run, "stored final", meta, at)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := f.writer.FinishRun(ctx, f.run, "succeeded", "", "{}", store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
	_, reader := f.open(t, "")
	frame := readStreamFrame(t, reader)
	if frame.event != "terminal" {
		t.Fatal(frame)
	}
	assets, err := json.Marshal(map[string]any{"initial": initial, "terminal": json.RawMessage(frame.data), "final": designRead(t, h, path), "turn": f.turn, "queued": queued.ID})
	if err != nil {
		t.Fatal(err)
	}
	return string(assets)
}

func TestConsoleDesignTerminalDetail(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		t.Run(fmt.Sprint("stopped=", stopped), func(t *testing.T) {
			assets := designTerminalAssets(t, stopped)
			script := strings.Replace(designStreamScript(t), "return structuredClone(detail);", "if(readWait)return readWait;return structuredClone(detail);", 1)
			script = strings.Replace(script, "e=>{throw e;}", "e=>{failures.push(e.message);}", 1)
			for _, failed := range []bool{false, true} {
				runDesignJS(t, "let readWait=null;const failures=[];\n"+script+`
const assets=`+assets+`, failed=`+strconv.FormatBool(failed)+`;
detail=assets.initial;location.pathname='/design/'+detail.chat.id;
await draw();const source=EventSource.all.at(-1);
const queue=()=>root.querySelector('[data-queue="'+assets.queued+'"]');
const queueNode=queue(),heading=root.querySelector('.design-heading').innerHTML;
const old=detail.turns.find(t=>t.delivery==='steered');assert.ok(old);
const oldAnswer=root.querySelector('[data-message="'+old.id+':answer"]');
assert.ok(oldAnswer.querySelector('.muted'),'steered is a status, not a successful answer');
assert.equal(assets.terminal.chat.queue_paused,undefined);
assert.equal(assets.terminal.chat.uncached,undefined);
assert.equal(assets.terminal.turns.find(t=>t.id===assets.queued).delivery,undefined);
assert.equal(detail.turns.find(t=>t.id===assets.queued).edit_version,1);
assert.equal(queue().querySelectorAll('button').length,3);
let resolveRead,rejectRead;readWait=new Promise((resolve,reject)=>{resolveRead=resolve;rejectRead=reject;});
source.emit('terminal',1,assets.terminal);await tick();
assert.equal(source.closed,true);assert.equal(reloads,1);
assert.ok(queue()===queueNode,'partial terminal must not replace queue controls');
assert.equal(root.querySelector('.design-heading').innerHTML,heading,'usage/context retained during GET');
assert.ok(root.querySelector('[data-message="'+old.id+':answer"]')===oldAnswer);
assert.equal(root.querySelector('[data-message="'+assets.queued+':answer"]').querySelector('[data-progress]'),null,'unexecuted queue never becomes Stop target');
assert.match(status(),/저장 상태 확인/);
if(failed){
 rejectRead(Error('detail unavailable'));await tick();await tick();
 assert.deepEqual(failures,['detail unavailable']);
 assert.ok(queue()===queueNode);assert.equal(root.querySelector('.design-heading').innerHTML,heading);
 assert.match(status(),/새로고침/,'failed full read is visible without publishing partial metadata');
 source.emit('terminal',1,assets.terminal);assert.equal(reloads,1);
 // A subsequent successful detail read is the sole final state replacement.
 readWait=null;detail=assets.final;await draw();
}else{
 detail=assets.final;resolveRead(structuredClone(detail));await tick();await tick();
 assert.deepEqual(failures,[]);
}
assert.equal(root.querySelectorAll('.design-stream').length,0);
assert.equal(queue().querySelectorAll('button').length,3);
assert.ok(root.querySelector('[data-message="'+old.id+':answer"]').querySelector('.muted'));
assert.equal(document.getElementById('design-send').getAttribute('aria-label'),'보내기 (Ctrl+Enter)');
assert.equal(document.getElementById('design-stop').hidden,true,'queue is not an active generation');
assert.equal(queue().textContent.includes('자동 전송 정지'),`+strconv.FormatBool(stopped)+`,'rendered queue pause comes from full detail');
assert.match(root.querySelector('.design-chat-stats').textContent,/입력 120/);
assert.match(document.getElementById('design-context').textContent,/150 \/ 1.0k/);
queue().querySelector('[data-queue-action="cancel"]').onclick();await tick();
assert.deepEqual(posts.at(-1),{path:'/design/queue/cancel',payload:{chat:detail.chat.id,turn:assets.queued,edit_version:1}},'queue action consumes the retained full edit version');
console.log('HTTP terminal: delayed/failed GET retains queue/version, steered status, usage/context; successful GET publishes full state',process.version,process.platform,process.arch);
}`)
			}
		})
	}
}
