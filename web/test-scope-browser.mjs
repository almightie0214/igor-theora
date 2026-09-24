import assert from 'node:assert/strict';

// Browser transport fixture, not scheduler/backend acceptance.
export async function testScopeBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    const state = await evaluate('({project:document.querySelector("[data-scope-control=project]")?.innerText,list:document.querySelector("[data-list-status]")?.textContent,connect:document.querySelector("[data-connect-status]")?.textContent,calls:scopeCalls.slice(-10).map(([route])=>route)})');
    assert.fail(`Timed out: ${expression} ${JSON.stringify(state)}`);
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.scopeCalls = []; window.scopeRevision = 0; window.pauseRevision = 0; window.paused = false;
    window.scopeFailure = ''; window.scopeHold = false; window.scopeReplace = false; window.scopeTaskFailure = false;
    window.taskStates = { A: 'succeeded', B: 'pending', D: 'pending', G: 'parked' };
    const ref = Task => ({ Goal: 'goal', Task });
    window.scopeRef = ref;
    const graph = { ID: 'graph', Revision: 1 };
    const bundle = { Project: 'project', ID: 'goal', Key: 'goal', Objective: 'Goal', Graph: graph, Edges: [{ From: 'B', To: 'D', Kind: 'dependency' }],
      Tasks: ['A', 'B', 'G', 'D'].map(ID => ({ ID, Key: ID, Objective: ID, Graph: { Revision: graph, Nodes: [{ ID: ID + '-node' }], CompletionNodes: [ID + '-node'] } })) };
    const runs = [{ Ref: ref('B'), Run: 'run-b', Node: 'B-node', Included: true, State: 'running', SlotState: 'active' }, { Ref: ref('G'), Run: 'unknown-g', Node: 'G-node', Included: false, State: 'unknown_effect', SlotState: 'quarantined' }];
    window.fetch = async (route, options) => {
      const body = JSON.parse(options.body); scopeCalls.push([route, body]);
      let value;
      if (route === '/api/development/query') value = { Project: 'project' };
      else if (route.endsWith('/tasks/query')) { if (scopeTaskFailure) throw Error('task query unavailable'); value = { Project: 'project', Goals: [{ Bundle: bundle, State: Object.values(taskStates).includes('active') ? 'active' : 'pending', Tasks: { ...taskStates } }] }; }
      else if (route.endsWith('/runtime/query')) value = { Snapshot: { Bundle: bundle }, Nodes: {} };
      else if (route === '/api/execution/query') value = { Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: bundle }, Nodes: {} }, Runs: [] } }, Studio: { Status: 'ok', Data: { Runs: [] } } };
      else if (route.endsWith('/scope/preview')) value = {
        Policy: { Revision: 1 }, Decision: { Project: 'project', Targets: [ref('D')], Required: [{ Ref: ref('B'), Automatic: true, State: 'pending' }, { Ref: ref('D'), State: 'pending' }], Reused: [{ Ref: ref('A'), Graph: graph }], Endpoints: [{ Ref: ref('D'), Mode: 'until' }] },
        Selection: body.Selection, Graphs: [{ Goal: 'goal', Graph: graph }], ScopeRevision: scopeRevision, CandidateDigest: Array(32).fill(5), Change: { Kind: scopeReplace ? 'replace' : 'add', Added: [ref('D')], Removed: scopeReplace ? [ref('G')] : [] }, ExistingRuns: runs,
        Nodes: [{ Ref: ref('D'), Node: 'D-node', State: 'parked', Reasons: [{ Code: 'node_parked' }, { Code: 'resource_wait' }] }], ClaimCandidates: [] };
      else if (route.endsWith('/scope/query')) value = { Project: 'project', CommandID: 'current-scope', Revision: scopeRevision, Members: scopeRevision ? [ref('B'), ref('D')] : [] };
      else if (route.endsWith('/scope/progress')) value = { Project: 'project', ScopeRevision: scopeRevision, Complete: false, Remaining: [ref('D')], Goals: [{ Goal: 'goal', State: 'active', RemainingTasks: 3, ExcludedRemainingTasks: 1 }] };
      else if (route.endsWith('/control/query')) value = { Control: { Project: 'project', Revision: pauseRevision, Paused: paused }, ScopeRevision: scopeRevision, ExistingRuns: runs };
      else {
        if (scopeFailure === 'lost') throw new Error('response lost');
        if (scopeFailure === 'forbidden') return { ok:false, status:403, json:async()=>{ throw Error('not JSON'); } };
        if (scopeFailure) return { ok: false, status: 409, json: async () => ({ Error: scopeFailure }) };
        if (route.endsWith('/approve')) {
          if (scopeHold) await new Promise(resolve => { window.releaseScope = resolve; });
          scopeRevision = body.ExpectedScopeRevision + 1;
          value = { Project: 'project', CommandID: body.CommandID, Revision: scopeRevision, Selection: body.Selection, Graphs: body.ExpectedGraphs, PreviewDigest: body.PreviewDigest };
        } else if (route === '/api/flow/control') { pauseRevision = body.ExpectedRevision + 1; paused = body.Paused; value = { Project: 'project', CommandID: body.CommandID, Revision: pauseRevision, ScopeRevision: scopeRevision, Paused: paused }; }
        else value = {};
      }
      return { ok: true, json: async () => value };
    };
    document.querySelector('#task-project').value = 'project';
    document.querySelector('#task-bearer').value = 'memory-only';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await waitFor('document.querySelectorAll("[data-task]").length === 4');
  await waitFor('!!document.querySelector("[data-scope-start=project]") && !!document.querySelector("[data-scope-start=goal]")');
  await command('Emulation.setDeviceMetricsOverride', { width:320, height:900, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate(`(() => {const button=document.querySelector('[data-task=D] [data-scope-start=task]');button.focus();return getComputedStyle(button.closest('.task-start-control')).opacity;})()`), '1', 'keyboard focus reveals Task start at 320px');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await command('Emulation.setDeviceMetricsOverride', { width:1440, height:1000, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate('scopeCalls.filter(([route]) => route.endsWith("/approve")).length'), 0, 'navigation never approves');
  await evaluate('document.querySelector("[data-scope-start=project]").click()');
  await waitFor('scopeRevision === 1');
  assert.deepEqual(await evaluate('scopeCalls.find(([r]) => r.endsWith("/approve"))[1].Selection'), { Mode:'project' });
  assert.equal(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).length'), 1);
  assert.equal(await evaluate(`(() => { const button=document.querySelector('[data-scope-start=goal]');button.focus();return getComputedStyle(button.closest('.goal-start-control')).opacity; })()`), '1', 'keyboard focus reveals Goal start');
  const goalOpen = await evaluate('document.querySelector(".goal-table-group").open');
  await evaluate('scopeFailure="lost"; document.querySelector("[data-scope-start=goal]").click()');
  assert.equal(await evaluate('document.querySelector(".goal-table-group").open'), goalOpen, 'Goal start does not toggle the disclosure');
  await waitFor('!document.querySelector("[data-scope-retry]").hidden');
  assert.equal(await evaluate('[...document.querySelectorAll("[data-scope-start]")].every(button => button.disabled)'), true);
  const original = await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).at(-1)[1]');
  await evaluate('scopeFailure=""; document.querySelector("[data-scope-retry]").click()');
  await waitFor('scopeRevision === 2');
  assert.deepEqual(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).at(-1)[1]'), original);
  assert.deepEqual(original.Selection, { Mode:'through_tasks', Endpoints:[{ Goal:'goal', Task:'D' }] });
  await evaluate('document.querySelector("[data-task=D] [data-task-detail]").click(); scopeReplace=true; document.querySelector("[data-task=D] [data-scope-start=task]").click()');
  await waitFor('!!document.querySelector("[data-scope-confirm]")');
  assert.match(await evaluate('document.querySelector("[data-task=D] [data-scope-control=task]").innerText'), /G/);
  assert.equal(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).length'), 3);
  await evaluate('document.querySelector("[data-scope-confirm]").click()');
  await waitFor('scopeRevision === 3');
  assert.deepEqual(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).at(-1)[1].Selection'), { Mode:'through_tasks', Endpoints:[{ Goal:'goal', Task:'D' }] });
  await evaluate('taskStates.B="active"; window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelectorAll("[data-scope-stop]:disabled").length >= 2');
  const beforeStop = await evaluate('scopeCalls.length');
  await evaluate('document.querySelector("[data-scope-stop]").click()');
  assert.equal(await evaluate('scopeCalls.length'), beforeStop, 'disabled placeholders have no handler or request');
  await evaluate('taskStates.B="pending";taskStates.G="succeeded";scopeTaskFailure=true;window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("갱신 필요")');
  assert.equal(await evaluate('document.querySelector("[data-scope-start]")'), null, 'stale Task projection disables mutations even when scope owners are current');
  assert.match(await evaluate('document.querySelector("[data-scope-control=project]").innerText'), /owner 상태를 새로 확인/);
  await evaluate('scopeTaskFailure=false;window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelector("[data-list-status]").textContent.includes("목표 1개")');
  await evaluate('scopeFailure="forbidden";document.querySelector("[data-scope-start=project]").click()');
  await waitFor('document.querySelector("[data-scope-control=project]").innerText.includes("실행 권한")');
  await evaluate('scopeFailure="";document.querySelector("#task-bearer").value="renewed";document.querySelector("[data-connect]").requestSubmit()');
  await waitFor('!!document.querySelector("[data-scope-start=project]")');
  await evaluate('scopeFailure="lost";document.querySelector("[data-scope-start=goal]").click()');
  await waitFor('!!document.querySelector("[data-scope-retry]")');
  await evaluate('scopeFailure="";document.querySelector("#task-bearer").value="renewed-again";document.querySelector("[data-connect]").requestSubmit()');
  await waitFor('!!document.querySelector("[data-scope-retry]")');
  const renewalReplayCount = await evaluate('scopeCalls.filter(([route])=>route.endsWith("/approve")).length');
  await evaluate('document.querySelector("[data-scope-retry]").click()');
  await waitFor(`scopeCalls.filter(([route])=>route.endsWith("/approve")).length === ${renewalReplayCount + 1}`);
  await command('Emulation.setDeviceMetricsOverride', { width:320, height:900, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  const recovered = await evaluate(`(async()=>{
    const payload={Project:'project',CommandID:'recovered-command',Selection:{Mode:'project'},ExpectedScopeRevision:scopeRevision,ExpectedGraphs:[{Goal:'goal',Graph:{ID:'graph',Revision:1}}],PreviewDigest:Array(32).fill(5)};
    sessionStorage.setItem('theora.recovery:'+JSON.stringify(['scope-command','project']),JSON.stringify({command:{route:'/api/flow/scope/approve',payload}}));
    document.querySelector('#app').replaceChildren();
    const {mountShell}=await import('/shell.js'),{mountTasks}=await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    document.querySelector('#task-project').value='project';document.querySelector('#task-bearer').value='renewed';document.querySelector('[data-connect]').requestSubmit();
    return payload;
  })()`);
  await waitFor('!!document.querySelector("[data-scope-control=project] [data-scope-retry]")');
  assert.match(await evaluate('document.querySelector("[data-scope-control=project]").innerText'),/결과 확인 필요/);
  await evaluate('document.querySelector("[data-scope-control=project] [data-scope-retry]").click()');
  await waitFor('scopeCalls.filter(([route])=>route.endsWith("/approve")).at(-1)[1].CommandID === "recovered-command"');
  assert.deepEqual(await evaluate('scopeCalls.filter(([route])=>route.endsWith("/approve")).at(-1)[1]'), recovered);
  console.log('PASS: exact target starts, frozen replay, replacement confirmation, inert stop placeholders and 320px layout');
}
