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
    const operation = Run => ({ID:'shared-very-long-operation-identity',Kind:'process',State:'unknown',Resource:'resource:0123456789abcdef0123456789abcdef',Evidence:'operation:fedcba9876543210',OwnerState:window.detailOwnerState[Run],RequiredConfirmation:'exact_owner_receipt',AllowedActions:['read_preserved_evidence','run_non_conflicting_work']});
    const run = (Run, Ordinal) => ({ Run, Ordinal, Task: 't', Node: 'review', Graph: 'eg', Revision: 1, State: 'succeeded' });
    const runs = [run('old',1), run('new',2)];
    const bundle = { Project: 'p', ID: 'g', Key: 'goal', Objective: 'Run history fixture', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Key: 'task', Objective: 'Review task', Graph: { Nodes: [{ ID: 'review', Key: 'Review' }] } }], Edges: [] };
    bundle.Tasks.push({ ID: 'other', Key: 'other', Objective: 'Other task', Graph: { Nodes: [{ ID: 'other-node', Key: 'Other' }] } });
    bundle.Tasks[0].Description = '설계 목적: 실행 이력과 검토 결과를 확인합니다.\\n입력: <script>설계 원문</script>\\n완료 조건: 현재 실행과 과거 실행의 로그를 구별합니다.';
    const api = async (route,q) => {
      detailCalls.push([route,q]);
      if (route === '/api/flow/tasks/query') return { Project: 'p', Goals: [{ Bundle: bundle, State: 'active', Tasks: { t: 'succeeded' } }] };
      if (route === '/api/flow/runtime/query') return { Snapshot: { Bundle: bundle }, Frontier: { Nodes: {} }, Nodes: {} };
      if (route === '/api/execution/query') return { Cursor: { Project: 'p', Goal: 'g' }, Flow: { Status: 'ok', Data: { Runs: runs.map(r => ({...r,Operations:[operation(r.Run)]})), Runtime: { Snapshot: { Bundle: bundle }, Nodes: { review: { LatestRun: 'new' } } } } }, Studio: { Status: 'ok', Data: { Runs: runs.map(r => ({ ID: 'agent-'+r.Run, NodeRun: r.Run, Goal: 'g', Task: 't', Node: 'review', Lane: { ID: 'lane-'+r.Run } })) } } };
      if (route === '/api/run/query') return { Project: 'p', Goal: 'g', Run: runs.find(r => r.Run === q.Run), Stage: 'review', Round: 3, Artifacts: [{ Binding: { ID: 'findings-'+q.Run, Type: 'flow.development.review_result', ProducerRun: q.Run }, Evidence: { Verdict: 'changes_requested', Findings: [{ Severity: 'P1', Summary: '<img src=x onerror=alert(1)>', Path: 'web/example.js', StartLine: 2, EndLine: 3, Detail: 'Fix the missing result' }], Commit: 'M-'+q.Run } }] };
      if (route === '/api/run/logs/query') return {Pages:q.Sources.map(source=>({Manifest:{ID:source.Agent,NodeRun:source.Run,Goal:'g',Task:'t',Node:'review'},Executor:'reviewer',Next:1,More:false,Refreshed:source.Refresh.length,Events:source.After?[]:[{Sequence:1,Run:source.Agent,Reference:'dispatch/dispatch-'+source.Run+'/response'}],Logs:[{Run:source.Agent,Dispatch:'dispatch-'+source.Run,Response:true,NoDispatch:window.detailNoDispatch||false,Result:window.detailNoDispatch?null:{invocation:source.Run},Events:[{id:'event-old',kind:'content',content:{role:'assistant',text:'<script>private HTML is text</script>'}}]}]}))};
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
      if (options.method !== 'POST' || options.headers.Authorization !== 'Bearer detail-fixture') throw Error('missing authenticated transport');
      return { ok: true, json: async () => api(route, JSON.parse(options.body)) };
    };
    document.querySelector('#task-project').value = 'p';
    document.querySelector('#task-bearer').value = 'detail-fixture';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  const wait = async expression => { for (let i=0;i<200;i++) { if (await evaluate(expression)) return; await new Promise(r=>setTimeout(r,20)); } assert.fail(expression + " " + await evaluate('document.querySelector(".run-detail")?.textContent')); };
  await wait('!!document.querySelector("[data-task=t]")');
  await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
  await wait('document.querySelector("[data-run]")?.options.length === 3');
  assert.equal(await evaluate('document.querySelectorAll(".operation-card").length'), 2, 'same operation ID in different Runs must remain distinct');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".run-detail [role=tab]")].map(e => e.textContent)'), ['상세정보', '작업 로그']);
  assert.equal(await evaluate('document.querySelector("[data-work-log]").hidden'), true);
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /설계 목적:.*실행 이력/s);
  assert.equal(await evaluate('document.querySelector("[data-specification] script")'), null);
  await evaluate('document.querySelector("[data-run]").value="attempt:1"; document.querySelector("[data-run]").dispatchEvent(new Event("change"))');
  await wait('document.querySelector("[data-operations]")?.textContent.includes("보호 중인 작업과 자원")');
  assert.match(await evaluate('document.querySelector("[data-operations]").textContent'), /보호 중인 작업과 자원.*exact_owner_receipt/s);
  assert.equal(await evaluate('document.querySelector("[data-operation-status]")?.getAttribute("aria-live")'), 'polite');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-operation-status]").textContent'), /해제/);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("private HTML is text")');
  assert.equal(await evaluate('var p=document.querySelector(".detail-area"); p.scrollHeight <= p.clientHeight'), true);
  assert.equal(await evaluate('var h=document.querySelector(".task-detail-title").getBoundingClientRect(), c=document.querySelector("[data-close-detail]").getBoundingClientRect(); Math.abs(h.top-c.top)<16'), true);
  const desktopShot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-detail-desktop.png'), Buffer.from(desktopShot.data, 'base64'));
  assert.match(await evaluate('document.querySelector("[data-run]").selectedOptions[0].textContent'), /1번째 시도/);
  assert.equal(await evaluate('document.querySelector("[data-panel] script")'), null);
  assert.equal(await evaluate('document.querySelector("[data-results], [data-notes], [data-run-identity], [data-refresh-runs], .progress-log > details")'), null);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-work-log]").innerText'), /모델 호출 기록|응답·출력 읽기|실행 결과·검토|에이전트에게 메모|보고 있는 기록|새 기록 확인|자동 따라가기/);
  await evaluate('window.detailNoDispatch = true');
  await wait('document.querySelector("[data-panel]").textContent.includes("전송 없음 확정")');
  await evaluate('document.querySelector("#run-tab-1").focus()');
  await command('Input.dispatchKeyEvent',{type:'keyDown',key:'ArrowRight',code:'ArrowRight',windowsVirtualKeyCode:39});
  assert.equal(await evaluate('document.activeElement.id'), 'run-tab-0');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('document.querySelector(".operation-card")?.scrollWidth <= document.querySelector(".operation-card")?.clientWidth'), true);
  await evaluate('window.detailOwnerState.old="active_execution"; document.querySelector("#run-tab-1").click()');
  await wait('document.querySelector("[data-operation-status]")?.textContent.includes("retained에서 active_execution")');
  await evaluate('document.querySelector("[data-refresh]").click()');
  await wait('document.querySelector("[data-run]")?.options.length === 3 && !document.querySelector("[data-run]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-run]").value'), 'attempt:1');
  assert.equal(await evaluate('detailCalls.every(([r])=>r.endsWith("/query"))'), true);
  assert.equal(await evaluate('["/api/execution/query", "/api/run/logs/query"].every(route => detailCalls.some(([r]) => r === route))'), true);
  assert.equal(await evaluate('detailCalls.some(([r]) => r === "/api/run/checkpoints/query" || r.includes("/messages/"))'), false);
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-detail-design.png'), Buffer.from(shot.data, 'base64'));
  await evaluate('document.querySelector("[data-task=other] [data-task-detail]").click()');
  await wait('document.querySelector("[data-run-status]")?.textContent.includes("아직 실행 기록")');
  await evaluate('window.fetch = window.detailFetch');
}
