import assert from 'node:assert/strict';

// Browser transport fixture, not scheduler/backend acceptance.
export async function testScopeBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}`);
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.scopeCalls = []; window.scopeRevision = 0; window.pauseRevision = 0; window.paused = false;
    window.scopeFailure = ''; window.scopeHold = false; window.scopeEndpointMode = 'until';
    const ref = Task => ({ Goal: 'goal', Task });
    window.scopeRef = ref;
    const graph = { ID: 'graph', Revision: 1 };
    const bundle = { Project: 'project', ID: 'goal', Key: 'goal', Objective: 'Goal', Graph: graph, Edges: [{ From: 'B', To: 'D', Kind: 'dependency' }],
      Tasks: ['A', 'B', 'D', 'G'].map(ID => ({ ID, Key: ID, Objective: ID, Graph: { Revision: graph, Nodes: [{ ID: ID + '-node' }], CompletionNodes: [ID + '-node'] } })) };
    const runs = [{ Ref: ref('B'), Run: 'run-b', Node: 'B-node', Included: true, State: 'running', SlotState: 'active' }, { Ref: ref('G'), Run: 'unknown-g', Node: 'G-node', Included: false, State: 'unknown_effect', SlotState: 'quarantined' }];
    window.fetch = async (route, options) => {
      const body = JSON.parse(options.body); scopeCalls.push([route, body]);
      let value;
      if (route.endsWith('/tasks/query')) value = { Project: 'project', Goals: [{ Bundle: bundle, State: 'active', Tasks: { A: 'succeeded', B: 'active', D: 'pending', G: 'parked' } }] };
      else if (route.endsWith('/runtime/query')) value = { Snapshot: { Bundle: bundle }, Nodes: {} };
      else if (route === '/api/execution/query') value = { Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: bundle }, Nodes: {} }, Runs: [] } }, Studio: { Status: 'ok', Data: { Runs: [] } } };
      else if (route.endsWith('/scope/preview')) value = {
        Policy: { Revision: 1 }, Decision: { Project: 'project', Targets: [ref('D')], Required: [{ Ref: ref('B'), Automatic: true, State: 'active', ActiveRuns: [{ Run: 'run-b' }] }, { Ref: ref('D'), State: 'pending' }], Reused: [{ Ref: ref('A'), Graph: graph }], Endpoints: [{ Ref: ref('D'), Mode: scopeEndpointMode }] },
        Selection: body.Selection, Graphs: [{ Goal: 'goal', Graph: graph }], ScopeRevision: scopeRevision, CandidateDigest: Array(32).fill(5), Change: { Kind: scopeRevision ? 'replace' : 'add', Added: [ref('D')], Removed: [ref('G')] }, ExistingRuns: runs,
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
        } else { pauseRevision = body.ExpectedRevision + 1; paused = body.Paused; value = { Project: 'project', CommandID: body.CommandID, Revision: pauseRevision, ScopeRevision: scopeRevision, Paused: paused }; }
      }
      return { ok: true, json: async () => value };
    };
    document.querySelector('#task-project').value = 'project';
    document.querySelector('#task-bearer').value = 'memory-only';
    document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await waitFor('document.querySelectorAll("[data-task]").length === 4');
  await evaluate('document.querySelector("[data-task=D] [data-endpoint-check]").click()');
  assert.equal(await evaluate('scopeCalls.some(([route]) => route.includes("scope"))'), false, 'selection never previews/approves');
  assert.equal(await evaluate('document.querySelector("[data-preview-panel]")'), null);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-slot=scope]").innerText'), /유효 기간|기술 진단/);
  await evaluate('document.querySelector("[data-scope-start]").click(); document.querySelector("[data-scope-start]").click()');
  await waitFor('scopeRevision === 1 && !document.querySelector("[data-scope-start]").disabled');
  assert.equal(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).length'), 1);
  assert.equal(await evaluate('scopeCalls.some(([r]) => r.includes("permission") || r.includes("delegation"))'), false);
  await evaluate('scopeFailure="lost"; document.querySelector("[data-scope-start]").click()');
  await waitFor('!document.querySelector("[data-scope-retry]").hidden');
  assert.equal(await evaluate('document.querySelector("[data-scope-start]").disabled'), true);
  const original = await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).at(-1)[1]');
  await evaluate('scopeFailure=""; document.querySelector("[data-scope-retry]").click()');
  await waitFor('scopeRevision === 2');
  assert.deepEqual(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).at(-1)[1]'), original);
  await command('Emulation.setDeviceMetricsOverride', { width:320, height:900, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  console.log('PASS: one-click execution, no permission panel, duplicate suppression, exact retry and 320px layout');
}
