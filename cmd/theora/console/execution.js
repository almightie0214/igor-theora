// Request ownership survives row replacement, folding and source navigation.
export function create({get,refresh,paint}) {
 const pending=new Map(), errors=new Map(), generations=new Map();
 const scope=t=>t.execution_scope||'task';
 const key=t=>scope(t)==='task'?[t.project,t.goal,t.id].join('/'):[t.project,t.goal||'', '@'+scope(t)].join('/');
 function accept(source,control) {
  if(!control || control.contract!==1)return true;
  const previous=generations.get(source)||0;
  if(control.generation<previous)return false;
  generations.set(source,control.generation);return true;
 }
 function decorate(t) {
  return {...t,execution_pending:pending.get(t.project)?.key===key(t)?pending.get(t.project).action:'',execution_busy:pending.has(t.project),execution_error:errors.get(key(t))||'',execution_key:key(t)};
 }
 async function command(t,action) {
  const source=t.project, control=t.execution_control;
  if(pending.has(source) || !control?.available || !accept(source,control))return;
  const request={key:key(t),action};pending.set(source,request);errors.delete(key(t));paint();
  try {
   const response=await fetch('/execution?project='+encodeURIComponent(source),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({project:source,scope:scope(t),action,target:scope(t)==='project'?'':scope(t)==='goal'?t.goal:t.goal+'/'+t.id,expected_generation:control.generation,...(action==='auto'?{enabled:!control.auto_start}:{})})});
   const result=await response.json();
   if(result.project!==undefined && result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   if(result.project===source && Number.isSafeInteger(result.generation))generations.set(source,Math.max(generations.get(source)||0,result.generation));
   if(!response.ok || result.error || result.state_error)throw new Error(result.error||result.state_error||String(response.status));
   if(result.project!==source)throw new Error('명령 출처가 일치하지 않습니다.');
   await readTarget(t);
   // Do not apply the reply snapshot to whichever source is now on screen.
   await refresh();
   if(action==='stop')await waitStopped(t);
  } catch(error) {
   errors.set(key(t),error.message);
   await refresh();
  } finally {pending.delete(source);paint();}
 }
 async function readTarget(t) {
  if(scope(t)!=='task') {
   const data=await get('/api/project-board?project='+encodeURIComponent(t.project)), control=data.execution?.[t.project];
   if(control?.contract!==1 || !data.projects.some(p=>p.id===t.project && !p.error))throw new Error('대상 프로젝트의 실행 상태를 확인할 수 없습니다.');
   const rows=data.goal_tasks.filter(row=>row.project===t.project && !row.goal.startsWith('theora-') && (scope(t)==='project'||row.goal===t.goal));
   return {row:{execution:{stopping:rows.some(row=>row.execution?.stopping)}},current:accept(t.project,control)};
  }
  const row=await get('/api/task/'+t.goal+'/'+t.id+'?project='+encodeURIComponent(t.project));
  if(row.project!==t.project || row.execution_control?.contract!==1 || !row.execution)throw new Error('대상 프로젝트의 실행 상태를 확인할 수 없습니다.');
  return {row,current:accept(t.project,row.execution_control)};
 }
 async function waitStopped(t) {
  const deadline=Date.now()+30000;
  while(true) {
   const {row,current}=await readTarget(t);
   if(current && !row.execution.stopping){await refresh();return;}
   if(Date.now()>=deadline)throw new Error('종료가 아직 확인되지 않았습니다. 상태를 다시 확인하세요.');
   await new Promise(resolve=>setTimeout(resolve,1000));
   await refresh();
  }
 }
 return {accept,decorate,command};
}
