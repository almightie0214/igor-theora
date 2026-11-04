 function mountProgress(root,engine,valid) {
  progressValid=valid;engineState=engine;
  for(const turn of data?.turns||[]) {
   let slot=root.querySelector(`[data-progress="${turn.id}"]`);
   let p=progress.get(turn.id);
   if(!slot&&!p?.node.isConnected){progress.delete(turn.id);continue;}
   if(!slot&&p.runID!==turn.run_id)slot=p.node;
   if(!p||p.runID!==turn.run_id) {
    const node=document.createElement('div');node.className='design-progress design-work';node.setAttribute('data-progress',turn.id);
    node.innerHTML=turn.run_id?`<button class="design-progress-head" aria-expanded="false"><span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span> <span class="design-progress-activity"></span> <span class="design-progress-arrow chevron folded">${V.icons.down}</span></button><div class="design-progress-log" hidden><p class="error-text" hidden></p><section data-run="${turn.run_id}"><div class="run-heading"></div></section></div>`:'<p class="muted"><span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span></p>';
    p={source:chatSource,node,runID:turn.run_id,after:0,open:false,opened:false,follow:false,logTop:0,busy:0,loaded:false,queue:Promise.resolve(),calls:new Map(),activity:t('시작하는 중')};
    progress.set(turn.id,p);
    if(turn.run_id)node.querySelector('button').onclick=()=>changeReading(()=>{
     const log=node.querySelector('.design-progress-log');
     p.open=!p.open;node.querySelector('button').setAttribute('aria-expanded',String(p.open));
     node.querySelector('.design-progress-arrow').classList.toggle('folded',!p.open);
     if(p.open) {
      log.hidden=false;
      // The hidden box keeps no reliable offset, so reopening uses the fold state.
      log.scrollTop=p.opened?(p.follow?log.scrollHeight:p.logTop):0;
      p.opened=true;
     }else {
      p.follow=log.scrollHeight-log.scrollTop-log.clientHeight<40;p.logTop=log.scrollTop;log.hidden=true;
     }
     if(p.open)loadProgress(turn.id,p);
     progressClocks();
    });
   }
   const pending=!turn.answer&&!turn.error&&!['queued','steer','cancelled'].includes(turn.delivery);
   p.pending=pending;p.turn=turn;if(slot&&slot!==p.node)slot.replaceWith(p.node);paintProgress(p);
   if(!p.loaded&&p.runID&&(p.open||p.pending))loadProgress(turn.id,p);
  }
  progressClocks();
 }
 function elapsed(start,end=Date.now()) {
  const n=Math.max(0,Math.floor((end-Date.parse(start))/1000));
  return n>=3600?t('{0}시간 {1}분',Math.floor(n/3600),Math.floor(n%3600/60)):n>=60?t('{0}분 {1}초',Math.floor(n/60),n%60):t('{0}초',n);
 }
 function paintProgress(p) {changeReading(()=>{
  const turn=p.turn,stopped=!p.runID&&engineState==='stopped';
  let text=turn.error?t('작업 기록'):t('{0} 동안 작업',elapsed(turn.created_at,Date.parse(turn.answered_at)));
  if(p.pending)text=stopped?t('엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.'):`${p.runID?t('생각 중'):t('시작하는 중')} · ${elapsed(turn.created_at)}`;
  p.node.querySelector('.design-progress-text').textContent=text;
  const activity=p.node.querySelector('.design-progress-activity');
  if(activity)activity.textContent=p.pending?(p.commentary?.trimEnd().split('\n').at(-1)||p.activity):'';
  p.node.querySelector('.design-typing').hidden=!p.pending||stopped;
 });}
 function progressActivity(p,events) {
  for(const e of events) {
   if(e.kind==='tool_call'){p.calls.set(e.call||e.seq,e);p.activity=toolActivity(e);}
   else if(e.kind==='tool_result'){
    p.calls.delete(e.call||[...p.calls.keys()].at(-1));
    const last=[...p.calls.values()].at(-1);p.activity=last?toolActivity(last):t('모델 응답을 기다리는 중');
   }else if(e.kind==='model_request')p.activity=t('모델 응답을 기다리는 중');
  }
 }
 async function confirmInput(p,events) {
  if(p.applied)return;
  for(const e of events.filter(e=>e.kind==='model_request')) {
   // Checkpoint requests share the event kind, including a failed checkpoint with no preceding compaction note.
   const body=await get('/api/log/theora-designer/designer?event='+e.seq,undefined,p.source);
   if(body.kind==='model_request'&&typeof body.text==='string'&&!body.text.split('\n\n',2)[1]?.startsWith('user:\n# 요약할 기록\n')){p.applied=true;return;}
  }
 }
 function toolActivity(e) {
  const labels={read_file:t('파일을 읽는 중'),list_dir:t('폴더를 보는 중'),search:t('검색하는 중'),save_draft:t('초안을 저장하는 중'),reply:t('답을 정리하는 중')};
  const path=['read_file','list_dir','search'].includes(e.label)?' · '+Array.from(e.text||'').slice(0,60).join(''):'';
  return (labels[e.label]||e.label+t(' 실행 중'))+path;
 }
 function loadProgress(id,p,fresh=false) {
  if(!p.runID)return;
  if(p.busy&&!fresh)return p.queue;
  p.busy++;
  return progressTask(id,p,()=>get('/api/log/theora-designer/designer?run='+p.runID+'&after='+(p.loaded?p.after:0),undefined,p.source),true).finally(()=>{p.busy--;});
 }
 function progressTask(id,p,read,initial=false) {
  // A same-chat detail read may advance its draw serial while this run is live.
  const valid=()=>p.node.isConnected&&currentChat()&&progress.get(id)===p;
  p.queue=p.queue.then(async()=>{
   if(!valid())return;
   let runs=await read();
   if(!valid())return;
   // Until the first full snapshot succeeds, pushes do not cover its earlier rows.
   if(!initial&&!p.loaded) {
    p.waiting ||= new Map();
    for(const run of runs)for(const e of run.events)p.waiting.set(e.seq,e);
    return;
   }
   const prior=[],seen=new Set([p.runID]);
   let previous=initial&&!p.loaded&&runs.find(run=>run.run===p.runID);
   while(previous) {
    const from=Number(previous.events.find(e=>e.kind==='note'&&e.label==='continued_from')?.text);
    if(!Number.isSafeInteger(from)||from<=0||seen.has(from))break;
    seen.add(from);
    previous=(await get('/api/log/theora-designer/designer?run='+from,undefined,p.source)).find(run=>run.run===from);
    if(previous)prior.unshift(previous);
   }
   if(!valid())return;
   if(!p.loaded&&p.waiting)runs=runs.map(run=>({...run,events:
    [...new Map([...p.waiting.values(),...run.events].map(e=>[e.seq,e])).values()].sort((a,b)=>a.seq-b.seq)
   }));
   for(const run of runs)await confirmInput(p,run.events.filter(e=>e.seq>p.after));
   if(!valid())return;
   changeReading(()=>{
    const log=p.node.querySelector('.design-progress-log'),open=!log.hidden;
    const top=log.scrollTop,rows=log.querySelectorAll('.event,.log-commentary').length,bottom=log.scrollHeight-top-log.clientHeight<40;
    const section=log.querySelector('[data-run="'+p.runID+'"]');
    for(const run of prior) {
     const earlier=document.createElement('section');earlier.innerHTML='<div class="run-heading"></div>';
     log.insertBefore(earlier,section);
     drawLogRun(earlier,run,[p.source,'theora-designer/designer'].filter(Boolean).join('/'));
    }
    for(const run of runs) {
     const events=run.events.filter(e=>e.seq>p.after);
     progressActivity(p,events);
     p.after=Math.max(p.after,drawLogRun(section,{...run,events},[p.source,'theora-designer/designer'].filter(Boolean).join('/')));
    }
    if(open)log.scrollTop=rows?(bottom?log.scrollHeight:top):0;
    log.querySelector('.error-text').hidden=true;p.loaded ||= initial;p.waiting=null;
    paintProgress(p);paintQueue(document);
   });
  }).catch(error=>{
   if(!error.cancelled&&valid())changeReading(()=>{const line=p.node.querySelector('.error-text');line.textContent=t('로그를 불러오지 못했습니다: ')+error.message;line.hidden=false;});
  });
  return p.queue;
 }
 async function log(message) {
  if(message.project&&message.project!==chatSource)return;
   if(message.goal!=='theora-designer'||message.task!=='designer')return;
  let changed=false;
  await Promise.all([...progress].map(([id,p])=>{
   const runs=message.runs.filter(run=>run.run===p.runID);
   if(runs.length)return progressTask(id,p,()=>{
    if(runs.some(run=>run.events.some(e=>e.seq>p.after&&e.kind==='note'&&['assistant_ask','assistant_decision','assistant_blocked'].includes(e.label))))changed=true;
    return runs;
   });
  }));
  if(changed&&progressValid())await reload();
 }
 function refreshLogs() {
  // Folded and finished runs keep their cursor until the person opens them.
  return Promise.all([...progress].filter(([,p])=>p.open||p.pending).map(([id,p])=>loadProgress(id,p,true)));
 }
 function progressClocks() {
  const pending=progressValid()&&[...progress.values()].some(p=>p.pending)&&!document.hidden;
  if(!pending){clearInterval(progressTimer);progressTimer=null;}
  if(pending&&!progressTimer)progressTimer=setInterval(()=>{
   if(!progressValid()){progressClocks();return;}
   for(const p of progress.values())if(p.pending)paintProgress(p);
  },1000);
 }
 document.addEventListener('visibilitychange',progressClocks);
