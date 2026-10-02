import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Deterministic operator fixture. No provider login, real workspace, or execution.
async function setupCleanupFixture() {
  const { mountShell } = await import('/shell.js');
  const { mountTasks } = await import('/tasks.js');
  localStorage.clear(); sessionStorage.clear();
  localStorage.setItem('theora.display', JSON.stringify({ mode: 'list', theme: 'paper', leftWidth: 224, rightWidth: 680 }));
  window.uiOriginalFetch = fetch; window.uiCalls = []; window.uiRunning = false; window.uiProblem = true;
  const task = (ID, Key, Objective) => ({ ID, Key, Objective, Description: '## 목표\n실행 상태와 실제 작업 근거를 분명하게 보여줍니다.', Workflow: { WorkflowRun: ID + '-workflow', Units: ['implement', 'finalize_implementation', 'prepare_integration', 'structural_gate', 'review', 'publish', 'conflict-analysis'].map(stage => ({ ID: ID + '-' + stage, Key: stage, ExecutorKey: 'development.' + stage })), Requirements: [] } });
  window.uiGoals = [
    { DisplayKey: 'THR1', State: 'active', Tasks: { a: 'completed', b: 'running' }, Bundle: { Project: 'theora-ui-review', ID: 'goal-a', Key: 'goal-a', Objective: '작업 진행과 로그를 읽기 쉽게 정리한다', Graph: { ID: 'goal-graph-a', Revision: 1 }, Tasks: [task('a', 'T1', '작업 화면의 정보 구조 정리'), task('b', 'T2', '실제 명령과 실패 근거를 보여준다')], Edges: [] } },
    { DisplayKey: 'THR2', State: 'pending', Tasks: { c: 'registered' }, Bundle: { Project: 'theora-ui-review', ID: 'goal-b', Key: 'goal-b', Objective: '실행 제어와 계정 정보를 명확하게 표시한다', Graph: { ID: 'goal-graph-b', Revision: 1 }, Tasks: [task('c', 'T1', '준비 상태에서 시작 버튼 확인')], Edges: [] } },
  ];
  const run = { Run: 'execution-b', Task: 'b', WorkUnit: 'b-implement', WorkflowRun: 'b-workflow', Round: 1, Stage: 'implement', AttemptState: 'current' };
  const manifest = { ID: 'agent-run-b', Execution: run.Run, Goal: 'goal-a', Task: 'b', WorkUnit: run.WorkUnit, Lane: { Agent: 'crew/implementer' } };
  const publicCall = (id, name, summary, subject, category, action, sequence, status) => {
    const observation = { constituent: id + '-' + sequence, invocation: 'inv-b', sequence, target: 'call', target_id: id, kind: status ? 'call_receipt' : 'call', name, ...(status ? { status } : { category, action, summary, ...(subject ? { subject } : {}) }) };
    return { Sequence: String(sequence), RecordedAt: '2026-09-28T14:30:00Z', Run: manifest.ID, Dispatch: 'dispatch-b', Target: 'call', TargetID: id, Constituents: [observation.constituent], Observations: [observation] };
  };
  const batches = [
    publicCall('command', 'process.run', '명령 실행', '', 'other', 'run', 1), publicCall('command', 'process.run', '', '', '', '', 2, 'failed'),
    publicCall('patch', 'workspace.patch', '파일 2개 수정', 'web/run-progress.js', 'modification', 'modify', 3), publicCall('patch', 'workspace.patch', '', '', '', '', 4, 'completed'),
    publicCall('source', 'source.read', '출력 더 읽기', '이전 Tool 출력', 'investigation', 'read', 5), publicCall('source', 'source.read', '', '', '', '', 6, 'completed'),
  ];
  const actual = [
    { id: 'command', name: 'process.run', invocation: 'inv-b', arguments: { executable: 'go', args: ['test', './internal/bridge', '-run', 'TestRunLog'], private_unknown: 'PRIVATE_SENTINEL' } },
    { id: 'patch', name: 'workspace.patch', invocation: 'inv-b', arguments: { files: [{ path: 'web/run-progress.js', operation: 'update', hunks: [{ old: "title = tool.subject", new: "title = activity.worker" }] }, { path: 'web/log-details.js', operation: 'create', content: 'export function showEvidence(receipt) { return receipt.Error; }' }] } },
    { id: 'source', name: 'source.read', invocation: 'inv-b', arguments: { source: 'command', offset: 1024, limit: 2048 } },
  ];
  const results = [
    { Call: 'command', Status: 'failed', Output: JSON.stringify({ exit_code: 1, stdout: 'FAIL internal/bridge', stderr: 'run_log_test.go:42: expected agent identity, got tool subject\n<script>window.uiInjected=true</script>\nAuthorization: Bearer SECRET_SENTINEL' }) },
    { Call: 'patch', Status: 'succeeded', Output: '[{"path":"web/run-progress.js","status":"updated"},{"path":"web/log-details.js","status":"created"}]' },
    { Call: 'source', Status: 'succeeded', Output: 'run_log_test.go:42: expected agent identity, got tool subject' },
  ];
  let account = { ID: 'account-review', Name: '개발 계정', Provider: 'openai', Active: true, Auth: 'ready', Usage: { ObservedAt: new Date().toISOString(), Windows: [{ Name: 'primary', Duration: 18e12, UsedPercent: 28, ResetAt: new Date(Date.now() + 18e6).toISOString() }, { Name: 'secondary', Duration: 6048e11, UsedPercent: null, ResetAt: '' }] } };
  let secondAccount = { ID: 'account-secondary', Name: '보조 계정', Provider: 'openai', Active: true, Auth: 'ready', Usage: { ObservedAt: new Date().toISOString(), Windows: [{ Name: 'primary', Duration: 18e12, UsedPercent: 40, ResetAt: new Date(Date.now() + 18e6).toISOString() }] } };
  window.observeFailure = '';
  const reply = data => ({ ok: true, json: async () => structuredClone(data) });
  window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\ndata: {}\n\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
    const q = JSON.parse(options.body || '{}'); uiCalls.push({ route, q });
    if (route === '/api/flow/tasks/query') return reply({ Project: q.Project, Goals: uiGoals });
    if (route === '/api/studio/accounts/query') return reply({ Project: q.Project, Accounts: [account, secondAccount, { ID: 'revoked-hidden', Active: false, Auth: 'revoked' }] });
    if (route === '/api/studio/accounts/observe') {
      if (q.Account === observeFailure) throw Error('provider unavailable');
      const current = q.Account === account.ID ? account : secondAccount;
      const used = current.Usage.Windows[0].UsedPercent + 1;
      const updated = { ...current, Usage: { ObservedAt: new Date().toISOString(), Windows: [{ Name: 'primary', Duration: 18e12, UsedPercent: used, ResetAt: new Date(Date.now() + 18e6).toISOString() }] } };
      if (q.Account === account.ID) account = updated; else secondAccount = updated;
      return reply({ Project: q.Project, Account: q.Account });
    }
    if (route === '/api/execution/control/query') {
      const targets = [{ Target: { Kind: 'project' }, Action: uiRunning ? 'stop' : 'start', Reason: uiRunning ? 'execution_enabled' : 'scope_required', Intent: { State: uiRunning ? 'started' : 'not_started' }, Local: { State: uiRunning ? 'running' : 'idle' } }];
      for (const goal of uiGoals) {
        targets.push({ Target: { Kind: 'goal', Goal: goal.Bundle.ID }, Action: 'start', Intent: { State: 'not_started' } });
        for (const task of goal.Bundle.Tasks) targets.push({ Target: { Kind: 'task', Goal: goal.Bundle.ID, Task: task.ID }, Action: goal.Tasks[task.ID] === 'completed' ? 'none' : uiRunning && task.ID === 'b' ? 'stop' : 'start', Intent: { State: 'not_started' }, Shape: { Selected: uiRunning && task.ID === 'b', Lifecycle: goal.Tasks[task.ID] === 'completed' ? 'completed' : uiRunning && task.ID === 'b' ? 'running' : 'registered', Owner: 'flow', Reason: 'fixture', DetailsStatus: 'ok' } });
      }
      return reply({ Project: q.Project, Pause: { Project: q.Project, Revision: 0, Paused: false }, ScopeRevision: 1, Targets: targets });
    }
    if (route === '/api/execution/query') {
      const goal = uiGoals.find(g => g.Bundle.ID === q.Goal);
      const issue = { Task: 'b', Run: run.Run, Stage: 'implement', AttemptState: 'current', Interruptions: [
        { Cause: 'waiting_dependency', Title: '선행 작업 대기', Owner: 'flow', NextAction: 'wait_for_dependency' },
        ...(uiProblem ? [{ Stage: 'implement', Cause: 'runtime_source_missing', Title: '원본 출력 확인 필요', Detail: '작업공간 원본 근거가 없습니다.', Owner: 'maestro-conductor', NextAction: 'investigate_runtime_cause', Wake: { Automatic: false, Condition: 'owner가 원본 근거를 복구합니다.' }, Evidence: [{ Kind: 'run', ID: run.Run }] }] : []),
      ] };
      return reply({ Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: goal.Bundle }, Frontier: { Units: { 'b-implement': { Task: 'b', State: uiRunning ? 'running' : 'parked' } } } }, Runs: goal.Bundle.ID === 'goal-a' ? [run] : [] } }, Crew: { Status: 'ok', Data: {} }, Studio: { Status: 'ok', Data: { Runs: [manifest] } }, Briefings: goal.Bundle.ID === 'goal-a' ? [issue] : [] });
    }
    if (route === '/api/run/logs/query') return reply({ Scope: 'ui-scope', CoveredThrough: '6', ReadyThrough: '6', Pages: q.Task === 'b' ? [{ Manifest: manifest, Executor: 'development.implement', Batches: batches }] : [], Replay: { Batches: [], Through: '6', More: false } });
    if (route === '/api/run/logs/stream') {
      return new Response('event: ready\ndata: ' + JSON.stringify({ Cursor: '6.' + 'a'.repeat(43), Through: '6' }) + '\n\nevent: server_closing\ndata: {}\n\n', { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
    }
    if (route === '/api/run/tool/query') {
      const call = actual.find(call => call.id === q.Call);
      return reply({ Run: manifest.ID, Dispatch: 'dispatch-b', Call: call.id, Name: call.name, Invocation: 'inv-b', Status: 'failed', Fields: [
        { Label: '실행 종류', Text: '검사 실행' }, { Label: '대상', Text: './internal/bridge' }, { Label: '종료 코드', Text: '1' },
        { Label: '오류 출력', Text: 'run_log_test.go:42: expected agent identity, got tool subject\n<script>window.uiInjected=true</script>\n[보호된 내용 가림]' },
      ], ...(call.id === 'source' ? { Source: { ID: 'command', Run: manifest.ID } } : {}) });
    }
    return { ok: false, status: 404, json: async () => ({ Error: 'fixture_no_evidence' }) };
  };
  window.uiShell = mountShell(document.querySelector('#app')); mountTasks(uiShell);
  document.querySelector('#task-project').value = 'theora-ui-review'; document.querySelector('#task-bearer').value = 'fixture-only'; document.querySelector('[data-connect]').requestSubmit();
}

export async function testUICleanupBrowser(evaluate, command, scratch) {
  const wait = async expression => { for (let n = 0; n < 200; n++) { if (await evaluate(expression)) return; await new Promise(r => setTimeout(r, 25)); } assert.fail(expression + '\n' + await evaluate('document.body.innerText')); };
  const frame = () => evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  const shot = async name => { await frame(); const result = await command('Page.captureScreenshot', { captureBeyondViewport: false }); await writeFile(path.join(scratch, name + '.png'), Buffer.from(result.data, 'base64')); };
  await command('Emulation.setDeviceMetricsOverride', { width: 1680, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate('(' + setupCleanupFixture.toString() + ')()');
  await wait('document.querySelectorAll(".goal-table-group").length === 2 && !!document.querySelector(".account-mini")');
  assert.equal(await evaluate('document.querySelector("h1").textContent'), '작업');
  assert.match(await evaluate('document.querySelector(".breadcrumb").textContent'), /theora-ui-review.*작업/s);
  assert.equal(await evaluate('document.querySelector(".footer, [data-footer-connect], .userrow, [data-settings-tab=execution], [data-slot=project-settings]")'), null);
  assert.equal(await evaluate('!!document.querySelector(".sidebar [data-open-connect]")'), true);
  assert.equal(await evaluate('document.querySelector("[data-slot=scope-project] button").textContent'), '전체 시작');
  assert.equal(await evaluate('document.querySelector("[data-scope-pause]")'), null);
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-key")].map(e=>e.textContent)'), ['THR1', 'THR2']);
  assert.equal(await evaluate('document.querySelector("[data-goal-summary]").textContent'), '전체 2 / 완료 1');
  await evaluate('document.querySelector("#task-search").value="실제 명령";document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  assert.equal(await evaluate('document.querySelector("[data-goal-summary]").textContent'), '전체 2 / 완료 1', 'filtering does not change Goal totals');
  await evaluate('document.querySelector("#task-search").value="";document.querySelector("#task-search").dispatchEvent(new Event("input"));uiRunning=true;window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('!document.querySelector("[data-goal-running]").hidden');
  await evaluate('document.querySelector(".goal-table-group").open=false');
  assert.equal(await evaluate('document.querySelector("[data-goal-running]").getClientRects().length > 0'), true);
  await evaluate('document.querySelector(".goal-table-group").open=true');
  assert.equal(await evaluate('document.querySelector("[data-slot=scope-project] button").textContent'), '정지');
  assert.match(await evaluate('document.querySelector("[data-task=b]").innerText'), /현재 실행 범위에 포함/);
  assert.equal(await evaluate('document.querySelector("[data-task=b]").dataset.executionSelected'), 'true');
  await evaluate('document.querySelector(".account-mini").open=true');
  assert.match(await evaluate('document.querySelector(".account-summary").innerText'), /OpenAI.*개발 계정.*사용 28%.*초기화.*account-review.*마지막 확인/s);
  assert.doesNotMatch(await evaluate('document.querySelector(".account-summary").innerText'), /revoked-hidden|사용 0%/);
  assert.equal(await evaluate('uiCalls.filter(c=>c.route==="/api/studio/accounts/observe").length'), 0, 'automatic summary refresh reads stored observations');
  await evaluate('document.querySelector("[data-summary-refresh]").click()');
  await wait('document.querySelector(".account-summary").innerText.includes("사용 29%") && document.querySelector(".account-summary").innerText.includes("사용 41%")');
  assert.deepEqual(await evaluate('uiCalls.filter(c=>c.route==="/api/studio/accounts/observe").map(c=>c.q.Account)'), ['account-review', 'account-secondary']);
  await evaluate('uiCalls=[];observeFailure="account-review";document.querySelector("[data-summary-refresh]").click()');
  await wait('document.querySelector(".account-summary").innerText.includes("사용 42%")');
  assert.match(await evaluate('document.querySelector(".account-summary").innerText'), /사용 29%.*사용 42%/s);
  assert.match(await evaluate('document.querySelector("[data-summary-status]").textContent'), /일부 계정/);
  await evaluate('uiCalls=[]');
  await evaluate('document.querySelector("[data-open-theme]").click()'); await frame();
  assert.equal(await evaluate('document.querySelector("#theme-popover").matches(":popover-open")'), true);
  await evaluate('document.querySelector("#theme-popover [data-theme-choice=slate]").click()');
  assert.equal(await evaluate('document.documentElement.dataset.theme'), 'slate');
  assert.equal(await evaluate('document.querySelector(".app-shell").dataset.pageCurrent'), 'work');
  assert.equal(await evaluate('document.activeElement.hasAttribute("data-open-theme")'), true);
  await evaluate('document.querySelector("[data-open-theme]").click();document.querySelector("#theme-popover [data-theme-choice=paper]").click();document.querySelector("[data-task=b] [data-task-detail]").click();document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll(".log-tool").length === 3');
  assert.equal(await evaluate('uiCalls.filter(c=>c.route==="/api/run/tool/query").length'), 0, 'collapsed log does not fetch bodies');
  assert.equal(await evaluate('document.querySelector("#run-tab-2").textContent'), '문제 1');
  assert.equal(await evaluate('document.querySelector("[data-current-briefing], .task-detail-current")'), null);
  await evaluate('document.querySelector(".log-tool summary").click()');
  await wait('document.querySelector(".log-call-evidence").textContent.includes("expected agent identity")');
  assert.match(await evaluate('document.querySelector(".log-call-evidence").innerText'), /실행 종류.*검사 실행.*대상.*internal\/bridge/s);
  assert.match(await evaluate('document.querySelector(".log-call-evidence").innerText'), /종료 코드.*1.*오류 출력/s);
  assert.doesNotMatch(await evaluate('document.querySelector(".run-detail").innerText'), /SECRET_SENTINEL|PRIVATE_SENTINEL/);
  assert.equal(await evaluate('window.uiInjected === undefined && document.querySelector(".log-call-evidence script") === null'), true);
  await shot('ui-cleanup-work-light');
  await evaluate('document.querySelectorAll(".log-tool summary")[2].click()');
  await wait('!!document.querySelector(".log-source-link")');
  await evaluate('document.querySelector(".log-source-link").click()');
  assert.equal(await evaluate('document.querySelector(".log-tool").open'), true);
  assert.match(await evaluate('document.querySelector(".progress-section").textContent'), /crew\/implementer/);
  await evaluate('document.querySelector("#run-tab-2").click()');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-problems]").innerText'), /선행 작업 대기/);
  assert.match(await evaluate('document.querySelector("[data-problems]").innerText'), /단계.*모델 구현.*원인.*작업공간 원본 근거가 없습니다.*재시도.*자동 재시도 없음.*재개 조건.*owner가 원본 근거를 복구합니다.*다음 조치.*Maestro가 누락된 source와 workspace owner 근거를 확인/s);
  await shot('ui-cleanup-problems');
  await evaluate('uiProblem=false;window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("#run-tab-2").hidden');
  assert.equal(await evaluate('document.querySelector("#run-tab-1").getAttribute("aria-selected")'), 'true');
  assert.equal(await evaluate('document.querySelector(".log-tool").open'), true, 'resolved Problems retains open log');
  await evaluate('document.querySelector("[data-open-theme]").click();document.querySelector("#theme-popover [data-theme-choice=slate]").click()');
  await shot('ui-cleanup-work-dark');
  await evaluate('uiShell.navigate("settings")');
  for (const section of ['general', 'roles', 'accounts', 'rotation', 'theme']) {
    await evaluate(`uiShell.settings('${section}')`);
    assert.equal(await evaluate('document.querySelectorAll("[data-settings-panel]:not([hidden])").length'), 1);
  }
  assert.equal(await evaluate('uiCalls.some(c=>["/api/flow/policy/query","/api/flow/policy"].includes(c.route))'), false);
  await evaluate('uiShell.settings("general")'); await shot('ui-cleanup-settings');
  for (const width of [960, 765, 320]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 800, deviceScaleFactor: 1, mobile: false });
    await evaluate('uiShell.navigate("work")'); await frame();
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'viewport overflow at ' + width);
    if (width === 320) await shot('ui-cleanup-mobile');
  }
  const unexpected = await evaluate('uiCalls.map(c=>c.route).filter(route=>!route.endsWith("/query") && !route.endsWith("/stream") && !["/api/crew/current", "/api/studio/role/accounts", "/api/authoring/templates"].includes(route))');
  assert.deepEqual(unexpected, [], 'inspection/theme changes never execute or change policy');
  await evaluate('document.querySelector("#app").replaceChildren();window.fetch=uiOriginalFetch');
  console.log('PASS: coherent workspace hierarchy, totals, running Goal, scoped highlight, inline theme, cached accounts, actual Tool evidence, source link, Problems lifecycle, responsive layout');
}
