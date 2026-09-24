import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRunReaderBrowser(evaluate, command, scratch) {
  const wait = async expression => { for(let i=0;i<500;i++){if(await evaluate(expression))return;await new Promise(resolve=>setTimeout(resolve,20));}assert.fail(expression); };
  await command('Emulation.setDeviceMetricsOverride',{width:900,height:900,deviceScaleFactor:1,mobile:false});
  await evaluate(`(async()=>{
    const {mountRunDetail}=await import('/run-detail.js');sessionStorage.clear();document.querySelector('#app').replaceChildren();
    window.readerCount=120;window.readerFail=false;window.readerCalls=[];window.readerLate=false;
    const task={ID:'t',Description:'설계서',Graph:{Revision:{ID:'task-graph',Revision:2},Nodes:[
      {ID:'input',Key:'input'},{ID:'impl',Key:'implement'},{ID:'prepare',Key:'prepare_integration'},{ID:'review-one',Key:'review'},{ID:'review-two',Key:'review'},{ID:'fix-two',Key:'fix'},{ID:'publish',Key:'publish_integration'}
    ]}};
    const goal={Bundle:{Project:'reader',ID:'g',Graph:{ID:'graph',Revision:1},Tasks:[task]}};
    const current=(Run,Node,Stage,Round,Ordinal=1)=>({Run,Task:'t',Node,Graph:'task-graph',Revision:2,Ordinal,Round,Stage});
    const runs=[
      {Run:'superseded',Task:'t',Node:'review-one',Graph:'task-graph',Revision:1,Ordinal:1,Round:1,Stage:'review'},
      current('input','input','input',1),current('impl','impl','implement',1),current('retry','impl','implement',1,2),
      current('review-one','review-one','review',1),current('review-two','review-two','review',2),current('fix-two','fix-two','fix',2),current('publish','publish','publish_integration',2),
    ];
    const bindings=runs.map(r=>({ID:'agent-'+r.Run,NodeRun:r.Run,Goal:'g',Task:'t',Node:r.Node}));
    const api=async(route,q)=>{
      readerCalls.push([route,q]);if(readerFail)throw Error('HTTP 401');
      if(route==='/api/execution/query')return {Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:goal.Bundle},Frontier:{Nodes:{input:{Task:'t',State:'succeeded'},impl:{Task:'t',State:'running'},prepare:{Task:'t',State:'pending'},'review-one':{Task:'t',State:'succeeded'},'review-two':{Task:'t',State:'running'},'fix-two':{Task:'t',State:'parked'},publish:{Task:'t',State:'pending'}}}},Runs:runs}},Studio:{Status:'ok',Data:{Runs:bindings}}};
      if(route!=='/api/run/logs/query')throw Error(route);
      if(window.readerDelay){window.readerDelay=false;await new Promise(resolve=>window.readerRelease=resolve);}
      if(window.readerBacklog===2){await new Promise(resolve=>window.readerBacklogRelease=resolve);window.readerBacklog=0;}
      const backlog=window.readerBacklog===1;
      const response={Pages:q.Sources.map(source=>{
        const progress=source.Run==='retry'?[{Run:source.Agent,Sequence:1,Kind:'progress',Reference:'failure_correction',RecordedAt:'2026-09-15T02:00:00Z'},{Run:source.Agent,Sequence:2,Kind:'progress',Reference:'investigate',RecordedAt:'2026-09-15T02:00:01Z'}]:[];
        const hour={input:'01',impl:'02',retry:'02','review-one':'03','review-two':'04','fix-two':'05',publish:'06'}[source.Run];
        const events=[...progress,...Array.from({length:readerCount},(_,i)=>({Run:source.Agent,Sequence:i+1+progress.length,Reference:'dispatch/d'+i+'/response',RecordedAt:'2026-09-15T'+hour+':00:'+String(i%60).padStart(2,'0')+'Z'}))];
        const logs=Array.from({length:readerCount},(_,i)=>({Run:source.Agent,Dispatch:'d'+i,Response:true,Result:{content:[{id:'text-'+i,role:'assistant',text:source.Run+' d'+i+' 읽기용 응답 <script>safe</script> '.repeat(50)},...(source.Run==='input'&&i===5?[{call:{id:'read-five',name:'workspace.read',arguments:{path:'AGENTS.md'}}}]:[])]},...(source.Run==='input'&&i===5?{ToolResults:[{Call:'read-five',Status:'succeeded',Output:'expanded output'}]}:{})}));
        if(readerLate&&source.Run==='input'){
          events.push({Run:source.Agent,Sequence:readerCount+1,Reference:'dispatch/late/response',RecordedAt:'2026-09-15T01:00:00.500Z'});
          logs.push({Run:source.Agent,Dispatch:'late',Response:true,Result:{content:[{id:'late-user',role:'user',text:'늦게 도착한 이전 사용자 기록'}]}});
        }
        return {Manifest:bindings.find(a=>a.ID===source.Agent),Executor:'구현',Next:readerCount+progress.length+(readerLate&&source.Run==='input'?1:0),More:backlog&&source.Run==='publish',Refreshed:source.Refresh.length,Events:events.filter(e=>e.Sequence>source.After),Logs:logs};
      })};if(backlog)window.readerBacklog=2;return response;
    };
    window.readerMount=()=>mountRunDetail(document.querySelector('#app'),goal,task,api);
    window.readerDispose=readerMount();
  })()`);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===840');
  const progressNotices=await evaluate('[...document.querySelectorAll(".progress-log .log-notice")].map(node=>node.textContent).filter(text=>text.includes("실패"))');
  assert.equal(progressNotices.length,2);assert.match(progressNotices[0],/같은 실패를 감지해 .*교정을 기록했습니다/);assert.match(progressNotices[1],/같은 실패가 교정 뒤에도 반복되어 원인 조사를 요청했습니다/);
  assert.equal(await evaluate('readerCalls.filter(([r])=>r==="/api/run/logs/query")[0][1].Sources.length'),7);
  assert.equal(await evaluate('document.querySelector(".progress-log script")'),null);
  await evaluate('var v=document.querySelector(".progress-log");v.scrollTop=0;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-section").textContent.includes("구현")');
  await evaluate('var v=document.querySelector(".progress-log");v.scrollTop=v.scrollHeight;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-section").textContent.includes("통합")');
  await evaluate('document.querySelector("#app").style.paddingTop="64px"');
  const navigation = await evaluate(`(()=>{
    const first=document.querySelector('.progress-log .readable-output'),count=document.querySelectorAll('.progress-log .readable-output').length;
    document.querySelector('[data-stage=review]').click();
    const review=[...document.querySelectorAll('.progress-rounds button')].map(button=>button.textContent);
    document.querySelector('.progress-rounds button:last-child').click();
    const reviewSection=document.querySelector('.progress-section').textContent;
    document.querySelector('[data-stage=correction]').click();
    const correction=[...document.querySelectorAll('.progress-rounds button')].map(button=>button.textContent);
    const viewport=document.querySelector('.progress-log'),record=[...viewport.querySelectorAll('[data-log-record]')].find(item=>item.dataset.stageLabel==='검토'&&item.dataset.round==='2');
    return {same:first===document.querySelector('.progress-log .readable-output'),count,after:document.querySelectorAll('.progress-log .readable-output').length,review,reviewSection,correction,verificationDisabled:document.querySelector('[data-stage=verification]').disabled,alignment:Math.abs(record.parentElement.getBoundingClientRect().top-viewport.getBoundingClientRect().top)};
  })()`);
  assert.ok(navigation.alignment<=2,`stage jump alignment ${navigation.alignment}`);
  assert.deepEqual({...navigation,alignment:undefined},{same:true,count:840,after:840,review:['1라운드','2라운드'],reviewSection:'구현 · 에이전트 메시지 · 검토 · 2라운드',correction:['2라운드'],verificationDisabled:true,alignment:undefined});
  await evaluate('document.querySelector("#app").style.paddingTop=""');
  await evaluate('window.readerNode=document.querySelector(".progress-log .readable-output");var v=document.querySelector(".progress-log");v.scrollTop=200;v.dispatchEvent(new Event("scroll"))');
  await wait('document.querySelector(".progress-log").scrollTop===200');
  await evaluate('readerCount=125');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===875');
  assert.equal(await evaluate('readerNode===document.querySelector(".progress-log .readable-output")'),true);
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),200);
  assert.match(await evaluate('document.querySelector("[data-new-records]").textContent'),/새 기록 35건/);
  await evaluate('document.querySelector("[data-new-records]").click();window.readerLatestTop=document.querySelector(".progress-log").scrollTop');
  assert.equal(await evaluate('document.querySelector("[data-new-records]").hidden'),true);
  assert.equal(await evaluate('Math.ceil(document.querySelector(".progress-log").scrollTop+document.querySelector(".progress-log").clientHeight)>=document.querySelector(".progress-log").scrollHeight'),true);
  await evaluate('document.querySelector("#run-tab-0").click();document.querySelector("#run-tab-1").click()');
  assert.equal(await evaluate('document.querySelector(".progress-log").scrollTop'),await evaluate('readerLatestTop'));
  await evaluate('var v=document.querySelector(".progress-log");v.scrollTop=200;v.dispatchEvent(new Event("scroll"));window.readerCount=126;window.readerBacklog=1;window.readerBacklogRelease=null');
  await wait('typeof readerBacklogRelease==="function"&&document.querySelector(".progress-reader-status").textContent.includes("이어 받는 중")');
  assert.match(await evaluate('document.querySelector("[data-new-records]").textContent'),/새 기록 7건/);
  await evaluate('readerBacklogRelease()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===882&&!document.querySelector(".progress-reader-status").textContent');
  const anchorBefore=await evaluate(`(()=>{const v=document.querySelector('.progress-log'),records=[...v.querySelectorAll('[data-log-record]')],target=records[30];v.scrollTop+=target.getBoundingClientRect().top-v.getBoundingClientRect().top+2;v.dispatchEvent(new Event('scroll'));document.querySelector('.log-tool').open=true;const current=records.find(record=>record.getBoundingClientRect().bottom>v.getBoundingClientRect().top+1);window.readerAnchor=current.dataset.logRecord;window.readerAnchorOffset=current.getBoundingClientRect().top-v.getBoundingClientRect().top;window.readerLate=true;return {id:readerAnchor,offset:readerAnchorOffset};})()`);
  await wait('document.querySelector(".progress-log").textContent.includes("늦게 도착한 이전 사용자 기록")');
  const anchorAfter=await evaluate(`(()=>{const v=document.querySelector('.progress-log'),current=[...v.querySelectorAll('[data-log-record]')].find(record=>record.getBoundingClientRect().bottom>v.getBoundingClientRect().top+1),late=[...v.querySelectorAll('[data-log-record]')].find(record=>record.textContent.includes('늦게 도착한 이전 사용자 기록')),next=late.parentElement.nextElementSibling?.querySelector?.('[data-log-record]')||late.nextElementSibling;return {id:current.dataset.logRecord,offset:current.getBoundingClientRect().top-v.getBoundingClientRect().top,expanded:document.querySelector('.log-tool').open,lateStart:late.classList.contains('log-group-start'),nextStart:next?.classList.contains('log-group-start'),sticky:document.querySelector('.progress-section').textContent,context:[current.dataset.speaker,current.dataset.role,current.dataset.stageLabel,current.dataset.round]};})()`);
  assert.equal(anchorAfter.id,anchorBefore.id);assert.ok(Math.abs(anchorAfter.offset-anchorBefore.offset)<=1,`visible record offset moved ${anchorBefore.offset} -> ${anchorAfter.offset}`);assert.equal(anchorAfter.expanded,true);assert.equal(anchorAfter.lateStart,true);assert.equal(anchorAfter.nextStart,true);
  for(const value of [anchorAfter.context[0],anchorAfter.context[2],anchorAfter.context[3]].filter(Boolean))assert.match(anchorAfter.sticky,new RegExp(value));
  assert.match(anchorAfter.sticky,new RegExp({assistant:'에이전트 메시지',user:'사용자 메시지',tool:'Tool',system:'시스템'}[anchorAfter.context[1]]));
  await evaluate('readerFail=true');
  await wait('document.querySelector("[data-run-status]").textContent.includes("HTTP 401")');
  await evaluate('readerFail=false;readerDispose();document.querySelector("#app").replaceChildren();readerDispose=readerMount()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===883');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth<=innerWidth'),true);
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'run-reader-320.png'),Buffer.from(shot.data,'base64'));
  await evaluate('readerDispose()');
  console.log('PASS: batched logs, grouped sticky context, late-insert anchor recovery, expansion, unread and backlog behavior');
}
