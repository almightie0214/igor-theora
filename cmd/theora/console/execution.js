// Request ownership survives row replacement, folding and source navigation.
export function create({paint}) {
 const pending=new Map(), errors=new Map(), generations=new Map(), commands=new Map();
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
  const k=key(t), action=waiting(t);
  return {...t,execution_pending:action,execution_busy:!!action,execution_error:errors.get(k)||'',execution_key:k};
 }
 async function command(t,action) {
  const source=t.project, control=t.execution_control, entry={action,reply:null};
  // A request in flight blocks this target; a row already at the reply leaves it free.
  if(waiting(t) || !control?.available)return;
  accept(source,control);
  pending.set(key(t),entry);errors.delete(key(t));paint();
  // Share the latest acknowledged generation without locking other controls.
  const request=(commands.get(source)||Promise.resolve()).then(()=>send(t,action,entry));
  commands.set(source,request);
  try {return await request;} finally {if(commands.get(source)===request)commands.delete(source);}
 }
 async function send(t,action,entry) {
  const source=t.project, control=t.execution_control, k=key(t);
  try {
   const response=await fetch('/execution?project='+encodeURIComponent(source),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({project:source,scope:scope(t),action,target:scope(t)==='project'?'':scope(t)==='goal'?t.goal:t.goal+'/'+t.id,expected_generation:generations.get(source),...(action==='auto'?{enabled:!control.auto_start}:{})})});
   const result=await response.json();
   if(result.project!==undefined && result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   if(result.project===source && Number.isSafeInteger(result.generation))generations.set(source,Math.max(generations.get(source)||0,result.generation));
   if(!response.ok || result.error || result.state_error)throw new Error(result.error||result.state_error||String(response.status));
   if(result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   if(!Number.isSafeInteger(result.generation) || !result.control)throw new Error('명령 출처의 실행 상태를 확인할 수 없습니다.');
   // Only an accepted reply keeps the wait; the row releases it by reaching this generation.
   entry.reply=result.generation;
  } catch(error) {
   pending.delete(k);errors.set(k,error.message);return error;
  } finally {paint();}
 }
 return {accept,observe,decorate,command};
}
