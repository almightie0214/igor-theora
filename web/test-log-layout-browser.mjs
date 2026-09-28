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
    const message=(id,worker,value,time)=>({id,worker,kind:'message',time,status:'pending',subjects:[],members:[{id,sequence:1n,text:value,complete:true,interrupted:false}]});
    const subject='long/path/'.repeat(60);
    const model={loading:false,verifiedEmpty:false,announcement:0,connection:'live',notice:'',activities:[
      {id:'tool',worker:'worker/haru',kind:'investigation',time:'2026-09-15T01:02:03Z',status:'completed',subjects:[subject],members:[{id:'c',sequence:1n,summary:'파일 읽기',subject,status:'completed'}]},
      message('m1','worker/haru','첫 메시지','2026-09-15T01:02:04Z'),message('m2','worker/haru','둘째 메시지','2026-09-15T01:02:05Z'),
      message('m3','worker/sora','사용자 확인','2026-09-15T01:02:06Z')
    ]};
    window.logLayoutView=createProgressView(model,'sticky-test'); logLayoutView.mount(panel);
    window.logLayoutModel=model;
  })()`);
  for (let i=0;i<100;i++) { if(await evaluate('!!document.querySelector(".log-tool summary")')) break; await new Promise(r=>setTimeout(r,20)); }
  const closed = await evaluate(`(() => {const h=document.querySelector('.log-tool summary'),p=h.querySelector('.log-preview');return {time:h.querySelector('time').dateTime,clock:h.querySelector('time').textContent,source:h.querySelector('.log-source').textContent,preview:p.textContent,height:h.clientHeight,ellipsis:getComputedStyle(p).textOverflow,nowrap:getComputedStyle(p).whiteSpace,overflow:p.scrollWidth>p.clientWidth};})()`);
  assert.equal(closed.time,'2026-09-15T01:02:03Z'); assert.match(closed.clock,/^\d{2}:\d{2}:\d{2}$/); assert.equal(closed.source,'코드 조사 1건'); assert.match(closed.preview,/^long\/path\//); assert.doesNotMatch(closed.preview,/workspace\.read/);
  assert.equal(closed.ellipsis,'ellipsis');assert.equal(closed.nowrap,'nowrap');assert.equal(closed.overflow,true);assert.ok(closed.height<=32);
  const groups=await evaluate(`[...document.querySelectorAll('[data-log-record]')].map(node=>({worker:node.dataset.worker,role:node.dataset.role,body:node.textContent}))`);
  assert.deepEqual(groups.map(group=>[group.worker,group.role]),[['worker/haru','tool'],['worker/haru','assistant'],['worker/haru','assistant'],['worker/sora','assistant']]);
  assert.deepEqual(await evaluate(`[...document.querySelectorAll('.worker-rail')].map(rail=>[rail.getAttribute('aria-label'),rail.querySelector('.worker-rail-title').textContent])`),[['worker/haru','worker/haru'],['worker/sora','worker/sora']]);
  assert.equal(await evaluate('document.querySelectorAll(".log-message details").length'),0,'message bodies stay directly visible');
  await evaluate('document.querySelector(".log-tool summary").click()');await frame();
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),0,'opening must keep header visible');
  await evaluate(`logLayoutModel.activities.push({id:'m4',worker:'worker/mina',kind:'message',time:'2026-09-15T01:02:07Z',status:'pending',subjects:[],members:[{id:'m4',sequence:1n,text:'새 워커 메시지',complete:true,interrupted:false}]});logLayoutView.update()`);await frame();
  assert.equal(await evaluate('document.querySelector("[data-new-records]").textContent'),'새 기록 1건 · 최신으로 이동','a new worker rail counts only its activity');
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),0,'new worker activity preserves the reading anchor');
  await evaluate('document.querySelector(".progress-log").scrollTop=500');await frame();
  const pinned=await evaluate(`(() => {const v=document.querySelector('.progress-log').getBoundingClientRect(),h=document.querySelector('.log-tool summary').getBoundingClientRect();return Math.abs(h.top-v.top-1);})()`);
  assert.ok(pinned<=1,`header must touch the inside of the top border: ${pinned}`);
  assert.match(await evaluate('document.querySelector(".progress-section").textContent'),/worker\/haru.*코드 조사/);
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
  assert.equal(await evaluate('document.documentElement.scrollHeight<=innerHeight'),true);
  await evaluate('document.documentElement.dataset.theme="graphite";document.querySelector(".log-tool summary").click();document.querySelector(".progress-log").scrollTop=400');await frame();
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'log-layout.png'),Buffer.from(shot.data,'base64'));
  await evaluate('logLayoutView.dispose()');
  console.log('PASS: compact clock/source rows, one-line ellipsis, sticky close header, expanded read position, 1000px resize and viewport-only shell');
}
