import assert from 'node:assert/strict';

export async function testTaskInputBackend(input, { evaluate, wait, command }) {
  await wait('!!document.querySelector("[data-task=A] [data-task-detail]")');
  await evaluate(`(() => {
    const fetchOwner = window.fetch.bind(window); window.inputOwnerRecords=[];
    window.inputStreamOpens=0;
    window.fetch=async(...args)=>{
      if(String(args[0]).includes('/api/run/logs/stream')) {
        const controller=new AbortController();
        args[1]?.signal?.addEventListener('abort',()=>controller.abort(),{once:true});
        args[1]={...args[1],signal:controller.signal};window.cutInputStream=()=>controller.abort();inputStreamOpens++;
      }
      const response=await fetchOwner(...args);
      if(String(args[0]).endsWith('/api/task/messages/submit')) inputOwnerRecords.push({Command:JSON.parse(args[1].body),Receipt:await response.clone().json()});
      return response;
    };
    document.querySelector('#task-project').value='project'; document.querySelector('#task-bearer').value=${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit();
  })()`);
  await wait('document.querySelector("#task-bearer").value==="" && !!document.querySelector("[data-task=A] [data-task-detail]")');
  await evaluate('document.querySelector("[data-task=A] [data-task-detail]").click()');
  await wait('document.querySelector("[data-specification]").textContent.includes("현재 유효 요구사항 · revision 1")');
  await evaluate('document.querySelector("#run-tab-1").click()');
  await evaluate(`(()=>{const body=document.querySelector('.task-input-composer textarea');body.value=${JSON.stringify('브라우저에서 저장한 입력\n원래 기준 유지')};body.dispatchEvent(new Event('input'));document.querySelector('.task-input-composer form').requestSubmit();})()`);
  try { await wait('inputOwnerRecords.length===1 && document.querySelector(".task-input-composer [role=status]").textContent.includes("저장됨")'); }
  catch (error) { throw Error(error.message + ' ' + JSON.stringify(await evaluate('({status:document.querySelector(".task-input-composer [role=status]")?.textContent,records:inputOwnerRecords.map(r=>({error:r.Receipt.Error,state:r.Receipt.State,task:r.Receipt.Task}))})'))); }
  await wait('document.querySelectorAll(".task-input-record").length===1');
  assert.match(await evaluate('document.querySelector(".task-input-record").textContent'), /원래 기준 유지/);
  await wait('inputStreamOpens>0 && !!window.cutInputStream');
  const opens = await evaluate('inputStreamOpens');
  await evaluate(`(async()=>{
    const body=document.querySelector('.task-input-composer textarea');body.value='연결 복구 중 초안';body.dispatchEvent(new Event('input'));
    cutInputStream();
    const c={...inputOwnerRecords[0].Command,Command:inputOwnerRecords[0].Command.Command+'-reconnect',Body:'연결이 끊긴 동안 저장한 입력'};
    const response=await fetch('/api/task/messages/submit',{method:'POST',headers:{'Content-Type':'application/json',Authorization:'Bearer '+${JSON.stringify(input.token)}},body:JSON.stringify(c)});
    if(!response.ok)throw Error('reconnect save '+response.status);
  })()`);
  await wait(`inputStreamOpens>${opens} && document.querySelectorAll('.task-input-record').length===2`);
  assert.equal(await evaluate('document.querySelector(".task-input-composer textarea").value'), '연결 복구 중 초안');
  assert.equal(await evaluate('[...document.querySelectorAll(".task-input-record")].filter(x=>x.textContent.includes("연결이 끊긴 동안 저장한 입력")).length'), 1);
  await evaluate('document.querySelector("#run-tab-0").click()');
  await evaluate(`(()=>{const body=document.querySelector('[data-requirements-control=proposed]');body.value='브라우저에서 승인한 새 요구사항';body.dispatchEvent(new Event('input'));[...document.querySelectorAll('[data-specification] button')].find(x=>x.textContent==='적용할 차이 확인').click();})()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("변경 전")');
  await evaluate(`[...document.querySelectorAll('[data-specification] button')].find(x=>x.textContent==='이 차이를 승인하고 적용').click()`);
  await wait('document.querySelector("[data-specification]").textContent.includes("현재 유효 요구사항 · revision 2")');
  await wait('document.querySelector("[data-specification]").textContent.includes("https://example.invalid/original-requirements") && document.querySelector("[data-specification]").textContent.includes("채택됨")');
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /https:\/\/example.invalid\/original-requirements/);
  assert.match(await evaluate('document.querySelector("[data-specification]").textContent'), /채택됨/);
  const savedInput = await evaluate('inputOwnerRecords[0]');
  assert.equal(savedInput.Receipt.RequirementsRevision, '1');
  // No credentials supplied: the same real endpoint must reject the read.
  assert.equal(await evaluate(`(async()=>{const response=await fetch('/api/task/messages/query',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Project:'project',Goal:'goal',Task:'A'})});return response.status;})()`), 401);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth<=innerWidth'), true);
  return { input: savedInput };
}
