import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testLogLayoutBrowser(evaluate, command, scratch) {
  const frame = () => evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  await command('Emulation.setDeviceMetricsOverride', {width:1920,height:900,deviceScaleFactor:1,mobile:false});
  await evaluate(`(async () => {
    const {mountShell}=await import('/shell.js');
    const {createProgressView}=await import('/run-progress.js');
    localStorage.clear();sessionStorage.clear();
    const shell=mountShell(document.querySelector('#app')); shell.openDetail(document.querySelector('[data-mode=graph]'));
    const panel=document.createElement('div');panel.className='run-detail';shell.slot('detail').append(panel);
    const log={Dispatch:'d',Response:true,Result:{content:[{call:{id:'c',name:'workspace.read',arguments:{path:'long/path/'.repeat(60)}}}]},ToolResults:[{Call:'c',Status:'succeeded',Output:'line of output\\n'.repeat(200)}]};
    const message=text=>({Response:true,Result:{content:[{id:text,role:'assistant',text}]}});
    const events=[
      {Run:'a',Sequence:1,Reference:'dispatch/d/response',RecordedAt:'2026-09-15T01:02:03Z',Executor:'민지',Stage:'implementation',StageLabel:'구현',Round:1},
      {Run:'a',Sequence:2,Reference:'dispatch/m1/response',RecordedAt:'2026-09-15T01:02:04Z',Executor:'민지',Stage:'implementation',StageLabel:'구현',Round:1},
      {Run:'a',Sequence:3,Reference:'dispatch/m2/response',RecordedAt:'2026-09-15T01:02:05Z',Executor:'민지',Stage:'implementation',StageLabel:'구현',Round:1},
      {Run:'a',Sequence:4,Reference:'dispatch/u/response',RecordedAt:'2026-09-15T01:02:06Z',Executor:'민지',Stage:'implementation',StageLabel:'구현',Round:1},
    ];
    const model={timeline:{Events:events},moreEvents:async()=>{},logs:new Map([
      [JSON.stringify(['a','d']),log],[JSON.stringify(['a','m1']),message('첫 메시지')],[JSON.stringify(['a','m2']),message('둘째 메시지')],
      [JSON.stringify(['a','u']),{Response:true,Result:{content:[{id:'request',role:'user',text:'사용자 확인'}]}}]
    ])};
    window.logLayoutView=createProgressView(model,'sticky-test'); logLayoutView.mount(panel);
    window.logLayoutModel=model;
  })()`);
  for (let i=0;i<100;i++) { if(await evaluate('!!document.querySelector(".log-tool summary")')) break; await new Promise(r=>setTimeout(r,20)); }
  const closed = await evaluate(`(() => {const h=document.querySelector('.log-tool summary'),p=h.querySelector('.log-preview');return {time:h.querySelector('time').dateTime,clock:h.querySelector('time').textContent,source:h.querySelector('.log-source').textContent,preview:p.textContent,height:h.clientHeight,ellipsis:getComputedStyle(p).textOverflow,nowrap:getComputedStyle(p).whiteSpace,overflow:p.scrollWidth>p.clientWidth};})()`);
  assert.equal(closed.time,'2026-09-15T01:02:03Z'); assert.match(closed.clock,/^\d{2}:\d{2}:\d{2}$/); assert.equal(closed.source,'민지'); assert.match(closed.preview,/^파일 읽기 · long\/path\//); assert.doesNotMatch(closed.preview,/workspace\.read/);
  assert.equal(closed.ellipsis,'ellipsis');assert.equal(closed.nowrap,'nowrap');assert.equal(closed.overflow,true);assert.ok(closed.height<=32);
  const groups=await evaluate(`[...document.querySelectorAll('[data-log-record]')].map(node=>({start:node.classList.contains('log-group-start'),speaker:node.dataset.speaker,role:node.dataset.role,stage:node.dataset.stageLabel,round:node.dataset.round,body:node.textContent}))`);
  assert.deepEqual(groups.map(group=>group.start),[true,true,false,true]);
  assert.deepEqual(groups.map(group=>[group.speaker,group.role,group.stage,group.round]),[['민지','tool','구현','1'],['민지','assistant','구현','1'],['민지','assistant','구현','1'],['사용자','user','구현','1']]);
  assert.equal(await evaluate('document.querySelectorAll(".log-message details").length'),0,'message bodies stay directly visible');
  await evaluate('document.querySelector(".log-tool summary").click()');await frame();
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),0,'opening must keep header visible');
  await evaluate('document.querySelector(".progress-log").scrollTop=500');await frame();
  const pinned=await evaluate(`(() => {const v=document.querySelector('.progress-log').getBoundingClientRect(),h=document.querySelector('.log-tool summary').getBoundingClientRect();return Math.abs(h.top-v.top-1);})()`);
  assert.ok(pinned<=1,`header must touch the inside of the top border: ${pinned}`);
  assert.match(await evaluate('document.querySelector(".progress-section").textContent'),/민지.*Tool.*구현.*1라운드/);
  await evaluate('document.querySelector(".log-tool summary").click()');await frame();
  assert.equal(await evaluate('document.querySelector(".log-tool").open'),false);
  assert.equal(await evaluate('JSON.parse(sessionStorage.getItem([...Object.keys(sessionStorage)].find(k=>k.includes("sticky-test")))).follow'),true,'closing at bottom restores follow');
  for (const viewport of [1920,960,765,320]) {
    await command('Emulation.setDeviceMetricsOverride',{width:viewport,height:740,deviceScaleFactor:1,mobile:false});await frame();
    assert.equal(await evaluate('document.documentElement.scrollHeight<=innerHeight && document.documentElement.scrollWidth<=innerWidth'),true,`root overflow at ${viewport}`);
  }
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});await frame();
  const narrow=await evaluate(`(()=>{const body=document.querySelector('.log-message .log-prose'),tool=document.querySelector('.log-tool-output'),head=document.querySelector('.log-entry-head');return {body:body.getBoundingClientRect().width,indent:parseFloat(getComputedStyle(tool).paddingLeft),columns:getComputedStyle(head).gridTemplateColumns,wrap:getComputedStyle(body).overflowWrap,aria:document.querySelector('.progress-section').getAttribute('aria-label')};})()`);
  assert.ok(narrow.body>=220,`message width at 320px: ${narrow.body}`);assert.ok(narrow.indent<=12,`tool indentation at 320px: ${narrow.indent}`);assert.match(narrow.wrap,/anywhere|break-word/);assert.equal(narrow.aria,'현재 읽는 구간');
  await command('Emulation.setDeviceMetricsOverride',{width:1920,height:900,deviceScaleFactor:1,mobile:false});await frame();
  await evaluate('document.querySelector(".panel-separator-right").focus()');
  await command('Input.dispatchKeyEvent',{type:'keyDown',key:'End'});await frame();
  assert.equal(await evaluate('document.querySelector(".detail-area").getBoundingClientRect().width'),1000);
  await evaluate('const s=document.createElement("span");s.className="sr-only";s.style.top="1600px";s.tabIndex=-1;document.querySelector(".app-shell").append(s);s.scrollIntoView();s.remove()');
  assert.equal(await evaluate('document.querySelector(".app-shell").scrollTop'),0,'focus must not scroll the clipped shell');
  await evaluate('document.querySelector(".app-shell").requestFullscreen=()=>Promise.reject(Error("fixture"));document.querySelector("[data-fullscreen]").click()');await frame();
  assert.equal(await evaluate('document.documentElement.scrollHeight<=innerHeight'),true);
  await evaluate('document.documentElement.dataset.theme="graphite";document.querySelector(".log-tool summary").click();document.querySelector(".progress-log").scrollTop=400');await frame();
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'log-layout.png'),Buffer.from(shot.data,'base64'));
  await evaluate('logLayoutView.dispose()');
  console.log('PASS: compact clock/source rows, one-line ellipsis, sticky close header, expanded read position, 1000px resize and viewport-only shell');
}
