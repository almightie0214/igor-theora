import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Presentation fixture: no provider, scheduler, mutation or real project data.
export async function testWorkspaceBrowser(evaluate, command, scratch) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.workspaceFetch = fetch;
    window.workspaceCalls = [];
    window.workspaceOffline = false;
    const task = (ID, Key, Objective) => ({ ID, Key, Objective, Graph: { Nodes: [{ ID: ID + '-implement', Key: 'Implement' }] } });
    window.workspaceGoals = [{ State: 'active', Tasks: { a: 'succeeded', b: 'active', c: 'active', d: 'pending' }, Bundle: {
      Project: 'igor-theora', ID: 'g1', Key: 'WORKSPACE', Objective: '더 나은 작업 공간 만들기', Graph: { ID: 'graph-1', Revision: 1 },
      Tasks: [task('a', 'TASK A', '작업 공간 기반 정리'), task('b', 'TASK B', '그래프와 실행 흐름'), task('c', 'TASK C', '역할별 모델과 계정 설정'), task('d', 'TASK D', '독립 검토와 통합')],
      Edges: [{ From: 'a', To: 'b', Kind: 'requires_success' }, { From: 'a', To: 'c', Kind: 'requires_success' }, { From: 'b', To: 'd', Kind: 'requires_success' }, { From: 'c', To: 'd', Kind: 'requires_success' }]
    } }, { State: 'pending', Tasks: { e: 'pending', f: 'succeeded', g: 'succeeded' }, Bundle: {
      Project: 'igor-theora', ID: 'g2', Key: 'NEXT', Objective: '다음 목표 준비', Graph: { ID: 'graph-2', Revision: 1 }, Tasks: [task('e', 'TASK E', '다음 개선 과제 정리'), task('f', 'TASK F', '검증 완료'), task('g', 'TASK G', '정리 완료')], Edges: []
    } }];
    window.fetch = async (route, options) => {
      workspaceCalls.push(route);
      if (workspaceOffline) throw new Error('offline');
      const payload = JSON.parse(options.body);
      if (route === '/api/flow/tasks/query') return { ok: true, json: async () => structuredClone({ Project: 'igor-theora', Goals: workspaceGoals }) };
      if (route === '/api/flow/runtime/query') return { ok: true, json: async () => ({ Snapshot: { Bundle: workspaceGoals.find(g => g.Bundle.ID === payload.Goal).Bundle }, Frontier: { Nodes: {} }, Nodes: {} }) };
      return { ok: false, status: 404, json: async () => ({ Error: 'fixture_no_evidence' }) };
    };
    document.querySelector('#task-project').value = 'igor-theora';
    document.querySelector('#task-bearer').value = 'test-only';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  const wait = async expression => {
    for (let i = 0; i < 250; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression);
  };
  await wait('document.querySelectorAll("[data-task]").length === 7 && !document.querySelector(".connection-panel").open');
  assert.deepEqual(await evaluate('["goal", "task", "running", "completed"].map(k => document.querySelector("[data-" + k + "-count]").textContent)'), ['2', '7', '2', '3']);
  assert.equal(await evaluate('document.querySelector(".head-metrics").getAttribute("aria-label")'), '프로젝트 작업 요약 · 전체 7개 · 진행 중 2개 · 완료 3개');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-progress-label]").textContent'), /7\s*\/\s*7/);
  assert.equal(await evaluate('document.querySelector("[data-progress]").value'), 3);
  assert.equal(await evaluate('document.querySelector("[data-description]").textContent'), '');
  assert.equal(await evaluate('document.querySelectorAll("[data-goal-nav], #task-goal-filter").length'), 0, 'Goal navigation lives only in the workspace');
  assert.equal(await evaluate('document.querySelectorAll(".goal-group").length'), 2);
  assert.equal(await evaluate('getComputedStyle(document.querySelector(".goal-group > summary")).position'), 'sticky');
  assert.equal(await evaluate('document.querySelectorAll(".scope-bar, [data-endpoint-check], [data-endpoints], [data-relation]").length'), 0);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-slot=tasks]").innerText'), /선택 안내|작업 간 선행 관계|선택한 종료점과 필요한 선행 작업/);
  assert.equal(await evaluate('document.querySelectorAll("foreignObject").length'), 7, 'all Goal Graphs are visible in the workspace');
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 500, deviceScaleFactor: 1, mobile: false });
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  await evaluate(`(() => {const goals=document.querySelector('[data-goals]'),second=document.querySelectorAll('.goal-group')[1];goals.scrollTop=second.offsetTop-goals.offsetTop;})()`);
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  assert.equal(await evaluate(`(() => {const goals=document.querySelector('[data-goals]').getBoundingClientRect(),summary=document.querySelectorAll('.goal-group > summary')[1].getBoundingClientRect();return summary.top>=goals.top&&summary.top<=goals.top+24;})()`), true, 'sticky title switches at the next Goal boundary');
  await evaluate('document.querySelector("[data-goals]").scrollTop=0');
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await verifyTabletWorkspace(evaluate, command);
  await verifyGoalFocus(evaluate, command, scratch);
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click()');
  await evaluate('workspaceGoals[0].Tasks.b="succeeded"');
  await wait('document.querySelector("[data-completed-count]").textContent === "4" && document.querySelector("[data-running-count]").textContent === "1"');
  assert.equal(await evaluate('document.querySelector("[data-task=b]").dataset.state'), 'succeeded');
  assert.match(await evaluate('document.querySelector("[data-slot=detail] [data-task-status]").textContent'), /완료/);
  await wait('document.querySelector("[data-specification]") !== null');
  await evaluate('document.querySelectorAll("[role=tab]")[1].click()');
  await evaluate('document.querySelector("[data-task=e] [data-task-detail]").click()');
  assert.match(await evaluate('document.querySelector(".task-detail-title").textContent'), /TASK E/);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=list]").click(); document.querySelector("[data-task=e] [data-task-detail]").scrollIntoView({block:"center"})');
  const taskTitleWidth = await evaluate('document.querySelector(".task-row-body").getBoundingClientRect().width');
  assert.ok(taskTitleWidth >= 120, `Task title keeps usable width at 320px: ${taskTitleWidth}`);
  await command('Emulation.setTouchEmulationEnabled', { enabled: true });
  const touch = await evaluate('(() => {const r=document.querySelector("[data-task=e] [data-task-detail]").getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2};})()');
  await command('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [touch] });
  await command('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  await wait('!document.querySelector(".detail-area").hidden');
  await command('Emulation.setTouchEmulationEnabled', { enabled: false });
  assert.equal(await evaluate('document.querySelector("[data-mode=list]").getAttribute("aria-pressed")'), 'true', 'view mode survives Goal changes');
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click()');
  assert.equal(await evaluate('document.querySelectorAll("[role=tab]")[1].getAttribute("aria-selected")'), 'true', 'Task detail tab restores after returning');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-open-connect]").click(); document.querySelector("[data-technical-import]").click()');
  assert.equal(await evaluate('document.querySelector(".task-intake").open && document.activeElement.id === "task-draft"'), true);
  await evaluate('document.querySelector("#task-draft").value="preserve this draft"; document.querySelector("[data-open-connect]").click()');
  assert.equal(await evaluate('!document.querySelector(".task-intake").open && document.querySelector(".connection-panel").open && document.activeElement.id === "task-project"'), true, 'Connection must not open behind the draft');
  assert.equal(await evaluate('(() => {const input=document.querySelector("#task-project"),r=input.getBoundingClientRect();return document.elementFromPoint(r.x+r.width/2,r.y+r.height/2)===input;})()'), true, 'Focused authentication input is unobscured');
  assert.equal(await evaluate('document.querySelector("#task-draft").value'), 'preserve this draft');
  await evaluate('document.querySelector("[data-open-connect]").click(); document.querySelector("[data-technical-import]").click()');
  assert.equal(await evaluate('!document.querySelector(".connection-panel").open && document.querySelector(".task-intake").open'), true, 'Draft must not overlap the connection form');
  await evaluate('document.querySelector(".task-intake").open = false; document.querySelector("[data-open-connect]").click()');
  assert.equal(await evaluate('document.querySelector(".connection-panel").open && document.activeElement.id === "task-project"'), true);
  await evaluate('document.querySelector(".connection-panel").open = false; workspaceOffline = true; document.querySelector("[data-refresh]").click()');
  await wait('document.querySelector("[data-list-status]").textContent.includes("갱신 필요")');
  assert.equal(await evaluate('document.querySelector("[data-task-count]").textContent'), '7', 'Stale totals remain tied to the retained snapshot');
  assert.equal(await evaluate('document.querySelector(".freshness").hidden'), false);
  assert.equal(await evaluate('workspaceCalls.every(route => route.endsWith("/query") || route === "/api/flow/scope/progress")'), true, 'navigation and selection issue read-only queries only: ' + JSON.stringify(await evaluate('workspaceCalls')));
  await evaluate('workspaceOffline = false; document.querySelector("[data-refresh]").click()');
  await wait('document.querySelector(".freshness").hidden');
  for (const [width, theme] of [[1440, 'paper'], [1440, 'slate'], [320, 'paper']]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.documentElement.dataset.theme = '${theme}'; window.scrollTo(0, 0); document.activeElement.blur();`);
    // Ensure layout has committed before a viewport-only product screenshot.
    await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
    const shot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(scratch, `workspace-fixture-${theme}-${width}.png`), Buffer.from(shot.data, 'base64'));
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 1600, height: 1100, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=graph]").click(); document.querySelector("[data-task=b] [data-task-detail]").click(); document.querySelector("[data-zoom-fit]").click(); window.scrollTo(0, 0); document.activeElement.blur()');
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  const detailShot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
  await writeFile(path.join(scratch, 'workspace-fixture-detail.png'), Buffer.from(detailShot.data, 'base64'));
  await evaluate('window.fetch = workspaceFetch; document.documentElement.dataset.theme = "paper"');
  console.log('PASS: selected-Goal workspace, Task recovery, endpoint-free navigation, 320px access, stale summary, no mutation; 3 fixture screenshots');
}

async function verifyGoalFocus(evaluate, command, scratch) {
  for (const width of [1440, 320]) for (const theme of ['paper', 'slate', 'forced']) for (const mode of ['graph', 'list']) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    await command('Emulation.setEmulatedMedia', { features: [{ name: 'forced-colors', value: theme === 'forced' ? 'active' : 'none' }] });
    await evaluate(`document.documentElement.dataset.theme = '${theme}'; document.querySelector('[data-mode=${mode}]').click(); document.querySelector('.goal-group').open = true; document.querySelector('.goal-group > summary').focus()`);
    for (const modifiers of [0, 8]) {
      await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers });
      await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers });
    }
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    const focus = await evaluate(`(() => {
      const summary = document.querySelector('.goal-group > summary'), style = getComputedStyle(summary);
      return { focused: summary === document.activeElement && summary.matches(':focus-visible'), open: summary.parentElement.open,
        outlineWidth: parseFloat(style.outlineWidth), outerEdge: parseFloat(style.outlineWidth) + parseFloat(style.outlineOffset), clipped: getComputedStyle(summary.parentElement).overflow === 'clip' };
    })()`);
    assert.equal(focus.focused && !focus.open, true, 'Native keyboard collapse retains visible focus');
    assert.ok(focus.outlineWidth >= 2 && (!focus.clipped || focus.outerEdge <= 0), `${theme}/${width}/${mode}: focused summary outline must remain inside its clipping boundary`);
    if (width === 320 && mode === 'list') {
      const shot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
      await writeFile(path.join(scratch, `goal-focus-${theme}.png`), Buffer.from(shot.data, 'base64'));
    }
    await evaluate('document.querySelector(".goal-group").open = true');
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await command('Emulation.setEmulatedMedia', { features: [] });
  await evaluate('document.documentElement.dataset.theme = "paper"; document.querySelector("[data-mode=graph]").click()');
}

async function verifyTabletWorkspace(evaluate, command) {
  await command('Emulation.setDeviceMetricsOverride', { width: 900, height: 740, deviceScaleFactor: 1, mobile: false });
  for (const mode of ['list', 'graph']) {
    await evaluate(`document.querySelector('[data-mode=${mode}]').click()`);
    const bounds = await evaluate('(() => {const work=document.querySelector(".work-layout").getBoundingClientRect(),goals=document.querySelector("[data-goals]").getBoundingClientRect();return {workBottom:work.bottom,goalsBottom:goals.bottom};})()');
    assert.ok(bounds.goalsBottom <= bounds.workBottom + 1, `${mode}: tablet workspace clipped: ${JSON.stringify(bounds)}`);
    await evaluate('document.querySelector("[data-goals]").scrollTop=document.querySelector("[data-goals]").scrollHeight');
    const last = await evaluate('(() => {const task=document.querySelector("[data-task=d]"),r=task.getBoundingClientRect(),w=document.querySelector(".work-layout").getBoundingClientRect();return {top:r.top,bottom:r.bottom,workBottom:w.bottom};})()');
    // A graph has its own scrollbar. Bring its final card into that visible
    // viewport without scrolling the application or relying on clipped parents.
    if (mode === 'list') assert.ok(last.top >= 0 && last.bottom <= last.workBottom, 'Final list Task is reachable');
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-goals]").scrollTop=0');
}
