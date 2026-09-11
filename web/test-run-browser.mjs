import assert from 'node:assert/strict';

export async function testRunBrowser(evaluate, command) {
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    const shell = mountShell(document.querySelector('#app'));
    mountTasks(shell);
    window.detailCalls = [];
    const run = (Run, Ordinal) => ({ Run, Ordinal, Task: 't', Node: 'review', Graph: 'eg', Revision: 1, State: 'succeeded' });
    const runs = [run('old',1), run('new',2)];
    const bundle = { Project: 'p', ID: 'g', Key: 'goal', Objective: 'Run history fixture', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Key: 'task', Objective: 'Review task', Graph: { Nodes: [{ ID: 'review', Key: 'Review' }] } }], Edges: [] };
    bundle.Tasks.push({ ID: 'other', Key: 'other', Objective: 'Other task', Graph: { Nodes: [{ ID: 'other-node', Key: 'Other' }] } });
    const api = async (route,q) => {
      detailCalls.push([route,q]);
      if (route === '/api/flow/tasks/query') return { Project: 'p', Goals: [{ Bundle: bundle, State: 'active', Tasks: { t: 'succeeded' } }] };
      if (route === '/api/flow/runtime/query') return { Snapshot: { Bundle: bundle }, Frontier: { Nodes: {} }, Nodes: {} };
      if (route === '/api/execution/query') return { Cursor: { Project: 'p', Goal: 'g' }, Flow: { Status: 'ok', Data: { Runs: runs, Runtime: { Snapshot: { Bundle: bundle }, Nodes: { review: { LatestRun: 'new' } } } } }, Studio: { Status: 'ok', Data: { Runs: runs.map(r => ({ ID: 'agent-'+r.Run, NodeRun: r.Run, Goal: 'g', Task: 't', Node: 'review', Lane: { ID: 'lane-'+r.Run } })) } } };
      if (route === '/api/run/query') return { Project: 'p', Goal: 'g', Run: runs.find(r => r.Run === q.Run), Stage: 'review', Round: 3, Artifacts: [{ Binding: { ID: 'findings-'+q.Run, Type: 'flow.development.review_result', ProducerRun: q.Run }, Evidence: { Verdict: 'changes_requested', Findings: [{ Severity: 'P1', Summary: '<img src=x onerror=alert(1)>', Path: 'web/example.js', StartLine: 2, EndLine: 3, Detail: 'Fix the missing result' }], Commit: 'M-'+q.Run } }] };
      if (route === '/api/run/agent/query') return { Manifest: { ID: q.Agent, NodeRun: q.Run, Goal: 'g', Task: 't', Node: 'review' }, Executor: 'reviewer', Ordinal: 1, Review: { ImplementationCommit: 'C-'+q.Run, Head: 'H-'+q.Run, Commit: 'M-'+q.Run }, Events: [{ Sequence: 1, Run: q.Agent, Kind: 'invocation', Invocation: 'dispatch-'+q.Run, Reference: 'dispatch/dispatch-'+q.Run+'/response' }], More: false, Next: 1 };
      if (route === '/api/run/log/query') return { Run: q.Agent, Dispatch: q.Dispatch, Response: true, NoDispatch: window.detailNoDispatch || false, Result: window.detailNoDispatch ? null : { invocation: q.Dispatch }, Events: [{ id: 'event-old', kind: 'content', content: { role: 'assistant', text: '<script>private HTML is text</script>' } }] };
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
  const wait = async expression => { for (let i=0;i<100;i++) { if (await evaluate(expression)) return; await new Promise(r=>setTimeout(r,20)); } assert.fail(expression); };
  await wait('!!document.querySelector("[data-task=t]")');
  await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
  await wait('document.querySelector("[data-run]")?.options.length === 3');
  await evaluate('document.querySelector("[data-run]").value="old"; document.querySelector("[data-run]").dispatchEvent(new Event("change"))');
  await wait('document.querySelector("[data-panel]").textContent.includes("검토 3회")');
  assert.match(await evaluate('document.querySelector("[data-run-identity]").textContent'), /과거/);
  await evaluate('document.querySelector("[data-agent]").value="agent-old"; document.querySelector("[data-agent]").dispatchEvent(new Event("change"))');
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate('document.querySelector("#run-tab-2").click()');
  assert.match(await evaluate('document.querySelector("[data-panel]").textContent'), /C-old/);
  assert.equal(await evaluate('document.querySelector("[data-panel] img") === null'), true);
  await evaluate('document.querySelector("#run-tab-1").click(); document.querySelector("[data-panel] details button").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("event-old")');
  assert.equal(await evaluate('document.querySelector("[data-panel] script") === null'), true);
  await evaluate('window.detailNoDispatch = true; document.querySelector("[data-panel] details button").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("전송 없음 확정")');
  assert.equal(await evaluate('document.querySelector("[data-panel] h4").textContent.includes("미확정")'), false);
  await evaluate('document.querySelector("#run-tab-3").click(); document.querySelector("[data-panel] button").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("suspend")');
  await evaluate('[...document.querySelectorAll("[data-panel] button")].find(b => b.textContent === "다음 기록").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("renew")');
  await evaluate('document.querySelector("#run-tab-3").focus()');
  await command('Input.dispatchKeyEvent',{type:'keyDown',key:'ArrowRight',code:'ArrowRight',windowsVirtualKeyCode:39});
  assert.equal(await evaluate('document.activeElement.id'), 'run-tab-0');
  assert.equal(await evaluate('document.activeElement.getAttribute("aria-selected")'), 'true');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await evaluate('document.querySelector("[data-refresh-runs]").click()');
  await wait('!document.querySelector("[data-run]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-run]").value'), 'old');
  assert.equal(await evaluate('detailCalls.every(([r])=>r.endsWith("/query"))'), true);
  assert.equal(await evaluate('["/api/execution/query", "/api/run/query", "/api/run/agent/query", "/api/run/log/query", "/api/run/checkpoints/query"].every(route => detailCalls.some(([r]) => r === route))'), true);
  await evaluate('document.querySelector("[data-agent]").value="agent-old"; document.querySelector("[data-agent]").dispatchEvent(new Event("change"))');
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate('document.querySelector("#run-tab-1").click(); const b=document.querySelector("[data-message-control=body]"); b.value="<img src=x onerror=alert(1)>"; b.dispatchEvent(new Event("input")); document.querySelector("[data-message-control=submit]").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("접수 미확정") && !document.querySelector("[data-message-control=submit]").disabled');
  // Both graph.replace() and Task navigation destroy/remount the detail view.
  await evaluate('document.querySelector("[data-refresh]").click()');
  await wait('!document.querySelector("[data-refresh]").disabled && !document.querySelector("[data-run]").disabled');
  await evaluate('document.querySelector("[data-agent]").value="agent-old"; document.querySelector("[data-agent]").dispatchEvent(new Event("change"))');
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate('document.querySelector("#run-tab-1").click()');
  assert.equal(await evaluate('document.querySelector("[data-message-control=submit]").textContent'), '접수 결과 다시 확인');
  await evaluate('document.querySelector("[data-task=other] [data-task-detail]").click()');
  await wait('!document.querySelector("[data-refresh-runs]").disabled');
  await evaluate('document.querySelector("[data-task=t] [data-task-detail]").click()');
  await wait('document.querySelector("[data-run]")?.options.length === 3 && !document.querySelector("[data-run]").disabled');
  await evaluate('document.querySelector("[data-run]").value="old"; document.querySelector("[data-run]").dispatchEvent(new Event("change"))');
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate('document.querySelector("[data-agent]").value="agent-old"; document.querySelector("[data-agent]").dispatchEvent(new Event("change"))');
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate('document.querySelector("#run-tab-1").click()');
  assert.equal(await evaluate('document.querySelector("[data-message-control=submit]").textContent'), '접수 결과 다시 확인');
  await evaluate('document.querySelector("[data-message-control=submit]").click()');
  await wait('document.querySelector("[data-panel]").textContent.includes("전달 거부")');
  assert.equal(await evaluate('JSON.stringify(detailCalls.filter(([r])=>r.endsWith("/submit"))[0][1]) === JSON.stringify(detailCalls.filter(([r])=>r.endsWith("/submit"))[1][1])'), true);
  assert.equal(await evaluate('document.querySelector("[data-panel] img") === null'), true);
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await evaluate('[...document.querySelectorAll("[data-panel] button")].find(b=>b.textContent.startsWith("메시지 새로고침")).click()');
  await wait('detailCalls.some(([r])=>r === "/api/run/messages/query")');
  await evaluate('window.fetch = window.detailFetch');
}
