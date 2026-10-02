import assert from 'node:assert/strict';
import { testViewportBrowser } from './test-viewport-browser.mjs';
import { testGraphResize } from './test-graph-resize-browser.mjs';

export async function testGraphBrowser(evaluate, command, scratch) {
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.graphCalls = [];
    window.runtimeFails = false;
    window.graphBundle = { Project: 'p', ID: 'g', Key: 'goal', Objective: 'Graph fixture', Graph: { ID: 'graph', Revision: 1 },
      Tasks: ['a','b','c','d'].map(ID => ({ ID, Key: ID, Objective: 'Task ' + ID, Workflow: { WorkflowRun: ID + '-workflow', Units: [{ ID: ID + '-implement', Key: 'Implement' }] } })),
      Edges: [{ From: 'a', To: 'b', Kind: 'requires_success' }, { From: 'a', To: 'c', Kind: 'requires_success' }, { From: 'b', To: 'd', Kind: 'requires_success' }] };
    window.savedFetch = fetch;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      graphCalls.push(route);
      if (route === '/api/run/logs/query') return {ok:true,json:async()=>({Scope:'graph-scope',CoveredThrough:'0',ReadyThrough:'0',Pages:[],Replay:{Batches:[],Through:'0',More:false}})};
      if (route === '/api/run/logs/stream') return new Response(['event: ready','data: '+JSON.stringify({Cursor:'0.'+'a'.repeat(43),Through:'0'}),'','event: server_closing','data: {}','',''].join(String.fromCharCode(10)),{status:200,headers:{'Content-Type':'text/event-stream'}});
      if (route === '/api/execution/control/query') return {ok:true,json:async()=>({Project:'p',Pause:{Project:'p'},Targets:['a','b','c','d'].map(Task=>({
        Target:{Kind:'task',Project:'p',Goal:'g',Task},Action:Task==='c'?'stop':Task==='b'?'none':Task==='a'?'none':'start',Intent:{State:['a','b','c'].includes(Task)?'started':'not_started'},Shape:{Selected:['a','b','c'].includes(Task),Lifecycle:Task==='a'?'completed':Task==='c'?'running':'registered',Owner:'flow',Reason:Task==='b'?'execution_preparing':'fixture',DetailsStatus:'ok'}
      }))})};
      if (route === '/api/execution/query') return { ok: true, json: async () => ({ Flow: { Status: 'ok', Data: {
        Runtime: { Snapshot: { Bundle: graphBundle }, Tasks: { a: 'succeeded', b: 'parked', c: 'active', d: 'pending' },
          Frontier: { Units: { 'b-implement': { Task: 'b', Reasons: [{ Code: 'budget_exhausted' }] } } }, Units: {} },
        Scope: { Revision: 1, Members: ['a','b','c','d'].map(Task => ({ Goal: 'g', Task })) }, Control: {}, Runs: []
      } }, Briefings: [{ Task: 'b', State: 'parked', Interruptions: [{ Cause: 'budget_exhausted', Title: '예산 소진', Detail: '실행 설정을 확인하세요.' }] }] }) };
      if (route.endsWith('/runtime/query')) {
        if (window.pendingRuntime) return new Promise(resolve => pendingRuntime.push(resolve));
        if (runtimeFails) throw new Error('offline');
        return { ok: true, json: async () => ({ Snapshot: { Bundle: graphBundle },
          Frontier: { Units: { 'b-implement': { Task: 'b', State: 'waiting', Reasons: [{ Code: 'resource_wait' }] } } }, Units: {} }) };
      }
      return { ok: true, json: async () => structuredClone({ Project: 'p', Goals: [{ Bundle: graphBundle, State: 'active', Tasks: { a: 'completed', b: 'registered', c: 'running', d: 'registered' } }] }) };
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
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check], [data-endpoints], [data-relation]").length'), 0, 'navigation has no endpoint draft controls or relations');
  assert.equal(await evaluate('document.querySelector(".scope-bar")'), null, 'large scope panel is absent');
  await wait('document.querySelector("[data-task=b]").dataset.state === "registered"');
  assert.equal(await evaluate('document.querySelector("[data-task=b]").dataset.executionSelected'), 'true');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-task=b]").textContent'), /parked|실패/);
  await evaluate('document.querySelector("[data-zoom-fit]").click()');
  const paddingHit = await evaluate(`(() => {const card=document.querySelector('[data-task=d]'),r=card.getBoundingClientRect(),points=[[r.right-5,r.bottom-5],[r.left+5,r.bottom-5],[r.right-5,r.top+5]];for(const [x,y] of points){const target=document.elementFromPoint(x,y);if(target?.closest('[data-task=d]')===card&&!target.closest('button, a, input, select, textarea'))return {x,y};}return null;})()`);
  assert.ok(paddingHit, 'Graph fixture exposes real non-interactive card padding');
  await command('Input.dispatchMouseEvent', { type: 'mousePressed', ...paddingHit, button: 'left', clickCount: 1 });
  await command('Input.dispatchMouseEvent', { type: 'mouseReleased', ...paddingHit, button: 'left', clickCount: 1 });
  assert.equal(await evaluate('document.querySelector("[data-task=d]").dataset.selectedTask'), 'true', 'Graph node padding selects the Task');
  assert.match(await evaluate('document.querySelector(".task-detail-title").textContent'), /Task d/);
  await evaluate('document.querySelector("[data-task=b]").click()');
  assert.equal(await evaluate('document.querySelector("[data-task=b]").dataset.selectedTask'), 'true');
  assert.equal(await evaluate('document.querySelector("[data-task=a]").dataset.taskPredecessor'), 'true');
  assert.equal(await evaluate('document.querySelector("[data-task=c]").dataset.taskPredecessor'), 'false');
  assert.equal(await evaluate('document.querySelectorAll(".task-edge[data-selected-path=true]").length'), 2, 'detail click preserves accepted execution range');
  await wait('document.querySelector("[data-specification]") !== null');
  assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
  assert.equal(await evaluate('document.querySelector(".graph-legend")'), null);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-slot=detail]").innerText'), /Source overlap|admission|Execution/);
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-task=b] [data-task-detail]").click()');
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-mode=list]").click()');
  await evaluate('document.querySelector("#task-search").value = "Task c"; document.querySelector("#task-search").dispatchEvent(new Event("input"))');
  assert.equal(await evaluate('document.querySelectorAll("[data-task]").length'), 1);

  await evaluate('document.querySelector("#task-search").value = ""; document.querySelector("#task-search").dispatchEvent(new Event("input")); document.querySelector("[data-task=b] [data-task-detail]").click()');
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /등록 원문.*등록된 요구사항이 없습니다/s);
  await evaluate('document.querySelector("[data-task=c] [data-task-detail]").click()');
  assert.match(await evaluate('document.querySelector(".task-detail-title").textContent'), /Task c/);
  assert.equal(await evaluate('graphCalls.includes("/api/flow/runtime/query")'), false, 'detail reads the stored design without a separate runtime query');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-mode=graph]").click()');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  // A transitive dependency must not hide the direct A→C edge under B.
  await evaluate(`delete window.pendingRuntime;
    graphBundle = { ...graphBundle, Tasks: graphBundle.Tasks.slice(0, 3), Edges: [
      { From: 'a', To: 'b', Kind: 'requires_success' },
      { From: 'b', To: 'c', Kind: 'requires_success' },
      { From: 'a', To: 'c', Kind: 'requires_success' }
    ] };
    window.dispatchEvent(new Event('theora-owner-change'));`);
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
    window.dispatchEvent(new Event('theora-owner-change'))`);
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
  await testViewportBrowser(evaluate, command, scratch);
  await evaluate('window.fetch = savedFetch');
  console.log('PASS: Task dependency Graph, endpoint-free navigation, details, resource reason/error, no execution, narrow layout');
}
