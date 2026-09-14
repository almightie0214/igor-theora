import assert from 'node:assert/strict';
import { testViewportBrowser } from './test-viewport-browser.mjs';
import { testGraphResize } from './test-graph-resize-browser.mjs';

export async function testGraphBrowser(evaluate, command) {
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.graphCalls = [];
    window.runtimeFails = false;
    window.graphBundle = { Project: 'p', ID: 'g', Key: 'goal', Objective: 'Graph fixture', Graph: { ID: 'graph', Revision: 1 },
      Tasks: ['a','b','c','d'].map(ID => ({ ID, Key: ID, Objective: 'Task ' + ID, Graph: { Nodes: [{ ID: ID + '-implement', Key: 'Implement' }] } })),
      Edges: [{ From: 'a', To: 'b', Kind: 'requires_success' }, { From: 'a', To: 'c', Kind: 'requires_success' }, { From: 'b', To: 'd', Kind: 'requires_success' }] };
    window.savedFetch = fetch;
    window.fetch = async (route, options) => {
      graphCalls.push(route);
      if (route === '/api/execution/query') return { ok: true, json: async () => ({ Flow: { Status: 'ok', Data: {
        Runtime: { Snapshot: { Bundle: graphBundle }, Tasks: { a: 'succeeded', b: 'parked', c: 'active', d: 'pending' },
          Frontier: { Nodes: { 'b-implement': { Task: 'b', Reasons: [{ Code: 'budget_exhausted' }] } } }, Nodes: {} },
        Scope: { Revision: 1, Members: ['a','b','c','d'].map(Task => ({ Goal: 'g', Task })) }, Control: {}, Runs: []
      } } }) };
      if (route.endsWith('/runtime/query')) {
        if (window.pendingRuntime) return new Promise(resolve => pendingRuntime.push(resolve));
        if (runtimeFails) throw new Error('offline');
        return { ok: true, json: async () => ({ Snapshot: { Bundle: graphBundle },
          Frontier: { Nodes: { 'b-implement': { Task: 'b', State: 'waiting', Reasons: [{ Code: 'capacity_wait' }] } } }, Nodes: {} }) };
      }
      return { ok: true, json: async () => ({ Project: 'p', Goals: [{ Bundle: graphBundle, State: 'active', Tasks: { a: 'succeeded', b: 'pending', c: 'running', d: 'pending' } }] }) };
    };
    document.querySelector('#task-project').value = 'p';
    document.querySelector('#task-bearer').value = 'fixture';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression);
  };
  await wait('document.querySelectorAll("[data-task]").length === 4');
  await evaluate('document.querySelector("[data-mode=graph]").click()');
  assert.equal(await evaluate('document.querySelectorAll(".task-edge").length'), 3);
  assert.equal(await evaluate('document.querySelectorAll("foreignObject [data-task]").length'), 4, 'internal Nodes are not Task graph nodes');
  await evaluate('document.querySelector("[data-task=d] [data-endpoint-check]").click()');
  assert.equal(await evaluate('document.querySelectorAll(".task-edge[data-related=true]").length'), 2, 'transitive predecessor edges only');
  assert.equal(await evaluate('document.querySelectorAll("[data-draft-predecessor=true]").length'), 2);
  await evaluate('document.querySelector("[data-task=d] [data-endpoint-check]").click()');
  await wait('document.querySelector("[data-task=b]").textContent.includes("예산 소진")');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-task=b]").textContent'), /parked|실패/);
  await evaluate('document.querySelector("[data-task=b] [data-task-detail]").click()');
  await wait('document.querySelector("[data-slot=detail]").textContent.includes("자원 대기")');
  assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
  assert.match(await evaluate('document.querySelector("[data-task=a]").textContent'), /선행/);
  assert.match(await evaluate('document.querySelector("[data-task=c]").textContent'), /병렬 가능/);
  assert.match(await evaluate('document.querySelector("[data-task=d]").textContent'), /후속/);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-slot=detail]").innerText'), /Source overlap|admission|NodeRun/);
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-task=b] [data-task-detail]").click()');
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 0, 'detail leaves endpoints unchanged');
  await evaluate('document.querySelector("[data-task=b] [data-endpoint-check]").click()');
  for (const task of ['a', 'c']) await evaluate(`document.querySelector('[data-task=${task}] [data-endpoint-check]').click()`);
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 3, 'dependent endpoints coexist without modifiers');
  await evaluate('document.querySelector("[data-task=a] [data-endpoint-check]").click()');
  await evaluate('document.querySelector("[data-task=c] [data-endpoint-check]").focus()');
  await command('Input.dispatchKeyEvent', { type: 'keyDown', key: ' ', code: 'Space', windowsVirtualKeyCode: 32 });
  await command('Input.dispatchKeyEvent', { type: 'keyUp', key: ' ', code: 'Space', windowsVirtualKeyCode: 32 });
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 1, 'native Space toggles once');
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-mode=list]").click()');
  assert.equal(await evaluate('document.querySelector("[data-task=b] [data-endpoint-check]").checked'), true);
  await evaluate('document.querySelector("#task-search").value = "Task c"; document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  assert.match(await evaluate('document.querySelector("[data-endpoints]").textContent'), /Task b/);
  assert.match(await evaluate('document.querySelector("[data-endpoints]").textContent'), /필터에 가려진 선택 1개/);
  await evaluate('document.querySelector("[data-remove-endpoint]").click()');
  assert.match(await evaluate('document.querySelector("[data-endpoints]").textContent'), /종료점 0개/);
  assert.equal(await evaluate('document.activeElement.matches("[data-endpoints]")'), true, 'last removal preserves focus on the selection group');
  await evaluate('document.querySelector("[data-task=c] [data-endpoint-check]").click(); document.querySelector("[data-clear-endpoints]").click()');
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 0);

  await evaluate('document.querySelector("#task-search").value = ""; document.querySelector("#task-search").dispatchEvent(new Event("input")); runtimeFails = true; document.querySelector("[data-task=b] [data-task-detail]").click()');
  await wait('document.querySelector("[data-slot=detail]").textContent.includes("불러오지 못")');
  assert.equal(await evaluate('graphCalls.every(r => ["/api/flow/tasks/query", "/api/flow/runtime/query", "/api/execution/query", "/api/development/query"].includes(r))'), true, JSON.stringify(await evaluate('graphCalls')));
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=graph]").click()');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  // Reject out-of-order reads and mismatched revisions rather than attaching
  // evidence from the previously selected Task/Graph to the current detail.
  await evaluate(`window.pendingRuntime = [];
    document.querySelector('[data-task=b] [data-task-detail]').click();
    document.querySelector('[data-task=c] [data-task-detail]').click();
    pendingRuntime[1]({ ok: true, json: async () => ({ Snapshot: { Bundle: { ...graphBundle, Graph: { ID: 'graph', Revision: 2 } } } }) });`);
  await wait('document.querySelector("[data-slot=detail]").textContent.includes("불러오지 못")');
  await evaluate(`pendingRuntime[0]({ ok: true, json: async () => ({ Snapshot: { Bundle: graphBundle }, Frontier: { Nodes: {} }, Nodes: {} }) });`);
  assert.match(await evaluate('document.querySelector("[data-slot=detail]").textContent'), /Task c/);
  assert.match(await evaluate('document.querySelector("[data-slot=detail]").textContent'), /불러오지 못/);
  // A transitive dependency must not hide the direct A→C edge under B.
  await evaluate(`delete window.pendingRuntime;
    graphBundle = { ...graphBundle, Tasks: graphBundle.Tasks.slice(0, 3), Edges: [
      { From: 'a', To: 'b', Kind: 'requires_success' },
      { From: 'b', To: 'c', Kind: 'requires_success' },
      { From: 'a', To: 'c', Kind: 'requires_success' }
    ] };
    document.querySelector('[data-refresh]').click();`);
  await wait('document.querySelectorAll("foreignObject").length === 3');
  const routing = await evaluate(`(() => {
    const cards = [...document.querySelectorAll('foreignObject')].map(n => n.getBBox());
    const paths = [...document.querySelectorAll('.task-edge')];
    const samples = paths.map(path => {
      const points = [];
      for (let d = 1; d < path.getTotalLength(); d += 1) points.push(path.getPointAtLength(d));
      return points;
    });
    return {
      covered: samples.some(points => points.some(p => cards.some(b => p.x > b.x + 1 && p.x < b.x + b.width - 1 && p.y > b.y + 1 && p.y < b.y + b.height - 1))),
      // The direct edge needs a visible segment not shared by either chain edge.
      distinct: samples[2].some(p => samples.slice(0, 2).every(points => points.every(q => Math.hypot(p.x - q.x, p.y - q.y) > 6))),
      arrowSeparation: Math.abs(paths[1].getPointAtLength(paths[1].getTotalLength()).y - paths[2].getPointAtLength(paths[2].getTotalLength()).y)
    };
  })()`);
  assert.equal(routing.covered, false, 'Task Edge paths must stay outside card interiors');
  assert.equal(routing.distinct, true, 'A→C must have its own visible route');
  assert.ok(routing.arrowSeparation > 10, 'B→C and A→C arrowheads must be separated');
  await evaluate(`graphBundle.Tasks[1].Objective='긴 작업 제목 / very-long-unbroken-identity-'.repeat(16);
    document.querySelector('[data-refresh]').click()`);
  await wait(`document.querySelector('[data-task=b] strong').textContent.length > 400`);
  await evaluate('new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))');
  assert.equal(await evaluate(`(() => {
    const card=document.querySelector('[data-task=b]'), box=card.parentElement.getBBox();
    return box.height>160 && card.scrollHeight<=box.height+1 && card.scrollWidth<=box.width;
  })()`), true, 'long titles grow the routed card rather than clipping or shrinking');
  assert.equal(await evaluate(`getComputedStyle(document.querySelector('foreignObject')).overflow`), 'visible', 'selection and parallel outlines extend beyond the card');
  assert.equal(await evaluate(`document.querySelector('[data-goals]').innerText.includes('requires_success')`), false);
  assert.match(await evaluate(`document.querySelector('[data-task=c]').textContent`), /선행 작업: 긴 작업 제목.*Task a/);
  await testGraphResize(evaluate, command);
  await testViewportBrowser(evaluate, command);
  await evaluate('window.fetch = savedFetch');
  console.log('PASS: Task Graph edges, relations, explicit checkbox/native keyboard selection, shared list draft, details, resource reason/error, no execution, narrow layout');
}
