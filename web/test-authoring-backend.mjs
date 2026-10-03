import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testAuthoringBackend(input, { evaluate, wait, command }) {
  await evaluate(`(async()=>{
    const { mountGoalAuthoring }=await import('/goal-authoring.js');
    const { createAPI }=await import('/tasks-model.js');
    const root=document.querySelector('#app');root.replaceChildren();
    const view=mountGoalAuthoring(root,async()=>{});
    view.connect('project',createAPI(${JSON.stringify(input.token)}));
    view.opener.click();
  })()`);
  await wait('document.querySelector("#goal-template").options.length>0');
  await wait('!document.querySelector("[data-preview-goal]").disabled');
  await evaluate(`(()=>{
    const set=(selector,value)=>{const field=document.querySelector(selector);field.value=value;field.dispatchEvent(new Event('input'));};
    set('#authoring-input','A와 C는 독립적으로 진행하며 B는 A가 완료된 뒤 진행합니다.');
    set('#goal-title','브라우저에서 확정한 Goal');
    for(let i=0;i<2;i++)document.querySelector('[data-add-task]').click();
    ['A','B','C'].forEach((name,index)=>{set('[data-field="Tasks.'+index+'.Title"]',name);set('[data-field="Tasks.'+index+'.Content"]','목표: '+name+' 구현\\n검증: 결과 확인');});
    document.querySelector('[data-dependencies="1"] input').click();
    document.querySelector('[data-goal-authoring]').requestSubmit();
  })()`);
  try { await wait('!document.querySelector("[data-authoring-review]").hidden'); }
  catch (error) { throw Error(error.message+' '+await evaluate('[...document.querySelectorAll("[data-authoring-status],[data-error]")].map(el=>el.textContent).filter(Boolean).join("; ")')); }
  assert.match(await evaluate('document.querySelector("[data-review-content]").textContent'), /먼저 완료: A/);
  await evaluate('document.querySelector("[data-publish-goal]").click()');
  try { await wait('document.querySelector("[data-authoring-status]").textContent.includes("등록했습니다")'); }
  catch (error) { throw Error(error.message+' '+await evaluate('document.querySelector("[data-authoring-status]").textContent')); }
  await wait('!document.querySelector("[data-new-goal]").disabled');
  const projection = await evaluate('document.querySelector("[data-authoring-projection]").textContent');
  assert.match(projection, /DAG상 병렬 가능/);
  assert.match(projection, /의존 조건 충족/); assert.match(projection, /현재 claim 후보/);
  const screenshot = await command('Page.captureScreenshot');
  await writeFile(path.join(process.env.TASK_TMP, 'authoring-real-backend.png'), Buffer.from(screenshot.data,'base64'));
  return evaluate(`JSON.parse(sessionStorage.getItem('theora.goal-draft:project')).workflow`);
}
