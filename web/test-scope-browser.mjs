import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testScopeBrowser(evaluate, command, scratch) {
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
    window.scopeCalls = []; window.scopeFailure = ''; window.scopeTaskFailure = false; window.scopeQueryGate = null;
    window.pauseRevision = 0; window.paused = false; window.generations = { project: 0, goal: 0, task: 0 };
    window.actions = { project: 'start', goal: 'start', A: 'stop', B: 'none', C: 'none' };
    window.scopeShapes = {
      A: {Selected:true,Active:true,Completed:false,Lifecycle:'running',Owner:'flow',Reason:'execution_active',DetailsStatus:'ok'},
      B: {Selected:true,Active:false,Completed:false,Lifecycle:'registered',Owner:'flow',Reason:'execution_preparing',DetailsStatus:'ok'},
      C: {Selected:false,Active:false,Completed:true,Lifecycle:'completed',Owner:'flow',Reason:'completed',DetailsStatus:'ok'},
    };
    window.scopeObservationFailure = false;
    const graph = { ID: 'graph', Revision: 1 };
    const bundle = { Project: 'project', ID: 'goal', Key: 'goal', Objective: 'Goal', Graph: graph, Edges: [{ From: 'A', To: 'B', Kind: 'dependency' }],
      Tasks: ['A', 'B', 'C'].map(ID => ({ ID, Key: ID, Objective: ID, Workflow: { WorkflowRun: ID + '-workflow', Units: [{ ID: ID + '-node' }], Required: [ID + '-node'] } })) };
    const target = (Kind, Goal='', Task='') => ({ Kind, Project:'project', Goal, Task });
    const item = (Target, Action) => ({ Target, Action, HoldGeneration:generations[Target.Kind] || 0, Graphs:[{Goal:'goal',Graph:graph}], Through:Target.Kind === 'task' && Action !== 'stop', Reason: Action === 'start' ? 'scope_required' : Action === 'stop' ? 'running' : 'preparing', Disposition:'accepted', Blockers:[],
      Shape:scopeShapes[Target.Task],Intent:{ State:Action === 'start' ? generations[Target.Kind] ? 'stopped' : 'not_started' : 'started', Generation:generations[Target.Kind] || 0 }, Local:{State:Action === 'stop' ? 'running' : 'idle'}, Recovery:{State:'ready'}, Effects:{State:'unconfirmed'}, Usage:{State:'unconfirmed'} });
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') { let cancelled = false; return new Response(new ReadableStream({ cancel() { cancelled = true; }, start(c) { window.scopeProjectChange = () => c.enqueue(new TextEncoder().encode('event: changed\\ndata: {}\\n\\n')); c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => { if (!cancelled) c.close(); }, { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } }); }
      const body = JSON.parse(options.body); scopeCalls.push([route, structuredClone(body)]);
      let value;
      if (route === '/api/development/query') value = { Project:'project' };
      else if (route.endsWith('/tasks/query')) { if (scopeTaskFailure) throw Error('task query unavailable'); value = { Project:'project', Goals:[{Bundle:bundle,State:'active',Tasks:{A:'running',B:'registered',C:'completed'}}] }; }
      else if (route.endsWith('/runtime/query')) value = { Snapshot:{Bundle:bundle}, Units:{} };
      else if (route === '/api/execution/query') value = { Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:bundle},Units:{}},Runs:[]}},Studio:{Status:'ok',Data:{Runs:[]}} };
      else if (route === '/api/execution/control/query') { if(scopeObservationFailure) throw Error('owner unavailable'); if (scopeQueryGate) await scopeQueryGate; value = { Project:'project',ScopeRevision:0,Pause:{Project:'project',Revision:pauseRevision,Paused:paused},Targets:[
        item(target('project'),actions.project),item(target('goal','goal'),actions.goal),item(target('task','goal','A'),actions.A),item(target('task','goal','B'),actions.B),item(target('task','goal','C'),actions.C)] }; }
      else if (route === '/api/execution/control/preview') value = { Target:target(body.Kind,body.Goal||'',body.Task||''),Mode:body.Mode||'exact',HoldGeneration:generations[body.Kind]||0,ScopeRevision:0,Graphs:[{Goal:'goal',Graph:graph}],Members:[],Added:[],Disposition:'accepted',Blockers:[],Digest:Array(32).fill(5) };
      else {
        if (scopeFailure === 'lost') throw Error('response lost');
        if (scopeFailure === 'forbidden') return {ok:false,status:403,json:async()=>({Error:'owner_authority_denied'})};
        if (scopeFailure === 'stale') return {ok:false,status:409,json:async()=>({Error:'execution_start_stale'})};
        if (route === '/api/execution/control/start') { const key=body.Kind==='task'?body.Task:body.Kind;actions[key]='stop'; value={Kind:'execution_start',Target:target(body.Kind,body.Goal||'',body.Task||''),CommandID:body.CommandID,Mode:body.Mode,HoldGeneration:body.ExpectedHoldGeneration,ScopeRevision:0,Disposition:'accepted',Blockers:[]}; }
        else if (route === '/api/execution/control/stop') { const key=body.Kind==='task'?body.Task:body.Kind;actions[key]='fresh_start';generations[body.Kind]=(body.ExpectedGeneration||0)+1;value={Target:target(body.Kind,body.Goal||'',body.Task||''),CommandID:body.CommandID,Generation:generations[body.Kind],Active:true}; }
        else if (route === '/api/flow/control') { paused=body.Paused;pauseRevision++;value={Project:'project',CommandID:body.CommandID,Revision:pauseRevision,ScopeRevision:0,Paused:paused}; }
        else value={};
      }
      return {ok:true,json:async()=>value};
    };
    document.querySelector('#task-project').value='project';document.querySelector('#task-bearer').value='memory-only';document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await waitFor('document.querySelectorAll("[data-task]").length === 3');
  await waitFor('!!document.querySelector("[data-scope-start]")');
	assert.equal(await evaluate('document.querySelector("[data-scope-control=project] [data-scope-start]").textContent'), '전체 시작');
  assert.equal(await evaluate('document.querySelector("[data-scope-pause]")'), null);
  assert.equal(await evaluate('scopeCalls.some(([route])=>route.includes("/start")||route.includes("/stop"))'), false, 'navigation and initial queries never mutate');
  assert.equal(await evaluate('document.querySelector("[data-task=A]").dataset.state'), 'running');
  assert.equal(await evaluate('document.querySelector("[data-task=B]").dataset.state'), 'registered');
  assert.equal(await evaluate('document.querySelector("[data-task=C]").dataset.state'), 'completed');
  assert.equal(await evaluate('document.querySelector("[data-running-count]").textContent'), '1');
  assert.equal(await evaluate('document.querySelector("[data-completed-count]").textContent'), '1');
  await evaluate('document.querySelector("[data-mode=graph]").click()');
  await evaluate('document.querySelector("[data-task=C] [data-task-detail]").click()');
  assert.equal(await evaluate('document.querySelector("[data-task=C]").dataset.executionSelected'), 'false', 'detail selection never extends execution range');
  await evaluate('document.querySelector("[data-close-detail]").click(); document.querySelector("[data-mode=list]").click()');
  assert.match(await evaluate('document.querySelector("[data-task=A]").innerText'), /실행 중/);
  assert.match(await evaluate('document.querySelector("[data-task=A]").getAttribute("aria-label") || document.querySelector("[data-task=A]").innerText'), /현재 실행 범위|실행 중/);
  assert.equal(await evaluate('document.querySelector("[data-task=A]").dataset.executionSelected'), 'true');
	assert.equal(await evaluate('document.querySelector("[data-task=A] [data-execution-range]").textContent'), '현재 실행 범위에 포함');
  assert.doesNotMatch(await evaluate('document.querySelector("[data-task=B]").innerText'), /대기|실패|정지/);
  assert.match(await evaluate('document.querySelector("[data-task=C]").innerText'), /완료/);
  await evaluate('scopeObservationFailure=true;dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelector("[data-task=A]").dataset.state === "unknown"');
  assert.match(await evaluate('document.querySelector("[data-task=A]").innerText'), /stale/);
  assert.equal(await evaluate('document.querySelector("[data-running-count]").textContent'), '—');
  await evaluate('scopeObservationFailure=false;dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.querySelector("[data-task=A]").dataset.state === "running"');

  const controlQueries = await evaluate('scopeCalls.filter(([route])=>route==="/api/execution/control/query").length');
  await evaluate('scopeQueryGate=new Promise(resolve=>scopeQueryRelease=resolve);dispatchEvent(new Event("theora-owner-change"))');
  await waitFor(`scopeCalls.filter(([route])=>route==="/api/execution/control/query").length>${controlQueries}`);
  assert.match(await evaluate('document.querySelector("[data-scope-control=project]").innerText'), /시작/, 'owner-change background refresh keeps the current action visible');
  await evaluate('scopeQueryGate=null;scopeQueryRelease()');

	await evaluate('actions.project="continue";dispatchEvent(new Event("theora-owner-change"))');
	await waitFor('document.querySelector("[data-scope-control=project] [data-scope-start]")?.textContent === "전체 시작"');
	await evaluate('actions.project="stop";scopeProjectChange()');
  await waitFor('!!document.querySelector("[data-scope-control=project] [data-scope-stop]")');
  await evaluate('actions.project="start";dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('!!document.querySelector("[data-scope-control=project] [data-scope-start]")');

  await evaluate('document.querySelector("[data-scope-control=goal] [data-scope-start]").click()');
  await waitFor('scopeCalls.some(([route])=>route.endsWith("/start"))');
  const goalStart = await evaluate('scopeCalls.find(([route])=>route.endsWith("/start"))[1]');
  assert.equal(goalStart.Kind, 'goal');
  assert.equal(goalStart.Task, undefined, 'Goal start never infers the last Task');

  await evaluate('document.querySelector("[data-task=B] [data-scope-through]").click()');
  await waitFor('scopeCalls.filter(([route])=>route.endsWith("/start")).length === 2');
  assert.equal(await evaluate('scopeCalls.filter(([route])=>route.endsWith("/start"))[1][1].Mode'), 'through_task');

	await evaluate('actions.B="continue";window.dispatchEvent(new Event("theora-owner-change"))');
	await waitFor('document.querySelector("[data-task=B] [data-scope-start]")?.textContent === "이어하기"');
	await evaluate('actions.B="stop";window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('!!document.querySelector("[data-task=B] [data-scope-stop]")');
  assert.equal(await evaluate('document.querySelectorAll("[data-task=B] [data-scope-stop]").length'), 1, 'one stop action only');
  await evaluate('document.querySelector("[data-task=B] [data-scope-stop]").focus();window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('document.activeElement?.dataset.scopeStop !== undefined');
  await evaluate('scopeFailure="lost";document.querySelector("[data-task=B] [data-scope-stop]").click()');
  await waitFor('!!document.querySelector("[data-scope-retry]")');
  const original = await evaluate('scopeCalls.filter(([route])=>route.endsWith("/stop")).at(-1)[1]');
  await evaluate('scopeFailure="";document.querySelector("[data-scope-retry]").click()');
  await waitFor('scopeCalls.filter(([route])=>route.endsWith("/stop")).length >= 2');
  assert.deepEqual(await evaluate('scopeCalls.filter(([route])=>route.endsWith("/stop")).at(-1)[1]'), original);

  // A host-owned pause may still exist. The single Start action resumes it.
  await evaluate('paused=true;actions.project="stop";dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('!!document.querySelector("[data-scope-resume]")');
	assert.equal(await evaluate('document.querySelector("[data-scope-resume]").textContent'), '전체 시작');
  const startsBeforeResume = await evaluate('scopeCalls.filter(([route])=>route.endsWith("/start")).length');
  await evaluate('document.querySelector("[data-scope-resume]").click()');
  await waitFor('scopeCalls.some(([route])=>route==="/api/flow/control") && !paused');
  assert.equal(await evaluate('scopeCalls.find(([route])=>route==="/api/flow/control")[1].Paused'), false);
  assert.equal(await evaluate('scopeCalls.filter(([route])=>route.endsWith("/start")).length'), startsBeforeResume);

  await evaluate('scopeFailure="forbidden";actions.project="start";window.dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('!!document.querySelector("[data-scope-control=project] [data-scope-start]")');
  await evaluate('document.querySelector("[data-scope-control=project] [data-scope-start]").click()');
  await waitFor('document.querySelector("[data-scope-control=project]").innerText.includes("실행 권한")');

  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 900, deviceScaleFactor: 1, mobile: false });
  await evaluate('scopeFailure="";document.querySelector("#task-bearer").value="renewed";document.querySelector("[data-connect]").requestSubmit()');
  await waitFor('!!document.querySelector("[data-task=B] button")');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate(`(() => { const button=document.querySelector('[data-task=B] [data-scope-start]'); button?.focus(); return button ? document.activeElement===button : true; })()`), true, 'keyboard focus remains available at 320px');
  assert.equal(await evaluate('document.querySelector("[data-task=B] [data-scope-start]").textContent'), '새로 시작', 'stopped Task uses the fresh Start verb');
  // Capture one coherent current snapshot, separately from stop/pause exercises.
  await evaluate('actions={project:"stop",goal:"stop",A:"stop",B:"stop",C:"none"}; paused=false; generations={project:0,goal:0,task:0}; dispatchEvent(new Event("theora-owner-change"))');
  await waitFor('!!document.querySelector("[data-task=B] [data-scope-stop]") && !!document.querySelector("[data-scope-control=project] [data-scope-stop]")');
  for (const width of [1440, 320]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    for (const mode of ['list', 'graph']) {
      await evaluate(`document.querySelector('[data-mode=${mode}]').click()`);
      if (mode === 'graph') await evaluate('document.querySelector("[data-zoom-fit]").click()');
      if (scratch) await writeFile(path.join(scratch, `completion-${mode}-${width}.png`), Buffer.from((await command('Page.captureScreenshot')).data, 'base64'));
    }
  }
  console.log('PASS: scoped Goal/Task controls, exact replay, host pause resumption, one stop, keyboard and 320px');
}
