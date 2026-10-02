import assert from 'node:assert/strict';

export async function testActivityBrowser(evaluate) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.activityFetch = fetch; window.activityCalls = []; window.historyPending = null;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      activityCalls.push(route); const q = JSON.parse(options.body);
      if (route === '/api/flow/tasks/query') return { ok:true, json:async()=>({ Project:'p', Goals:['g1','g2'].map(ID=>({ State:'pending', Tasks:{}, Bundle:{ Project:'p', ID, Key:ID, Objective:ID, Graph:{ID:'graph-'+ID,Revision:1}, Tasks:[], Edges:[] } })) }) };
      if (route === '/api/development/query') return {ok:true,json:async()=>({Project:'p'})};
      if (route === '/api/settings/query') return {ok:true,json:async()=>({Project:'p'})};
      if (route === '/api/execution/control/query') return {ok:true,json:async()=>({Project:'p',Targets:[]})};
      if (route === '/api/studio/accounts/query') return {ok:true,json:async()=>({Accounts:[]})};
      if (route === '/api/studio/role/accounts') return {ok:true,json:async()=>({Project:'p',Policy:{},Accounts:[]})};
      if (route === '/api/crew/current') return { ok:true, json:async()=>({ Project:'p',Revision:1,Digest:Array(32).fill(1),Registry:{Roles:[{ID:'implementer'}],Agents:[{ID:'<img src=x>',Role:'implementer'}]},Routes:[{Role:'implementer',Provider:'openai',Model:'model'}] }) };
      if (route === '/api/execution/query') return new Promise(resolve => { historyPending = () => resolve({ok:true,json:async()=>({ Cursor:{Project:'p',Goal:q.Goal},Flow:{Status:'ok',Data:{Runs:[{Task:'t',WorkUnit:'implement',WorkflowRun:'workflow-'+q.Goal,Run:'run-'+q.Goal,State:'succeeded'}]}} })}); });
      throw Error('unexpected route');
    };
    document.querySelector('#task-project').value='p'; document.querySelector('#task-bearer').value='fixture'; document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await wait('document.querySelector("[data-goal-count]").textContent === "2"');
  await evaluate('document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=roles]").click(); document.querySelector("[data-role-refresh]").click()');
  await wait('document.querySelector("#role-implementer-Model").value === "model"');
  assert.equal(await evaluate('document.querySelectorAll(".role-card img").length'), 0);
  assert.equal(await evaluate('document.querySelector("#role-implementer-Provider").value'), 'openai');
  assert.equal(await evaluate('document.querySelector("#role-implementer-Model").disabled'), false);
  await evaluate('document.querySelector("[data-page=history]").click(); var activityPicker=document.querySelector("[data-history-goal]"); activityPicker.value="g1"; activityPicker.dispatchEvent(new Event("change")); document.querySelector("[data-history-refresh]").click()');
  await wait('historyPending !== null');
  await evaluate('var activityPicker=document.querySelector("[data-history-goal]"); activityPicker.value="g2"; activityPicker.dispatchEvent(new Event("change")); historyPending(); historyPending=null');
  await evaluate('new Promise(resolve => setTimeout(resolve, 0))');
  assert.equal(await evaluate('document.querySelector("[data-history-runs]").textContent'), '', 'A late response never paints the previous Goal');
  await evaluate('document.querySelector("[data-history-refresh]").click()');
  await wait('historyPending !== null');
  await evaluate('historyPending()');
  await wait('document.querySelectorAll("[data-history-runs] tbody tr").length === 1');
  assert.equal(await evaluate('activityCalls.every(route => ["/api/development/query","/api/flow/tasks/query","/api/crew/current","/api/settings/query","/api/studio/role/accounts","/api/execution/query","/api/execution/control/query","/api/studio/accounts/query"].includes(route))'), true,JSON.stringify(await evaluate('activityCalls')));
  await evaluate('window.fetch=activityFetch');
  console.log('PASS: role settings and execution history, owner identity, safe text and late Goal response rejection');
}
