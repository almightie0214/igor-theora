import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRunBrowser(evaluate, command) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 946, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    const shell = mountShell(document.querySelector('#app'));
    mountTasks(shell);
    window.detailCalls = [];
    window.detailOwnerState = {old:'retained',new:'retained'};
    window.detailTaskState = 'registered';
    window.detailExecutionFails = false;
    window.detailRegistration = 1;
    const operation = Run => ({ID:'shared-very-long-operation-identity',Kind:'process',State:'unknown',Resource:'resource:0123456789abcdef0123456789abcdef',Evidence:'operation:fedcba9876543210',OwnerState:window.detailOwnerState[Run],RequiredConfirmation:'exact_owner_receipt',AllowedActions:['read_preserved_evidence','run_non_conflicting_work']});
    const run = (Run, AttemptReference, AttemptState) => ({ Run, Round: 3, AttemptReference, AttemptState, Task: 't', WorkUnit: 'review', WorkflowRun: 'eg', State: 'succeeded' });
    const runs = [run('old','workflow-attempt:a1a1','historical'), run('new','workflow-attempt:b2b2','current')];
    const bundle = { Project: 'p', ID: 'g', Key: 'goal', Objective: 'Run history fixture', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Key: 'task', Objective: 'Review task', Workflow: { WorkflowRun: 'eg', Units: [{ ID: 'review', Key: 'review' }] } }], Edges: [] };
    bundle.Tasks.push({ ID: 'other', Key: 'other', Objective: 'Other task', Workflow: { WorkflowRun: 'other-eg', Units: [{ ID: 'other-node', Key: 'Other' }] } });
    bundle.Tasks[0].Description = '설계 목적: 실행 이력과 검토 결과를 확인합니다.\\n입력: <script>설계 원문</script>\\n완료 조건: 현재 실행과 과거 실행의 로그를 구별합니다.';
    const api = async (route,q) => {
      detailCalls.push([route,q]);
      if (route === '/api/execution/control/query') return {Project:'p', ScopeRevision:1, Pause:{Project:'p',Revision:0,Paused:false}, Targets:bundle.Tasks.map(task=>({Target:{Kind:'task',Project:'p',Goal:'g',Task:task.ID},Action:'none',Shape:{Lifecycle:task.ID==='t'?detailTaskState:'registered',Selected:task.ID==='t',Owner:'flow',DetailsStatus:'ok'}}))};
      if (route === '/api/flow/tasks/query') return { Project: 'p', Goals: [{ Bundle: bundle, State: 'active', Tasks: { t: detailTaskState } }] };
      if (route === '/api/flow/runtime/query') return { Snapshot: { Bundle: bundle }, Frontier: { Units: {} }, Units: {} };
      if (route === '/api/execution/query') { if (detailExecutionFails) throw Error('offline fixture'); const executionBundle=structuredClone(bundle);if(detailRegistration>1)executionBundle.Tasks[0].Workflow.Units.push({ID:'registered-'+detailRegistration,Key:'fix'}); return { Cursor: { Project: 'p', Goal: 'g' }, Flow: { Status: 'ok', Data: { Runs: runs.map(r => ({...r,Operations:window.detailOperations === false ? [] : [operation(r.Run)]})), Runtime: { Snapshot: { Bundle: executionBundle }, Units: { review: { LatestRun: 'new' } } } } }, Studio: { Status: 'ok', Data: { Runs: runs.map(r => ({ ID: 'agent-'+r.Run, Execution: r.Run, Goal: 'g', Task: 't', WorkUnit: 'review', Lane: { ID: 'lane-'+r.Run } })) } }, Briefings: [{Task:'t',Round:3,AttemptReference:'',AttemptState:'',State:'parked',Interruptions:[{Cause:'input_required',Title:'registration '+detailRegistration+' · 입력 확인 필요',Owner:'flow_owner',NextAction:'confirm_input'}]},{Task:'t',Run:'new',AgentRun:'agent-new',Round:3,AttemptReference:'workflow-attempt:b2b2',AttemptState:'current',State:'parked',Work:{Goal:'Run history fixture',Task:'Review task',Stage:'review',Completion:['reviewed'],Inputs:[]},Progress:{ModelClaims:['review finished'],Verified:[],Remaining:['confirm evidence']},Workspace:{State:'observed_non_atomic',Allocation:'allocation:abc',BaseCommit:'a'.repeat(40),HeadCommit:'b'.repeat(40),Dirty:true},Budget:{InputTokens:10,OutputTokens:2,ReasoningTokens:null,CostMicros:null,UnknownUsage:1,Input:{Unknown:true},Output:{Unknown:false}},Interruptions:[{Cause:'effect_unknown',Title:'실행 효과 확인 필요',Detail:'정확한 receipt를 확인하세요.',Impact:'repository',Owner:'studio_effect_owner',NextAction:'confirm_exact_effect_receipt',Wake:{Condition:'exact receipt arrives'},Reported:{Reason:'worker report',NextAction:'confirm_exact_effect_receipt'}}],Recovery:{Status:'ok',Linked:true,Total:1,Runs:[{Identity:'investigation/original',Source:'original',AnalysisNode:'analysis-node',State:'investigating',DecisionState:'applied',DecisionAction:'user_decision',DecisionReason:'승인된 근거가 부족합니다.'}]},Sources:[{Owner:'flow',Status:'ok',ObservedAt:'2026-09-16T00:00:00Z',Revision:[1,2,3]},{Owner:'crew',Status:'query_failed',ObservedAt:'2026-09-16T00:00:01Z',Revision:[4,5,6],Stale:true,Retryable:true}],Revalidation:{ExecutionAuthority:false}}] }; }
      if (route === '/api/run/query') return { Project: 'p', Goal: 'g', Run: runs.find(r => r.Run === q.Run), Stage: 'review', Round: 3, Artifacts: [{ Binding: { ID: 'findings-'+q.Run, Type: 'flow.development.review_result', ProducerRun: q.Run }, Evidence: { Verdict: 'changes_requested', Findings: [{ Severity: 'P1', Summary: '<img src=x onerror=alert(1)>', Path: 'web/example.js', StartLine: 2, EndLine: 3, Detail: 'Fix the missing result' }], Commit: 'M-'+q.Run } }] };
      if (route === '/api/run/logs/query') {
        if (q.Task !== 't') return {Scope:'other-scope',CoveredThrough:'0',ReadyThrough:'0',Pages:[],Replay:{Batches:[],Through:'0',More:false}};
		const pages=runs.map((run,index)=>({Manifest:{ID:'agent-'+run.Run,Execution:run.Run,Goal:'g',Task:'t',WorkUnit:'review',Lane:{Agent:'worker/'+run.Run}},Executor:'reviewer',Next:String(index+1),More:false,CoveredThrough:'2',Batches:[{Sequence:String(index+1),RecordedAt:'2026-09-27T08:05:52Z',Run:'agent-'+run.Run,Dispatch:'dispatch-'+run.Run,Target:'item',TargetID:'item-'+run.Run,Constituents:['fragment-'+run.Run],Observations:[{constituent:'fragment-'+run.Run,invocation:'invocation-'+run.Run,sequence:1,target:'item',target_id:'item-'+run.Run,kind:'text_append',text:'public '+run.Run+' output'}]}]}));
        return {Scope:'detail-scope',CoveredThrough:'2',ReadyThrough:'2',Pages:pages,Replay:{Batches:[],Through:'2',More:false},Issues:[{Owner:'studio',Cause:'manifest_identity_mismatch'}]};
      }
      if (route === '/api/run/messages/submit') {
        const receipt = { Sequence: 1, Run: q.Agent, Command: q.Command, Kind: q.Kind, Body: q.Body, State: 'rejected', Reason: 'run_closed' };
        window.messageReceipt = receipt;
        if (!window.messageLost) { window.messageLost = true; throw Error('response lost'); }
        return receipt;
      }
      if (route === '/api/run/messages/query') return { Run: q.Agent, Entries: window.messageReceipt ? [window.messageReceipt] : [], Next: 1, More: false };
      if (route === '/api/run/checkpoints/query') return { Run: q.Agent, Entries: [{ Step: q.Step === null ? 0 : 2, Action: q.Step === null ? 'suspend' : 'renew', Invocation: 'dispatch-old' }], Next: q.Step === null ? 0 : 2, More: q.Step === null };
      throw Error('unexpected route');
    };
    window.detailFetch = window.fetch;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      if (options.method !== 'POST' || options.headers.Authorization !== 'Bearer detail-fixture') throw Error('missing authenticated transport');
      if (route === '/api/run/logs/stream') {
        const query=JSON.parse(options.body), position=query.After||query.Cursor?.split('.')[0]||'0', cursor=position+'.'+'a'.repeat(43);
        return new Response('event: ready\\ndata: '+JSON.stringify({Cursor:cursor,Through:position})+'\\n\\nevent: server_closing\\ndata: {}\\n\\n',{status:200,headers:{'Content-Type':'text/event-stream'}});
      }
      return { ok: true, json: async () => api(route, JSON.parse(options.body)) };
    };
    document.querySelector('#task-project').value = 'p';
    document.querySelector('#task-bearer').value = 'detail-fixture';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  const wait = async expression => { for (let i=0;i<200;i++) { if (await evaluate(expression)) return; await new Promise(r=>setTimeout(r,20)); } assert.fail(expression + " " + await evaluate('document.querySelector(".run-detail")?.textContent')); };
  await wait('!!document.querySelector("[data-task=t]")');
  await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
	await wait('detailCalls.some(([route]) => route === "/api/execution/query")');
	assert.match(await evaluate('document.querySelector("[data-problems]").textContent'), /입력 확인 필요.*flow_owner.*confirm_input.*실행 효과 확인 필요.*studio_effect_owner.*실제 실행 결과/s);
	assert.equal(await evaluate('document.querySelector("[data-briefing-details], [data-operation-details], [data-briefing], [data-operations]")'), null, 'technical evidence panels stay out of the work log');
	assert.equal(await evaluate('document.querySelector("[data-run], [data-execution-wake], [data-execution-resume], [data-execution-wake-retry]")'), null, 'attempt and wake controls stay out of the Task reader');
	assert.equal(await evaluate('document.querySelector(".task-detail-title").contains(document.querySelector("[data-panel]"))'), false, 'task objective stays outside the scrolling log');
	await evaluate('document.querySelector("#run-tab-1").click()');
	const investigationDesktop = await command('Page.captureScreenshot', { captureBeyondViewport: true });
	await writeFile(path.join(process.env.TASK_TMP, 'investigation-desktop.png'), Buffer.from(investigationDesktop.data, 'base64'));
	await evaluate('document.querySelector("#run-tab-0").click()');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".run-detail [role=tab]")].map(e => e.textContent)'), ['요구사항', '진척', '문제 2']);
  assert.equal(await evaluate('document.querySelector("[data-work-log]").hidden'), true);
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /설계 목적:.*실행 이력/s);
  assert.equal(await evaluate('document.querySelector("[data-specification] script")'), null);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll("[data-panel] .readable-output").length === 2');
  assert.match(await evaluate('document.querySelector("[data-run-status]").textContent'),/Studio Run identity 불일치.*로그 후보를 격리/);
  const initialBodyReads=await evaluate('detailCalls.filter(([route])=>route==="/api/run/logs/query").length');
  await evaluate('window.beforeRevisionRow=document.querySelector("[data-panel] .readable-output");detailRegistration=2;window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("[data-problems]").textContent.includes("registration 2")');
  assert.equal(await evaluate('detailCalls.filter(([route])=>route==="/api/run/logs/query").length'),initialBodyReads,'new work registration does not reload the Task lineage snapshot');
  assert.equal(await evaluate('window.beforeRevisionRow===document.querySelector("[data-panel] .readable-output")'),true,'current Workflow refresh retains the existing log DOM');
  await evaluate('detailExecutionFails=true;window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("[data-run-status]").textContent.includes("offline fixture")');
  assert.equal(await evaluate('document.querySelector("[data-panel]").hidden'),false,'transient metadata failure preserves verified log body');
  await evaluate('detailExecutionFails=false;detailRegistration=1;window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('!document.querySelector("[data-panel]").hidden');
  assert.equal(await evaluate('document.querySelector(".progress-log > p").hidden'), true, 'a rendered log never shares the empty notice');
  assert.equal(await evaluate('var p=document.querySelector(".detail-area"); p.scrollHeight <= p.clientHeight'), true);
  assert.equal(await evaluate('var h=document.querySelector(".task-detail-title").getBoundingClientRect(), c=document.querySelector("[data-close-detail]").getBoundingClientRect(); Math.abs(h.top-c.top)<16'), true);
  const desktopShot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-detail-desktop.png'), Buffer.from(desktopShot.data, 'base64'));
  assert.equal(await evaluate('document.querySelector("[data-panel] script")'), null);
  assert.equal(await evaluate('document.querySelector("[data-results], [data-notes], [data-run-identity], [data-refresh-runs], .progress-log > details")'), null);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-work-log]").innerText'), /모델 호출 기록|응답·출력 읽기|실행 결과·검토|에이전트에게 메모|보고 있는 기록|새 기록 확인|자동 따라가기/);
  const quietBodyReads=await evaluate('detailCalls.filter(([route])=>route==="/api/run/logs/query").length');
  await new Promise(resolve=>setTimeout(resolve,1100));
  assert.equal(await evaluate('detailCalls.filter(([route])=>route==="/api/run/logs/query").length'),quietBodyReads,'completed Task does not poll log bodies');
  await evaluate('document.querySelector("#run-tab-1").focus()');
  await command('Input.dispatchKeyEvent',{type:'keyDown',key:'ArrowRight',code:'ArrowRight',windowsVirtualKeyCode:39});
  assert.equal(await evaluate('document.activeElement.id'), 'run-tab-2');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
	await evaluate('document.querySelector("#run-tab-1").click(); document.querySelector(".detail-area").scrollIntoView({block:"start"})');
	const investigationNarrow = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'investigation-320.png'), Buffer.from(investigationNarrow.data, 'base64'));
  await evaluate('window.detailOwnerState.old="active_execution"');
  const refreshReads = await evaluate('detailCalls.filter(([route])=>route==="/api/flow/tasks/query").length');
  await evaluate('window.dispatchEvent(new Event("theora-owner-change"))');
  await wait(`detailCalls.filter(([route])=>route==="/api/flow/tasks/query").length > ${refreshReads}`);
  assert.equal(await evaluate('["/api/execution/query", "/api/run/logs/query"].every(route => detailCalls.some(([r]) => r === route))'), true);
  assert.equal(await evaluate('detailCalls.some(([r]) => r === "/api/run/checkpoints/query" || r.startsWith("/api/run/messages/"))'), false);
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-detail-design.png'), Buffer.from(shot.data, 'base64'));
  const staleReads = await evaluate('detailCalls.filter(([route])=>route==="/api/flow/tasks/query").length');
  await evaluate('detailExecutionFails=true; detailTaskState="running"; window.dispatchEvent(new Event("theora-owner-change"))');
  await wait(`detailCalls.filter(([route])=>route==="/api/flow/tasks/query").length > ${staleReads} && document.querySelector("[data-task=t]").dataset.state === "running" && document.querySelector("#run-tab-2").textContent.includes("갱신 필요")`);
  assert.match(await evaluate('document.querySelector("[data-run-status]").textContent'), /조회 실패/);
  assert.match(await evaluate('document.querySelector("[data-panel]").textContent'), /public (old|new) output/);
  await evaluate('detailExecutionFails=false');
  await evaluate('document.querySelector("[data-task=other] [data-task-detail]").click()');
  await wait('detailCalls.some(([route,query])=>route==="/api/run/logs/query"&&query.Task==="other")');
  assert.equal(await evaluate('document.querySelectorAll("[data-panel] .readable-output").length'),0);
  await evaluate('document.querySelector("#app").replaceChildren(); window.fetch = window.detailFetch');
}
