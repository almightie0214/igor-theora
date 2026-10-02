import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import assert from 'node:assert/strict';

export async function testTaskInputBrowser(evaluate, command) {
  const wait = async expression => { for (let i = 0; i < 250; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); } assert.fail(expression); };
  await command('Emulation.setDeviceMetricsOverride', { width: 1000, height: 900, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async()=>{
    const {mountRunDetail}=await import('/run-detail.js'); const {createAPI}=await import('/tasks-model.js');
    sessionStorage.clear(); document.querySelector('#app').replaceChildren();
    window.inputCalls=[]; window.inputRows=[]; window.inputFailure=500; window.adopted=false; window.amendments=[];
    const graph={ID:'graph',Revision:1}; const task={ID:'t',Description:'https://example.invalid/spec',Workflow:{WorkflowRun:'wf',Units:[]}};
    const bundle={Project:'p',ID:'g',Graph:graph,Tasks:[task]};
    const transport=async(route,options)=>{
      const q=JSON.parse(options.body);inputCalls.push({route,q,auth:options.headers.Authorization});
      if(route==='/api/execution/query')return Response.json({Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:bundle}},Runs:[]}},Studio:{Status:'ok',Data:{Runs:[]}}});
      if(route==='/api/run/logs/query')return Response.json({Scope:'scope',CoveredThrough:'10',ReadyThrough:'10',Pages:[],Replay:{Batches:[],Through:'10',More:false},TaskInputs:inputRows.map(row=>({...row,TimelineSequence:'10'}))});
      if(route==='/api/task/messages/query' && window.inputQueryGate){const gate=inputQueryGate;inputQueryGate=null;window.inputHeld=true;await gate;}
      if(route==='/api/task/messages/query')return Response.json({Project:'p',Goal:'g',Task:q.Task,Entries:inputRows.filter(row=>row.Task===q.Task),Next:1,More:false,Candidates:[],RequirementsRevision:'1'});
      if(route==='/api/task/messages/submit'){
        if(!inputRows.length)inputRows.push({...q,Sequence:1,State:'waiting',TimelineSequence:'10'});
        if(inputFailure)return new Response('',{status:inputFailure}); return Response.json(inputRows[0]);
      }
      if(route==='/api/task/requirements/query')return Response.json({Project:'p',Goal:'g',Task:q.Task,Original:task.Description,Effective:adopted?'승인된 조건':task.Description,RequirementsRevision:adopted?2:1,Graph:graph,Amendments:amendments});
      if(route==='/api/task/requirements/preview')return Response.json({...q,Effective:task.Description,RequirementsRevision:1,Graph:graph,Observation:Array(32).fill(1),Sources:[]});
      if(route==='/api/task/requirements/approve'){const r={CommandID:q.CommandID,Preview:q.Preview,State:'approved_pending'};amendments=[r];return Response.json(r);}
      if(route==='/api/task/requirements/apply'){adopted=true;amendments[0].State='adopted';return Response.json(amendments[0]);}
      throw Error(route);
    };
    const api=createAPI('operator',transport);api.openRunLogStream=async(_q,options)=>{window.inputStream=options;return new Promise(()=>{});};
    window.mountInput=(id='t')=>{window.inputDispose?.();document.querySelector('#app').replaceChildren();window.inputDispose=mountRunDetail(document.querySelector('#app'),{Bundle:bundle},{...task,ID:id},api);};
    mountInput();
  })()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("현재 유효 요구사항 · revision 1")');
  assert.equal(await evaluate('document.querySelector("#run-tab-0").textContent'), '요구사항');
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /자동으로 읽혔음을 뜻하지 않습니다/);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('!!document.querySelector(".task-input-composer textarea")');
  assert.equal(await evaluate('document.querySelectorAll(".task-input-composer textarea").length'), 1);
  assert.match(await evaluate('document.querySelector(".task-input-composer").textContent'), /기존 요구사항의 해석 정정·추가 설명도 여기로 보내세요/);
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /목표·고정 입력·수용조건이 달라질 때 변경을 승인합니다/);
  await evaluate(`(()=>{const body=document.querySelector('.task-input-composer textarea');body.value='Task 원문';body.dispatchEvent(new Event('input'));document.querySelector('.task-input-composer form').requestSubmit();})()`);
  await wait('document.querySelector(".task-input-composer [role=status]").textContent.includes("전송 확인 중") && inputCalls.some(x=>x.route.endsWith("messages/submit"))');
  const original = await evaluate('inputCalls.find(x=>x.route.endsWith("messages/submit")).q');
  await evaluate('inputFailure=403; document.querySelector(".task-input-composer form").requestSubmit()');
  await wait('inputCalls.filter(x=>x.route.endsWith("messages/submit")).length===2');
  assert.equal(await evaluate('document.querySelector(".task-input-composer textarea").value'), 'Task 원문');
  await evaluate('inputFailure=0; document.querySelector(".task-input-composer form").requestSubmit()');
  await wait('document.querySelector(".task-input-composer [role=status]").textContent.includes("저장됨")');
  assert.deepEqual(await evaluate('inputCalls.filter(x=>x.route.endsWith("messages/submit")).map(x=>x.q)'), [original, original, original]);
  assert.equal(await evaluate('inputCalls.filter(x=>x.route.endsWith("messages/submit")).every(x=>x.auth==="Bearer operator")'), true);
  await evaluate(`(()=>{const body=document.querySelector('.task-input-composer textarea');body.value='Task 전용 초안';body.dispatchEvent(new Event('input'));mountInput('other');})()`);
  await wait('document.querySelector(".task-input-composer textarea").value===""');
  await evaluate('mountInput()');
  await wait('document.querySelector(".task-input-composer textarea").value==="Task 전용 초안"');
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll(".task-input-record").length===1');
  assert.equal(await evaluate('document.querySelector(".task-input-record").textContent.includes("Task 원문")'), true);
  const logShot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-input-timeline.png'), Buffer.from(logShot.data, 'base64'));
  await evaluate('document.querySelector("#run-tab-0").click()');
  await evaluate(`(()=>{const body=document.querySelector('[data-requirements-control=proposed]');body.value='승인된 조건';body.dispatchEvent(new Event('input'));[...document.querySelectorAll('[data-specification] button')].find(x=>x.textContent==='적용할 차이 확인').click();})()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("변경 전")');
  assert.equal(await evaluate('adopted'), false);
  await evaluate(`[...document.querySelectorAll('[data-specification] button')].find(x=>x.textContent==='이 차이를 승인하고 적용').click()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("요구사항 채택됨")');
  assert.equal(await evaluate('inputCalls.some(x=>x.route.endsWith("control/start"))'), false);
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /등록 원문[\s\S]*https:\/\/example.invalid\/spec[\s\S]*현재 유효 요구사항 · revision 2[\s\S]*승인된 조건/);
  await evaluate(`(()=>{
    const detail=document.querySelector('[data-specification] details');detail.open=true;
    window.requirementsNode=detail;window.composerNode=document.querySelector('.task-input-composer textarea');
    window.requirementsDraft=document.querySelector('[data-requirements-control=proposed]');requirementsDraft.value='입력 중인 별도 초안';requirementsDraft.dispatchEvent(new Event('input'));requirementsDraft.focus();
    composerNode.value='아직 보내지 않은 초안';composerNode.dispatchEvent(new Event('input'));
    inputStream.onEvent({type:'input',data:{Cursor:'11.'+'a'.repeat(43),Input:{Project:'p',Goal:'g',Task:'t',Command:'new-public-input',Body:'공개 입력',State:'waiting',RequirementsRevision:'2',TimelineSequence:'11'}}});
  })()`);
  assert.equal(await evaluate('requirementsNode===document.querySelector("[data-specification] details") && requirementsNode.open && document.activeElement===requirementsDraft && composerNode===document.querySelector(".task-input-composer textarea")'), true, 'unrelated public events preserve composer nodes, expanded requirements and focus');
  await evaluate(`(()=>{amendments.push({CommandID:'needs-confirmation',State:'confirmation_required',Preview:{Project:'p',Goal:'g',Task:'t',Proposed:'별도 변경',RequirementsRevision:2}});inputDispose.refresh();})()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("새 기준 확인 필요")');
  assert.equal(await evaluate('document.querySelector("[data-command=needs-confirmation] button")'), null, 'same-revision confirmation_required cannot offer apply retry');
  const requirementShot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(process.env.TASK_TMP, 'task-requirements-adopted.png'), Buffer.from(requirementShot.data, 'base64'));
  await evaluate('window.inputHeld=false;window.inputQueryGate=new Promise(resolve=>window.releaseInputQuery=resolve);inputDispose.refresh()');
  await wait('inputHeld');
  await evaluate('mountInput()');
  await wait('!!document.querySelector(".task-input-composer textarea")');
  await evaluate(`(()=>{const body=document.querySelector('.task-input-composer textarea');body.value='재진입 후 최신 초안';body.dispatchEvent(new Event('input'));releaseInputQuery();})()`);
  await new Promise(resolve => setTimeout(resolve, 40));
  await evaluate('mountInput()');
  await wait('document.querySelector(".task-input-composer textarea").value==="재진입 후 최신 초안"');
  await evaluate('inputDispose()');
  console.log('PASS: mounted Task composer/log/requirements, auth replay, task drafts and no implicit Start');
}
