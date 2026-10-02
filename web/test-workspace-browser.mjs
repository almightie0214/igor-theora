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
    const task = (ID, Key, Objective) => ({ ID, Key, Objective, Workflow: { WorkflowRun: ID + '-workflow', Units: [{ ID: ID + '-implement', Key: 'Implement' }] } });
    window.workspaceGoals = [{ State: 'active', Tasks: { a: 'completed', b: 'running', c: 'running', d: 'registered' }, Bundle: {
      Project: 'igor-theora', ID: 'g1', Key: 'WORKSPACE', Objective: '더 나은 작업 공간 만들기', Graph: { ID: 'graph-1', Revision: 1 },
      Tasks: [task('a', 'T10', '작업 공간 기반 정리'), task('b', 'T2', '그래프와 실행 흐름'), task('c', 'T1', '역할별 모델과 계정 설정'), task('d', 'T11', '독립 검토와 통합')],
      Edges: [{ From: 'a', To: 'b', Kind: 'requires_success' }, { From: 'a', To: 'c', Kind: 'requires_success' }, { From: 'b', To: 'd', Kind: 'requires_success' }, { From: 'c', To: 'd', Kind: 'requires_success' }]
    } }, { State: 'pending', Tasks: { e: 'registered', f: 'completed', g: 'completed' }, Bundle: {
      Project: 'igor-theora', ID: 'g2', Key: 'NEXT', Objective: '다음 목표 준비', Graph: { ID: 'graph-2', Revision: 1 }, Tasks: [task('e', 'T3', '다음 개선 과제 정리'), task('f', 'T1', '검증 완료'), task('g', 'T2', '정리 완료')], Edges: []
    } }];
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { window.workspaceChanged = () => c.enqueue(new TextEncoder().encode('event: changed\\ndata: {}\\n\\n')); c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      workspaceCalls.push(route);
      if (workspaceOffline) throw new Error('offline');
      const payload = JSON.parse(options.body);
      if (route === '/api/execution/control/query') return { ok: true, json: async () => ({Project:'igor-theora', ScopeRevision:1, Pause:{Project:'igor-theora',Revision:0,Paused:false}, Targets: workspaceGoals.flatMap(goal => goal.Bundle.Tasks.map(task => ({Target:{Kind:'task',Project:'igor-theora',Goal:goal.Bundle.ID,Task:task.ID},Action:goal.Tasks[task.ID]==='running'?'stop':goal.Tasks[task.ID]==='completed'?'none':'start',Shape:{Selected:goal.Tasks[task.ID]==='running',Lifecycle:goal.Tasks[task.ID],Owner:'flow',Reason:'fixture',DetailsStatus:'ok'}})))}) };
      if (route === '/api/flow/tasks/query') return { ok: true, json: async () => structuredClone({ Project: 'igor-theora', Goals: workspaceGoals }) };
      if (route === '/api/flow/runtime/query') return { ok: true, json: async () => ({ Snapshot: { Bundle: workspaceGoals.find(g => g.Bundle.ID === payload.Goal).Bundle }, Frontier: { Units: {} }, Units: {} }) };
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
  await wait('document.querySelectorAll(".goal-table-group").length === 2 && document.querySelectorAll("[data-task]").length === 4 && !document.querySelector(".connection-panel").open');
  assert.deepEqual(await evaluate('["goal", "task", "running", "completed"].map(k => document.querySelector("[data-" + k + "-count]").textContent)'), ['2', '7', '2', '3']);
  assert.equal(await evaluate('document.querySelector(".head-metrics").getAttribute("aria-label")'), '프로젝트 작업 요약 · 전체 7개 · 실행 중 2개 · 완료 3개');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-progress-label]").textContent'), /7\s*\/\s*7/);
  assert.equal(await evaluate('document.querySelector("[data-progress]").value'), 3);
  assert.equal(await evaluate('document.querySelector("[data-description]").textContent'), '');
  assert.equal(await evaluate('document.querySelectorAll("[data-goal-nav], #task-goal-filter").length'), 0, 'Goal navigation lives only in the workspace');
  assert.equal(await evaluate('document.querySelector(".task-list-columns").firstElementChild.textContent'), 'Goal 2 / Tasks 7');
  assert.equal(await evaluate('document.querySelector("[data-goals] .task-list-columns")'), null, 'table header stays outside the scrolling rows');
  assert.equal(await evaluate('document.querySelector(".boardtools h2, .list-status-row")'), null);
  assert.equal(await evaluate('document.querySelector("[data-refresh]")'), null, 'manual refresh is absent');
  assert.equal(await evaluate('document.querySelector(".topbar [data-open-authoring]")'), null);
  assert.equal(await evaluate('document.querySelector(".goal-authoring").getBoundingClientRect().height'), 0, 'moved authoring opener leaves no empty strip');
  assert.equal(await evaluate(`(() => {const controls=[document.querySelector('[data-open-authoring]'),document.querySelector('.task-search'),document.querySelector('.view-toggle')].map(node=>node.getBoundingClientRect());return Math.max(...controls.map(r=>r.top+r.height/2))-Math.min(...controls.map(r=>r.top+r.height/2))<2;})()`), true, 'new Goal, search and view mode share one row');
  assert.equal(await evaluate(`(() => {const table=document.querySelector('.task-list-table').getBoundingClientRect(),goals=document.querySelector('[data-goals]').getBoundingClientRect(),style=getComputedStyle(document.querySelector('.task-list-table'));return Math.abs(table.left-goals.left)<1&&Math.abs(table.right-goals.right)<1&&parseFloat(style.borderRadius)===0;})()`), true, 'table uses the full workspace width without a card shell');
  assert.notEqual(await evaluate('getComputedStyle(document.querySelector(".task-list-columns")).backgroundColor'), await evaluate('getComputedStyle(document.querySelector(".goal-table-row")).backgroundColor'), 'header and Goal rows have distinct surfaces');
  assert.equal(await evaluate('document.querySelectorAll(".scope-bar, [data-endpoint-check], [data-endpoints], [data-relation]").length'), 0);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-slot=tasks]").innerText'), /선택 안내|작업 간 선행 관계|선택한 종료점과 필요한 선행 작업/);
  assert.equal(await evaluate('document.querySelectorAll(".task-graph-scroll").length'), 1, 'Graph mode renders one Graph');
  assert.equal(await evaluate('document.querySelectorAll(".graph-toolbar").length'), 1, 'Graph controls render once');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>group.open)'), [true, false]);
  await evaluate('document.querySelectorAll(".goal-table-row")[1].click()');
  await wait('document.querySelector("[data-task=e]") !== null');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>group.open)'), [false, true], 'Graph Goal rows behave as an accordion');
  assert.equal(await evaluate('document.querySelectorAll(".task-graph-scroll").length'), 1);
  await evaluate('document.querySelectorAll(".goal-table-row")[0].click()');
  await wait('document.querySelector("[data-task=b]") !== null');
  await evaluate('document.querySelector("#task-search").value="다음";document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  await wait('document.querySelector("[data-task=e]") !== null');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>group.open)'), [true], 'Graph search activates the only matching Goal');
  assert.equal(await evaluate('document.querySelectorAll(".task-graph-scroll").length'), 1);
  assert.equal(await evaluate('document.querySelectorAll(".graph-toolbar").length'), 1);
  await evaluate('document.querySelector("#task-search").value="";document.querySelector("#task-search").dispatchEvent(new Event("input"));document.querySelectorAll(".goal-table-row")[0].click()');
  await wait('document.querySelector("[data-task=b]") !== null');
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 500, deviceScaleFactor: 1, mobile: false });
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  const headerTop = await evaluate('document.querySelector(".task-list-columns").getBoundingClientRect().top');
  await evaluate(`document.querySelector('[data-goals]').scrollTop=200`);
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  assert.equal(await evaluate(`(() => {const goals=document.querySelector('[data-goals]').getBoundingClientRect(),header=document.querySelector('.task-list-columns').getBoundingClientRect();return Math.abs(header.top-${headerTop})<2&&Math.abs(header.bottom-goals.top)<2;})()`), true, 'table header remains fixed while rows scroll');
  await evaluate('document.querySelector("[data-mode=list]").click(); document.querySelector("[data-goals]").scrollTop=80');
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  assert.equal(await evaluate(`(() => {const goals=document.querySelector('[data-goals]').getBoundingClientRect(),goal=document.querySelector('.goal-table-row').getBoundingClientRect();return document.querySelector('[data-goals]').scrollTop>=60&&Math.abs(goal.top-goals.top)<2;})()`), true, 'the Goal for visible Tasks remains pinned below the table header');
  await evaluate('document.querySelector("[data-goals]").scrollTop=0');
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await verifyTabletWorkspace(evaluate, command);
  await verifyGoalFocus(evaluate, command, scratch);
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click()');
  await evaluate('workspaceGoals[0].Tasks.b="completed"; workspaceChanged()');
  await wait('document.querySelector("[data-completed-count]").textContent === "4" && document.querySelector("[data-running-count]").textContent === "1"');
  assert.equal(await evaluate('document.querySelector("[data-task=b]").dataset.state'), 'completed');
  assert.match(await evaluate('document.querySelector("[data-task=b] [data-task-status]").textContent'), /완료/);
  await wait('document.querySelector("[data-specification]") !== null');
  await evaluate('document.querySelectorAll("[role=tab]")[1].click()');
  await evaluate('document.querySelectorAll(".goal-table-row")[1].click()');
  await wait('document.querySelector("[data-task=e]") !== null');
  await evaluate('document.querySelector("[data-task=e] [data-task-detail]").click()');
  assert.match(await evaluate('document.querySelector(".task-detail-title").textContent'), /T3/);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=list]").click(); document.querySelector("[data-task=e] .task-row-main").scrollIntoView({block:"center"})');
  assert.equal(await evaluate('document.querySelectorAll(".task-list-table").length'), 1, 'all Goals share one table');
  assert.equal(await evaluate('document.querySelectorAll(".goal-table-group").length'), 2);
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>group.open)'), [true, true], 'Graph accordion state does not overwrite List disclosures');
  assert.equal(await evaluate('document.querySelector(".goal-group")'), null, 'list mode has no floating Goal summary');
  assert.deepEqual(await evaluate('[...document.querySelector(".goal-table-group").querySelectorAll(".task-row-key")].map(node=>node.textContent)'), ['T1', 'T2', 'T10', 'T11']);
  assert.equal(await evaluate('parseFloat(getComputedStyle(document.querySelector(".goal-table-row .goal-title")).fontSize) > parseFloat(getComputedStyle(document.querySelector(".task-row-name")).fontSize)'), true, 'Goal title is visually stronger than Task content');
  await evaluate('document.querySelector("#task-search").value="정리";document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>[...group.querySelectorAll(".task-row-key")].map(node=>node.textContent))'), [['T10'], ['T2', 'T3']], 'search keeps matching Goals and numeric order');
  await evaluate('document.querySelector("#task-search").value="";document.querySelector("#task-search").dispatchEvent(new Event("input"));document.querySelector(".goal-table-group").open=true');
  await evaluate('document.querySelector(".goal-table-row").scrollIntoView({block:"center"})');
  const goalBlank = await evaluate(`(() => {const row=document.querySelector('.goal-table-row'),r=row.getBoundingClientRect(),points=[[r.right-5,r.top+r.height/2],[r.left+r.width*.8,r.top+r.height/2]];for(const [x,y] of points){const target=document.elementFromPoint(x,y);if(target?.closest('.goal-table-row')===row&&!target.closest('button, a, input, select, textarea'))return {x,y,interactive:false,goal:true};}return {interactive:false,goal:false};})()`);
  assert.deepEqual([goalBlank.interactive, goalBlank.goal], [false, true], 'Goal blank-row test uses a non-interactive hit point');
  await command('Input.dispatchMouseEvent', { type: 'mousePressed', x: goalBlank.x, y: goalBlank.y, button: 'left', clickCount: 1 });
  await command('Input.dispatchMouseEvent', { type: 'mouseReleased', x: goalBlank.x, y: goalBlank.y, button: 'left', clickCount: 1 });
  await wait('!document.querySelector(".goal-table-group").open');
  const goalBlankOpen = await evaluate(`(() => {const row=document.querySelector('.goal-table-row'),r=row.getBoundingClientRect(),x=r.right-5,y=r.top+r.height/2;return {x,y};})()`);
  await command('Input.dispatchMouseEvent', { type: 'mousePressed', x: goalBlankOpen.x, y: goalBlankOpen.y, button: 'left', clickCount: 1 });
  await command('Input.dispatchMouseEvent', { type: 'mouseReleased', x: goalBlankOpen.x, y: goalBlankOpen.y, button: 'left', clickCount: 1 });
  await wait('document.querySelector(".goal-table-group").open');
  const taskTitleWidth = await evaluate('document.querySelector(".task-row-body").getBoundingClientRect().width');
  assert.ok(taskTitleWidth >= 120, `Task title keeps usable width at 320px: ${taskTitleWidth}`);
  await evaluate('document.querySelector("[data-close-detail]").click()');
  await command('Emulation.setTouchEmulationEnabled', { enabled: true });
  await evaluate('document.querySelector("[data-task=e] .task-row-main").scrollIntoView({block:"center"})');
  const touch = await evaluate('(() => {const r=document.querySelector("[data-task=e] .task-row-body").getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2};})()');
  await command('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [touch] });
  await command('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  await wait('!document.querySelector(".detail-area").hidden');
  await command('Emulation.setTouchEmulationEnabled', { enabled: false });
  assert.equal(await evaluate('document.querySelector("[data-mode=list]").getAttribute("aria-pressed")'), 'true', 'view mode survives Goal changes');
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click()');
  assert.equal(await evaluate('document.querySelectorAll("[role=tab]")[1].getAttribute("aria-selected")'), 'true', 'Task detail tab restores after returning');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('document.querySelector("[data-goals]").scrollWidth <= document.querySelector("[data-goals]").clientWidth + 1'), true, 'nested table has no horizontal scrollbar');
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
  await evaluate('document.querySelector(".connection-panel").open = false; workspaceOffline = true; window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("[data-list-status]").textContent.includes("갱신 필요")');
  assert.equal(await evaluate('document.querySelector("[data-task-count]").textContent'), '7', 'Stale totals remain tied to the retained snapshot');
  assert.equal(await evaluate('document.querySelector(".freshness").hidden'), false);
  assert.equal(await evaluate('workspaceCalls.every(route => route.endsWith("/query") || route === "/api/flow/scope/progress")'), true, 'navigation and selection issue read-only queries only: ' + JSON.stringify(await evaluate('workspaceCalls')));
  await evaluate('workspaceOffline = false; window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector(".freshness").hidden');
  for (const [width, theme] of [[1440, 'paper'], [1440, 'slate'], [320, 'paper']]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.documentElement.dataset.theme = '${theme}'; window.scrollTo(0, 0); document.querySelector('main').scrollTop=0; document.querySelector('.work-layout').scrollTop=0; document.querySelector('[data-goals]').scrollTop=0; document.activeElement.blur();`);
    // Ensure layout has committed before a viewport-only product screenshot.
    await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
    if (width === 320) {
      const fixedRows = await evaluate(`(() => {const toolbar=document.querySelector('.boardtools').getBoundingClientRect(),header=document.querySelector('.task-list-columns').getBoundingClientRect(),goals=document.querySelector('[data-goals]').getBoundingClientRect();return {toolbar:[toolbar.top,toolbar.bottom],header:[header.top,header.bottom],goals:[goals.top,goals.bottom],scrolls:[document.querySelector('main').scrollTop,document.querySelector('.work-layout').scrollTop,document.querySelector('[data-goals]').scrollTop]};})()`);
      assert.ok(fixedRows.toolbar[0] >= 0 && fixedRows.toolbar[1] <= fixedRows.header[0] + 1 && fixedRows.header[1] <= fixedRows.goals[0] + 1, `mobile toolbar/header rows visible: ${JSON.stringify(fixedRows)}`);
    }
    const shot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(scratch, `workspace-fixture-${theme}-${width}.png`), Buffer.from(shot.data, 'base64'));
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 1600, height: 1100, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=graph]").click(); if(!document.querySelector("[data-task=b]")) document.querySelectorAll(".goal-table-row")[0].click()');
  await wait('document.querySelector("[data-task=b]") !== null');
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click(); document.querySelector("[data-zoom-fit]").click(); window.scrollTo(0, 0); document.activeElement.blur()');
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  const detailShot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
  await writeFile(path.join(scratch, 'workspace-fixture-detail.png'), Buffer.from(detailShot.data, 'base64'));
  await evaluate('window.fetch = workspaceFetch; document.documentElement.dataset.theme = "paper"');
  console.log('PASS: nested Goal/Task table, numeric Task order, full-row selection, Graph recovery, 320px access, stale summary, no mutation; 3 fixture screenshots');
}

async function verifyGoalFocus(evaluate, command, scratch) {
  for (const width of [1440, 320]) for (const theme of ['paper', 'slate', 'forced']) for (const mode of ['graph', 'list']) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    await command('Emulation.setEmulatedMedia', { features: [{ name: 'forced-colors', value: theme === 'forced' ? 'active' : 'none' }] });
    await evaluate(`document.documentElement.dataset.theme = '${theme}'; document.querySelector('[data-mode=${mode}]').click(); (()=>{const control=document.querySelector('.goal-table-row');if(!control.parentElement.open)control.click();control.focus();})()`);
    for (const modifiers of [0, 8]) {
      await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers });
      await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers });
    }
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    const focus = await evaluate(`(() => {
      const control = document.querySelector('.goal-table-row'), style = getComputedStyle(control);
      return { focused: control === document.activeElement && control.matches(':focus-visible'), open: control.parentElement.open,
        outlineWidth: parseFloat(style.outlineWidth), outerEdge: parseFloat(style.outlineWidth) + parseFloat(style.outlineOffset), clipped: getComputedStyle(control.parentElement).overflow === 'clip' };
    })()`);
    assert.equal(focus.focused && focus.open === (mode === 'graph'), true, `${mode === 'graph' ? 'Active Graph Goal remains open' : 'List Goal collapses'} with visible keyboard focus`);
    assert.ok(focus.outlineWidth >= 2 && (!focus.clipped || focus.outerEdge <= 0), `${theme}/${width}/${mode}: focused summary outline must remain inside its clipping boundary`);
    if (width === 320 && mode === 'list') {
      const shot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
      await writeFile(path.join(scratch, `goal-focus-${theme}.png`), Buffer.from(shot.data, 'base64'));
    }
    if (mode === 'graph') {
      await evaluate('document.querySelectorAll(".goal-table-row")[1].focus()');
      await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' });
      await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
      await evaluate('new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)))');
      assert.deepEqual(await evaluate('[...document.querySelectorAll(".goal-table-group")].map(group=>group.open)'), [false, true], 'keyboard switches the single Graph Goal');
      await evaluate('document.querySelectorAll(".goal-table-row")[0].click()');
    } else await evaluate('document.querySelector(".goal-table-group").open=true');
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
    if (mode === 'list') assert.ok(last.top >= 0 && last.bottom <= last.workBottom, 'Final list Task is reachable');
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-goals]").scrollTop=0');
}
