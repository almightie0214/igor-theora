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
    const graph = { ID: 'graph', Revision: 1, SchemaVersion: 1 };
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
        Decision: { Project: 'project', Targets: [ref('D')], Required: [{ Ref: ref('B'), Automatic: true, State: 'active', ActiveRuns: [{ Run: 'run-b' }] }, { Ref: ref('D'), State: 'pending' }], Reused: [{ Ref: ref('A'), Graph: graph }], Endpoints: [{ Ref: ref('D'), Mode: scopeEndpointMode }] },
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
  await evaluate('document.querySelector("[data-scope-preview]").click()');
  await waitFor('!document.querySelector("[data-scope-approve]").disabled');
  let evidence = await evaluate('document.querySelector("[data-scope-preview-evidence]").textContent');
  assert.match(evidence, /D까지 실행/);
  assert.match(evidence, /Goal \/ G.*실행 결과 확인 필요.*범위 밖/);
  assert.match(evidence, /자원 대기/);
  assert.equal(await evaluate('document.querySelector("[data-preview-reasons]").open'), false);
  assert.match(await evaluate('document.querySelector("[data-scope-preview-evidence]").innerText'), /Goal \/ G.*실행 결과 확인 필요.*범위 밖/);
  await evaluate('document.querySelector("[data-preview-reasons] summary").click()');
  assert.match(await evaluate('document.querySelector("[data-preview-reasons]").innerText'), /자원 대기/);
  assert.match(await evaluate('document.querySelector("[data-task=B] [data-scope-mark]").textContent'), /자동 선행/);
  assert.match(await evaluate('document.querySelector("[data-task=A] [data-scope-mark]").textContent'), /완료 재사용/);
  assert.match(await evaluate('document.querySelector("[data-task=G] [data-scope-mark]").textContent'), /범위 밖/);
  assert.match(await evaluate('document.querySelector("[data-scope-approve]").textContent'), /미완료 2개.*자동 선행 1개/);
  await evaluate('document.querySelector("[data-task=B] [data-endpoint-check]").click()');
  assert.equal(await evaluate('document.querySelector("[data-scope-approve]").disabled'), true, 'endpoint editing invalidates preview');
  assert.match(await evaluate('document.querySelector("[data-scope-preview]").textContent'), /종료점 2개까지/);
  await evaluate('document.querySelector("[data-task=B] [data-endpoint-check]").click(); document.querySelector("[data-scope-preview]").click()');
  await waitFor('!document.querySelector("[data-scope-approve]").disabled');
  await evaluate('scopeHold = true; document.querySelector("[data-scope-approve]").click(); document.querySelector("[data-scope-approve]").click()');
  await waitFor('typeof releaseScope === "function"');
  assert.match(await evaluate('document.querySelector("[data-scope-command]").textContent'), /저장 중|결과 확인 필요/);
  assert.equal(await evaluate('scopeRevision'), 0);
  assert.equal(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/approve")).length'), 1);
  await evaluate('scopeHold = false; releaseScope()');
  await waitFor('document.querySelector("[data-scope-command]").textContent.includes("저장됨") && scopeRevision === 1');
  assert.match(await evaluate('document.querySelector("[data-scope-active]").textContent'), /범위 밖 1개/);
  await evaluate('scopeEndpointMode = "only"; document.querySelector("[data-scope-preview]").click()');
  await waitFor('document.querySelector("[data-scope-preview-evidence]").textContent.includes("D만 실행")');
  assert.match(await evaluate('document.querySelector("[data-scope-preview-evidence]").textContent'), /범위 변경/);
  await evaluate('scopeFailure = "scope_preview_stale"; document.querySelector("[data-scope-approve]").click()');
  await waitFor('document.querySelector("[data-scope-command]").textContent.includes("저장하지 못")');
  assert.match(await evaluate('document.querySelector("[data-scope-command]").textContent'), /실행 범위가 변경/);
  assert.equal(await evaluate('document.querySelector("[data-scope-approve]").disabled'), true);
  await evaluate('scopeFailure = ""; document.querySelector("[data-scope-refresh]").click()');
  await waitFor('document.querySelector("[data-scope-freshness]").hidden && !document.querySelector("[data-scope-refresh]").disabled');
  await evaluate('document.querySelector("#scope-pause-reason").value = "operator drain"; document.querySelector("#scope-pause-reason").dispatchEvent(new Event("input")); document.querySelector("[data-scope-pause]").click()');
  await waitFor('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
  assert.match(await evaluate('document.querySelector("[data-scope-active]").textContent'), /실행 결과 확인 필요/);
  await evaluate('scopeFailure = "execution_resume_blocked"; document.querySelector("[data-scope-resume]").click()');
  await waitFor('document.querySelector("[data-scope-command]").textContent.includes("재개할 수 없습니다")');
  assert.equal(await evaluate('paused'), true);
  await evaluate('scopeFailure = ""; document.querySelector("[data-scope-refresh]").click()');
  await waitFor('document.querySelector("[data-scope-freshness]").hidden && !document.querySelector("[data-scope-refresh]").disabled');
  await evaluate('scopeFailure = "lost"; document.querySelector("[data-scope-resume]").click()');
  await waitFor('!document.querySelector("[data-scope-retry]").hidden');
  assert.match(await evaluate('document.querySelector("[data-scope-command]").textContent'), /저장 중|결과 확인 필요/);
  await evaluate('scopeFailure = ""; document.querySelector("[data-scope-retry]").click()');
  await waitFor('document.querySelector("[data-scope-command]").textContent.includes("저장됨")');
  assert.equal(await evaluate('JSON.stringify(scopeCalls.filter(([r]) => r.endsWith("/control")).at(-1)[1]) === JSON.stringify(scopeCalls.filter(([r]) => r.endsWith("/control")).at(-2)[1])'), true);
  for (const mode of ['project', 'goals']) {
    await evaluate(`document.querySelector('#scope-mode').value = '${mode}'; document.querySelector('#scope-mode').dispatchEvent(new Event('change'))`);
    if (mode === 'goals') await evaluate('document.querySelector("[data-scope-goal-options] input").click()');
    await evaluate('document.querySelector("[data-scope-preview]").click()');
    await waitFor('!document.querySelector("[data-scope-approve]").disabled');
    assert.equal(await evaluate('scopeCalls.filter(([r]) => r.endsWith("/preview")).at(-1)[1].Selection.Mode'), mode);
  }
  for (const action of ['approve','pause','resume']) {
    await evaluate('scopeFailure=""; document.querySelector("[data-scope-refresh]").click()');
    await waitFor('document.querySelector("[data-scope-freshness]").hidden && !document.querySelector("[data-scope-refresh]").disabled');
    if (action === 'approve') { await evaluate('document.querySelector("[data-scope-preview]").click()'); await waitFor('!document.querySelector("[data-scope-approve]").disabled'); }
    await evaluate(`scopeFailure='forbidden'; document.querySelector('[data-scope-${action}]').click()`);
    await waitFor('document.querySelector("[data-scope-command]").textContent.includes("권한이 없습니다")');
    assert.doesNotMatch(await evaluate('document.querySelector("[data-scope-command]").textContent'), /새로|다시 시도/);
    assert.match(await evaluate('JSON.parse(document.querySelector("[data-scope-command-json]").textContent).Reason'), /HTTP 403/);
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'scope evidence fits narrow viewport');
  assert.equal(await evaluate('scopeCalls.some(([r]) => /claim|dispatch|settle|cancel/.test(r))'), false);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: browser scope modes, Graph marks, owner preview/receipt, stale conflict, pause/drain/resume, exact retry, narrow layout');
}
