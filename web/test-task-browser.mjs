import assert from 'node:assert/strict';

// Transport fixture only: browser behavior is checked here; the Go API regression
// uses the real Flow publish/query transaction and replay receipt.
export async function testTaskBrowser(evaluate, command) {
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.originalFetch = window.fetch;
    window.taskCalls = [];
    window.taskQueryFails = false;
    window.taskPublished = false;
    window.taskDraft = { Project: 'project', CommandID: 'browser-command', ExpectedCurrentRevision: 0, Bundle: {
      Project: 'project', ID: 'goal', Key: 'goal-key', Objective: '<img src=x onerror=alert(1)>',
      Graph: { ID: 'graph', Revision: 1 }, Edges: [], Tasks: [
        { ID: 'task-a', Key: 'alpha', Objective: '첫 번째 작업', Workflow: { WorkflowRun: 'workflow-a', Units: [{ ID: 'a' }], Required: ['a'] } },
        { ID: 'task-b', Key: 'beta', Objective: '두 번째 작업', Workflow: { WorkflowRun: 'workflow-b', Units: [{ ID: 'b' }], Required: ['b'] } }
      ]
    } };
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      taskCalls.push([route, JSON.parse(options.body)]);
      if (route.endsWith('/publish')) return new Promise(resolve => { window.acceptTask = () => {
        taskPublished = true;
        resolve({ ok: true, json: async () => ({ GoalID: 'goal', Graph: taskDraft.Bundle.Graph }) });
      }; });
      if (taskQueryFails) throw new Error('offline');
      if (route === '/api/execution/control/query') return {ok:true,json:async()=>({Project:'project',Pause:{Project:'project'},Targets:['task-a','task-b'].map(Task=>({
        Target:{Kind:'task',Project:'project',Goal:'goal',Task},Shape:{Selected:Task==='task-b',Lifecycle:Task==='task-b'?'running':'registered',Owner:'flow',Reason:'fixture',DetailsStatus:'ok'}
      }))})};
      return { ok: true, json: async () => ({ Project: 'project', Goals: taskPublished ? [{ Bundle: taskDraft.Bundle, State: 'active', Tasks: { 'task-a': 'registered', 'task-b': 'running' } }] : [] }) };
    };
    document.querySelector('#task-project').value = 'project';
    document.querySelector('#task-bearer').value = 'test-memory-bearer';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}`);
  };
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("목표 0개")');
  await evaluate('document.querySelector("[data-mode=list]").click()');
  assert.equal(await evaluate('document.querySelector("#task-bearer").value'), '');
  assert.match(await evaluate('document.querySelector("[data-goals]").textContent'), /등록된 목표와 작업이 없습니다/);
  await evaluate(`document.querySelector('.task-intake').open = true;
    document.querySelector('#task-draft').value = '{';
    document.querySelector('[data-publish]').requestSubmit();`);
  assert.match(await evaluate('document.querySelector("#draft-validation").textContent'), /입력 오류/);
  assert.equal(await evaluate('taskCalls.filter(([route]) => route.endsWith("/publish")).length'), 0);
  await evaluate(`document.querySelector('#task-draft').value = JSON.stringify(taskDraft);
    document.querySelector('[data-publish]').requestSubmit();
    document.querySelector('[data-publish]').requestSubmit();`);
  assert.equal(await evaluate('taskCalls.filter(([route]) => route.endsWith("/publish")).length'), 1);
  assert.match(await evaluate('document.querySelector("[data-command]").textContent'), /저장 중|결과 확인 필요/);
  assert.equal(await evaluate('document.querySelector("#task-draft").readOnly'), true);
  assert.equal(await evaluate('document.querySelectorAll(".goal-table-group").length'), 0);
  await evaluate('acceptTask()');
  await waitFor('document.querySelector("[data-command]").textContent.includes("저장됨") && document.querySelectorAll(".goal-table-group li").length === 2');
  assert.equal(await evaluate('document.querySelectorAll("[data-goals] img").length'), 0, 'owner text is not markup');
  assert.match(await evaluate('document.querySelector(".goal-table-group").textContent'), /실행 중/);
  const callsBeforeDisclosure = await evaluate('taskCalls.length');
  // Keyboard collapse, then search and owner replacement must retain it.
  await evaluate('document.querySelector(".goal-table-row").focus()');
  await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' });
  await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
  await waitFor('!document.querySelector(".goal-table-group").open');
  await evaluate('document.querySelector("#task-search").value = "beta"; document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  assert.equal(await evaluate('document.querySelectorAll(".goal-table-group li").length'), 1);
  assert.equal(await evaluate('document.querySelector(".goal-table-group").open'), false);
  assert.equal(await evaluate('taskCalls.length'), callsBeforeDisclosure, 'filter/collapse do not dispatch');
  const callsBeforeRefresh = await evaluate('taskCalls.length');
  await evaluate('window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor(`taskCalls.length > ${callsBeforeRefresh} && document.querySelector("[data-list-status]").textContent.includes("목표")`);
  assert.equal(await evaluate('document.querySelector(".goal-table-group").open'), false);
  assert.equal(await evaluate('document.querySelectorAll(".goal-table-group li").length'), 1);
  await evaluate('taskQueryFails = true; window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("갱신 필요")');
  assert.equal(await evaluate('document.querySelectorAll(".goal-table-group li").length'), 1, 'stale query retains owner list');
  await evaluate('document.querySelector("[data-page=settings]").click(); document.querySelector("[data-page=work]").click()');
  assert.equal(await evaluate('document.querySelector("#task-search").value'), 'beta');
  assert.equal(await evaluate('JSON.parse(document.querySelector("#task-draft").value).CommandID'), 'browser-command');
  assert.equal(await evaluate('taskCalls.every(([route]) => !/approve|claim|scope\\/(preview|start|stop)/.test(route))'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'intake/list usable at 320px: ' + JSON.stringify(await evaluate('[...document.querySelectorAll("body *")].filter(el => el.getBoundingClientRect().right > innerWidth + 1).slice(0,8).map(el => [el.tagName,el.className,el.getBoundingClientRect().right])')));
  // A committed publish with a lost response stays locked through denied retries
  // and an explicit session renewal, even when list refresh already sees the Goal.
  await evaluate(`window.recoveryBodies = [];
    window.recoveryStatus = 0;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      if (route.endsWith('/publish')) {
        recoveryBodies.push(options.body);
        if (recoveryStatus === 0) throw new Error('committed, response lost');
        if (recoveryStatus !== 200) return { ok: false, status: recoveryStatus, json: async () => ({}) };
        return { ok: true, json: async () => ({ GoalID: 'goal', Graph: taskDraft.Bundle.Graph }) };
      }
      return { ok: true, json: async () => ({ Project: 'project', Goals: [] }) };
    };
    document.querySelector('#task-bearer').value = 'recovery-session';
    document.querySelector('[data-connect]').requestSubmit();`);
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("목표")');
  await evaluate(`taskDraft.CommandID = 'recovery-command';
    document.querySelector('#task-draft').value = JSON.stringify(taskDraft);
    document.querySelector('[data-publish]').requestSubmit();`);
  await waitFor('!document.querySelector("[data-retry]").hidden && !document.querySelector("[data-retry]").disabled');
  for (const status of [401, 403]) {
    await evaluate(`recoveryStatus = ${status}; document.querySelector('[data-retry]').click()`);
    await waitFor('!document.querySelector("[data-retry]").disabled');
    assert.match(await evaluate('document.querySelector("[data-command]").textContent'), /저장 중|결과 확인 필요/);
    assert.equal(await evaluate('document.querySelector("[data-retry]").hidden'), false);
    assert.equal(await evaluate('document.querySelector("#task-draft").readOnly'), true);
    assert.equal(await evaluate('document.querySelector("[data-submit]").disabled'), true);
  }
  await evaluate(`recoveryStatus = 200;
    document.querySelector('#task-bearer').value = 'renewed-session';
    document.querySelector('[data-connect]').requestSubmit();`);
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("목표")');
  assert.match(await evaluate('document.querySelector("[data-command]").textContent'), /저장 중|결과 확인 필요/);
  await evaluate('document.querySelector("[data-retry]").click()');
  await waitFor('document.querySelector("[data-command]").textContent.includes("저장됨")');
  assert.equal(await evaluate('recoveryBodies.length === 4 && recoveryBodies.every(body => body === recoveryBodies[0])'), true);
  assert.equal(await evaluate('document.querySelector("#task-draft").readOnly'), false);
  assert.equal(await evaluate('document.querySelector("[data-retry]").hidden'), true);
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: browser intake validation, explicit session, pending/accepted, double-submit, safe owner list, keyboard collapse, search, refresh/stale retention, 320px layout, no scope commands/storage');
}
