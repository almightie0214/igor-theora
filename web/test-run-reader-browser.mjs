import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRunReaderBrowser(evaluate, command, scratch) {
  const wait = async expression => { for(let i=0;i<500;i++){if(await evaluate(expression))return;await new Promise(resolve=>setTimeout(resolve,20));}assert.fail(expression); };
  await command('Emulation.setDeviceMetricsOverride',{width:900,height:900,deviceScaleFactor:1,mobile:false});
  await evaluate(`(async()=>{
    const {mountRunDetail}=await import('/run-detail.js');sessionStorage.clear();document.querySelector('#app').replaceChildren();
    window.readerCount=120;window.readerFail=false;window.readerCalls=[];
    const task={ID:'t',Description:'설계서',Graph:{Nodes:[]}};
    const goal={Bundle:{Project:'reader',ID:'g',Graph:{ID:'graph',Revision:1},Tasks:[task]}};
    const runs=[{Run:'input',Task:'t',Node:'input',Ordinal:1,Round:1,AttemptReference:'workflow-attempt:a1a1',AttemptState:'historical',Stage:'input'},{Run:'impl',Task:'t',Node:'impl',Ordinal:1,Round:1,AttemptReference:'workflow-attempt:a1a1',AttemptState:'historical',Stage:'implement'},{Run:'retry',Task:'t',Node:'impl',Ordinal:1,Round:1,AttemptReference:'workflow-attempt:b2b2',AttemptState:'current',Stage:'implement'}];
    const bindings=runs.map(r=>({ID:'agent-'+r.Run,NodeRun:r.Run,Goal:'g',Task:'t',Node:r.Node}));
    const api=async(route,q)=>{
      readerCalls.push([route,q]);if(readerFail)throw Error('HTTP 401');
      if(route==='/api/execution/query')return {Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:goal.Bundle}},Runs:runs}},Studio:{Status:'ok',Data:{Runs:bindings}}};
      if(route!=='/api/run/logs/query')throw Error(route);
      if(window.readerDelay){window.readerDelay=false;await new Promise(resolve=>window.readerRelease=resolve);}
      return {Pages:q.Sources.map(source=>({Manifest:bindings.find(a=>a.ID===source.Agent),Executor:'구현',Next:readerCount,More:false,Refreshed:source.Refresh.length,
        Events:Array.from({length:readerCount},(_,i)=>({Run:source.Agent,Sequence:i+1,Reference:'dispatch/d'+i+'/response',RecordedAt:'2026-09-15T'+(source.Run==='input'?'01':source.Run==='impl'?'02':'03')+':00:'+String(i%60).padStart(2,'0')+'Z'})).filter(e=>e.Sequence>source.After),
        Logs:Array.from({length:readerCount},(_,i)=>({Run:source.Agent,Dispatch:'d'+i,Response:true,Result:{content:[{role:'assistant',text:source.Run+' d'+i+' 읽기용 응답 <script>safe</script> '.repeat(50)}]}}))
      }))};
    };
    window.readerMount=()=>mountRunDetail(document.querySelector('#app'),goal,task,api);
    window.readerDispose=readerMount();
  })()`);
  await wait('document.querySelector("[data-run]").options.length===3');
  assert.equal(await evaluate('document.querySelector("[data-run]").value'),'@all');
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===360');
  assert.equal(await evaluate('readerCalls.filter(([r])=>r==="/api/run/logs/query")[0][1].Sources.length'),3);
  assert.equal(await evaluate('document.querySelector(".progress-log script")'),null);
  await evaluate('var v=document.querySelector(".progress-log");v.scrollTop=0;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-section").textContent.includes("workflow-attempt:a1a1")');
  await evaluate('var v=document.querySelector(".progress-log");v.scrollTop=v.scrollHeight;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-section").textContent.includes("workflow-attempt:b2b2")');
  const cachedFilter = await evaluate(`(async()=>{
    const before=readerCalls.length,select=document.querySelector('[data-run]');
    select.value='attempt:workflow-attempt:a1a1';select.dispatchEvent(new Event('change'));
    await Promise.resolve();
    return {calls:readerCalls.length-before,outputs:document.querySelectorAll('.progress-log .readable-output').length};
  })()`);
  assert.deepEqual(cachedFilter,{calls:0,outputs:240});
  await evaluate('window.readerNode=document.querySelector(".progress-log .readable-output");var v=document.querySelector(".progress-log");v.scrollTop=200;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-log").scrollTop===200');
  await evaluate('readerCount=125');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===250');
  assert.equal(await evaluate('readerNode===document.querySelector(".progress-log .readable-output")'),true);
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),200);
  assert.match(await evaluate('document.querySelector("[data-new-records]").textContent'),/새 기록 10건/);
  await evaluate('document.querySelector("[data-new-records]").click();window.readerLatestTop=document.querySelector(".progress-log").scrollTop');
  assert.equal(await evaluate('document.querySelector("[data-new-records]").hidden'),true);
  assert.equal(await evaluate('Math.ceil(document.querySelector(".progress-log").scrollTop+document.querySelector(".progress-log").clientHeight)>=document.querySelector(".progress-log").scrollHeight'),true);
  await evaluate('document.querySelector("#run-tab-0").click();document.querySelector("#run-tab-1").click()');
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),await evaluate('readerLatestTop'));
  await evaluate('window.readerDelay=true;window.readerRelease=null');
  await wait('typeof readerRelease==="function"');
  await evaluate('document.querySelector("[data-run]").value="attempt:workflow-attempt:b2b2";document.querySelector("[data-run]").dispatchEvent(new Event("change"));readerRelease()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===125');
  assert.doesNotMatch(await evaluate('document.querySelector(".progress-log").textContent'),/input d0|impl d0/);
  await evaluate('readerFail=true');
  await wait('document.querySelector("[data-run-status]").textContent.includes("HTTP 401")');
  assert.equal(await evaluate('document.querySelector("[data-run]").value'),'attempt:workflow-attempt:b2b2');
  await evaluate('readerFail=false;readerDispose();document.querySelector("#app").replaceChildren();readerDispose=readerMount()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===125');
  assert.equal(await evaluate('document.querySelector("[data-run]").value'),'attempt:workflow-attempt:b2b2');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth<=innerWidth'),true);
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'run-reader-320.png'),Buffer.from(shot.data,'base64'));
  await evaluate('readerDispose()');
  console.log('PASS: 360 logs in a batch, cached attempt filters, pinned section, scroll recovery and delayed refresh');
}
