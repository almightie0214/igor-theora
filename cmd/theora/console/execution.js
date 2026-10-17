// Request ownership survives row replacement, folding and source navigation.
export function create({apply,paint}) {
 const pending=new Map(), errors=new Map(), generations=new Map(), commands=new Map(), observations=new Map();
 let observed=0;
 const scope=t=>t.execution_scope||'task';
 const key=t=>scope(t)==='task'?[t.project,t.goal,t.id].join('/'):[t.project,t.goal||'', '@'+scope(t)].join('/');
 function accept(source,control) {
  if(!control || control.contract!==1)return true;
  const previous=generations.get(source)||0;
  if(control.generation<previous)return false;
  generations.set(source,control.generation);return true;
 }
 const rowKey=(source,kind,row)=>source+'/'+kind+'/'+(kind==='tasks'?row.goal+'/':'')+row.id;
 function observe(view) {
  if(view.execution?.contract!==1 || !accept(view.project,view.execution))return;
  const version=++observed;
  for(const kind of ['tasks','goals'])for(const row of view[kind]||[])observations.set(rowKey(view.project,kind,row),{version,generation:view.execution.generation,row});
 }
 function decorate(t) {
  return {...t,execution_pending:pending.get(key(t))||'',execution_busy:pending.has(key(t)),execution_error:errors.get(key(t))||'',execution_key:key(t)};
 }
 async function command(t,action) {
  const source=t.project, control=t.execution_control;
  if(pending.has(key(t)) || !control?.available)return;
  accept(source,control);
  pending.set(key(t),action);errors.delete(key(t));paint();
  // Share the latest acknowledged generation without locking other controls.
  const request=(commands.get(source)||Promise.resolve()).then(()=>send(t,action));
  commands.set(source,request);
  try {return await request;} finally {if(commands.get(source)===request)commands.delete(source);}
 }
 async function send(t,action) {
  const source=t.project, control=t.execution_control;
  const before=observed;
  try {
   const response=await fetch('/execution?project='+encodeURIComponent(source),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({project:source,scope:scope(t),action,target:scope(t)==='project'?'':scope(t)==='goal'?t.goal:t.goal+'/'+t.id,expected_generation:generations.get(source),...(action==='auto'?{enabled:!control.auto_start}:{})})});
   const result=await response.json();
   if(result.project!==undefined && result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   if(result.project===source && Number.isSafeInteger(result.generation))generations.set(source,Math.max(generations.get(source)||0,result.generation));
   if(result.snapshot) {
    const view=result.snapshot;
    if(result.project!==source || view.project!==source || view.execution?.contract!==1 || !Number.isSafeInteger(view.execution.generation))throw new Error('명령 출처의 실행 상태를 확인할 수 없습니다.');
    if(accept(source,view.execution)) {
     // Shutdown completion keeps its generation; preserve only rows actually read since send.
     const rows=kind=>view[kind].map(row=>{
      const current=observations.get(rowKey(source,kind,row));
      return current?.version>before && current.generation>=view.execution.generation?{...row,...current.row}:row;
     });
     apply({...view,tasks:rows('tasks'),goals:rows('goals')});
    }
   }
   if(!response.ok || result.error || result.state_error)throw new Error(result.error||result.state_error||String(response.status));
   if(result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   if(!result.snapshot)throw new Error('명령 출처의 실행 상태를 확인할 수 없습니다.');
  } catch(error) {
   errors.set(key(t),error.message);return error;
  } finally {pending.delete(key(t));paint();}
 }
 return {accept,observe,decorate,command};
}
