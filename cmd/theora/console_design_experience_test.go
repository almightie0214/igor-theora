package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

// The provider is scripted, but agent parsing, execution, SQLite, HTTP, served
// modules and SSE delivery are real. Only DOM geometry and EventSource's network
// adapter are substituted; neither is evidence of browser rendering or OS IME.
func chatExperiencePage(t *testing.T, e *engine.Engine, f *streamFixture, controls map[string]chan struct{}) string {
	dir := filepath.Dir(filepath.Dir(filepath.Dir(f.file)))
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), dir, "", signals)
	c.wakeSettings = func(string) { e.Wake() }
	c.models = emptyConsoleModels
	server := httptest.NewUnstartedServer(nil)
	h := uiHandlerControl(f.reader, dir, server.Listener.Addr().String(), "", signals, c)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test/reopen" {
			if err := chatPartialProjection(r.Context(), f); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 500)
				return
			}
			_, err := w.Write([]byte(`{}`))
			if err != nil {
				t.Error(err)
			}
			return
		}
		if signal, ok := controls[r.URL.Path]; ok {
			select {
			case signal <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			_, err := w.Write([]byte(`{}`))
			if err != nil {
				t.Error(err)
			}
			return
		}
		h.ServeHTTP(w, r)
	})
	server.Start()
	t.Cleanup(server.Close)
	return designStreamDOM + chatExperienceNetwork + `
 const base=` + strconv.Quote(server.URL) + `;
 const moduleURL=s=>'data:text/javascript;base64,'+Buffer.from(s).toString('base64');
 const asset=async name=>{const r=await fetch(base+'/static/'+name);assert.equal(r.status,200);return r.text();};
 const graph=moduleURL(await asset('graph.js')),table=moduleURL(await asset('table.js'));
 const views=moduleURL((await asset('views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
 const shipped=await asset('design.js');
 const {create}=await import(moduleURL(shipped.replace("'/static/views.js'",JSON.stringify(views))));
 const css=await asset('console.css');assert.ok(css.length>1000);
 console.log('assets served and executed: design.js + views.js + graph.js; console.css fetched (not rendered)');
 const network=globalThis.fetch;
 globalThis.fetch=(path,options)=>network(new URL(path,base),options);
 let id=` + strconv.FormatInt(f.chat, 10) + `,api,reloads=0;
 const get=async path=>{const r=await fetch(path);assert.equal(r.status,200,path);return r.json();};
 const post=async(path,payload)=>{const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json',Origin:base},body:JSON.stringify(payload)});return {...await r.json(),status:r.status};};
 const signal=async path=>{assert.equal((await post(path,{})).status,200);};
 const draw=()=>api.draw(root,id,'running',()=>location.pathname==='/design/'+id);
 const open=()=>{api=create(get,post,()=>{},e=>{throw e;},async()=>{reloads++;await draw();},()=>0);location.pathname='/design/'+id;};
 const snapshot=()=>get('/api/design/'+id);
 const input=()=>document.getElementById('design-text');
 const setText=text=>{input().value=text;input().fire('input');input().oninput();};
 const send=()=>document.getElementById('design-send').onclick();
 const mode=value=>{const n=document.getElementById('design-mode');n.value=value;n.onchange();};
 const preview=()=>root.querySelectorAll('.design-stream-text').map(n=>n.textContent).join('');
 open();await draw();
 `
}

func chatPartialProjection(ctx context.Context, f *streamFixture) error {
	_, turns, err := f.reader.DesignChat(ctx, f.chat)
	if err != nil {
		return err
	}
	if len(turns) != 1 || turns[0].Answer != "" {
		return errors.New("expected channel-blocked turn without authoritative answer")
	}
	before, err := f.reader.ReadDesignStream(ctx, f.chat, f.turn, turns[0].RunID, 0)
	if err != nil {
		return err
	}
	other, err := store.Open(f.file)
	if err != nil {
		return err
	}
	after, readErr := other.ReadDesignStream(ctx, f.chat, f.turn, turns[0].RunID, 0)
	if err := errors.Join(readErr, other.Close()); err != nil {
		return err
	}
	if !before.Active || !reflect.DeepEqual(before, after) {
		return errors.New("channel-blocked stream projection changed on Open")
	}
	return nil
}

func runChatEngine(t *testing.T, e *engine.Engine) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("chat engine did not exit")
		}
	})
}

func TestDesignChatFlow(t *testing.T) {
	release, started := make(chan struct{}), make(chan struct{})
	requests := make(chan codex.Request, 8)
	e, f := newStreamEngine(t, chatFlowProvider(release, started, requests))
	page := chatExperiencePage(t, e, f, map[string]chan struct{}{"/test/release": release})
	runChatEngine(t, e)
	awaitSignal(t, started)
	runDesignJS(t, page+`
 mode('queue');setText('FIFO_AFTER_ANSWER');await send();
 let state=await snapshot();const queued=state.turns.at(-1).id;
 assert.equal(state.turns.at(-1).delivery,'queued');
 mode('steer');setText('STEER_TO_QUESTION');await send();
 state=await snapshot();const steer=state.turns.at(-1).id;
 assert.equal(state.turns.at(-1).delivery,'steer');
 assert.equal(state.turns[0].answer,'','provider still blocked');
 await signal('/test/release');
 await until(async()=>{await draw();return (await snapshot()).chat.pending_choice===steer&&!!root.querySelector('[data-choice="'+steer+'"]')&&input().disabled;},'steer question rendered and locked');
 state=await snapshot();assert.equal(state.turns[0].delivery,'steered');
 assert.equal(state.turns.find(t=>t.id===queued).run_id,0,'queue cannot run before answer');
 const card=root.querySelector('[data-choice="'+steer+'"]');assert.ok(card);
 assert.equal(input().disabled,true);assert.equal(card.querySelector('[data-choice-send]').disabled,true);
 assert.equal((await post('/design/send',{chat:id,text:'blocked old tab'})).status,409);
 const version=state.turns.find(t=>t.id===queued).edit_version;
 assert.equal((await post('/design/queue/now',{chat:id,turn:queued,edit_version:version})).status,409);
 const answer={chat:id,source_turn_id:steer,option_id:'b',request_id:'tab-a',accepts_choices:true};
 const other={...answer,request_id:'tab-b',option_id:'a'};
 const pair=await Promise.all([post('/design/choice/answer',answer),post('/design/choice/answer',other)]);
 assert.deepEqual(pair.map(r=>r.status).sort(),[200,409]);
 const winner=pair.findIndex(r=>r.status===200),accepted=pair[winner];
 assert.equal((await post('/design/choice/answer',winner===0?answer:other)).turn,accepted.turn);
 await until(async()=>{await draw();state=await snapshot();return state.turns.find(t=>t.id===queued).answer==='queue final'&&!state.chat.current_run;},'answer then FIFO completion');
 assert.equal(state.turns.filter(t=>t.kind==='answer').length,1);
 assert.equal(state.turns.find(t=>t.id===accepted.turn).answer,'answer final');
 assert.equal(state.turns.find(t=>t.id===accepted.turn).previous_turn_id,steer);
 assert.equal(state.turns.find(t=>t.id===queued).previous_turn_id,accepted.turn);
 assert.equal(state.chat.pending_choice,0);assert.equal(state.chat.pending,false);
 assert.equal(root.querySelectorAll('[data-message="'+accepted.turn+':answer"]').length,1);
 assert.doesNotMatch(root.textContent,/OBSOLETE_TERMINAL/);
 root.replaceChildren();open();await draw();assert.match(root.textContent,/queue final/);assert.equal(input().disabled,false);
 console.log('HTTP queue -> steer safe boundary -> choice -> two-tab answer -> final -> FIFO; UI reopen OK',process.version,process.platform,process.arch);
 `)
	assertChatFlowRequests(t, requests)
	assertChatReopen(t, f)
}

func chatFlowProvider(release <-chan struct{}, started chan<- struct{}, requests chan<- codex.Request) tellScript {
	n := 0 // One chat, one provider call at a time.
	return tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		requests <- req
		call := n
		n++
		text, decision := "queue final", ""
		switch call {
		case 0:
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			text = "OBSOLETE_TERMINAL"
		case 1:
			text, decision = "결정해 주세요", `,"decision":`+consoleChoiceCard
		case 2:
			text = "answer final"
		}
		encoded, _ := json.Marshal(text)
		return codex.Response{Provider: req.Provider, Model: req.Model, Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "reply-" + strconv.Itoa(call), Arguments: `{"text":` + string(encoded) + decision + `}`}}}, nil
	})
}

func assertChatFlowRequests(t *testing.T, requests <-chan codex.Request) {
	var consumed []string
	for i := 0; i < 4; i++ {
		select {
		case req := <-requests:
			data, err := json.Marshal(req.Items)
			if err != nil {
				t.Fatal(err)
			}
			consumed = append(consumed, string(data))
		case <-time.After(5 * time.Second):
			t.Fatal("missing provider input", i)
		}
	}
	if strings.Contains(consumed[1], "FIFO_AFTER_ANSWER") || strings.Contains(consumed[1], "OBSOLETE_TERMINAL") || !strings.Contains(consumed[1], "STEER_TO_QUESTION") || strings.Contains(consumed[2], "FIFO_AFTER_ANSWER") || !strings.Contains(consumed[2], "# Choice answer") || !strings.Contains(consumed[3], "FIFO_AFTER_ANSWER") {
		t.Fatal("wrong consumed provider inputs", consumed)
	}
	if len(requests) != 0 {
		t.Fatal("duplicate provider request")
	}
	t.Log("consumed provider order: original, steer (queue absent), choice answer (queue absent), FIFO")
}

func assertChatReopen(t *testing.T, f *streamFixture) {
	before, err := f.reader.DesignDeliveries(context.Background(), f.chat)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(f.file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	after, err := reopened.DesignDeliveries(context.Background(), f.chat)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("durable projection changed on Open", before, after, err)
	}
	t.Log("independent SQLite Open: complete delivery projection unchanged")
}

func TestDesignChatStreamFlow(t *testing.T) {
	next, terminal, started := make(chan struct{}), make(chan struct{}), make(chan struct{})
	e, f := newStreamEngine(t, streamProvider(next, terminal, started))
	page := chatExperiencePage(t, e, f, map[string]chan struct{}{"/test/next": next, "/test/terminal": terminal})
	runChatEngine(t, e)
	awaitSignal(t, started)
	runDesignJS(t, page+`
 await until(()=>preview().includes('observer first'),'first observer fragment');
 assert.equal((await snapshot()).turns[0].answer,'');
 const composer=input();setText('미전송 초안');input().focus();input().selectionStart=2;input().selectionEnd=4;
 await signal('/test/next');
 await until(()=>preview().includes('observer second'),'second observer fragment');
 const partial=preview();assert.equal((await snapshot()).turns[0].answer,'','terminal remains channel-blocked');
 await signal('/test/reopen');console.log('channel-blocked partial SQLite projection unchanged after independent Open');
 assert.equal(input(),composer);assert.equal(input().value,'미전송 초안');assert.equal(document.activeElement,composer);
 let source=EventSource.all.at(-1);const cursor=source.cursor;await source.reconnect();
 await until(()=>source.frames.some(f=>f.kind==='snapshot'&&f.seq===cursor),'HTTP reconnect snapshot');
 assert.equal(preview(),partial,'reconnect replaces instead of duplicating');
 const frame=source.frames.findLast(f=>f.kind==='update');assert.ok(frame,'received real SSE update before reconnect');source.dispatch(frame);source.dispatch(frame);assert.equal(preview(),partial,'duplicate seq is ignored');
 assert.doesNotMatch(root.textContent,/private credential reasoning/);
 assert.doesNotMatch(JSON.stringify(source.frames),/private credential reasoning|private raw/);
 await signal('/test/terminal');
 await until(()=>root.querySelector('[data-message="'+(source.turn)+':answer"]')?.textContent.includes('verified final'),'stored terminal replacement');
 await until(()=>reloads===1,'authoritative detail reload');
 assert.equal(source.closed,true);assert.equal(root.querySelectorAll('.design-stream').length,0);
 assert.equal(root.querySelectorAll('[data-message="'+source.turn+':answer"]').length,1);
 assert.doesNotMatch(root.querySelector('[data-message="'+source.turn+':answer"]').textContent,/observer first|observer second/);
 assert.equal(input(),composer);assert.equal(input().value,'미전송 초안');assert.equal(input().selectionStart,2);assert.equal(input().selectionEnd,4);
 const count=EventSource.all.length;await draw();assert.equal(EventSource.all.length,count,'no terminal reconnect');
 console.log('channel-blocked provider -> observer -> SQLite -> HTTP SSE -> embedded DOM: two early fragments, reconnect, duplicate filtering, one stored final, connected draft OK',process.version,process.platform,process.arch);
 `)
	assertChatReopen(t, f)
}

const chatExperienceNetwork = `
import {setTimeout as delay} from 'node:timers/promises';
const deadline=setTimeout(()=>{console.error('chat fixture exceeded 35s');process.exit(1);},35000);deadline.unref();
const until=async(fn,label)=>{const end=Date.now()+20000;while(!await fn()){assert.ok(Date.now()<end,'waiting for '+label);await delay(10);}};
Element.prototype.before=function(...nodes){const parent=this.parent;for(const node of nodes){node.remove();const i=parent.children.indexOf(this);node.parent=parent;parent.children.splice(i,0,node);}};
// Browser-free adapter: parse actual HTTP/SSE frames without manufacturing events.
globalThis.EventSource=class {
 static all=[];
 constructor(url){this.url=url;this.turn=Number(new URL(url,'http://fixture').searchParams.get('turn'));this.listeners={};this.frames=[];this.cursor=0;this.closed=false;EventSource.all.push(this);this.connect();}
 addEventListener(kind,fn){this.listeners[kind]=fn;}
 dispatch(frame){this.listeners[frame.kind]?.({lastEventId:String(frame.seq),data:frame.data});}
 async connect(){
  const abort=this.abort=new AbortController();this.readyState=0;
  try{
   const r=await fetch(this.url,{signal:abort.signal,headers:this.cursor?{'Last-Event-ID':String(this.cursor)}:{}});assert.equal(r.status,200);
   this.readyState=1;this.onopen?.();let pending='';const decoder=new TextDecoder();
   for await(const chunk of r.body){pending+=decoder.decode(chunk,{stream:true});let end;
    while((end=pending.indexOf('\n\n'))>=0){const raw=pending.slice(0,end);pending=pending.slice(end+2);
     const lines=raw.split('\n'),kind=lines.find(s=>s.startsWith('event: '))?.slice(7);if(!kind)continue;
     const frame={kind,seq:Number(lines.find(s=>s.startsWith('id: '))?.slice(4)),data:lines.find(s=>s.startsWith('data: '))?.slice(6)};
     this.cursor=frame.seq;this.frames.push(frame);this.dispatch(frame);if(this.closed)return;
    }
   }
  }catch(e){if(!abort.signal.aborted)throw e;}
 }
 close(){this.closed=true;this.readyState=2;this.abort.abort();}
 async reconnect(){this.abort.abort();this.readyState=0;this.onerror?.();this.connect();}
};
`
