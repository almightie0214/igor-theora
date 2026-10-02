import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Isolated owner projections exercise the real browser DOM across all four
// surfaces. No provider, original run host, mutation, or production data is used.
export async function testStatusBrowser(evaluate, command, scratch) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression);
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.statusFetch = fetch; window.statusCalls = []; window.statusOffline = false;
    window.statusBundle = {Project:'p',ID:'g',Key:'RECOVERY',Objective:'실행 중단 이유와 다음 행동',Graph:{ID:'graph',Revision:1},
      Tasks:[{ID:'t',Key:'TASK 01',Objective:'중단한 작업 이어서 확인하기',Workflow:{WorkflowRun:'exec',Units:[{ID:'n',Key:'implement'}]}}],Edges:[]};
    window.statusScenario = 'budget';
	window.statusProjection = () => {
      const codes = {budget:'budget_exhausted',context:'context_capacity_exceeded',auth:'effect_unknown',laterauth:'effect_unknown',preauth:'preparation_unavailable',admission:'admission_failed',gate:'gate_repair_required',integration:'publication_confirmation_required',resource:'resource_wait',pause:'execution_paused',dependency:'waiting_dependency'};
      const reason = codes[statusScenario], wait = ['resource','pause','dependency'].includes(statusScenario);
      const state = wait ? 'active' : 'parked';
      const result = {Class:statusScenario === 'budget' ? reason : ['auth','laterauth'].includes(statusScenario) ? 'effect_unknown' : 'parked',Reason:reason,EffectState:['auth','laterauth'].includes(statusScenario) ? 'unknown':'settled'};
      const run = {Run:'current',Task:'t',WorkUnit:'n',WorkflowRun:'exec',Round:1,AttemptReference:'workflow-attempt:status-current',AttemptState:'current',State:wait?'running':'suspended',SlotState:['auth','laterauth'].includes(statusScenario)?'quarantined':'',Result:wait?null:result};
      const old = {...run,Run:'old',AttemptReference:'workflow-attempt:status-old',AttemptState:'historical',State:'suspended',SlotState:'',Result:{Class:'parked',Reason:'context_capacity_exceeded',EffectState:'settled'}};
		const titles = {budget:'예산 소진',context:'컨텍스트 한도 초과',auth:'계정 인증 필요',laterauth:'계정 인증 필요',preauth:'계정 인증 필요',admission:'실행 조건 확인 필요',gate:'검증 수정 필요',integration:'게시 결과 확인 필요',resource:'자원 대기',pause:'사용자 일시정지',dependency:'선행 대기'};
		const surfaces = {auth:'accounts',laterauth:'accounts',preauth:'accounts',context:'roles',budget:'execution',admission:'execution',gate:'run',integration:'run',pause:'scope'};
		const details = {budget:'실행 설정과 승인된 reserve를 확인하세요.',context:'모델·컨텍스트 설정을 확인하세요.',auth:'계정 인증과 미확정 효과를 확인 전 재실행하지 마세요.',laterauth:'계정 인증과 미확정 효과를 확인 전 재실행하지 마세요.',preauth:'계정 인증을 확인하세요.',admission:'실행 설정을 확인하세요.',gate:'개발 세션의 검증 보고서를 확인하세요.',integration:'개발 세션에서 대상 ref를 확인하고 다시 게시하지 마세요.',resource:'Flow가 자원 해제를 기다립니다.',pause:'승인 범위에서 재개하며 진행 중인 실행은 즉시 취소되지 않습니다.',dependency:'선행 accepted result를 기다립니다.'};
		const interruption = {Cause:reason,Title:titles[statusScenario],Detail:details[statusScenario],Owner:statusScenario==='pause'?'operator':'owner',NextAction:'owner action',Surface:surfaces[statusScenario]||'',Wake:{Condition:'owner evidence changes'}};
		return {Cursor:{Project:'p',Goal:'g'},Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:statusBundle},Tasks:{t:state},Units:{n:{LatestRun:'current',RunState:run.State,SlotState:run.SlotState}},Frontier:{Units:{n:{Task:'t',State:wait?'running':'parked',Reasons:[{Code:wait?reason:'parked'}]}}}},Runs:[old,run],Scope:{Revision:1,Members:[{Goal:'g',Task:'t'}]},Control:{Paused:statusScenario==='pause'}}},Studio:{Status:'ok',Data:{Runs:[{ID:'agent',Execution:'current',Task:'t',WorkUnit:'n',Goal:'g'}]}},Briefings:[{Task:'t',Run:'current',State:state,Interruptions:[interruption]}]};
	};
    window.fetch = async (route,options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      statusCalls.push(route);
      const q = JSON.parse(options.body);
      if (route === '/api/flow/tasks/query') return {ok:true,json:async()=>({Project:'p',Goals:[{Bundle:statusBundle,State:'active',Tasks:{t:['resource','pause','dependency'].includes(statusScenario)?'running':'registered'}}]})};
      if (statusOffline) throw Error('offline fixture');
      if (route === '/api/execution/control/query') {
        const run = statusProjection().Flow.Data.Runs.at(-1), running = run.State === 'running';
        return {ok:true,json:async()=>({Project:'p',ScopeRevision:1,Pause:{Project:'p',Paused:statusScenario==='pause'},Targets:[{
          Target:{Kind:'task',Project:'p',Goal:'g',Task:'t'},Action:'none',Reason:run.Result?.Reason || statusScenario,Blockers:[],
          Current:{Ref:{Goal:'g',Task:'t'},Run:run.Run,WorkUnit:run.WorkUnit,WorkflowRun:run.WorkflowRun,State:run.State,Class:run.Result?.Class || '',Reason:run.Result?.Reason || '',EffectState:run.Result?.EffectState || 'settled'},
          Shape:{Selected:true,Lifecycle:running?'running':'registered',Owner:'flow',Reason:running?'execution_active':'execution_preparing',WakeCondition:running?'':'current execution claim or termination',DetailsStatus:'ok'}
        }]})};
      }
      if (route === '/api/studio/accounts/query') return {ok:true,json:async()=>({Accounts:[]})};
      if (route === '/api/execution/query') return {ok:true,json:async()=>statusProjection()};
      if (route === '/api/flow/runtime/query') return {ok:true,json:async()=>statusProjection().Flow.Data.Runtime};
      if (route === '/api/run/logs/query') return {ok:true,json:async()=>({Scope:'status-scope',CoveredThrough:'0',ReadyThrough:'0',Pages:[],Replay:{Batches:[],Through:'0',More:false}})};
      if (route === '/api/run/logs/stream') return new Response(['event: ready','data: '+JSON.stringify({Cursor:'0.'+'a'.repeat(43),Through:'0'}),'','event: server_closing','data: {}','',''].join(String.fromCharCode(10)),{status:200,headers:{'Content-Type':'text/event-stream'}});
      if (route === '/api/run/agent/query') return {ok:true,json:async()=>({Manifest:{ID:q.Agent,Execution:q.Run,Goal:'g',Task:'t',WorkUnit:'n'},Events:[],Next:0,More:false})};
      if (route === '/api/run/query') {
        const run=statusProjection().Flow.Data.Runs.find(r=>r.Run===q.Run);
        return {ok:true,json:async()=>({Project:'p',Goal:'g',Run:run,...run.Result,Artifacts:[]})};
      }
      throw Error('unexpected route '+route);
    };
    document.querySelector('#task-project').value='p'; document.querySelector('#task-bearer').value='fixture'; document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await wait('document.querySelector("[data-task-status=t]")?.title.includes("execution_preparing")');
  const cases = [['budget','예산 소진','실행 설정'],['context','컨텍스트 한도 초과','모델·컨텍스트'],['auth','계정 인증 필요','계정 인증'],['laterauth','계정 인증 필요','계정 인증'],['preauth','계정 인증 필요','계정 인증'],['admission','실행 조건 확인 필요','실행 설정'],['gate','검증 수정 필요','개발 세션'],['integration','게시 결과 확인 필요','개발 세션'],['resource','자원 대기',null],['pause','사용자 일시정지','승인 범위'],['dependency','선행 대기',null]];
  for (const [scenario, expected, action] of cases) {
    await evaluate(`statusScenario=${JSON.stringify(scenario)}; document.querySelector('[data-page=work]').click(); window.dispatchEvent(new Event('theora-owner-change'))`);
    const running = ['resource','pause','dependency'].includes(scenario);
    await wait(`document.querySelector('[data-task=t]').dataset.state === '${running?'running':'registered'}' && document.querySelector('[data-task-status=t]').title.includes('${running?'execution_active':'execution_preparing'}')`);
    const current = await evaluate('document.querySelector("[data-task-status=t]").title');
    assert.match(current,/담당: flow/);
    await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
    if (!running) await wait(`document.querySelector('[data-problems]').textContent.includes(${JSON.stringify(expected)})`);
    else assert.equal(await evaluate('document.querySelectorAll(".task-problem").length'), 0, 'normal resource/scope/dependency waits are not actionable problems');
    const problem = await evaluate('document.querySelector("[data-problems]").textContent');
    if (scenario === 'budget') assert.doesNotMatch(problem,/실패|컨텍스트/);
    if (scenario === 'auth') assert.match(problem,/재실행하지/);
    await evaluate('document.querySelector("#run-tab-1").click()');
    await wait('!document.querySelector("[data-run]")');
    if (scenario === 'auth' || scenario === 'context') {
      const screenshot = await command('Page.captureScreenshot',{captureBeyondViewport:true});
      await writeFile(path.join(scratch,`status-${scenario}-detail.png`),Buffer.from(screenshot.data,'base64'));
    }
    await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-mode=list]").click()');
    assert.equal(await evaluate('document.querySelector("[data-task-status=t]").title'),current);
    await evaluate('document.querySelector("[data-page=history]").click(); var goal=document.querySelector("[data-history-goal]"); goal.value="g"; goal.dispatchEvent(new Event("change")); document.querySelector("[data-history-refresh]").click()');
    await wait('document.querySelectorAll("[data-history-runs] tbody tr").length === 2');
    const historyStatus = await evaluate('[...document.querySelectorAll("[data-history-runs] tbody tr")].map(r=>r.children[2].textContent)');
    assert.equal(historyStatus[0],historyStatus[1], 'both execution rows show the same current Task interruption');
    assert.ok(historyStatus.every(value => value.includes(expected)), 'history retains the exact current interruption independently of card execution Shape');
	if (scenario === 'budget') {
	  const historical = await evaluate('document.querySelector("[data-history-runs] tbody tr").children[3].textContent');
	  assert.match(historical,/실행 중단/); assert.doesNotMatch(historical,/컨텍스트|예산/);
      const screenshot = await command('Page.captureScreenshot',{captureBeyondViewport:true});
      await writeFile(path.join(scratch,'status-budget-history.png'),Buffer.from(screenshot.data,'base64'));
    }
    await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("[data-mode=graph]").click()');
  }
  await evaluate('statusOffline=true; window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("[data-task-status=t]").title.includes("상태 미확인 · stale")');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-task-status=t]").title'),/선행 대기/);
  assert.equal(await evaluate('statusCalls.every(r=>["/api/development/query","/api/flow/tasks/query","/api/flow/scope/query","/api/flow/control/query","/api/flow/scope/progress","/api/execution/query","/api/execution/control/query","/api/flow/runtime/query","/api/run/query","/api/run/agent/query","/api/run/logs/query","/api/run/logs/stream","/api/studio/accounts/query","/api/studio/accounts/connections"].includes(r))'),true,JSON.stringify(await evaluate('statusCalls')));
  await evaluate('window.fetch=statusFetch');
  console.log('PASS: eleven stop scenarios preserve current execution Shape, exact interruption detail/history, normal-wait separation, historical cause isolation, auth effect fence, failed-read invalidation; 3 screenshots');
}
