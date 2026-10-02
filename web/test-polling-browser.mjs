import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { testMetadataConsumersBrowser } from './test-metadata-consumers-browser.mjs';

// Real shell/controllers/transport calls, deterministic browser timers, fixture
// owner responses. Count actual fetch invocations, excluding connection reads.
export async function testPollingBrowser(evaluate, command, scratch) {
  await evaluate(`(async () => {
    sessionStorage.clear(); localStorage.clear();
    sessionStorage.setItem('theora.recovery:'+JSON.stringify(['navigation','tab']), JSON.stringify({page:'settings',section:'accounts'}));
    window.poll = { now:0, timers:new Map(), next:0, calls:[], hidden:false, active:false, preparing:false, fail:false, holds:new Map(), inflight:{}, maximum:{}, streams:0, aborted:0, metadataStreams:0, metadataAborted:0, autoReady:false, policy:{Provider:'openai',Revision:1,Mode:'continuity'}, accounts:[] };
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
    poll.emit = (type='changed',scopes=['flow','crew','studio','accounts','rotation','session']) => poll.metadata.enqueue(new TextEncoder().encode('event: '+type+'\\ndata: '+JSON.stringify(type==='changed'?{Scopes:scopes}:{})+'\\n\\n'));
    poll.bundle={Project:'project',ID:'goal',Key:'G',Objective:'Polling fixture',Graph:{ID:'graph',Revision:1},Edges:[],Tasks:['A','B'].map(ID=>({ID,Key:ID,Objective:ID,Workflow:{WorkflowRun:ID+'-workflow',Units:[{ID:ID+'-unit',Key:'Implement'}],Required:[ID+'-unit']}}))};
    poll.target=(Kind,Task='')=>({Kind,Project:'project',...(Kind!=='project'?{Goal:'goal'}:{}),...(Task?{Task}:{})});
    window.fetch = async (route, options) => {
      const body=JSON.parse(options.body); poll.calls.push({route,body,at:poll.now,auth:options.headers.Authorization});
      if(route==='/api/project/changes/stream'){
        if(poll.deny)return new Response('',{status:403});
        poll.metadataStreams++;
        return new Response(new ReadableStream({start(c){poll.metadata=c; if(poll.autoReady)poll.emit('ready'); options.signal.addEventListener('abort',()=>{poll.metadataAborted++;try{c.close();}catch{}},{once:true});}}),{headers:{'Content-Type':'text/event-stream'}});
      }
      poll.inflight[route]=(poll.inflight[route]||0)+1; poll.maximum[route]=Math.max(poll.maximum[route]||0,poll.inflight[route]);
      const capturedBundle=structuredClone(poll.bundle), capturedAccounts=structuredClone(poll.accounts);
      try {
        if(poll.holds.has(route))await poll.holds.get(route);
        if(poll.fail || poll.failRoute===route || poll.failOnce===route){poll.failOnce='';throw Error('offline');}
        if(poll.bodyFailureRoute===route)return {ok:true,json:async()=>{throw ['AbortError','TimeoutError'].includes(poll.bodyFailureKind)?new DOMException('body failure',poll.bodyFailureKind):new window[poll.bodyFailureKind]('body failure');}};
        if(poll.httpRoute===route)return {ok:false,status:poll.httpStatus,json:async()=>({})};
        let value={};
        if(route==='/api/flow/tasks/query')value={Project:'project',Goals:[{Bundle:capturedBundle,State:'active',Tasks:{A:poll.taskState||(poll.active?'running':'registered'),B:'registered'}}]};
        if(route==='/api/execution/control/query')value={Project:'project',ScopeRevision:0,Pause:{Project:'project',Revision:0,Paused:false},Targets:[poll.target('project'),poll.target('task','A'),poll.target('task','B')].map(Target=>({Target,Graphs:[{Goal:'goal',Graph:capturedBundle.Graph}],Action:poll.active?'stop':poll.preparing?'none':'start',Reason:poll.active?'running':poll.preparing?'preparing':'scope_required',Shape:{Selected:poll.active||poll.preparing,Active:poll.active,Completed:false,Lifecycle:poll.active?'running':'registered',Reason:poll.preparing?'execution_preparing':'scope_required'},Local:{State:poll.confirming?'termination_unknown':poll.active?'running':'idle'}}))};
        if(route==='/api/development/query')value={Active:poll.active?1:0,Reason:'waiting',LastError:'',LastRun:'',AdmissionError:''};
        if(route==='/api/studio/accounts/query')value={Project:'project',Accounts:capturedAccounts};
        if(route==='/api/settings/query')value={Project:'project'};
        if(route==='/api/studio/rotation/query')value=poll.policy;
        if(route==='/api/resources/query')value={Project:'project',Studio:{Status:'ok',Data:{Entries:[],Next:0,More:false}}};
        if(route==='/api/execution/query')value={Cursor:{Project:'project',Goal:body.Goal},Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:capturedBundle},Units:{}},Runs:poll.historyRuns||[]}},Studio:{Status:'ok',Data:{Runs:[]}}};
        if(route===poll.partialRoute)value.Flow={Status:'query_failed',Retryable:poll.partialRetryable,Stale:true};
        if(route==='/api/run/logs/query')value={Scope:'scope',CoveredThrough:'0',ReadyThrough:'0',Pages:[],Replay:{Batches:[]}};
        if(route==='/api/task/requirements/query')value={Project:body.Project,Goal:body.Goal,Task:body.Task,Original:'',Effective:'',RequirementsRevision:1,Graph:capturedBundle.Graph,Amendments:[]};
        if(route==='/api/task/messages/query')value={Project:body.Project,Goal:body.Goal,Task:body.Task,Entries:poll.inputReceipt?[poll.inputReceipt]:[],Candidates:[],Next:1,More:false};
        if(route==='/api/task/messages/submit'){poll.inputReceipt={...body,Sequence:1,State:'waiting'};value=poll.inputReceipt;}
        if(route==='/api/run/logs/stream'){
          poll.streams++;
          const stream=new ReadableStream({start(controller){poll.logs=controller;options.signal.addEventListener('abort',()=>{poll.aborted++;controller.close();},{once:true});}});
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
    await poll.flush(); await poll.tick(0);
  })()`);
  const act = expression => evaluate(`(async()=>{${expression}})()`);
  const count = route => evaluate(`poll.calls.filter(c=>c.route===${JSON.stringify(route)}).length`);
  const control='/api/execution/control/query', tasks='/api/flow/tasks/query', detail='/api/execution/query', stream='/api/project/changes/stream';
  assert.deepEqual(await evaluate('poll.count()'),{[stream]:1},'no canonical request before ready');
  assert.equal(await evaluate(`document.querySelector('.app-shell').dataset.pageCurrent`),'settings','restores Settings before connecting');
  await act(`window.dispatchEvent(new Event('focus'));poll.shell.settings('accounts');await poll.tick(60000)`);
  assert.equal(await count(tasks),0,'focus and navigation cannot bypass ready');
  await act(`poll.autoReady=true;poll.emit('ready');await poll.tick(0)`);
  assert.equal(await evaluate(`document.querySelector('[data-summary-refresh]').disabled`),false,'ready initializes the sidebar on restored Settings');
  assert.equal(await evaluate(`document.querySelector('[data-summary-status]').textContent`),'사용할 수 있는 연결 계정이 없습니다.');
  await act(`poll.shell.navigate('work');await poll.tick(0)`);
  assert.equal(await count(tasks),1);
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();document.querySelector('#run-tab-1').click();await poll.tick(0);
    const b=document.querySelector('.task-input-composer textarea');b.value='자동 접수 상태';b.dispatchEvent(new Event('input'));document.querySelector('.task-input-composer form').requestSubmit();await poll.tick(0);
    poll.calls=[];poll.inputReceipt.State='invocation_received';poll.inputReceipt.Invocation='invocation';poll.emit('changed',['studio']);await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('.task-input-composer [role=status]').textContent`),/호출 입력에 포함/,'Studio metadata updates receipt without manual refresh');
  assert.equal(await count('/api/task/messages/query'),1,'one metadata refresh owns one messages read');
  assert.equal(await count('/api/task/messages/submit'),0,'receipt refresh never resends input');
  await act(`poll.failOnce='/api/task/messages/query';poll.emit('changed',['studio']);await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('[data-input-query-error]').textContent`),/재접속 확인 필요/);
  await act('await poll.tick(1000)');
  assert.match(await evaluate(`document.querySelector('.task-input-composer [role=status]').textContent`),/호출 입력에 포함/,'existing snapshot recovery restores input status');
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('/api/task/messages/query',new Promise(resolve=>poll.release=resolve));
    poll.emit('changed',['studio']);await poll.tick(0);for(let i=0;i<5;i++)poll.emit('changed',['studio']);await poll.tick(0);
    poll.holds.delete('/api/task/messages/query');poll.release();await poll.tick(0)`);
  assert.equal(await count('/api/task/messages/query'),2,'one queued follow-up consumes receipt invalidations');
  assert.equal(await evaluate(`poll.maximum['/api/task/messages/query']`),1,'input receipt queries never overlap');
  await act(`poll.calls=[];poll.visibility(true);await poll.tick(60000)`);
  assert.equal(await count('/api/task/messages/query'),0,'hidden detail suspends input reads');
  await act(`poll.visibility(false);await poll.tick(0);document.querySelector('[data-close-detail]').click();poll.inputReceipt=null;poll.calls=[];poll.emit('changed',['studio']);await poll.tick(0)`);
  assert.equal(await count('/api/task/messages/query'),0,'closed detail has no input reads');
  console.log('PASS: Task input subscription receipt updates, transient query recovery, single-flight reads and hidden/closed lifecycle');
  const measure = async (name, setup='') => {
    const counts = await act(`${setup};await poll.flush();await poll.tick(0);poll.calls=[];await poll.tick(60000);return poll.count();`);
    return [name, counts];
  };
  const results = Object.fromEntries([
    await measure('visibleIdle'),
    await measure('detailIdle', `document.querySelector('[data-task=A] [data-task-detail]').click();document.querySelector('#run-tab-1').click()`),
    await measure('background', 'poll.visibility(true)'),
    await measure('closedDetail', `poll.visibility(false);document.querySelector('[data-close-detail]').click()`),
    await measure('settings', `poll.shell.navigate('settings')`),
    await measure('active', `poll.shell.navigate('work');poll.active=true;poll.emit()`),
  ]);
  await writeFile(path.join(scratch,'subscription-after.json'), JSON.stringify(results,null,2)+'\n');
  console.log('Subscription request counts / 60 virtual seconds:', JSON.stringify(results));
  for(const [name,counts] of Object.entries(results))assert.deepEqual(counts,{},name+' has no steady metadata query or reconnect');
  // Sustained categorized writes refresh only their consumers, and categories
  // arriving during a read are unioned into the existing follow-up queue.
  await act(`poll.calls=[];for(let i=0;i<30;i++){poll.emit('changed',['studio']);await poll.tick(200)}`);
  assert.equal(await count(control),30);
  for (const route of [tasks,'/api/studio/accounts/query','/api/development/query']) assert.equal(await count(route),0,'studio must not invalidate '+route);
  await act(`poll.calls=[];for(let i=0;i<12;i++){poll.emit('changed',['session']);await poll.tick(200)}`);
  assert.deepEqual(await evaluate('poll.count()'),{'/api/development/query':12},'session observations do not change execution owner projections');
  await act(`poll.calls=[];poll.emit('changed',['accounts']);await poll.tick(0)`);
  assert.deepEqual(await evaluate('poll.count()'),{'/api/studio/accounts/query':1});
  await act(`poll.calls=[];poll.holds.set('${control}',new Promise(resolve=>poll.release=resolve));poll.emit('changed',['studio']);await poll.tick(0);
    poll.emit('changed',['accounts']);poll.emit('changed',['flow']);await poll.tick(0);
    poll.holds.delete('${control}');poll.release();await poll.tick(0)`);
  assert.equal(await count(tasks),1,'queued Flow category survives Studio read');
  assert.equal(await count('/api/studio/accounts/query'),1,'queued account category survives Flow merge');
  assert.equal(await count(control),2);
  // A missed snapshot self-recovers even when the healthy stream stays silent.
  await act(`poll.calls=[];poll.failOnce='${tasks}';poll.bundle.Objective='Recovered without notification';poll.emit();await poll.tick(0)`);
  assert.equal(await count(tasks),1);
  assert.equal(await evaluate(`document.querySelector('.freshness').hidden`),false,'failure is visible during backoff');
  await act('await poll.tick(999)');
  assert.equal(await count(tasks),1,'first retry waits one second');
  await act('await poll.tick(1)');
  assert.equal(await count(tasks),2,'transient failure retries without another dirty or focus');
  assert.match(await evaluate('document.querySelector("[data-goals]").textContent'),/Recovered without notification/);
  assert.equal(await evaluate(`document.querySelector('.freshness').hidden`),true);
  await act('poll.calls=[];await poll.tick(60000)');
  assert.deepEqual(await evaluate('poll.count()'),{},'recovery returns to zero idle reads');
  await act(`window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  await act(`poll.calls=[];poll.failOnce='/api/studio/accounts/query';poll.emit('changed',['accounts']);await poll.tick(0);
    await poll.tick(500);poll.emit('changed',['studio']);await poll.tick(0)`);
  assert.equal(await count('/api/studio/accounts/query'),1,'unrelated category leaves failed account read pending');
  await act('await poll.tick(500)');
  assert.equal(await count('/api/studio/accounts/query'),2,'unrelated category preserves account recovery');
  for (let cycle=0;cycle<4;cycle++) {
    await act(`poll.calls=[];poll.failOnce='/api/studio/accounts/query';poll.emit('changed',['accounts']);await poll.tick(1000)`);
    assert.equal(await count('/api/studio/accounts/query'),2,'each new scoped wake replenishes recovery budget');
  }
  await act(`poll.calls=[];poll.failRoute='${tasks}';poll.emit();await poll.tick(60000)`);
  assert.deepEqual(await evaluate(`poll.calls.filter(c=>c.route==='${tasks}').map(c=>c.at-poll.calls.find(c=>c.route==='${tasks}').at)`),[0,1000,3000,7000],'persistent failures stop after three backoff retries');
  await act(`poll.failRoute='';poll.emit();await poll.tick(0)`);
  for (const status of [400,401,403,408,429]) {
    await act(`poll.calls=[];poll.httpRoute='${tasks}';poll.httpStatus=${status};poll.emit();await poll.tick(60000)`);
    assert.equal(await count(tasks),1,`HTTP ${status} is not automatically retried`);
  }
  await act(`poll.httpStatus=503;poll.calls=[];poll.emit();await poll.tick(0);poll.httpRoute='';await poll.tick(1000)`);
  assert.equal(await count(tasks),2,'HTTP 503 recovers automatically');
  for (const kind of ['TypeError','TimeoutError','AbortError','SyntaxError']) {
    await act(`poll.calls=[];poll.bodyFailureRoute='${tasks}';poll.bodyFailureKind='${kind}';poll.emit();await poll.tick(0);
      poll.bodyFailureRoute='';await poll.tick(1000)`);
    assert.equal(await count(tasks),kind==='SyntaxError'?1:2,kind+' body failure classification');
  }
  await act(`poll.calls=[];poll.maximum={};poll.failOnce='${tasks}';poll.emit();await poll.tick(0);
    poll.holds.set('${tasks}',new Promise(resolve=>poll.release=resolve));await poll.tick(1000);
    for(let i=0;i<20;i++)poll.emit();await poll.tick(10000)`);
  assert.equal(await count(tasks),2,'dirty notifications during a slow retry remain queued');
  await act(`poll.holds.delete('${tasks}');poll.release();await poll.tick(0)`);
  assert.equal(await count(tasks),3,'one follow-up read consumes queued invalidations');
  assert.equal(await evaluate(`poll.maximum['${tasks}']`),1,'retry never overlaps the existing read');
  // Each lifecycle stop invalidates both pending backoff and late read failures.
  for (const [name, stop, resume] of [
    ['hidden', 'poll.visibility(true)', 'poll.visibility(false)'],
    ['pagehide', "window.dispatchEvent(new PageTransitionEvent('pagehide',{persisted:true}))", "window.dispatchEvent(new PageTransitionEvent('pageshow',{persisted:true}))"],
    ['detached', "poll.taskRoot=document.querySelector('.task-browser');poll.taskParent=poll.taskRoot.parentNode;poll.taskRoot.remove()", 'poll.taskParent.append(poll.taskRoot);window.dispatchEvent(new Event("focus"))'],
    ['disconnect', 'poll.autoReady=false;poll.metadata.close();await poll.tick(0)', "poll.autoReady=true;poll.emit('ready')"],
  ]) {
    await act(`poll.failOnce='${tasks}';poll.emit();await poll.tick(0);${stop};poll.calls=[];await poll.tick(60000)`);
    assert.equal(await count(tasks),0,name+' cancels pending snapshot retry');
    await act(`${resume};await poll.tick(0)`);
    await act(`poll.calls=[];poll.holds.set('${tasks}',new Promise(resolve=>poll.release=resolve));poll.emit();await poll.tick(0);
      ${stop};poll.failOnce='${tasks}';poll.holds.delete('${tasks}');poll.release();await poll.tick(60000)`);
    assert.equal(await count(tasks),1,name+' late failure cannot schedule a retry');
    await act(`${resume};await poll.tick(0)`);
  }
  await act(`poll.failOnce='${tasks}';poll.emit();await poll.tick(0);poll.autoReady=false;
    document.querySelector('#task-bearer').value='retry-renewed';document.querySelector('[data-connect]').requestSubmit();poll.calls=[];await poll.tick(60000)`);
  assert.equal(await count(tasks),0,'auth replacement cancels pending retry');
  await act(`poll.autoReady=true;poll.emit('ready');await poll.tick(0)`);
  await act(`poll.active=false;poll.emit();await poll.tick(0);poll.calls=[];
    window.dispatchEvent(new Event('focus'));poll.visibility(false);for(let i=0;i<50;i++)poll.emit();await poll.tick(0)`);
  assert.equal(await count(control),1,'event burst and local wakeups coalesce');
  await act(`poll.calls=[];poll.bundle.Objective='External metadata';poll.active=true;poll.emit();await poll.tick(0)`);
  assert.equal(await count(tasks),1);assert.equal(await evaluate(`document.querySelector('[data-running-count]').textContent`),'2');
  assert.match(await evaluate('document.querySelector("[data-goals]").textContent'),/External metadata/);
  await act(`poll.active=false;poll.emit();await poll.tick(0);poll.calls=[]`);
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${tasks}',new Promise(resolve=>poll.release=resolve));
    poll.emit();await poll.tick(0);poll.bundle.Objective='Latest during slow snapshot';for(let i=0;i<20;i++)poll.emit();await poll.tick(0)`);
  assert.equal(await count(tasks),1);
  await act(`poll.holds.delete('${tasks}');poll.release();await poll.tick(0)`);
  assert.equal(await count(tasks),2);assert.equal(await evaluate(`poll.maximum['${tasks}']`),1);
  assert.match(await evaluate('document.querySelector("[data-goals]").textContent'),/Latest during slow snapshot/);
  await act(`poll.shell.navigate('settings');poll.shell.settings('rotation');await poll.tick(0);poll.calls=[];
    document.querySelector('#rotation-mode').value='sequential';document.querySelector('#rotation-mode').dispatchEvent(new Event('input'));
    poll.policy={Provider:'openai',Revision:2,Mode:'continuity'};poll.emit();await poll.tick(0)`);
  assert.equal(await count('/api/studio/rotation/query'),1,'external settings commit reloads visible settings');
  assert.equal(await evaluate(`document.querySelector('#rotation-mode').value`),'sequential','dirty draft retained');
  assert.match(await evaluate(`document.querySelector('[data-rotation-draft]').textContent`),/충돌/);
  await act(`poll.calls=[];poll.emit('changed',['studio']);await poll.tick(0)`);
  assert.equal(await count('/api/resources/query'),1,'execution usage refreshes visible rotation history');
  assert.equal(await count('/api/studio/accounts/query'),0);
  assert.equal(await evaluate(`document.querySelector('#rotation-mode').value`),'sequential','execution refresh retains rotation draft');
  await act(`document.querySelector('[data-rotation-reset]').click();poll.calls=[];poll.policy={Provider:'openai',Revision:3,Mode:'sequential'};poll.emit();await poll.tick(0)`);
  assert.equal(await evaluate(`document.querySelector('#rotation-mode').value`),'sequential','unedited settings follow other window');
  await act(`poll.shell.settings('accounts');await poll.tick(0);poll.accounts=[{ID:'account',Revision:1,Name:'External account',Provider:'openai',Auth:'ready',Active:true}];poll.emit();await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('#account-choice').textContent`),/External account/);
  assert.match(await evaluate(`document.querySelector('[data-summary-accounts]').textContent`),/External account/);
  await testMetadataConsumersBrowser({evaluate,act,count});
  await act(`poll.accounts[0].Name='Visible external rename';poll.emit();await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('[data-summary-accounts]').textContent`),/Visible external rename/,'settings notifications refresh the sidebar');
  await act(`poll.calls=[];poll.visibility(true);poll.accounts[0].Name='Hidden external rename';await poll.tick(60000)`);
  assert.deepEqual(await evaluate('poll.count()'),{});
  await act(`poll.visibility(false);await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('#account-choice').textContent`),/Hidden external rename/);
  assert.match(await evaluate(`document.querySelector('[data-summary-accounts]').textContent`),/Hidden external rename/);
  await act(`poll.accounts[0].Active=false;poll.emit();await poll.tick(0)`);
  assert.equal(await evaluate(`document.querySelectorAll('[data-summary-accounts] [data-account-id]').length`),0,'disabled account leaves the sidebar while Settings stays open');
  assert.equal(await evaluate(`document.querySelector('[data-summary-status]').textContent`),'사용할 수 있는 연결 계정이 없습니다.');

  // A successful history query cannot make a retained failed task snapshot current.
  await act(`poll.taskState='completed';poll.historyRuns=[{Task:'A',WorkUnit:'A-unit',WorkflowRun:'A-workflow',Run:'run-A',State:'succeeded'}];
    poll.shell.navigate('history');await poll.tick(0);document.querySelector('[data-history-goal]').value='goal';
    document.querySelector('[data-history-goal]').dispatchEvent(new Event('change'));poll.emit();await poll.tick(0)`);
  const currentTaskState = () => evaluate(`document.querySelector('[data-history-runs] tbody tr td:nth-child(3)').textContent`);
  assert.match(await currentTaskState(),/현재 owner 결과/);
  await act(`poll.calls=[];poll.taskState='running';poll.failRoute='${tasks}';poll.emit();await poll.tick(0)`);
  assert.equal(await count(detail),1,'history execution query succeeds after task-list failure');
  assert.equal(await currentTaskState(),'현재 작업 상태 미확인','stale task lifecycle is never presented as current');
  await act(`poll.failRoute='';poll.emit();await poll.tick(0)`);
  assert.match(await currentTaskState(),/실행 중/,'automatic history recovers current lifecycle after the task-list read succeeds');
  await act(`poll.failRoute='${tasks}';document.querySelector('[data-history-refresh]').click();await poll.tick(0)`);
  assert.equal(await currentTaskState(),'현재 작업 상태 미확인','explicit history refresh still prepares task freshness');
  await act(`poll.failRoute='';poll.taskState='';poll.historyRuns=[];
    document.querySelector('[data-history-goal]').value='';document.querySelector('[data-history-goal]').dispatchEvent(new Event('change'))`);
  await act(`poll.shell.navigate('work');await poll.tick(0);poll.calls=[]`);
  // Lost Start receipt remains pending; notifications never automatically replay it.
  await act(`poll.loseStart=true;poll.calls=[];document.querySelector('[data-scope-control=project] [data-scope-start]').click();await poll.tick(0)`);
  assert.equal(await count(control),2,'Start checks latest owner before sending and observes local command completion');
  await act('poll.emit();await poll.tick(0);await poll.tick(60000)');
  assert.equal(await count(control),3,'pending receipt remains pending across notifications');
  assert.equal(await count('/api/execution/control/start'),1,'pending reads never replay commands');
  await act(`poll.loseStart=false;document.querySelector('[data-scope-control=project] [data-scope-retry]').click();await poll.tick(0)`);
  const starts=await evaluate(`poll.calls.filter(c=>c.route==='/api/execution/control/start').map(c=>c.body)`);
  assert.equal(starts.length,2); assert.deepEqual(starts[0],starts[1],'explicit retry preserves exact command, CAS and preview digest');
  assert.equal(await evaluate(`!!document.querySelector('[data-scope-control=project] [data-scope-stop]')`),true,'normal Start receipt presents Stop');

  // Slow snapshots never overlap; a wakeup during one produces one follow-up read.
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${control}',new Promise(resolve=>poll.release=resolve));
    window.dispatchEvent(new Event('focus'));await poll.tick(0);poll.emit();poll.emit();await poll.tick(9000)`);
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
  assert.equal(await count(detail),0,'active detail never polls');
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

  // Detail failures use their controller's lifetime; log snapshots keep their own protocol.
  await act(`poll.calls=[];poll.partialRoute='${detail}';poll.partialRetryable=true;poll.emit();await poll.tick(0)`);
  assert.match(await evaluate(`document.querySelector('[data-run-status]').textContent`),/조회 실패/);
  await act(`poll.partialRoute='';await poll.tick(1000)`);
  assert.equal(await count(detail),2,'retryable partial owner projection recovers without another event');
  assert.equal(await evaluate(`document.querySelector('[data-run-status]').hidden`),true);
  await act(`poll.calls=[];poll.partialRoute='${detail}';poll.partialRetryable=true;poll.emit();await poll.tick(60000)`);
  assert.equal(await count(detail),4,'successful sibling reads do not replenish partial-failure retry budget');
  assert.match(await evaluate(`document.querySelector('[data-run-status]').textContent`),/다시 조회할 수 있습니다/,'exhausted retry budget does not promise another automatic read');
  await act(`poll.calls=[];poll.partialRoute='${detail}';poll.partialRetryable=false;poll.emit();await poll.tick(60000)`);
  assert.equal(await count(detail),1,'non-retryable partial owner projection is not retried');
  await act(`poll.partialRoute='';poll.emit();await poll.tick(0);poll.calls=[];
    poll.failOnce='${detail}';poll.emit();await poll.tick(0);document.querySelector('[data-close-detail]').click();await poll.tick(60000)`);
  assert.equal(await count(detail),1,'closing a detail cancels its pending retry');
  assert.equal(await count(tasks),1,'disposed detail retry cannot wake the workspace');
  await act(`document.querySelector('[data-task=B] [data-task-detail]').click();await poll.tick(0);
    poll.calls=[];poll.holds.set('${detail}',new Promise(resolve=>poll.release=resolve));poll.emit();await poll.tick(0);
    document.querySelector('[data-close-detail]').click();poll.failOnce='${detail}';poll.holds.delete('${detail}');poll.release();await poll.tick(60000)`);
  assert.equal(await count(detail),1,'disposed detail late failure cannot schedule a retry');
  assert.equal(await count(tasks),1);
  await act(`document.querySelector('[data-task=B] [data-task-detail]').click();await poll.tick(0)`);

  // Workspace refreshes must preserve the detail's queued tab-0 read.
  await act(`document.querySelector('#run-tab-0').click();await poll.tick(0);poll.calls=[];
    window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(detail),1,'workspace subscription preserves a queued overview-tab refresh');
  await act(`poll.calls=[];document.querySelector('#run-tab-1').click();await poll.tick(0);await poll.tick(3000)`);
  assert.equal(await count(detail),1,'a later tab action still refreshes after the overview interleaving');
  await act(`document.querySelector('#run-tab-0').click();poll.visibility(true);await poll.tick(0);poll.calls=[];
    poll.visibility(false);window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(detail),1,'hiding cancels the queued read cleanly so visibility can resume it');
  await act(`document.querySelector('#run-tab-1').click();await poll.tick(0)`);

  // BFCache freezes the page without disposing it. Restore and simultaneous
  // browser wakeups must coalesce, then leave actions and subscription reads alive.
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
  assert.equal(await count(control),0,'workspace never polls after restore');
  assert.equal(await count(detail),2,'detail actions remain active after restore');

  // Metadata invalidation during slow detail reads is queued, never concurrent.
  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${detail}',new Promise(resolve=>poll.release=resolve));
    window.dispatchEvent(new Event('focus'));await poll.tick(0);poll.bundle.Objective='Changed during query';
    poll.emit();await poll.tick(0);await poll.tick(6000)`);
  assert.equal(await count(detail),1);assert.equal(await evaluate(`poll.maximum['${detail}']`),1);
  await act(`poll.holds.delete('${detail}');poll.release();await poll.tick(0)`);
  assert.equal(await count(detail),2);assert.equal(await evaluate(`poll.maximum['${detail}']`),1);
  // A late response after disposal must not reopen the old reader.
  await act(`poll.holds.set('${detail}',new Promise(resolve=>poll.release=resolve));window.dispatchEvent(new Event('focus'));await poll.tick(0);
    document.querySelector('[data-close-detail]').click();poll.beforeStreams=poll.streams;poll.holds.delete('${detail}');poll.release();await poll.tick(0)`);
  assert.equal(await evaluate('poll.streams'),await evaluate('poll.beforeStreams'));assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();await poll.tick(0);poll.calls=[];
    poll.logs.enqueue(new TextEncoder().encode('event: batch\\ndata: '+JSON.stringify({Cursor:'1.'+'a'.repeat(43),Batch:{Sequence:'1',RecordedAt:'2026-10-02T00:00:00Z',Run:'agent-A',Dispatch:'dispatch-A',Target:'item',TargetID:'item-A',Constituents:['fragment-A'],Observations:[{constituent:'fragment-A',invocation:'invocation-A',sequence:0,target:'item',target_id:'item-A',kind:'text_append',text:'Live log fragment'}]}})+'\\n\\n'));await poll.tick(0)`);
  assert.equal(await count(control),0);assert.equal(await count(detail),0,'log delivery does not invalidate metadata');
  await act(`poll.autoReady=false;poll.metadata.close();await poll.tick(1000);poll.calls=[];window.dispatchEvent(new Event('focus'));await poll.tick(0)`);
  assert.equal(await count(tasks),0,'reconnect waits for subscription registration');
  await act(`poll.emit('ready');await poll.tick(0)`);
  assert.equal(await count(tasks),1);assert.equal(await count(detail),1,'reconnect ready reloads selected detail');
  await act(`poll.autoReady=true;poll.deny=true;poll.metadata.close();await poll.tick(1000);poll.calls=[];await poll.tick(60000)`);
  assert.deepEqual(await evaluate('poll.count()'),{},'authorization failure stops automatic retries');
  await act(`poll.deny=false;poll.calls=[];document.querySelector('#task-project').value='project';document.querySelector('#task-bearer').value='renewed';document.querySelector('[data-connect]').requestSubmit();await poll.tick(0)`);
  assert.equal(await count(tasks),1);assert.equal(await evaluate(`poll.calls.find(c=>c.route==='${stream}').auth`),'Bearer renewed');
  assert.equal(await evaluate('poll.streams-poll.aborted'),1,'renewal leaves one detail stream');
  await act(`poll.calls=[];poll.holds.set('${tasks}',new Promise(resolve=>poll.release=resolve));poll.emit();await poll.tick(0);
    poll.autoReady=false;document.querySelector('#task-project').value='project';document.querySelector('#task-bearer').value='inflight-renewed';document.querySelector('[data-connect]').requestSubmit();await poll.tick(0);
    poll.bundle.Objective='Renewed latest snapshot';poll.failOnce='${tasks}';poll.holds.delete('${tasks}');poll.release();await poll.tick(0)`);
  assert.equal(await count(tasks),1,'auth renewal cannot query before replacement ready');
  await act(`poll.emit('ready');await poll.tick(0)`);
  assert.equal(await count(tasks),2,'auth renewal retains fresh read after old inflight completion');
  assert.match(await evaluate('document.querySelector("[data-goals]").textContent'),/Renewed latest snapshot/);
  assert.equal(await evaluate(`poll.calls.filter(c=>c.route==='${tasks}').at(-1).auth`),'Bearer inflight-renewed');
  await act('poll.calls=[];await poll.tick(60000)');
  assert.deepEqual(await evaluate('poll.count()'),{},'late old-auth failure cannot schedule retry in the new session');
  await act(`document.querySelector('[data-task=A] [data-task-detail]').click();await poll.tick(0);
    poll.failOnce='${tasks}';poll.emit();await poll.tick(0);
    window.dispatchEvent(new PageTransitionEvent('pagehide',{persisted:false}));poll.calls=[];
    window.dispatchEvent(new PageTransitionEvent('pageshow',{persisted:true}));poll.visibility(false);
    window.dispatchEvent(new Event('focus'));window.dispatchEvent(new Event('theora-owner-change'));await poll.tick(60000)`);
  assert.equal(await count(control),0); assert.equal(await count(detail),0);assert.equal(await evaluate('poll.streams-poll.aborted'),0);
  console.log('Subscription lifecycle: bounded transient/partial failure recovery and cancellation; zero idle reads; burst/inflight coalescing, exact Start replay, tab queue, BFCache restore, disposal and stream checks passed.');

}
