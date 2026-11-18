Object.assign(state,{goalBusy:new Set(),priorities:new Map(),goalBoardHTML:'',graphHTML:'',graphSerial:0});
function rowLabel(t) {return [state.project?'':t.project_name||t.project||'',V.taskLabel(t),V.statusName(V.taskStatus(t))].filter(Boolean).join(' · ');}
function goalBoard() {
 if(paintBoardSearch())return;
 if(!$('goal-board')){$('content').innerHTML=V.goalBoardTable();state.goalBoardHTML='';}
 paintBoardSearch();
 const d=boardData(), all=[...d.tasks,...(d.graph_tasks||[])];
 const q=state.query.toLowerCase();
 const matches=t=>V.taskMatches(t,q) && columnMatches(t);
 let html='';
 if(projectGroups()) {
  for(const project of state.projects) {
   const goals=matchingGoals(d.goals.filter(g=>g.project===project.id),d.rows||all,matches);
   const ended=finishedBand(d,goals,'@finished/'+project.id,project.id);
   if(!goals.length && !ended.count)continue;
   const folded=state.boardProjectFolds.has(project.id), count=state.query?goals.length:hasColumnFilter()?(ended.count==='—'?'—':goals.length):goals.filter(g=>!['done','closed'].includes(g.status)).length;
   html+=V.projectGroup(project,count,folded,V.columnCount('goals'));
   if(!folded)html+=goalSections(d,goals,all,matches,'@finished/'+project.id,project.id);
  }
 } else html=goalSections(d,matchingGoals(d.goals,d.rows||all,matches),all,matches);
 const body=$('goal-board').querySelector('tbody');
 const filtered=q || hasColumnFilter();
 $('goal-empty').hidden=matchingGoals(d.goals,d.rows||all,matches).length>0 || !!finishedBand(d,d.goals,'@finished','',false).count;
 if(!$('goal-empty').hidden)$('goal-empty').innerHTML=V.empty(filtered?t('일치하는 Task가 없습니다.'):t('열린 Goal이 없습니다.'),filtered?'filter':'projects');
 paintBoardHead();
 if(html!==state.goalBoardHTML) {
  const focus=boardFocus(body,'[data-task],[data-goal-group],[data-project-group]');
  const expanded=new Set([...body.querySelectorAll('[data-goal-read][aria-expanded=true]')].map(el=>el.dataset.goalRead));
  body.innerHTML=html;state.goalBoardHTML=html;
  for(const el of body.querySelectorAll('[data-goal-read][aria-expanded]'))if(expanded.has(el.dataset.goalRead))el.setAttribute('aria-expanded','true');
  focusBoard(body,focus,'[data-task],[data-goal-group],[data-project-group]');
 }
 markSelected();
}
function goalStatusCounts(g,rows) {
 if(!state.query && ['done','closed'].includes(g.status))return new Map([['done',g.done],['blocked',g.status==='closed'?g.total-g.done:0]]);
 const counts=new Map();
 for(const row of rows.filter(t=>V.goalKey(t)===V.goalKey(g))) {
  const status=V.taskStatus(row);counts.set(status,(counts.get(status)||0)+1);
 }
 return counts;
}
function matchingGoals(goals,rows,matches) {
 if(state.query)return goals.filter(g=>rows.some(t=>V.goalKey(t)===V.goalKey(g) && matches(t)));
 if(!hasColumnFilter())return goals;
 const selected=boardOrder().filters.status;
 return goals.filter(g=>[...goalStatusCounts(g,rows)].some(([status,n])=>n>0 && (!selected.size || selected.has(status))));
}
function finishedBand(d,goals,key='@finished',project='',read=true) {
 const expanded=state.goalFolds.get(key)===false, filtered=hasColumnFilter();
 if(state.query)return {count:goals.filter(g=>['done','closed'].includes(g.status)).length};
 const selected=boardOrder().filters.status;
 if(filtered && !selected.has('done') && !selected.has('blocked'))return {count:0};
 let count=0,loading=false,error=false;
 for(const [id,finished] of Object.entries(d.finished||{})) {
  if(project && project!==id || !finished?.goals)continue;
  const visible=!projectGroups() || !state.boardProjectFolds.has(id);
  if(read && visible && (expanded || filtered))readFinishedHeads(id);
  const entry=finishedEntries.get(id), ready=finishedHeads(id);
  count+=filtered?(ready?matchingGoals(ready.rows.map(g=>({...g,project:id})),[],()=>true).length:finished.goals):finished.goals;
  loading ||= !ready;error ||= entry?.rev===finished.rev && !!entry.error;
 }
 return {count:filtered && loading?'—':count,loading,error};
}
function goalSections(d,goals,all,matches,key='@finished',project='') {
 const band=finishedBand(d,goals,key,project);
 const finished=goals.filter(g=>['done','closed'].includes(g.status)), expanded=state.goalFolds.get(key)===false;
 const open=goals.filter(g=>!['done','closed'].includes(g.status));let html='';
 if(boardOrder().sort==='id'){open.sort(compareGoals);finished.sort(compareGoals);}
 for(let g of [...open,null,...(expanded?finished:[])]) {
  if(!g){
   if(band.count)html+=V.finishedGoals(band.count,!expanded,key);
   if(band.count && expanded && band.loading)html+=`<tr><td colspan="${V.columnCount('goals')}" class="muted">${band.error?t('불러오지 못함 — 다시 펼치세요'):t('불러오는 중…')}</td></tr>`;
   continue;
  }
  const priority=priorityCurrent(g.project).findIndex(item=>item.id===g.id)+1;
  g={...g,priority,priority_busy:!!state.priorities.get(g.project)?.busy,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)};
  const ended=['done','closed'].includes(g.status), folded=goalFold(g);
  const id=V.goalKey(g), current=state.query?{rows:(d.rows||all).filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null;
  if(ended && !folded && !current)readGoalTasks(id);
  const item=ended?(current||state.goalTasks.get(id)):null;
  const rows=(current?current.rows:ended?item?.rows||[]:all.filter(t=>t.goal===g.id && t.project===g.project)).filter(matches).sort(compareTasks).map(t=>executionTask(t));
  html+=V.goalGroup(g,folded,d.goals);
  if(folded)continue;
  if(ended && (!item || item.error))html+=`<tr><td colspan="${V.columnCount('goals')}" class="muted">${item?.error?t('불러오지 못함 — 다시 펼치세요'):t('불러오는 중…')}</td></tr>`;
  else html+=rows.map(t=>V.goalTaskRow(t)).join('');
 }
 return html;
}
Object.assign(state,{priorityPanel:false});
try {state.priorityPanel=localStorage.getItem('priorityPanel')==='on';}catch{}
// The right side belongs to whoever opened last, so an open Task detail hides the priority panel.
function priorityPanelShown() {return screen==='tasks' && state.priorityPanel && !state.selected;}
function priorityItems(project) {
 return (sourceViews.get(project)?.goals||[]).filter(g=>!['done','closed'].includes(g.status) && !g.id.startsWith('theora-') && g.priority>0).sort((a,b)=>a.priority-b.priority);
}
function priorityCurrent(project) {
 const entry=state.priorities.get(project), control=sourceViews.get(project)?.execution;
 return entry && (entry.busy || entry.reply>control?.generation)?entry.items:priorityItems(project);
}
function paintPriority() {
 const box=$('page-detail-body');
 if(state.dragging?.list.closest('#page-detail-body')===box)return;
 const groups=state.projects.filter(p=>!state.project || p.id===state.project).map(project=>{
  const entry=state.priorities.get(project.id), control=sourceViews.get(project.id)?.execution;
  return {project,items:priorityCurrent(project.id).map(g=>({...g,project:project.id})),busy:!!entry?.busy,error:entry?.error||'',available:!!control?.available};
 }).filter(group=>state.project || group.items.length);
 const html=V.goalPriority(groups);
 if(box.priorityHTML===html)return;
 keepFocus(box,()=>{box.innerHTML=html;box.priorityHTML=html;},{others:['#priority-title']});
}
function priorityFocus(focus) {
 if($('page-detail').hidden)return;
 const group=[...$('page-detail-body').querySelectorAll('[data-priority-project]')].find(g=>g.dataset.priorityProject===focus.project);
 const row=[...(group?.querySelectorAll('[data-priority-goal]')||[])].find(row=>row.dataset.priorityItem===focus.id);
 (row||$('priority-title'))?.focus({preventScroll:true});
}
function togglePriorityPanel() {
 // A press takes the right side: an open Task detail closes, and the panel is on unless it already was.
 const open=!priorityPanelShown();
 state.priorityPanel=open;remember('priorityPanel',open?'on':'off');
 if($('toolbar-menu').matches(':popover-open'))$('toolbar-menu').hidePopover();
 if(open && state.selected)closeTaskDetail();
 if(!open)$('page-detail').classList.remove('expanded');
 boardTools();
 if(open && !state.selected)$('priority-title')?.focus({preventScroll:true});
 else if(!open) {
  const toggle=document.querySelector('[data-priority-panel]');
  (toggle?.checkVisibility()?toggle:$('toolbar-more')).focus({preventScroll:true});
 }
}
function priorityOrderable(list) {
 const project=list.closest('[data-priority-project]')?.dataset.priorityProject, control=sourceViews.get(project)?.execution;
 return !!control?.available && !state.priorities.get(project)?.busy;
}
function paintPriorityBoard() {
 if(screen!=='tasks')return;
 if(state.boardView==='goals')goalBoard();
 paintPagePanel();
}
async function savePriority(project,items) {
 const control=sourceViews.get(project)?.execution;
 if(!control?.available || state.priorities.get(project)?.busy)return;
 const entry={busy:true,error:'',items};state.priorities.set(project,entry);paintPriorityBoard();
 try {
  const result=await executionUI().priority(project,items.map(g=>g.id),control);
  if(result.accepted===true)entry.reply=result.generation;
  if(result.error || result.accepted!==true) {
   entry.error=result.error?.message||t('우선순위 접수를 확인할 수 없습니다.');
   // A conflict can precede its SSE rows; read the source without the board's search filter.
   const before=sourceViews.get(project), data=await get('/api/project-board?project='+encodeURIComponent(project));
   const latest=data.execution?.[project], view=sourceViews.get(project);
   if(view && latest && (view===before || latest.generation>view.execution?.generation) && acceptExecution(project,latest)) {
    view.goals=data.goals;view.execution=latest;sourceControls.set(project,latest);rebuildBoard();
   }
  }
 } catch(error){entry.error=[entry.error,error.message].filter(Boolean).join(' · ');}
 finally {
  entry.busy=false;
  paintPriorityBoard();
  if(entry.error)fail(new Error(entry.error));
 }
}
function togglePriorityGoal(button) {
 if(button.disabled)return;
 const project=button.dataset.source, id=button.dataset.priorityToggle, goals=sourceViews.get(project)?.goals||[];
 const goal=goals.find(g=>g.id===id && !['done','closed'].includes(g.status) && !g.id.startsWith('theora-'));
 if(!goal)return;
 const items=priorityCurrent(project), at=items.findIndex(g=>g.id===id), inside=!!button.closest('[data-priority-goal]');
 const next=items[at+1]||items[at-1];
 savePriority(project,at<0?[...items,goal]:items.filter(g=>g.id!==id));
 if(inside)priorityFocus({project,id:next?.id});
}
async function priorityDropped(d,changed,discard=false) {
 if(discard || !changed){paintPriorityBoard();return;}
 if(!priorityOrderable(d.list)){paintPriorityBoard();return;}
 const project=d.list.closest('[data-priority-project]').dataset.priorityProject;
 const goals=sourceViews.get(project)?.goals||[];
 await savePriority(project,[...d.list.querySelectorAll('[data-priority-item]')].map(row=>goals.find(g=>g.id===row.dataset.priorityItem)));
}
document.addEventListener('keydown',event=>{
 const row=event.target.closest?.('[data-priority-goal]');
 if(!row || !event.altKey || !['ArrowUp','ArrowDown'].includes(event.key) || state.dragging)return;
 event.preventDefault();
 const list=row.closest('.priority-list');if(!priorityOrderable(list))return;
 const items=[...list.querySelectorAll('[data-priority-item]')], at=items.indexOf(row), up=event.key==='ArrowUp', other=items[at+(up?-1:1)];
 if(!other)return;
 const focus={project:list.closest('[data-priority-project]').dataset.priorityProject,id:row.dataset.priorityItem};
 list.insertBefore(up?row:other,up?other:row);
 priorityFocus(focus);
 priorityDropped({entry:row,list},true);
});
function toggleGoalGroup(id) {
 const g=boardData().goals.find(g=>V.goalKey(g)===id);
 const folded=id.startsWith('@finished')?state.goalFolds.get(id)!==false:goalFold(g);
 state.goalFolds.set(id,!folded);
 if(folded && id.startsWith('@finished'))for(const [project,entry] of finishedEntries) {
  if((id==='@finished' || id==='@finished/'+project) && entry.error)entry.error='';
 }
 if(!folded && !state.goalTasks.get(id)?.done)state.goalTasks.delete(id);
 goalBoard();
}
async function graphBoard() {
 if(paintBoardSearch())return;
 if(!$('board-graph')){$('content').innerHTML='<div id="board-graph" class="board-graph"></div>';state.graphHTML='';}
 paintBoardSearch();
 const root=$('board-graph'), generation=++state.graphSerial, serial=state.serial, snapshot=state.snapshot;
 const scope=JSON.stringify([state.project,state.query]);
 const current=()=>generation===state.graphSerial && serial===state.serial && snapshot===state.snapshot && root===$('board-graph') && screen==='tasks' && state.boardView==='graph' && scope===JSON.stringify([state.project,state.query]);
 const d=boardData(), q=state.query.toLowerCase(), active=new Set();
 const sources=d.graph_sources||[{tasks:d.tasks,graph_tasks:d.graph_tasks||[]}];
 try {
  const work=sources.map(s=>{
   const all=[...s.tasks,...s.graph_tasks], nodes=V.graphNodes(all,q), goals=d.goals.filter(g=>g.project===s.project).map(g=>({...g,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)}));
   for(const {g} of V.graphGroups(nodes,goals,q))active.add(V.goalKey(g));
   if(!nodes.length)return '';
   return V.boardGraph(nodes,goals,q,state.graphCache);
  });
  for(const key of state.graphCache.keys())if(!active.has(key))state.graphCache.delete(key);
  const parts=await Promise.all(work);
  if(!current())return;
  const html=parts.join('')||V.empty(q?t('일치하는 Task가 없습니다.'):t('열린 Goal이 없습니다.'),q?'filter':'projects');
  if(html!==state.graphHTML) {
   const focus=boardFocus(root,'.graph-node[data-task]');
   const scrolls=new Map([...root.querySelectorAll('[data-graph-scroll]')].map(el=>[el.dataset.graphScroll,el.scrollLeft]));
   root.innerHTML=html;state.graphHTML=html;
   for(const el of root.querySelectorAll('[data-graph-scroll]'))el.scrollLeft=scrolls.get(el.dataset.graphScroll)||0;
   focusBoard(root,focus,'.graph-node[data-task]');
  }
  markSelected();paintGraphSelection();
 }catch(error){if(current()){state.graphPick=null;paintGraphSelection();fail(error);}}
}
function paintGraphSelection() {
 const root=$('board-graph');
 if(!root)return;
 const nodes=[...root.querySelectorAll('.graph-node[data-task]')], pick=state.graphPick;
 const chosen=nodes.find(n=>n.dataset.task===pick?.task && n.closest('[data-graph-goal]').dataset.graphGoal===pick.goal);
 if(!chosen)state.graphPick=null;
 for(const n of nodes){n.setAttribute('aria-pressed',String(n===chosen));n.classList.toggle('selected',n===chosen);}
 for(const group of root.querySelectorAll('[data-graph-goal]')) {
  const layer=group.querySelector('.graph-overlay');layer.replaceChildren();
  if(group.dataset.graphGoal!==state.graphPick?.goal)continue;
  for(const edge of group.querySelectorAll('[data-edge-source]')) {
   if(edge.dataset.edgeSource!==state.graphPick.task && edge.dataset.edgeTarget!==state.graphPick.task)continue;
   const copy=edge.cloneNode(true);copy.removeAttribute('data-edge-source');copy.removeAttribute('data-edge-target');
   copy.setAttribute('class','graph-highlight'+(edge.classList.contains('wait')?' wait':edge.classList.contains('cross') && !edge.classList.contains('tip')?' cross':''));
   if(copy.hasAttribute('marker-end'))copy.setAttribute('marker-end',`url(#${layer.dataset.marker})`);
   layer.append(copy);
  }
 }
}
function selectGraphNode(node) {
 const pick={goal:node.closest('[data-graph-goal]').dataset.graphGoal,task:node.dataset.task};
 state.graphPick=state.graphPick?.goal===pick.goal && state.graphPick.task===pick.task?null:pick;
 paintGraphSelection();
}

