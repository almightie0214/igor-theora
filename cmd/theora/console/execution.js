import {t} from '/static/lang.js';

export function create({paint}) {
 const pending=new Map(), errors=new Map(), generations=new Map(), commands=new Map(), reserved=new Map();
 let owners=0;
 const scope=t=>t.execution_scope||'task';
 const key=t=>scope(t)==='task'?[t.project,t.goal,t.id].join('/'):[t.project,t.goal||'', '@'+scope(t)].join('/');
 const waiting=t=>{
  const entry=pending.get(key(t));
  if(!entry)return '';
  if(entry.reply===null)return entry.action;
  const row=t.execution?.generation ?? t.execution_control?.generation;
  return Number.isSafeInteger(row) && row>=entry.reply?'':entry.action;
 };
 function accept(source,control) {
  if(!control?.available)return true;
  const previous=generations.get(source)||0;
  if(control.generation<previous)return false;
  generations.set(source,control.generation);return true;
 }
 function observe(view) {accept(view.project,view.execution);}
 function decorate(t) {
  const k=key(t), held=reserved.get(k), action=waiting(t)||held?.action||'';
  return {...t,execution_pending:action,execution_busy:!!action,execution_error:errors.get(k)||'',execution_key:k};
 }
 function reply(source,response,result) {
  if(!result || typeof result!=='object')return {error:new Error(t('명령 접수를 확인할 수 없습니다.'))};
  const cause=result.error||result.state_error||(!response.ok?String(response.status):'');
  if(result.project!==undefined && result.project!==source)return {error:new Error(t('명령 출처가 일치하지 않습니다.'))};
  if(result.project!==source)return {error:new Error(cause||t('명령 접수를 확인할 수 없습니다.'))};
  if(Number.isSafeInteger(result.generation))generations.set(source,Math.max(generations.get(source)||0,result.generation));
  if(result.accepted===true) {
   // Acceptance is decided by the reply's intent, not by whether its follow-up could be read.
   const generation=Number.isSafeInteger(result.generation)?result.generation:null;
   const reason=cause || (generation!==null && result.control?'':t('명령 출처의 실행 상태를 확인할 수 없습니다.'));
   return {accepted:true,generation,error:reason?new Error(reason):null};
  }
  if(result.accepted===false)return {accepted:false,error:new Error(cause||t('요청이 거부되었습니다.'))};
  return {error:new Error(cause||t('명령 접수를 확인할 수 없습니다.'))};
 }
 async function send(t,action,entries) {
  const source=t.project, control=t.execution_control;
  let outcome;
  try {
   const priority=scope(t)==='priority';
   const body=priority?{project:source,goals:t.goals,expected_generation:generations.get(source)}:{project:source,scope:scope(t),action,...(scope(t)==='tasks'?{targets:t.targets}:{target:scope(t)==='project'?'':scope(t)==='goal'?t.goal:t.goal+'/'+t.id}),expected_generation:generations.get(source),...(action==='auto'?{enabled:!control.auto_start}:{})};
   const response=await fetch('/execution'+(priority?'/priority':'')+'?project='+encodeURIComponent(source),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});
   outcome=reply(source,response,await response.json());
  } catch(error) {outcome={error};}
  // A lost, foreign or unreadable reply leaves the intent unknown: never a refusal, never a success.
  const result={sent:true,accepted:outcome.accepted??null,generation:outcome.generation??null,error:outcome.error??null};
  for(const [k,entry] of entries) {
   if(scope(t)!=='priority' && result.accepted===true && Number.isSafeInteger(result.generation))entry.reply=result.generation;
   else pending.delete(k);
   if(result.error)errors.set(k,result.error.message);
  }
  paint();
  return result;
 }
 // One request per source is in flight, so each one uses that source's latest generation.
 async function dispatch(source,send) {
  const request=(commands.get(source)||Promise.resolve()).then(send);
  commands.set(source,request);
  try {return await request;} finally {if(commands.get(source)===request)commands.delete(source);}
 }
 async function command(t,action) {
  const control=t.execution_control, k=key(t);
  if(waiting(t) || reserved.has(k) || !control?.available)return {sent:false,accepted:null,generation:null,error:null};
  const entry={action,reply:null};
  accept(t.project,control);
  pending.set(k,entry);errors.delete(k);paint();
  return await dispatch(t.project,()=>send(t,action,new Map([[k,entry]])));
 }
 // A confirmed list reserves all fixed keys before the first send, so another click cannot send a target this request has not reached.
 async function commandGroup(targets,action,latest) {
  const fixed=targets.map(t=>({project:t.project,goal:t.goal||'',id:t.id,seq:t.seq||0}))
   .sort((a,b)=>a.project.localeCompare(b.project)||a.seq-b.seq||a.goal.localeCompare(b.goal)||a.id.localeCompare(b.id));
  const outcome={total:fixed.length,sent:0,accepted:0,refused:0,unconfirmed:0,unsent:fixed.length,failed:null};
  const keys=fixed.map(key);
  const fail=(ref,reason,accepted)=>(outcome.failed={project:ref.project,target:ref.goal?ref.goal+'/'+ref.id:ref.id,reason,accepted},outcome);
  if(!fixed.length)return outcome;
  const clash=keys.findIndex(k=>reserved.has(k));
  if(clash>=0)return fail(fixed[clash],t('이미 진행 중인 일괄 요청이 있습니다.'),null);
  const owner=++owners;
  for(const k of keys)reserved.set(k,{owner,action});
  try {
   const groups=new Map();
   const blocked=refs=>refs.map(ref=>({ref,target:latest(ref)})).find(({target})=>!target || !target.execution_control?.available || target.execution?.stopping || waiting(target));
   const refuse=({ref,target})=>fail(ref,!target?t('대상을 찾을 수 없습니다.'):!target.execution_control?.available?t('실행 제어를 사용할 수 없습니다.'):target.execution?.stopping?t('일시정지 확인을 기다리는 중입니다.'):t('이미 진행 중인 요청이 있습니다.'),null);
   const invalid=blocked(fixed);if(invalid)return refuse(invalid);
   for(const ref of fixed) {
    const group=groups.get(ref.project)||[];group.push(ref);groups.set(ref.project,group);
    errors.delete(key(ref));
   }
   paint();
   for(const [source,refs] of groups) {
    const result=await dispatch(source,()=>{
     const invalid=blocked(refs);if(invalid){refuse(invalid);return {sent:false};}
     const entries=new Map();
     for(const ref of refs) {
      accept(source,latest(ref).execution_control);
      const entry={action,reply:null};pending.set(key(ref),entry);entries.set(key(ref),entry);
     }
     paint();
     return send({project:source,execution_scope:'tasks',targets:refs.map(ref=>ref.goal+'/'+ref.id)},action,entries);
    });
    if(!result.sent)return outcome;
    outcome.sent+=refs.length;outcome.unsent-=refs.length;
    if(result.accepted===true)outcome.accepted+=refs.length;else if(result.accepted===false)outcome.refused+=refs.length;else outcome.unconfirmed+=refs.length;
    if(result.accepted!==true || result.error)return fail(refs[0],result.error?result.error.message:t('요청을 접수하지 못했습니다.'),result.accepted);
   }
   return outcome;
  } finally {
   let released=false;
   for(const k of keys)if(reserved.get(k)?.owner===owner){reserved.delete(k);released=true;}
   if(released)paint();
  }
 }
 const priority=(project,goals,control)=>command({project,goals:[...goals],execution_scope:'priority',execution_control:control},'priority');
 return {accept,observe,decorate,command,commandGroup,priority};
}
