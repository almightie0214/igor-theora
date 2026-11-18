Object.assign(state,{reloading:false});
let initialScreenReads;
const screenReads=()=>Promise.allSettled([get('/api/projects'),get('/api/quotas')]);
const panelTables={decision:['events','runs','task_inputs','design_chats','design_turns'],task:['tasks','runs','events','task_inputs','design_chats','design_turns'],goal:['goals','tasks'],quotas:['quotas','login'],design:['design_chats','design_turns','design_attachments','design_drafts','runs','goals','tasks','task_inputs'],done:['tasks','goals','runs'],usage:['usage','quotas','quota_observations','login','projects'],inbox:['inbox.hidden'],compare:['goals','tasks','runs','task_edges','events']};
const panelReads=new Map();
function readPanels(message,base=false) {
 boardSearchChanged(message,base);
 const project=message?.project||currentProject(),owner=addressKey,key=owner+'|'+project;
 let read=panelReads.get(key);
 if(read){read.base ||= base;for(const name of message?.tables||[])read.tables.add(name);read.again=true;return read.request;}
 read={project,owner,base,tables:new Set(message?.tables||[]),again:false};panelReads.set(key,read);
 read.request=panelRounds(read).finally(()=>panelReads.delete(key));return read.request;
}
function readVisiblePanels() {
 const sources=new Set([currentProject()]);
 if(screen==='decisions' || screen==='tasks' && state.query && state.project)sources.add(state.project);
 if(state.selected||screen==='design')sources.add(state.source||currentProject());
 return Promise.all([...sources].map(project=>readPanels({project},true)));
}
async function panelRounds(read) {
 let error;
 do {
  const base=read.base,tables=[...read.tables];read.base=false;read.tables.clear();read.again=false;
  try{await readPanelsOnce({project:read.project,tables},base);error=null;}catch(value){error=value;}
 }while(read.again && read.owner===addressKey);
 if(error)throw error;
}
async function readPanelsOnce(message,base) {
 if(!state.snapshot || document.hidden)return;
 const source=message?.project||currentProject(), tables=message?.tables||[];
 const own=source===currentProject(), hit=panel=>base || panelTables[panel].some(t=>tables.includes(t));
 const work=[],serial=state.serial;
 if(screen==='tasks') {
  work.push(loadBoardSearch());
  if(hit('goal')) {
   for(const [key,item] of state.goalTasks)if(key.startsWith(source+'/') && !item.done)state.goalTasks.delete(key);
   if(state.boardView==='goals')goalBoard();
  }
 }
 if(own && base || tables.includes('projects'))work.push(get('/api/projects').then(async data=>{if(serial!==state.serial)return;projectData(data);await loadBoardSearch();paintPush();syncPolling();}));
 if(own && hit('quotas'))work.push(get('/api/quotas').then(data=>{state.quotaReadError='';state.quotas=data;quotas();accountQuotas();quotaProgress();roleBadges();},error=>{if(!error.cancelled){state.quotaReadError=error.message;quotas();accountQuotas();}throw error;}));
 if(state.selected && source===state.source) {
  if(hit('task')){if(['task','log'].includes(state.detailTab))work.push(refreshTask(state.serial));else state.taskDirty=true;}
  if(hit('decision'))work.push(invalidateDecisionTab());
  if(hit('goal') && state.detailTab==='goal')work.push(loadGoal(true));
  if(base)work.push(loadLog());
 }
 const visibleSource=own || !state.project || state.project===source;
 if(screen==='decisions' && (source===state.project && hit('decision') || tables.includes('projects'))){state.decisionList.dirty=true;work.push(view(state.serial));}
 if(screen==='done' && (visibleSource && hit('done') || tables.includes('projects')))work.push(view(state.serial));
 if(screen==='usage' && hit('usage'))work.push(view(state.serial));
 if(own && screen==='compare' && hit('compare'))work.push(view(state.serial));
 // A foreign source changed, so only the conversation list can differ.
 if(screen==='design' && hit('design')) {
  if(source===(state.source||currentProject()))work.push(view(state.serial).then(()=>base?design.refreshLogs():undefined));
  else work.push(design.draw($('content'),0,null,()=>screen==='design'&&serial===state.serial,{listOnly:true}));
 }
 if(own && tables.includes('login')){state.settingsDirty=true;state.settingsSerial++;}
 if(own && screen==='settings' && (base || tables.includes('login'))){state.settingsDirty=true;work.push(view(state.serial));}
 else if(own && state.loginPending && tables.includes('login'))work.push(get('/api/settings').then(data=>{if(loginDone(data)){state.loginPending=null;closeToast('login');}}));
 // Inbox contents arrive in rows; the table name never requests a board.
 if(hit('inbox'))paintInbox();
 const results=await Promise.allSettled(work),failed=results.find(result=>result.status==='rejected');
 if(failed)throw failed.reason;
}
function paintDesignUnread() {
 let total=0,choices=0;
 const open=screen==='design'?Number(route.split('/')[2]||0):0;
 const source=state.source||currentProject();
 for(const p of state.projects) {
  if(p.error)continue;
  choices+=(sourceViews.get(p.id)?.design_choices||[]).length;
  for(const [id,n] of Object.entries(sourceViews.get(p.id)?.design_unread||{})) {
   if(p.id!==source || Number(id)!==open)total+=n;
  }
 }
 for(const mark of document.querySelectorAll('[data-design-choice]'))mark.hidden=choices===0;
 let label=total>0?t('대화 · 읽지 않은 답 {0}개',total):t('대화');
 if(choices>0)label+=t(' · 답할 결정 카드 {0}개',choices);
 for(const badge of document.querySelectorAll('[data-design-unread]')) {
  badge.textContent=String(total);badge.hidden=total===0;
  const link=badge.closest('a');
  if(total>0 || choices>0)link.setAttribute('aria-label',label);
  else link.removeAttribute('aria-label');
 }
}
function paintPush() {
 if(!state.snapshot)return;
 const {ui_page:page,ui_style:style}=state.snapshot.engine;
 if(state.uiPage!==undefined && state.uiPage!==page){if(!state.reloading){state.reloading=true;location.reload();}return;}
 if(state.uiStyle!==undefined && state.uiStyle!==style) {
  const links=[...document.querySelectorAll('link[rel="stylesheet"]')],old=links.at(-1),link=old.cloneNode();
  link.href='/static/console.css?v='+style;link.onload=()=>links.forEach(n=>n.remove());
  old.parentElement.insertBefore(link,old.nextElementSibling);
 }
 state.uiPage=page;state.uiStyle=style;
 if(document.hidden && state.baseDrawn)return;
 header(state.snapshot);quotas();paintDesignUnread();
 if(['tasks','projects'].includes(screen)) {
  rebuildBoard();
  if(screen==='tasks')board();else {paintProjects();paintPagePanel();}
 }
 if(screen==='usage')usagePaint();
 if(state.task) {
  const view=sourceViews.get(state.source), rows=mergeRows(view?.tasks,view?.graph_tasks);
  const row=rows.find(t=>t.goal===state.task.goal && t.id===state.task.id);
  // Only the detail read owns input bodies and delivery membership; board rows are metadata.
  if(row){
    // Board rows own question membership but only project the newest link. Input bodies stay detail-owned.
    const links=new Map(state.task.human_questions?.map(q=>[q.seq,q.chat]));
    const questions=row.human_questions?.map((q,i,all)=>{
     const chat=i<all.length-1&&!V.taskEnded(row)&&!row.closed&&links.get(q.seq);
     return chat&&!q.chat?{...q,chat}:q;
    });
    state.task={...state.task,...row,human_questions:questions,pending_inputs:state.task.pending_inputs,execution_control:view.execution};
   }
  if($('detail-facts'))taskFacts(state.task);
 }
 if(state.goal) {
  const view=sourceViews.get(state.source), goal=view?.goals.find(g=>g.id===state.goal.id);
  if(goal)state.goal={...state.goal,...goal,tasks:state.goal.tasks?.map(t=>({...t,...mergeRows(view.tasks,view.graph_tasks).find(x=>x.goal===state.goal.id && x.id===t.id)}))};
  paintGoal();
 }
}
async function screenBase(message) {
 for(const item of message.sources)boardSearchChanged({project:item.project},true);
 let changed=false;
 for(const item of message.sources) {
  const view=item.snapshot;
  changed ||= JSON.stringify(sourceViews.get(item.project))!==JSON.stringify(view);
  sourceViews.set(item.project,view);sourceControls.set(item.project,view.execution);
  if(view.engine)restartToasts(view.engine,item.project,view.project?.name);
  if(item.current || item.project===currentProject()) {
   state.snapshot=view;state.snapshotAt=new Date().toISOString();
   if(!state.projects.some(p=>p.current))state.projects.unshift({id:item.project,current:true,...view.project});
  }
 }
 if(!state.snapshot)return;
 closeToast('ui');
 if(changed)paintPush();else syncPolling();
 if(!state.baseDrawn){state.baseDrawn=true;
  const pending=initialScreenReads||screenReads();initialScreenReads=pending;
  try {
   const results=await pending;
   if(document.hidden || initialScreenReads!==pending)return;
   const failed=results.find(result=>result.status==='rejected');
   if(failed)throw failed.reason;
   initialScreenReads=null;
   const [list,limits]=results.map(result=>result.value);
   projectData(list);state.quotas=limits;quotas();syncPolling();
   await view(state.serial,true);
  }catch(error){
   if(document.hidden || initialScreenReads && initialScreenReads!==pending)return;
   initialScreenReads=null;state.baseDrawn=false;
   if(error.cancelled)await screenBase({sources:[]});else throw error;
  }
 }
 else for(const item of message.sources)await readPanels({project:item.project},true);
}
function screenRows(message) {
 const {source,...changes}=message,old=sourceViews.get(source);if(!old)return;
 const next={...old,...changes};delete next.removed;
 for(const key of ['tasks','goals','graph_tasks'])if(message[key] || message.removed?.[key])next[key]=mergeRows(old[key],message[key],message.removed?.[key]);
 sourceViews.set(source,next);sourceControls.set(source,next.execution);
 if(changes.project)state.projects=state.projects.map(p=>p.id===source?{...p,...changes.project}:p);
 if(next.engine)restartToasts(next.engine,source,next.project?.name);
 executionUI().observe({project:source,execution:next.execution});
 if(source===currentProject())state.snapshot=next;
 if(['tasks','goals','graph_tasks'].some(key=>message[key] || message.removed?.[key])) {
  boardSearchChanged({project:source,tables:['tasks']});loadBoardSearch().catch(fail);
 }
 paintPush();
}
function screenLog(message) {
 if(document.hidden)return;
 if(screen==='design')return design.log(message);
 if(!state.selected || [message.project,message.goal,message.task].join('/')!==state.selected)return;
 if($('raw').getAttribute('aria-pressed')==='true')return loadLog();
 const box=$('detail-log'),top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40,before=box.querySelectorAll('.event').length;
 box.querySelector('.empty')?.remove();
 for(const run of message.runs) {
  let section=$('log-run-'+run.run);
  if(!section){section=document.createElement('section');section.id='log-run-'+run.run;section.innerHTML='<div class="run-heading"></div>';box.insertBefore(section,$('log-pending-inputs'));}
  state.after=Math.max(state.after,drawLogRun(section,run,state.selected));
 }
 box.scrollTop=bottom?box.scrollHeight:top;noteLog(bottom,box.querySelectorAll('.event').length-before);focusTaskRun(box);
}
function bindScreen(stream) {
 for(const [name,apply] of Object.entries({base:screenBase,rows:screenRows,log:screenLog,tables:readPanels}))stream.addEventListener(name,event=>{
  let message;
  try{message=JSON.parse(event.data);}
  catch(error){fail(jsonReadError(error,'SSE /events '+name));return;}
  try{return Promise.resolve(apply(message)).catch(fail);}catch(error){fail(error);}
 });
}
const projectStreams=new Map();
function syncPolling() {
 if(document.hidden)return;
 const sources=new Set();
 for(const p of state.projects)if(!p.current && !p.error)sources.add(p.id);
 if(state.selected && state.source!==currentProject())sources.add(state.source);
 const ids=[...sources].sort();
 if(ids.join(',')!==[...projectStreams.keys()].join(',')) {
  projectStreams.values().next().value?.close();projectStreams.clear();
  if(ids.length){const stream=new EventSource('/events?project='+encodeURIComponent(ids.join(',')));bindScreen(stream);for(const id of ids)projectStreams.set(id,stream);}
 }
}
let events;
function connectScreen() {
 if(document.hidden){
  events?.close();events=null;projectStreams.values().next().value?.close();projectStreams.clear();
  if(initialScreenReads){initialScreenReads=null;state.baseDrawn=false;}
  return;
 }
 if(!events){
  if(!state.baseDrawn)initialScreenReads=screenReads();
  events=new EventSource('/events');bindScreen(events);events.addEventListener('ui',()=>toast(t('UI 재시작 중'),'info','ui',null,true));
 }
 syncPolling();
}
address(boardAddress(location.href),'replace');
connectScreen();
document.addEventListener('visibilitychange',connectScreen);
paintIcons();
applyRoute();
$('content').innerHTML=V.skeleton();

V.bindTips(document);
