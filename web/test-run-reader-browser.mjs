import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRunReaderBrowser(evaluate, command, scratch) {
  const wait = async expression => { for (let i = 0; i < 500; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); } assert.fail(expression); };
  await command('Emulation.setDeviceMetricsOverride', { width: 900, height: 900, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const {mountRunDetail}=await import('/run-detail.js');sessionStorage.clear();document.querySelector('#app').replaceChildren();
    const task={ID:'t',Description:'설계서',Workflow:{WorkflowRun:'reader-workflow',Units:[
      {ID:'input',Key:'input'},{ID:'impl',Key:'implement'},{ID:'review-one',Key:'review'},{ID:'review-two',Key:'review'},{ID:'fix-two',Key:'fix'},{ID:'publish',Key:'publish_integration'}
    ]}};
    const goal={Bundle:{Project:'reader',ID:'g',Graph:{ID:'graph',Revision:1},Tasks:[task]}};
    const current=(Run,WorkUnit,Stage,Round)=>({Run,Task:'t',WorkUnit,WorkflowRun:'reader-workflow',Round,Stage});
    const runs=[current('input','input','input',1),current('impl','impl','implement',1),current('review-one','review-one','review',1),current('review-two','review-two','review',2),current('fix-two','fix-two','fix',2),current('publish','publish','publish_integration',2),current('extra','impl','implement',1)];
    const bindings=runs.map(run=>({ID:'agent-'+run.Run,Execution:run.Run,Goal:'g',Task:'t',WorkUnit:run.WorkUnit,Lane:{Agent:'worker/'+run.Run}}));
    let sequence=0;
    const observation=(constituent,item,text)=>({constituent,invocation:'invocation-'+item,sequence:1,target:'item',target_id:item,kind:'text_append',text});
    const batch=(run,dispatch,target,targetID,observations)=>({Sequence:String(++sequence),RecordedAt:'2026-09-27T08:05:52Z',Run:run,Dispatch:dispatch,Target:target,TargetID:targetID,Constituents:observations.map(o=>o.constituent),Observations:observations.map(o=>({...o,target,target_id:targetID}))});
    const pages=bindings.map(binding=>({Manifest:binding,Executor:'development.implement',Next:'0',More:false,CoveredThrough:'842',Batches:Array.from({length:120},(_,index)=>{
      const id=binding.ID+'-'+index;return batch(binding.ID,'dispatch-'+id,'item','item-'+id,[observation('fragment-'+id,'item-'+id,binding.Execution+' '+index+' **safe**')]);
    })}));
    pages[0].Batches.push(batch(bindings[0].ID,'tool-dispatch','call','tool-call',[{constituent:'tool-call',invocation:'tool-invocation',sequence:1,target:'call',target_id:'tool-call',kind:'call',name:'process.run',category:'investigation',action:'search',subject:'web',summary:'관련 코드 찾기'}]));
    window.readerCalls=[];window.readerStreamOptions=null;window.readerStreamResolve=null;window.readerStageState='running';
    const api=async(route,query)=>{
      readerCalls.push([route,query]);
      if(route==='/api/execution/query')return {Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:goal.Bundle},Frontier:{Units:{impl:{Task:'t',State:readerStageState}}}},Runs:runs}},Studio:{Status:'ok',Data:{Runs:bindings}}};
      if(route==='/api/run/logs/query')return {Scope:'scope',CoveredThrough:'842',ReadyThrough:'842',Pages:pages,Replay:{Batches:[],Through:'842',More:false}};
      throw Error(route);
    };
    api.openRunLogStream=async(payload,options)=>{readerCalls.push(['/api/run/logs/stream',payload]);readerStreamOptions=options;options.onEvent({type:'ready',data:{Cursor:'842.'+'a'.repeat(43),Through:'842'}});return new Promise(resolve=>readerStreamResolve=resolve);};
    window.readerBatch=(position,dispatch,target,targetID,observations)=>({Sequence:String(position),RecordedAt:'2026-09-27T08:05:52Z',Run:bindings[0].ID,Dispatch:dispatch,Target:target,TargetID:targetID,Constituents:observations.map(o=>o.constituent),Observations:observations.map(o=>({...o,target,target_id:targetID}))});
    window.readerObservation=(constituent,item,kind,text='',status='')=>({constituent,invocation:'live-invocation',sequence:1,target:'item',target_id:item,kind,...(text?{text}:{}),...(status?{status}:{})});
    window.readerCall=(id,constituent,kind,status='')=>({constituent,invocation:id==='tool-call'?'tool-invocation':'live-invocation',sequence:1,target:'call',target_id:id,kind,name:id==='tool-call'?'process.run':'workspace.read',...(kind==='call'?{category:'investigation',action:'read',subject:id==='tool-call-2'?'web/run-progress.js':'web/log-presentation.js',summary:'파일 읽기'}:{}),...(status?{status}:{})});
    window.readerDispose=mountRunDetail(document.querySelector('#app'),goal,task,api);
  })()`);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelectorAll(".progress-log .readable-output").length===840');
  assert.equal(await evaluate('readerCalls.filter(([route])=>route==="/api/run/logs/query").length'), 1, 'one snapshot body query');
  assert.equal(await evaluate('document.querySelector(".progress-log").getAttribute("aria-busy")'), 'false');
  assert.equal(await evaluate('document.querySelector(".progress-log > p").hidden'), true);
  const displayedTime = await evaluate('(()=>{const time=document.querySelector(".progress-log .log-time");return {dateTime:time.dateTime,text:time.textContent};})()');
  assert.equal(displayedTime.dateTime, '2026-09-27T08:05:52Z');
  assert.match(displayedTime.text, /^\d{2}:\d{2}:\d{2}$/, 'durable event time is visible in the log row');
  await new Promise(resolve => setTimeout(resolve, 1100));
  assert.equal(await evaluate('readerCalls.filter(([route])=>route==="/api/run/logs/query").length'), 1, 'quiet completed reader does not poll bodies');
  assert.equal(await evaluate('typeof readerStreamResolve'), 'function', 'idle stream remains open');

  const rails = await evaluate(`[...document.querySelectorAll('.worker-rail')].map(rail=>({name:rail.getAttribute('aria-label'),visual:[...rail.querySelectorAll('.worker-rail-title')].map(node=>node.textContent),rows:rail.querySelectorAll('[data-log-record]').length}))`);
  assert.equal(await evaluate('document.querySelector(".progress-stages,.progress-rounds")'), null, 'fixed stage and round navigation is absent');
  assert.ok(rails.length >= 7); assert.equal(rails[0].name, 'worker/input'); assert.deepEqual(rails[0].visual, ['worker/input']);
  assert.equal(await evaluate('[...document.querySelectorAll("[data-log-record]")].some(row=>row.textContent.includes("worker/input"))'), false, 'worker label is not repeated on activity rows');
  assert.equal(await evaluate('document.querySelector(".progress-reader-status").textContent'), '', 'normal live connection guidance is suppressed');

  await evaluate(`(()=>{const v=document.querySelector('.progress-log');v.scrollTop=Math.min(100,v.scrollHeight-v.clientHeight);v.dispatchEvent(new Event('scroll'));const tool=document.querySelector('.log-tool'),summary=tool.querySelector('summary');summary.click();if(!tool.open)summary.click();summary.focus();window.readerTool=tool;window.readerFocus=summary;window.readerFirst=document.querySelector('.readable-output');readerStreamOptions.onEvent({type:'batch',data:{Cursor:'843.'+'a'.repeat(43),Batch:readerBatch(843,'tool-dispatch-2','call','tool-call-2',[readerCall('tool-call-2','tool-call-2','call')])}});})()`);
  await wait('readerTool.textContent.includes("코드 조사 2건") && readerTool.textContent.includes("web/run-progress.js")');
  assert.equal(await evaluate('readerTool===document.querySelector(".log-tool") && readerTool.open && document.activeElement===readerFocus'), true, 'bundle growth preserves the expanded focused node');
  assert.equal(await evaluate('readerTool.dataset.status==="pending" && readerTool.textContent.includes("실행 중") && !readerTool.classList.contains("log-error")'), true, 'pending is neutral');
  assert.equal(await evaluate('readerTool.textContent.includes("PRIVATE_QUERY")||readerTool.textContent.includes("PRIVATE_ARGV")'), false, 'private call fields never reach the DOM');
  await evaluate(`(()=>{const v=document.querySelector('.progress-log');v.scrollTop=100;v.dispatchEvent(new Event('scroll'));})()`);
  await evaluate(`(()=>{const item='live-item';readerStreamOptions.onEvent({type:'batch',data:{Cursor:'844.'+'a'.repeat(43),Batch:readerBatch(844,'live-dispatch','item',item,[readerObservation('live-1',item,'text_append','**live** ')])}});readerStreamOptions.onEvent({type:'batch',data:{Cursor:'845.'+'a'.repeat(43),Batch:readerBatch(845,'live-dispatch','item',item,[readerObservation('live-1',item,'text_append','MUTATED'),readerObservation('live-2',item,'text_append','tail')])}});})()`);
  await wait('document.querySelectorAll(".progress-log .readable-output").length===841');
  assert.equal(await evaluate('var row=[...document.querySelectorAll(".readable-output")].at(-1); !row.querySelector("strong") && row.textContent.includes("**live** tail")'), true);
  assert.equal(await evaluate('readerTool.open && document.activeElement===readerFocus'), true, 'Tool expansion and focus survive target append');
  assert.equal(await evaluate('readerFirst===document.querySelector(".readable-output")'), true, 'unchanged item DOM is retained');
  assert.match(await evaluate('document.querySelector("[data-new-records]").textContent'), /새 기록/);
  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'846.'+'a'.repeat(43),Batch:readerBatch(846,'live-dispatch','item','live-item',[readerObservation('live-complete','live-item','item_complete')])}})`);
  await wait('[...document.querySelectorAll(".readable-output")].at(-1).querySelector("strong")?.textContent==="live"');
  assert.equal(await evaluate('[...document.querySelectorAll(".readable-output")].at(-1).textContent.includes("MUTATED")'), false);

  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'847.'+'a'.repeat(43),Batch:readerBatch(847,'tool-dispatch','call','tool-call',[readerCall('tool-call','tool-call-completed','call_receipt','completed')])}});readerStreamOptions.onEvent({type:'batch',data:{Cursor:'848.'+'a'.repeat(43),Batch:readerBatch(848,'tool-dispatch-2','call','tool-call-2',[readerCall('tool-call-2','tool-call-failed','call_receipt','failed')])}})`);
  await wait('readerTool.dataset.status==="partial_failure"');
  assert.equal(await evaluate('readerTool.open && readerTool.textContent.includes("! 일부 실패") && readerTool.textContent.includes("✕ 실패")'), true, 'late failure updates the stable expanded bundle with non-color cues');
  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'849.'+'a'.repeat(43),Batch:readerBatch(849,'tool-dispatch-3','call','tool-call-3',[readerCall('tool-call-3','tool-call-3','call')])}});readerStreamOptions.onEvent({type:'batch',data:{Cursor:'850.'+'a'.repeat(43),Batch:readerBatch(850,'tool-dispatch-3','call','tool-call-3',[readerCall('tool-call-3','tool-call-unknown','call_receipt','effect_unknown')])}})`);
  await wait('document.querySelectorAll(".log-tool").length===2');
  assert.equal(await evaluate('[...document.querySelectorAll(".log-tool")].at(-1).textContent.includes("? 실행 효과 확인 필요")'), true, 'effect unknown is distinct from failure');

  const anchor = await evaluate(`(()=>{const v=document.querySelector('.progress-log'),record=[...v.querySelectorAll('[data-log-record]')][30];v.scrollTop+=record.getBoundingClientRect().top-v.getBoundingClientRect().top+1;v.dispatchEvent(new Event('scroll'));const current=[...v.querySelectorAll('[data-log-record]')].find(r=>r.getBoundingClientRect().bottom>v.getBoundingClientRect().top+1);return {id:current.dataset.logRecord,offset:current.getBoundingClientRect().top-v.getBoundingClientRect().top};})()`);
  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'851.'+'a'.repeat(43),Batch:readerBatch(851,'late-dispatch','item','late-item',[readerObservation('late-fragment','late-item','text_append','late')])}})`);
  await wait('document.querySelectorAll(".progress-log .readable-output").length===842');
  const after = await evaluate(`(()=>{const v=document.querySelector('.progress-log'),current=[...v.querySelectorAll('[data-log-record]')].find(r=>r.getBoundingClientRect().bottom>v.getBoundingClientRect().top+1);return {id:current.dataset.logRecord,offset:current.getBoundingClientRect().top-v.getBoundingClientRect().top};})()`);
  assert.equal(after.id, anchor.id); assert.ok(Math.abs(after.offset - anchor.offset) <= 1, `1px anchor moved ${anchor.offset} -> ${after.offset}`);

  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'852.'+'a'.repeat(43),Batch:readerBatch(852,'record-dispatch','record','recovery',[readerObservation('recovery-waiting','recovery','recovery_decision','','waiting')])}})`);
  await wait('[...document.querySelectorAll(".log-notice")].some(row=>row.textContent.includes("waiting"))');
  await evaluate('window.readerRecord=[...document.querySelectorAll(".log-notice")].find(row=>row.textContent.includes("waiting"))');
  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'853.'+'a'.repeat(43),Batch:readerBatch(853,'record-dispatch','record','recovery',[readerObservation('recovery-abandoned','recovery','recovery_decision','','abandoned')])}})`);
  await wait('readerRecord.textContent.includes("abandoned")');
  assert.equal(await evaluate('readerRecord===[...document.querySelectorAll(".log-notice")].find(row=>row.textContent.includes("abandoned"))'), true, 'late record status updates one stable DOM node');

  const domLatency = await evaluate(`(async()=>{
    const samples=[];
    for(let index=0;index<100;index++){
      const position=854+index, item='latency-item-'+index, token='latency-token-'+index, started=performance.now();
      await new Promise((resolve,reject)=>{
        const viewport=document.querySelector('.progress-log');
        const find=()=>[...viewport.querySelectorAll('[data-public-body]')].some(body=>body.textContent===token);
        const timer=setTimeout(()=>{observer.disconnect();reject(Error('DOM latency timeout'));},1000);
        const observer=new MutationObserver(()=>{if(find()){clearTimeout(timer);observer.disconnect();resolve();}});
        observer.observe(viewport,{childList:true,subtree:true,characterData:true});
        readerStreamOptions.onEvent({type:'batch',data:{Cursor:String(position)+'.'+'a'.repeat(43),Batch:readerBatch(position,'latency-dispatch-'+index,'item',item,[readerObservation('latency-fragment-'+index,item,'text_append',token)])}});
        if(find()){clearTimeout(timer);observer.disconnect();resolve();}
      });
      samples.push(performance.now()-started);
    }
    samples.sort((a,b)=>a-b);const percentile=value=>samples[Math.ceil(samples.length*value)-1];
    return {count:samples.length,p50:percentile(.5),p95:percentile(.95)};
  })()`);
  assert.equal(domLatency.count, 100); assert.ok(Number.isFinite(domLatency.p50) && Number.isFinite(domLatency.p95), 'DOM latency baseline is measurable');

  await evaluate(`readerStreamOptions.onEvent({type:'batch',data:{Cursor:'953.'+'a'.repeat(43),Batch:readerBatch(953,'status-submission','item','status-submission',[readerObservation('status-submission','status-submission','submission','','completed')])}})`);
  assert.equal(await evaluate('document.querySelector(".progress-reader-status").textContent'), '', 'status-only submission keeps the reader healthy');
  assert.equal(await evaluate('readerFirst===document.querySelector(".readable-output")'), true, 'submission preserves prior public log DOM');
  await evaluate(`readerStreamResolve({state:'auth_required',cursor:'953.'+'a'.repeat(43)})`);
  await wait('document.querySelector(".progress-reader-status").textContent.includes("새로 신뢰할 수 있는 LocalAPI 화면")');
  assert.equal(await evaluate('document.querySelectorAll(".progress-log .readable-output").length'), 943, 'auth failure preserves body and status-only submission');
  assert.equal(await evaluate('readerTool.open'), true);
  const calls = await evaluate('readerCalls.filter(([route])=>route==="/api/run/logs/stream").length');
  await new Promise(resolve => setTimeout(resolve, 600));
  assert.equal(await evaluate('readerCalls.filter(([route])=>route==="/api/run/logs/stream").length'), calls, '401/403 state stops retry');
  await evaluate('readerDispose();readerStreamOptions.onEvent({type:"batch",data:{Cursor:"954."+"a".repeat(43),Batch:readerBatch(954,"wrong-task","item","wrong",[readerObservation("wrong","wrong","text_append","WRONG TASK")])}})');
  assert.equal(await evaluate('document.querySelector(".progress-log").textContent.includes("WRONG TASK")'), false);

  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth<=innerWidth'), true);
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(scratch, 'run-reader-320.png'), Buffer.from(shot.data, 'base64'));
  await evaluate(`(async()=>{
    const {mountRunDetail}=await import('/run-detail.js');document.querySelector('#app').replaceChildren();
    const task={ID:'empty',Description:'',Workflow:{WorkflowRun:'empty-workflow',Units:[{ID:'empty-node',Key:'implement'}]}};
    const goal={Bundle:{Project:'reader',ID:'g',Graph:{ID:'graph',Revision:1},Tasks:[task]}};
    let release;window.emptySnapshot=new Promise(resolve=>release=resolve);window.emptyRelease=release;
    const api=async route=>route==='/api/execution/query'?{Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:goal.Bundle},Frontier:{Units:{}}},Runs:[]}},Studio:{Status:'ok',Data:{Runs:[]}}}:emptySnapshot;
    api.openRunLogStream=async(_payload,options)=>{options.onEvent({type:'ready',data:{Cursor:'0.'+'a'.repeat(43),Through:'0'}});return {state:'closed',cursor:'0.'+'a'.repeat(43)};};
    window.emptyDispose=mountRunDetail(document.querySelector('#app'),goal,task,api);
  })()`);
  await evaluate('document.querySelector("#run-tab-1").click()');
  await wait('document.querySelector(".progress-log")?.getAttribute("aria-busy")==="true"');
  assert.equal(await evaluate('document.querySelector(".progress-log > p").hidden'), true, 'loading is not verified empty');
  await evaluate('emptyRelease({Scope:"empty-scope",CoveredThrough:"0",ReadyThrough:"0",Pages:[],Replay:{Batches:[],Through:"0",More:false}})');
  await wait('document.querySelector(".progress-log > p").hidden === false && document.querySelector(".progress-log").getAttribute("aria-busy") === "false"');
  assert.equal(await evaluate('document.querySelector(".progress-log > p").hidden'), false, 'ready empty is visible');
  await evaluate('emptyDispose()');
  console.log(`PASS: 840 records, stable DOM, stream finalize, auth stop, anchor, Tool focus and 320px; reducer_to_DOM_p50=${domLatency.p50.toFixed(3)}ms p95=${domLatency.p95.toFixed(3)}ms samples=${domLatency.count}`);
}
