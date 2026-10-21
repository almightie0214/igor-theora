// Request ownership survives row replacement, folding and source navigation.
export function create({paint}) {
 const pending=new Map(), errors=new Map(), generations=new Map(), commands=new Map(), reserved=new Map();
 let owners=0;
 const scope=t=>t.execution_scope||'task';
 const key=t=>scope(t)==='task'?[t.project,t.goal,t.id].join('/'):[t.project,t.goal||'', '@'+scope(t)].join('/');
 // The row that draws a request keeps waiting until its generation reaches the reply.
 const waiting=t=>{
  const entry=pending.get(key(t));
  if(!entry)return '';
  if(entry.reply===null)return entry.action;
  const row=t.execution?.generation ?? t.execution_control?.generation;
  return Number.isSafeInteger(row) && row>=entry.reply?'':entry.action;
 };
 function accept(source,control) {
  if(!control || control.contract!==1)return true;
  const previous=generations.get(source)||0;
  if(control.generation<previous)return false;
  generations.set(source,control.generation);return true;
 }
 function observe(view) {accept(view.project,view.execution);}
 function decorate(t) {
  const k=key(t), held=reserved.get(k), action=waiting(t)||held?.action||'';
  return {...t,execution_pending:action,execution_busy:!!action,execution_error:errors.get(k)||'',execution_key:k};
 }
 // Only a reply that names this source and its acceptance decides the outcome.
 function reply(source,response,result) {
  if(!result || typeof result!=='object')return {error:new Error('명령 접수를 확인할 수 없습니다.')};
  const cause=result.error||result.state_error||(!response.ok?String(response.status):'');
  // A body naming another source is not an answer to this request; a source-less body is a plain error.
  if(result.project!==undefined && result.project!==source)return {error:new Error('명령 출처가 일치하지 않습니다.')};
  if(result.project!==source)return {error:new Error(cause||'명령 접수를 확인할 수 없습니다.')};
  if(Number.isSafeInteger(result.generation))generations.set(source,Math.max(generations.get(source)||0,result.generation));
  if(result.accepted===true) {
   // Acceptance is decided by the reply's intent, not by whether its follow-up could be read.
   const generation=Number.isSafeInteger(result.generation)?result.generation:null;
   const reason=cause || (generation!==null && result.control?'':'명령 출처의 실행 상태를 확인할 수 없습니다.');
   return {accepted:true,generation,error:reason?new Error(reason):null};
  }
  if(result.accepted===false)return {accepted:false,error:new Error(cause||'요청이 거부되었습니다.')};
  return {error:new Error(cause||'명령 접수를 확인할 수 없습니다.')};
 }
 async function send(t,action,entry) {
  const source=t.project, control=t.execution_control, k=key(t);
  let outcome;
  try {
   const response=await fetch('/execution?project='+encodeURIComponent(source),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({project:source,scope:scope(t),action,target:scope(t)==='project'?'':scope(t)==='goal'?t.goal:t.goal+'/'+t.id,expected_generation:generations.get(source),...(action==='auto'?{enabled:!control.auto_start}:{})})});
   outcome=reply(source,response,await response.json());
  } catch(error) {outcome={error};}
  // A lost, foreign or unreadable reply leaves the intent unknown: never a refusal, never a success.
  const result={sent:true,accepted:outcome.accepted??null,generation:outcome.generation??null,error:outcome.error??null};
  // Only an accepted reply with its generation keeps the wait; the row releases it by reaching that number.
  if(result.accepted===true && Number.isSafeInteger(result.generation))entry.reply=result.generation;
  else pending.delete(k);
  if(result.error)errors.set(k,result.error.message);
  paint();
  return result;
 }
 // One request per source is in flight, so each one uses that source's latest generation.
 async function dispatch(t,action,entry) {
  const source=t.project;
  const request=(commands.get(source)||Promise.resolve()).then(()=>send(t,action,entry));
  commands.set(source,request);
  try {return await request;} finally {if(commands.get(source)===request)commands.delete(source);}
 }
 async function command(t,action) {
  const control=t.execution_control, k=key(t);
  // A reserved key already belongs to a group request that will send it.
  if(waiting(t) || reserved.has(k) || !control?.available)return {sent:false,accepted:null,generation:null,error:null};
  const entry={action,reply:null};
  accept(t.project,control);
  pending.set(k,entry);errors.delete(k);paint();
  return await dispatch(t,action,entry);
 }
 // A confirmed list reserves all fixed keys before the first send, so neither an
 // individual click nor another group sends a target this request has not reached.
 async function commandGroup(targets,action,latest) {
  const fixed=targets.map(t=>({project:t.project,goal:t.goal||'',id:t.id,seq:t.seq||0}))
   .sort((a,b)=>a.project.localeCompare(b.project)||a.seq-b.seq||a.goal.localeCompare(b.goal)||a.id.localeCompare(b.id));
  const outcome={total:fixed.length,sent:0,accepted:0,refused:0,unconfirmed:0,unsent:fixed.length,failed:null};
  const keys=fixed.map(key);
  const fail=(ref,reason,accepted)=>(outcome.failed={project:ref.project,target:ref.goal?ref.goal+'/'+ref.id:ref.id,reason,accepted},outcome);
  if(!fixed.length)return outcome;
  // Another group's unsent target owns its key already; nothing here may send it.
  const clash=keys.findIndex(k=>reserved.has(k));
  if(clash>=0)return fail(fixed[clash],'이미 진행 중인 일괄 요청이 있습니다.',null);
  const owner=++owners;
  for(const k of keys)reserved.set(k,{owner,action});
  try {
   for(const ref of fixed) {
    const k=key(ref), t=latest(ref);
    const blocked=!t?'대상을 찾을 수 없습니다.':!t.execution_control?.available?'실행 제어를 사용할 수 없습니다.':t.execution?.stopping?'일시정지 확인을 기다리는 중입니다.':waiting(t)?'이미 진행 중인 요청이 있습니다.':'';
    if(blocked)return fail(ref,blocked,null);
    // Like command, the row control can carry the newest generation this request may expect.
    accept(t.project,t.execution_control);
    const entry={action,reply:null};
    pending.set(k,entry);errors.delete(k);paint();
    const result=await dispatch(t,action,entry);
    outcome.sent++;outcome.unsent--;
    if(result.accepted===true)outcome.accepted++;else if(result.accepted===false)outcome.refused++;else outcome.unconfirmed++;
    if(result.accepted!==true || result.error)return fail(ref,result.error?result.error.message:'요청을 접수하지 못했습니다.',result.accepted);
   }
   return outcome;
  } finally {
   // Sent targets follow their own row rules; every remaining key becomes clickable again.
   let released=false;
   for(const k of keys)if(reserved.get(k)?.owner===owner){reserved.delete(k);released=true;}
   if(released)paint();
  }
 }
 return {accept,observe,decorate,command,commandGroup};
}
