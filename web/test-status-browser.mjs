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
      Tasks:[{ID:'t',Key:'TASK 01',Objective:'중단한 작업 이어서 확인하기',Graph:{Nodes:[{ID:'n',Key:'구현'}]}}],Edges:[]};
    window.statusScenario = 'budget';
    window.statusProjection = () => {
      const codes = {budget:'budget_exhausted',context:'context_capacity_exceeded',auth:'effect_unknown',laterauth:'effect_unknown',preauth:'preparation_unavailable',admission:'admission_failed',gate:'gate_repair_required',integration:'publication_confirmation_required',resource:'capacity_wait',pause:'execution_paused',dependency:'waiting_dependency'};
      const reason = codes[statusScenario], wait = ['resource','pause','dependency'].includes(statusScenario);
      const state = wait ? 'active' : 'parked';
      const result = {Class:statusScenario === 'budget' ? reason : ['auth','laterauth'].includes(statusScenario) ? 'effect_unknown' : 'parked',Reason:reason,EffectState:['auth','laterauth'].includes(statusScenario) ? 'unknown':'settled'};
      const run = {Run:'current',Task:'t',Node:'n',Graph:'exec',Revision:1,Ordinal:2,State:wait?'running':'suspended',SlotState:['auth','laterauth'].includes(statusScenario)?'quarantined':'',Result:wait?null:result};
      const old = {...run,Run:'old',Ordinal:1,State:'suspended',SlotState:'',Result:{Class:'parked',Reason:'context_capacity_exceeded',EffectState:'settled'}};
      return {Cursor:{Project:'p',Goal:'g'},Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:statusBundle},Tasks:{t:state},Nodes:{n:{LatestRun:'current',RunState:run.State,SlotState:run.SlotState}},Frontier:{Nodes:{n:{Task:'t',State:wait?'running':'parked',Reasons:[{Code:wait?reason:'parked'}]}}}},Runs:[old,run],Scope:{Revision:1,Members:[{Goal:'g',Task:'t'}]},Control:{Paused:statusScenario==='pause'}}},Studio:{Status:'ok',Data:{Runs:[{ID:'agent',NodeRun:'current',Task:'t',Node:'n',Goal:'g',Diagnostics:statusScenario==='auth'?[{Status:401,ErrorType:'authentication_error'}]:[],PreparationReasons:statusScenario==='preauth'?['account_authentication_required']:[],SelectionFailures:statusScenario==='laterauth'?[{Invocation:'inv-2',Reason:'account_authentication_required'}]:[]}]}}};
    };
    window.fetch = async (route,options) => {
      statusCalls.push(route);
      const q = JSON.parse(options.body);
      if (route === '/api/flow/tasks/query') return {ok:true,json:async()=>({Project:'p',Goals:[{Bundle:statusBundle,State:'active',Tasks:{t:'active'}}]})};
      if (statusOffline) throw Error('offline fixture');
      if (route === '/api/studio/accounts/query') return {ok:true,json:async()=>({Accounts:[]})};
      if (route === '/api/execution/query') return {ok:true,json:async()=>statusProjection()};
      if (route === '/api/flow/runtime/query') return {ok:true,json:async()=>statusProjection().Flow.Data.Runtime};
      if (route === '/api/run/agent/query') return {ok:true,json:async()=>({Manifest:{ID:q.Agent,NodeRun:q.Run,Goal:'g',Task:'t',Node:'n'},Events:[],Next:0,More:false})};
      if (route === '/api/run/query') {
        const run=statusProjection().Flow.Data.Runs.find(r=>r.Run===q.Run);
        return {ok:true,json:async()=>({Project:'p',Goal:'g',Run:run,...run.Result,Artifacts:[]})};
      }
      throw Error('unexpected route '+route);
    };
    document.querySelector('#task-project').value='p'; document.querySelector('#task-bearer').value='fixture'; document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await wait('document.querySelector("[data-task-status=t]")?.title.includes("예산 소진")');
  const cases = [['budget','예산 소진','실행 설정'],['context','컨텍스트 한도 초과','모델·컨텍스트'],['auth','계정 인증 필요','계정 인증'],['laterauth','계정 인증 필요','계정 인증'],['preauth','계정 인증 필요','계정 인증'],['admission','실행 조건 확인 필요','실행 설정'],['gate','검증 수정 필요','개발 세션'],['integration','게시 결과 확인 필요','개발 세션'],['resource','자원 대기',null],['pause','사용자 일시정지','승인 범위'],['dependency','선행 대기',null]];
  for (const [scenario, expected, action] of cases) {
    await evaluate(`statusScenario=${JSON.stringify(scenario)}; document.querySelector('[data-page=work]').click(); document.querySelector('[data-refresh]').click()`);
    await wait(`document.querySelector('[data-task-status=t]').title.includes(${JSON.stringify(expected)})`);
    const current = await evaluate('document.querySelector("[data-task-status=t]").title');
    if (scenario === 'budget') assert.doesNotMatch(current,/실패|컨텍스트/);
    if (scenario === 'auth') assert.match(current,/재실행하지/);
    await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
    await wait(`document.querySelector('[data-slot=detail] [data-task-status=t]').textContent.includes(${JSON.stringify(expected)})`);
    assert.equal(await evaluate('document.querySelector("[data-slot=detail] [data-task-status=t]").title'),current);
    if (action) assert.match(await evaluate('document.querySelector("[data-recovery]").textContent'),new RegExp(action));
    if (scenario === 'auth') {
      await evaluate('[...document.querySelectorAll("[data-recovery] button")].find(b=>b.textContent.includes("계정 인증")).click()');
      assert.equal(await evaluate('document.querySelector("[data-settings-tab=accounts]").getAttribute("aria-current")'),'page');
      await evaluate('document.querySelector("[data-page=work]").click()');
    }
    await evaluate('var select=document.querySelector("[data-run]"); select.value="current"; select.dispatchEvent(new Event("change"))');
    await wait('document.querySelector("[data-panel]").textContent.includes("번째 시도")');
    if (!['resource','pause','dependency'].includes(scenario)) assert.match(await evaluate('document.querySelector("[data-panel]").textContent'),new RegExp(expected));
    if (scenario === 'auth' || scenario === 'context') {
      const screenshot = await command('Page.captureScreenshot',{captureBeyondViewport:true});
      await writeFile(path.join(scratch,`status-${scenario}-detail.png`),Buffer.from(screenshot.data,'base64'));
    }
    await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-mode=list]").click()');
    assert.equal(await evaluate('document.querySelector("[data-task-status=t]").title'),current);
    await evaluate('document.querySelector("[data-page=history]").click(); var goal=document.querySelector("[data-history-goal]"); goal.value="g"; goal.dispatchEvent(new Event("change")); document.querySelector("[data-history-refresh]").click()');
    await wait('document.querySelectorAll("[data-history-runs] tbody tr").length === 2');
    assert.deepEqual(await evaluate('[...document.querySelectorAll("[data-history-runs] tbody tr")].map(r=>r.children[2].textContent)'),[current,current]);
    if (scenario === 'budget') {
      assert.match(await evaluate('document.querySelector("[data-history-runs] tbody tr").children[3].textContent'),/컨텍스트/);
      const screenshot = await command('Page.captureScreenshot',{captureBeyondViewport:true});
      await writeFile(path.join(scratch,'status-budget-history.png'),Buffer.from(screenshot.data,'base64'));
    }
    await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("[data-mode=graph]").click()');
  }
  await evaluate('statusOffline=true; document.querySelector("[data-refresh]").click()');
  await wait('document.querySelector("[data-task-status=t]").title.includes("조회 실패")');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-task-status=t]").title'),/선행 대기/);
  assert.equal(await evaluate('statusCalls.every(r=>["/api/flow/tasks/query","/api/execution/query","/api/flow/runtime/query","/api/run/query","/api/run/agent/query","/api/studio/accounts/query","/api/studio/accounts/connections"].includes(r))'),true,JSON.stringify(await evaluate('statusCalls')));
  await evaluate('window.fetch=statusFetch');
  console.log('PASS: eleven stop scenarios share graph/list/detail/history state, historical cause isolation, auth effect fence, conditional navigation, failed-read invalidation; 3 screenshots');
}
