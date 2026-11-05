function boardData() {
 if(!state.browse)return state.snapshot;
 return {...state.snapshot,...state.browse,graph_tasks:state.browse.graph_sources?.flatMap(s=>s.graph_tasks)||[]};
}
function browseHeader(data=state.browse) {
 paintCreate();
 engineMenu();
 const projects=state.projects;
 $('title').textContent=screenByName(screen)?.title??'';
 $('search').placeholder=screen==='decisions'?t('결정·응답 검색'):t('id · 제목 · spec 검색');
 $('project-list').innerHTML=projects.map(p=>`<a href="/tasks?project=${V.esc(p.id)}" class="${state.project===p.id?'active':''}" title="${V.esc(p.path)}"><span data-user class="avatar">${V.esc(p.name[0])}</span><span data-user>${V.esc(p.name)}</span></a>`).join('');
 const options=(screen==='decisions'?(projects.some(p=>p.id===state.project)?'':`<option data-user value="${V.esc(state.project)}">${V.esc(state.project)}</option>`):`<option value="">${V.esc(t('전체 프로젝트'))}</option>`)+projects.map(p=>`<option data-user value="${V.esc(p.id)}">${V.esc(p.name)}</option>`).join('');
 if($('project-filter').innerHTML!==options)$('project-filter').innerHTML=options;
 $('project-filter').value=state.project;
 for(const link of document.querySelectorAll('#sidebar nav a,#bottom-tabs a,#bottom-menu a'))link.classList.toggle('active',link.getAttribute('href')==='/'+screen && (!state.project || screen==='decisions'));
 if(screenByName(screen)?.counts) {
  for(const key of ['running','blocked','pending'])document.querySelector(`#counts [data-count="${key}"] strong`).textContent=data?(key==='pending'?data.counts.pending+data.counts.ready:data.counts[key]):'—';
  $('done-count').textContent=data?.counts.done??'—';document.querySelector('#counts a').href=listPath('/done');
 }
 if(data?.partial)toast(t('일부 프로젝트 조회 불가: {0}',[data.registry_error,...data.projects.filter(p=>p.error).map(p=>p.name+': '+p.error)].filter(Boolean).join(' · ')),'error','partial');
 else if(data)closeToast('partial');
}
const sourceViews=new Map(), sourceControls=new Map(), finishedEntries=new Map();
function finishedHeads(project,summary=false) {
 const entry=finishedEntries.get(project), rev=sourceViews.get(project)?.finished?.rev;
 return entry && entry.rev===rev && entry.rows && (!summary || entry.summary)?entry:null;
}
function readFinishedHeads(project,summary=false) {
 const finished=sourceViews.get(project)?.finished;
 if(!finished?.goals || finishedHeads(project,summary))return;
 const previous=finishedEntries.get(project);
 const same=previous?.rev===finished.rev;
 if(same && (previous.loading || previous.error && (!summary || previous.requestSummary)))return;
 const entry={rev:finished.rev,summary:same && previous.summary,requestSummary:summary,rows:same?previous.rows:null,loading:true,error:''};finishedEntries.set(project,entry);
 get('/api/project-board?project='+encodeURIComponent(project)+'&finished=1'+(summary?'&summary=1':'')).then(data=>{
  if(finishedEntries.get(project)!==entry || sourceViews.get(project)?.finished?.rev!==entry.rev)return;
  entry.rows=data.goals;entry.summary=summary;
 },error=>{
  if(finishedEntries.get(project)!==entry || sourceViews.get(project)?.finished?.rev!==entry.rev)return;
  if(error.cancelled){if(same)finishedEntries.set(project,previous);else finishedEntries.delete(project);}
  else {entry.error=error.message;fail(error);}
 }).finally(()=>{
  entry.loading=false;
  if(!document.hidden)paintPush();
 });
}
function projectData(data) {
 state.projects=data.projects;state.registryError=data.partial?data.registry_error||'':'';
 state.engines=data.engines||{};
 for(const [id,control] of Object.entries(data.execution||{}))sourceControls.set(id,control);
}
function rowKey(row) {return (row.goal?row.goal+'/':'')+row.id;}
function mergeRows(before=[],changed=[],removed=[]) {
 const rows=new Map(before.map(row=>[rowKey(row),row]));
 for(const row of removed)rows.delete(rowKey(row));
 for(const row of changed)rows.set(rowKey(row),row);
 return [...rows.values()].sort((a,b)=>(a.seq||0)-(b.seq||0));
}
function rebuildBoard() {
 const search=syncBoardSearch();
 const data={projects:state.projects,partial:!!state.registryError||state.projects.some(p=>p.error),registry_error:state.registryError,execution:Object.fromEntries(sourceControls),counts:{blocked:0,running:0,ready:0,pending:0,done:0},tasks:[],goals:[],finished:{},rows:[],graph_sources:[]};
 for(const p of state.projects) {
  p.engine=sourceEngine(p.id);p.execution=sourceControls.get(p.id);
  const view=sourceViews.get(p.id);if(!view)continue;
  const control=view.execution;
  data.execution[p.id]=control;p.counts=view.counts;p.finished=view.finished;
  if(state.project && state.project!==p.id && screen!=='projects')continue;
  data.finished[p.id]=view.finished;
  const row=t=>searchRow({...t,project:p.id,project_name:t.project_name||p.name,execution_control:control},search);
  const rich=mergeRows(view.tasks,view.graph_tasks);
  const results=search?.result?.matches.filter(t=>t.project===p.id)||[];
  const all=mergeRows(results,rich).map(row), q=state.query.toLowerCase();
  const matched=screen==='projects'?all:all.filter(t=>V.taskMatches(t,q));
  const heads=[...(view.goals||[]),...(finishedHeads(p.id)?.rows||[])];
  for(const g of search?.result?.goals||[])if(g.project===p.id && !heads.some(base=>base.id===g.id))heads.push(g);
  const goals=heads.map(g=>({...g,project:p.id,project_name:p.name,execution:control}));
  const closed=new Set(goals.filter(g=>g.closed).map(g=>g.id));
  const tasks=matched.filter(t=>t.status!=='done' && !closed.has(t.goal));
  data.rows.push(...matched);data.tasks.push(...tasks);
  data.goals.push(...goals.filter(g=>!q || screen==='projects' || matched.some(t=>t.goal===g.id)));
  const open=new Set(goals.filter(g=>!['done','closed'].includes(g.status)).map(g=>g.id));
  const refs=new Set(tasks.flatMap(t=>(t.before||[]).map(id=>id.includes('/')?id:t.goal+'/'+id)));
  const graph_tasks=all.filter(t=>!tasks.some(x=>rowKey(x)===rowKey(t)) && (open.has(t.goal)&&t.status==='done' || refs.has(rowKey(t))));
  data.graph_sources.push({project:p.id,tasks,graph_tasks});
  if(!q && view.counts)for(const [key,n] of Object.entries(view.counts))data.counts[key]=(data.counts[key]||0)+n;
  else for(const t of matched){if(t.status!=='done'&&closed.has(t.goal))continue;const key=t.execution?.active?'running':t.execution&&t.status==='running'?'waiting':t.status;data.counts[key]=(data.counts[key]||0)+1;}
 }
 state.browse=data;browseHeader(search && !search.result?null:data);projectOperations();syncPolling();
}
async function readBoard(serial) {
 if(serial!==state.serial)return false;
 await loadBoardSearch();
 if(serial!==state.serial)return false;
 rebuildBoard();return true;
}
