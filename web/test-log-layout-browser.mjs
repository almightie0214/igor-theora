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
    const log={Dispatch:'d',Response:true,Result:{content:[{call:{id:'c',name:'process.run',arguments:{executable:'powershell.exe',args:['-Command','long command '.repeat(60)]}}}]},ToolResults:[{Call:'c',Status:'succeeded',Output:'line of output\\n'.repeat(200)}]};
    const model={selected:'r',agentID:'a',agent:{Executor:'구현 에이전트',Events:[{Run:'a',Sequence:1,Reference:'dispatch/d/response',RecordedAt:'2026-09-15T01:02:03Z'}]},moreEvents:async()=>{},logs:new Map([[JSON.stringify(['a','d']),log]])};
    window.logLayoutView=createProgressView(model,'sticky-test'); logLayoutView.mount(panel);
    window.logLayoutModel=model;
  })()`);
  for (let i=0;i<100;i++) { if(await evaluate('!!document.querySelector(".log-tool summary")')) break; await new Promise(r=>setTimeout(r,20)); }
  const closed = await evaluate(`(() => {const h=document.querySelector('.log-tool summary'),p=h.querySelector('.log-preview');return {time:h.querySelector('time').dateTime,clock:h.querySelector('time').textContent,source:h.querySelector('.log-source').textContent,preview:p.textContent,height:h.clientHeight,ellipsis:getComputedStyle(p).textOverflow,nowrap:getComputedStyle(p).whiteSpace,overflow:p.scrollWidth>p.clientWidth};})()`);
  assert.equal(closed.time,'2026-09-15T01:02:03Z'); assert.match(closed.clock,/^\d{2}:\d{2}:\d{2}$/); assert.equal(closed.source,'구현 에이전트'); assert.match(closed.preview,/^명령 실행 · powershell\.exe/); assert.doesNotMatch(closed.preview,/process\.run/);
  assert.equal(closed.ellipsis,'ellipsis');assert.equal(closed.nowrap,'nowrap');assert.equal(closed.overflow,true);assert.ok(closed.height<=32);
  await evaluate('document.querySelector(".log-tool summary").click()');await frame();
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),0,'opening must keep header visible');
  await evaluate('document.querySelector(".progress-log").scrollTop=500');await frame();
  const pinned=await evaluate(`(() => {const v=document.querySelector('.progress-log').getBoundingClientRect(),h=document.querySelector('.log-tool summary').getBoundingClientRect();return Math.abs(h.top-v.top-1);})()`);
  assert.ok(pinned<=1,`header must touch the inside of the top border: ${pinned}`);
  await evaluate('document.querySelector(".log-tool summary").click()');await frame();
  assert.equal(await evaluate('document.querySelector(".log-tool").open'),false);
  assert.equal(await evaluate('JSON.parse(sessionStorage.getItem([...Object.keys(sessionStorage)].find(k=>k.includes("sticky-test")))).follow'),true,'closing at bottom restores follow');
  for (const viewport of [1920,960,765,320]) {
    await command('Emulation.setDeviceMetricsOverride',{width:viewport,height:740,deviceScaleFactor:1,mobile:false});await frame();
    assert.equal(await evaluate('document.documentElement.scrollHeight<=innerHeight && document.documentElement.scrollWidth<=innerWidth'),true,`root overflow at ${viewport}`);
  }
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
