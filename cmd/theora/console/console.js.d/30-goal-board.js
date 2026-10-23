Object.assign(state,{goalBusy:new Set(),priorities:new Map(),goalBoardHTML:'',graphHTML:'',graphSerial:0});
function rowLabel(t) {return [state.project?'':t.project_name||t.project||'',V.taskLabel(t),V.statusName(V.taskStatus(t))].filter(Boolean).join(' · ');}
function goalBoard() {
 if(!$('goal-board')){$('content').innerHTML=V.goalBoardTable();state.goalBoardHTML='';}
 paintPriority();
 const d=boardData(), all=[...d.tasks,...(d.graph_tasks||[])];
 const q=state.query.toLowerCase();
 const matches=t=>V.taskMatches(t,q) && columnMatches(t);
 let html='';
 if(projectGroups()) {
  for(const project of state.projects) {
   const goals=matchingGoals(d.goals.filter(g=>g.project===project.id),d.goal_tasks||all,matches);
   if(!goals.length)continue;
   const folded=state.boardProjectFolds.has(project.id), count=goals.filter(g=>!['done','closed'].includes(g.status)).length;
   html+=V.projectGroup(project,count,folded,V.columnCount('goals'));
   if(!folded)html+=goalSections(d,goals,all,matches,'@finished/'+project.id);
  }
 } else html=goalSections(d,d.goals,all,matches);
 const body=$('goal-board').querySelector('tbody');
 const filtered=q || hasColumnFilter();
 $('goal-empty').hidden=filtered?(d.goal_tasks||all).some(matches):d.goals.length>0;
 if(!$('goal-empty').hidden)$('goal-empty').innerHTML=V.empty(filtered?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',filtered?'filter':'projects');
 paintBoardHead();
 if(html!==state.goalBoardHTML) {
  const focus=boardFocus(body,'[data-task],[data-goal-group],[data-project-group]');
  body.innerHTML=html;state.goalBoardHTML=html;
  focusBoard(body,focus,'[data-task],[data-goal-group],[data-project-group]');
 }
 markSelected();
}
function matchingGoals(goals,rows,matches) {
 return state.query || hasColumnFilter()?goals.filter(g=>rows.some(t=>V.goalKey(t)===V.goalKey(g) && matches(t))):goals;
}
function goalSections(d,goals,all,matches,key='@finished') {
 const finished=goals.filter(g=>['done','closed'].includes(g.status)), expanded=state.goalFolds.get(key)===false;
 const open=goals.filter(g=>!['done','closed'].includes(g.status));let html='';
 for(let g of [...open,null,...(expanded?finished:[])]) {
  if(!g){if(finished.length)html+=V.finishedGoals(finished.length,!expanded,key);continue;}
  g={...g,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)};
  const ended=['done','closed'].includes(g.status), folded=goalFold(g);
  const id=V.goalKey(g), current=state.browse?{rows:d.goal_tasks.filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null;
  if(ended && !folded && !current)readGoalTasks(id);
  const item=ended?(current||state.goalTasks.get(id)):null;
  const rows=(state.browse?current.rows:ended?item?.rows||[]:all.filter(t=>t.goal===g.id && t.project===g.project)).filter(matches).sort(compareTasks).map(t=>executionTask(t));
  if((state.query || hasColumnFilter()) && !rows.length)continue;
  html+=V.goalGroup(g,folded,d.goals);
  if(folded)continue;
  if(ended && (!item || item.error))html+=`<tr><td colspan="${V.columnCount('goals')}" class="muted">${item?.error?'불러오지 못함 — 다시 펼치세요':'불러오는 중…'}</td></tr>`;
  else html+=rows.map(t=>V.goalTaskRow(t)).join('');
 }
 return html;
}
function priorityItems(project) {
 const goals=(sourceViews.get(project)?.goals||[]).filter(g=>!['done','closed'].includes(g.status) && !g.id.startsWith('theora-'));
 return [...goals.filter(g=>g.priority>0).sort((a,b)=>a.priority-b.priority),null,...goals.filter(g=>!g.priority).sort((a,b)=>a.seq-b.seq)];
}
function paintPriority() {
 const box=$('goal-priority');if(!box)return;
 if(state.dragging?.list.closest('#goal-priority')===box)return;
 const project=state.project, control=sourceViews.get(project)?.execution, entry=state.priorities.get(project);
 const row=document.activeElement?.closest('[data-priority-goal]');
 const focus=row && box.contains(row)?{project:box.dataset.project,id:row.dataset.priorityItem}:null;
 box.dataset.project=project;
 const held=entry?.busy || entry?.reply>control?.generation;
 const html=project && control?.contract===1?V.goalPriority((held?entry.items:priorityItems(project)).map(g=>g?{...g,project}:null),!!entry?.busy,entry?.error||'',control.available):'';
 if(box.priorityHTML===html)return;
 box.innerHTML=html;box.priorityHTML=html;
 if(focus)priorityFocus(box,focus);
}
function priorityFocus(box,focus) {
 if(box.dataset.project!==focus.project)return;
 [...box.querySelectorAll('[data-priority-goal]')].find(row=>row.dataset.priorityItem===focus.id)?.focus({preventScroll:true});
}
function priorityOrderable(list) {
 const project=list.closest('#goal-priority')?.dataset.project;
 return project===state.project && sourceViews.get(project)?.execution?.available && !state.priorities.get(project)?.busy;
}
async function priorityDropped(d,changed,discard=false) {
 if(discard || !changed){paintPriority();return;}
 const project=d.list.closest('#goal-priority').dataset.project, control=sourceViews.get(project)?.execution;
 const ids=[...d.list.querySelectorAll('[data-priority-item]')].map(row=>row.dataset.priorityItem), split=ids.indexOf('');
 const goals=sourceViews.get(project)?.goals||[], items=ids.map(id=>id?goals.find(g=>g.id===id):null);
 const entry={busy:true,error:'',items};state.priorities.set(project,entry);paintPriority();
 try {
  const result=await executionUI().priority(project,ids.slice(0,split),control);
  if(result.accepted===true)entry.reply=result.generation;
  if(result.error || result.accepted!==true) {
   entry.error=result.error?.message||'우선순위 접수를 확인할 수 없습니다.';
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
  if(screen==='tasks' && state.boardView==='goals')goalBoard();
 }
}
document.addEventListener('keydown',event=>{
 const row=event.target.closest?.('[data-priority-goal]');
 if(!row || !event.altKey || !['ArrowUp','ArrowDown'].includes(event.key) || state.dragging)return;
 event.preventDefault();
 const list=row.closest('.priority-list');if(!priorityOrderable(list))return;
 const items=[...list.querySelectorAll('[data-priority-item]')], at=items.indexOf(row), up=event.key==='ArrowUp', other=items[at+(up?-1:1)];
 if(!other)return;
 const box=list.closest('#goal-priority'), focus={project:box.dataset.project,id:row.dataset.priorityItem};
 list.insertBefore(up?row:other,up?other:row);
 priorityFocus(box,focus);
 priorityDropped({entry:row,list},true);
});
function toggleGoalGroup(id) {
 const g=boardData().goals.find(g=>V.goalKey(g)===id);
 const folded=id.startsWith('@finished')?state.goalFolds.get(id)!==false:goalFold(g);
 state.goalFolds.set(id,!folded);
 if(!folded && !state.goalTasks.get(id)?.done)state.goalTasks.delete(id);
 goalBoard();
}
async function graphBoard() {
 if(!$('board-graph')){$('content').innerHTML='<div id="board-graph" class="board-graph"></div>';state.graphHTML='';}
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
  const html=parts.join('')||V.empty(q?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',q?'filter':'projects');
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

