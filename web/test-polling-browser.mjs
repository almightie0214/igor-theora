import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Real shell/controllers/transport calls, deterministic browser timers, fixture
// owner responses. Count actual fetch invocations, excluding connection reads.
export async function testPollingBrowser(evaluate, command, scratch) {
  await evaluate(`(async () => {
    sessionStorage.clear(); localStorage.clear();
    window.poll = { now:0, timers:new Map(), next:0, calls:[], hidden:false, active:false, preparing:false, fail:false, holds:new Map(), inflight:{}, maximum:{}, streams:0, aborted:0 };
    Object.defineProperty(document, 'hidden', { configurable:true, get:() => poll.hidden });
    window.setTimeout = (fn, delay=0, ...args) => { const id=++poll.next; poll.timers.set(id,{fn:()=>fn(...args),at:poll.now+delay}); return id; };
    window.setInterval = (fn, delay=0) => { const id=++poll.next; poll.timers.set(id,{fn,at:poll.now+delay,interval:delay}); return id; };
    window.clearTimeout = window.clearInterval = id => poll.timers.delete(id);
    poll.flush = async () => { for(let i=0;i<60;i++) await Promise.resolve(); };
    poll.tick = async ms => {
      const end=poll.now+ms; await poll.flush();
      for(let count=0;;count++) {
        if(count>10000) throw Error('timer loop');
        const next=[...poll.timers].filter(([,t])=>t.at<=end).sort((a,b)=>a[1].at-b[1].at||a[0]-b[0])[0];
        if(!next) break;
        const [id,t]=next; poll.now=t.at; if(t.interval)t.at+=t.interval;else poll.timers.delete(id);
        t.fn(); await poll.flush();
      }
      poll.now=end; await poll.flush();
    };
    poll.visibility = hidden => { poll.hidden=hidden; document.dispatchEvent(new Event('visibilitychange')); };
    poll.count = () => Object.fromEntries([...new Set(poll.calls.map(c=>c.route))].sort().map(route=>[route,poll.calls.filter(c=>c.route===route).length]));
    poll.bundle={Project:'project',ID:'goal',Key:'G',Objective:'Polling fixture',Graph:{ID:'graph',Revision:1},Edges:[],Tasks:['A','B'].map(ID=>({ID,Key:ID,Objective:ID,Workflow:{WorkflowRun:ID+'-workflow',Units:[{ID:ID+'-unit',Key:'Implement'}],Required:[ID+'-unit']}}))};
    poll.target=(Kind,Task='')=>({Kind,Project:'project',...(Kind!=='project'?{Goal:'goal'}:{}),...(Task?{Task}:{})});
    window.fetch = async (route, options) => {
      const body=JSON.parse(options.body); poll.calls.push({route,body,at:poll.now});
      poll.inflight[route]=(poll.inflight[route]||0)+1; poll.maximum[route]=Math.max(poll.maximum[route]||0,poll.inflight[route]);
      try {
        if(poll.holds.has(route))await poll.holds.get(route);
        if(poll.fail)throw Error('offline');
        let value={};
        if(route==='/api/flow/tasks/query')value={Project:'project',Goals:[{Bundle:poll.bundle,State:'active',Tasks:{A:poll.active?'running':'registered',B:'registered'}}]};
        if(route==='/api/execution/control/query')value={Project:'project',ScopeRevision:0,Pause:{Project:'project',Revision:0,Paused:false},Targets:[poll.target('project'),poll.target('task','A'),poll.target('task','B')].map(Target=>({Target,Action:poll.active?'stop':poll.preparing?'none':'start',Reason:poll.active?'running':poll.preparing?'preparing':'scope_required',Shape:{Selected:poll.active||poll.preparing,Active:poll.active,Completed:false,Lifecycle:poll.active?'running':'registered',Reason:poll.preparing?'execution_preparing':'scope_required'},Local:{State:poll.confirming?'termination_unknown':poll.active?'running':'idle'}}))};
        if(route==='/api/development/query')value={Active:poll.active?1:0,Reason:'waiting',LastError:'',LastRun:'',AdmissionError:''};
        if(route==='/api/studio/accounts/query')value={Project:'project',Accounts:[]};
        if(route==='/api/execution/query')value={Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:poll.bundle},Units:{}},Runs:[]}},Studio:{Status:'ok',Data:{Runs:[]}}};
        if(route==='/api/run/logs/query')value={Scope:'scope',CoveredThrough:'0',ReadyThrough:'0',Pages:[],Replay:{Batches:[]}};
        if(route==='/api/run/logs/stream'){
          poll.streams++;
          const stream=new ReadableStream({start(controller){options.signal.addEventListener('abort',()=>{poll.aborted++;controller.close();},{once:true});}});
          return new Response(stream,{headers:{'Content-Type':'text/event-stream'}});
        }
        if(route==='/api/execution/control/preview')value={Target:poll.target(body.Kind,body.Task),Mode:body.Mode,HoldGeneration:0,ScopeRevision:0,Graphs:[{Goal:'goal',Graph:poll.bundle.Graph}],Digest:Array(32).fill(1)};
        if(route==='/api/execution/control/start'){
          if(poll.loseStart)throw Error('receipt lost');
          poll.active=true; value={CommandID:body.CommandID,Target:poll.target(body.Kind,body.Task),Mode:body.Mode};
        }
        return {ok:true,json:async()=>structuredClone(value)};
      } finally { poll.inflight[route]--; }
    };
    const {mountShell}=await import('/shell.js'),{mountTasks}=await import('/tasks.js');
    poll.shell=mountShell(document.querySelector('#app')); mountTasks(poll.shell);
    document.querySelector('#task-project').value='project'; document.querySelector('#task-bearer').value='fixture';document.querySelector('[data-connect]').requestSubmit();
    await poll.flush(); await poll.tick(0); poll.calls=[];
  })()`);
  const measure = async (name, setup='') => {
    const counts = await evaluate(`(async()=>{${setup};await poll.flush();await poll.tick(0);poll.calls=[];await poll.tick(60000);return poll.count();})()`);
    return [name, counts];
  };
  const results = Object.fromEntries([
    await measure('visibleIdle'),
    await measure('detailIdle', `document.querySelector('[data-task=A] [data-task-detail]').click();document.querySelector('#run-tab-1').click()`),
    await measure('background', 'poll.visibility(true)'),
    await measure('closedDetail', `poll.visibility(false);document.querySelector('[data-close-detail]').click()`),
    await measure('settings', `poll.shell.navigate('settings')`),
    await measure('active', `poll.shell.navigate('work');poll.active=true;window.dispatchEvent(new Event('theora-owner-change'))`),
  ]);
  const baseline = !!process.env.POLLING_BASELINE;
  await writeFile(path.join(scratch, baseline?'polling-baseline.json':'polling-after.json'), JSON.stringify(results,null,2)+'\n');
  console.log('Polling request counts / 60 virtual seconds:', JSON.stringify(results));
  if(baseline)return;
  assert.deepEqual(results.visibleIdle, {'/api/development/query':2,'/api/execution/control/query':2,'/api/flow/tasks/query':2,'/api/studio/accounts/query':1});
  assert.equal(results.detailIdle['/api/execution/query'],2);
  assert.deepEqual(results.background,{});
  assert.equal(results.closedDetail['/api/execution/query']||0,0);
  assert.deepEqual(results.settings,{'/api/studio/accounts/query':1});
  assert.equal(results.active['/api/execution/control/query'],20);
  // Return from a hidden/off-page view and simultaneous wakeups coalesce.
  const act = expression => evaluate(`(async()=>{${expression}})()`);
  const count = route => evaluate(`poll.calls.filter(c=>c.route===${JSON.stringify(route)}).length`);
  const control='/api/execution/control/query', tasks='/api/flow/tasks/query', detail='/api/execution/query';
  await act(`poll.active=false;window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);poll.calls=[];
    window.dispatchEvent(new Event('focus'));poll.visibility(false);window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0)`);
  assert.equal(await count(control),1,'focus, visibility and owner events share one observation');
  await act(`window.dispatchEvent(new Event('focus'));poll.shell.navigate('settings');await poll.tick(0);poll.calls=[];poll.shell.navigate('work');await poll.tick(0)`);
  assert.equal(await count(control),1,'navigation cannot strand a cancelled queued refresh');

  // External starts and metadata without an event remain bounded by idle poll.
  await act(`window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);poll.calls=[];await poll.tick(1);poll.externalAt=poll.now;poll.active=true;await poll.tick(29998)`);
  assert.equal(await count(control),0);
  await act('await poll.tick(1)');
  assert.equal(await count(control),1);
  assert.equal(await evaluate(`poll.calls.find(c=>c.route==='/api/execution/control/query').at-poll.externalAt`),29999);
  assert.equal(await evaluate(`document.querySelector('[data-running-count]').textContent`),'2');
  await act('poll.calls=[];await poll.tick(3000)');
  assert.equal(await count(control),1,'observed external activity switches to 3 seconds');
  await act(`poll.active=false;poll.preparing=true;window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);poll.calls=[];await poll.tick(3000)`);
  assert.equal(await count(control),1,'preparation is fast even before a Run is active');
  await act(`poll.preparing=false;poll.confirming=true;window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);poll.calls=[];await poll.tick(3000)`);
  assert.equal(await count(control),1,'local termination confirmation keeps fast cadence');
  await evaluate('poll.confirming=false');
  await act(`poll.preparing=false;window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);poll.calls=[];
    await poll.tick(1);poll.bundle.Objective='External metadata';await poll.tick(29999)`);
  assert.match(await evaluate(`document.querySelector('[data-goals]').textContent`),/External metadata/);

  // Lost Start receipt remains pending; polling never automatically replays it.
  await act(`poll.loseStart=true;poll.calls=[];document.querySelector('[data-scope-control=project] [data-scope-start]').click();await poll.tick(0)`);
  assert.equal(await count(control),1,'local command completion immediately observes the owner');
  await act('await poll.tick(6000)');
  assert.equal(await count(control),3,'pending command keeps fast cadence');
  assert.equal(await count('/api/execution/control/start'),1,'pending reads never replay commands');
  await act(`poll.loseStart=false;document.querySelector('[data-scope-control=project] [data-scope-retry]').click();await poll.tick(0)`);
  const starts=await evaluate(`poll.calls.filter(c=>c.route==='/api/execution/control/start').map(c=>c.body)`);
  assert.equal(starts.length,2); assert.deepEqual(starts[0],starts[1],'explicit retry preserves exact command, CAS and preview digest');
  assert.equal(await evaluate(`!!document.querySelector('[data-scope-control=project] [data-scope-stop]')`),true,'normal Start receipt presents Stop');

  // Slow polls never overlap; a wakeup during one produces one follow-up read.
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${control}',new Promise(resolve=>poll.release=resolve));
    window.dispatchEvent(new Event('focus'));await poll.tick(0);window.dispatchEvent(new Event('focus'));window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(9000)`);
  assert.equal(await count(control),1);
  assert.equal(await count(tasks),1);
  await act(`poll.holds.delete('${control}');poll.release();await poll.tick(0)`);
  assert.equal(await count(control),2);
  assert.equal(await evaluate(`poll.maximum['${control}']`),1);
  await act(`poll.fail=true;window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await evaluate(`document.querySelector('.freshness').hidden`),false,'failed observation is stale');
  await act(`poll.fail=false;window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await evaluate(`document.querySelector('.freshness').hidden`),true,'subsequent observation recovers');

  // A closed, off-page or background detail owns no timer/stream. Replacement
  // disposes the preceding reader; reopening obtains a fresh snapshot/stream.
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();document.querySelector('#run-tab-1').click();await poll.tick(0);poll.calls=[];await poll.tick(6000)`);
  assert.equal(await count(detail),2,'active detail cadence is 3 seconds');
  assert.equal(await evaluate('poll.streams-poll.aborted'),1);
  await act(`document.querySelector('[data-close-detail]').click();poll.calls=[];await poll.tick(6000)`);
  assert.equal(await count(detail),0);assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();await poll.tick(0)`);
  assert.equal(await evaluate('poll.streams-poll.aborted'),1);
  await act(`document.querySelector('[data-task=B] [data-task-detail]').click();document.querySelector('#run-tab-1').click();await poll.tick(0)`);
  assert.equal(await evaluate('poll.streams-poll.aborted'),1,'replacement keeps exactly one live stream');
  await act(`poll.shell.navigate('history');poll.calls=[];await poll.tick(6000)`);
  assert.equal(await count(detail),0); assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act(`poll.shell.navigate('work');await poll.tick(0);poll.visibility(true);poll.calls=[];await poll.tick(60000)`);
  assert.deepEqual(await evaluate('poll.count()'),{});assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act(`poll.visibility(false);window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(detail),1); assert.equal(await count(control),1);assert.equal(await evaluate('poll.streams-poll.aborted'),1);

  // Workspace cadence updates must preserve the detail's queued tab-0 read.
  await act(`document.querySelector('#run-tab-0').click();await poll.tick(0);poll.calls=[];
    window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(detail),1,'workspace cadence update preserves a queued overview-tab refresh');
  await act(`poll.calls=[];document.querySelector('#run-tab-1').click();await poll.tick(0);await poll.tick(3000)`);
  assert.equal(await count(detail),2,'a later tab action and timer still refresh after the overview interleaving');
  await act(`document.querySelector('#run-tab-0').click();poll.visibility(true);await poll.tick(0);poll.calls=[];
    poll.visibility(false);window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(detail),1,'hiding cancels the queued read cleanly so visibility can resume it');
  await act(`document.querySelector('#run-tab-1').click();await poll.tick(0)`);

  // BFCache freezes the page without disposing it. Restore and simultaneous
  // browser wakeups must coalesce, then leave actions and periodic reads alive.
  await act(`window.dispatchEvent(new PageTransitionEvent('pagehide',{persisted:true}));poll.calls=[];
    window.dispatchEvent(new Event('focus'));window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(60000)`);
  assert.equal(await count(control),0);assert.equal(await count(tasks),0);assert.equal(await count(detail),0);
  assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act('poll.calls=[]');
  await act(`window.dispatchEvent(new PageTransitionEvent('pageshow',{persisted:true}));
    poll.visibility(false);window.dispatchEvent(new Event('focus'));window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0)`);
  assert.equal(await count(control),1,'BFCache restore resumes one workspace refresh');
  assert.equal(await count(detail),1,'BFCache restore resumes one detail refresh');
  assert.equal(await evaluate('poll.streams-poll.aborted'),1,'BFCache restore reopens the stream');
  await act(`poll.calls=[];document.querySelector('#run-tab-0').click();await poll.tick(0);
    document.querySelector('#run-tab-1').click();await poll.tick(0);await poll.tick(3000)`);
  assert.equal(await count(control),1,'workspace timer remains active after restore');
  assert.equal(await count(detail),3,'detail actions and timer remain active after restore');

  // Metadata invalidation during slow detail reads is queued, never concurrent.
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${detail}',new Promise(resolve=>poll.release=resolve));
    window.dispatchEvent(new Event('focus'));await poll.tick(0);poll.bundle.Objective='Changed during query';
    window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(0);await poll.tick(6000)`);
  assert.equal(await count(detail),1);assert.equal(await evaluate(`poll.maximum['${detail}']`),1);
  await act(`poll.holds.delete('${detail}');poll.release();await poll.tick(0)`);
  assert.equal(await count(detail),2);assert.equal(await evaluate(`poll.maximum['${detail}']`),1);
  // A late response after disposal must not reopen the old reader.
  await act(`poll.holds.set('${detail}',new Promise(resolve=>poll.release=resolve));window.dispatchEvent(new Event('focus'));await poll.tick(0);
    document.querySelector('[data-close-detail]').click();poll.beforeStreams=poll.streams;poll.holds.delete('${detail}');poll.release();await poll.tick(0)`);
  assert.equal(await evaluate('poll.streams'),await evaluate('poll.beforeStreams'));assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();await poll.tick(0);
    window.dispatchEvent(new PageTransitionEvent('pagehide',{persisted:false}));poll.calls=[];
    window.dispatchEvent(new PageTransitionEvent('pageshow',{persisted:true}));poll.visibility(false);
    window.dispatchEvent(new Event('focus'));window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(60000)`);
  assert.equal(await count(control),0); assert.equal(await count(detail),0);assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  console.log('Polling lifecycle: external bound 29,999 ms; preparation/pending/active 3,000 ms; coalescing, failure recovery, exact Start replay, tab-0 queue, BFCache restore, disposal and stream checks passed.');

}
