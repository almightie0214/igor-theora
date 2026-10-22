// Only the console's own project has its run-scope control in the screen data; another
// project's rows carry no old-scope control, so their actions cannot target the wrong one.
Object.assign(state,{goalBusy:new Set(),goalBoardHTML:'',graphHTML:'',graphSerial:0});
const ownScope=project=>project===currentProject()?state.snapshot.control:null;
function boardRowsControl(t) {return ownScope(t.project);}
function boardEngine() {return state.snapshot.engine.state;}
// A board spanning every project names each row's project, so two identical Goal/Task
// numbers stay distinguishable before their actions are used.
function rowProject(t) {return state.project?'':t.project_name||t.project||'';}
function rowLabel(t) {return [rowProject(t),V.taskLabel(t),V.statusName(V.taskStatus(t))].filter(Boolean).join(' · ');}
function goalBoard() {
 if(!$('goal-board')){$('content').innerHTML=V.goalBoardTable();state.goalBoardHTML='';}
 const d=boardData(), all=[...d.tasks,...(d.graph_tasks||[])];
 const q=state.query.toLowerCase();
 const matches=t=>V.taskMatches(t,q) && columnMatches(t);
 const finished=d.goals.filter(g=>['done','closed'].includes(g.status));
 const expanded=state.goalFolds.get('@finished')===false;
 let html='';
 const open=d.goals.filter(g=>!['done','closed'].includes(g.status));
 for(let g of [...open,null,...(expanded?finished:[])]) {
  if(!g){if(finished.length)html+=V.finishedGoals(finished.length,!expanded);continue;}
  g={...g,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)};
  const ended=['done','closed'].includes(g.status);
  const folded=goalFold(g);
  const id=V.goalKey(g), current=state.browse?{rows:d.goal_tasks.filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null;
  if(ended && !folded && !current)readGoalTasks(id);
  // Keep the displayed rows while a closed Goal is being checked again.
  const item=ended?(current||state.goalTasks.get(id)):null;
  const rows=(state.browse?current.rows:ended?item?.rows||[]:all.filter(t=>t.goal===g.id && t.project===g.project)).filter(matches).sort(compareTasks).map(t=>executionTask(t));
  if((q || hasColumnFilter()) && !rows.length)continue;
  html+=V.goalGroup(g,folded,d.goals,state.goalPending);
  if(folded)continue;
  if(ended && (!item || item.error))html+=`<tr><td colspan="${V.columnCount('goals')}" class="muted">${item?.error?'불러오지 못함 — 다시 펼치세요':'불러오는 중…'}</td></tr>`;
  else html+=rows.map(t=>V.goalTaskRow(t,all,boardRowsControl(t),boardEngine())).join('');
 }
 const body=$('goal-board').querySelector('tbody');
 const filtered=q || hasColumnFilter();
 $('goal-empty').hidden=filtered?(d.goal_tasks||all).some(matches):d.goals.length>0;
 if(!$('goal-empty').hidden)$('goal-empty').innerHTML=V.empty(filtered?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',filtered?'filter':'projects');
 paintBoardHead();
 if(html!==state.goalBoardHTML) {
  const focus=boardFocus(body,'[data-task],[data-goal-group]');
  body.innerHTML=html;state.goalBoardHTML=html;
  focusBoard(body,focus,'[data-task],[data-goal-group]');
 }
 markSelected();
}
function toggleGoalGroup(id) {
 const g=boardData().goals.find(g=>V.goalKey(g)===id);
 const folded=id==='@finished'?state.goalFolds.get(id)!==false:goalFold(g);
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
// A Goal command's pending mark is what both the goal board and the compare screen draw.
for(const name of ['goal-stop','goal-start'])
 posted(name,{goalPending:true, send:button=>post('/run/goal',{goal:button.dataset.goal,action:name.slice(5)},button.dataset.source||'')});

