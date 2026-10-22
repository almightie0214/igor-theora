// Every table starts in its default order: the empty order is distinct from choosing that column.
function resetTables() {
 state.runningChip='';
 state.tableOrders={board:{sort:'',dir:'',filters:{goal:new Map()}},goals:{sort:'',dir:'',filters:{status:new Map()}},done:{sort:'',dir:'',filters:{goal:new Map()}}};
 T.resetOrders(document);
}
resetTables();
const boardScreen=()=>state.boardView==='goals'?'goals':'board';
const boardOrder=()=>state.tableOrders[boardScreen()];
const columnOrder=()=>screen==='done'?state.tableOrders.done:boardOrder();
// The server's own default order for 작업 이력 is what the empty order shows.
const doneQuery=()=>{const order=state.tableOrders.done;return {sort:order.sort||'completed',dir:order.dir||'desc'};};
const columnValue=(t,column)=>column==='goal'?V.goalKey(t):V.taskStatus(t);
const columnLabel=(t,column,value)=>column==='goal'?V.goalLabel({id:t.goal,seq:t.goal_seq,title:t.goal_title},true):V.statusName(value);
const hasColumnFilter=()=>Object.values(boardOrder().filters).some(values=>values.size);
const columnMatches=(t,except='')=>Object.entries(boardOrder().filters).every(([column,values])=>column===except || !values.size || values.has(columnValue(t,column)));
// The default board order is the ID order, and a chosen column reverses only when it asks to.
function compareTasks(a,b) {
 const {sort,dir}=boardOrder();
 const n=sort==='task'?(a.title||'').localeCompare(b.title||'','ko'):sort==='goal'?(a.goal_seq||0)-(b.goal_seq||0):sort==='status'?V.taskStatuses.indexOf(V.taskStatus(a))-V.taskStatuses.indexOf(V.taskStatus(b)):a.seq-b.seq;
 return (sort && dir==='desc'?-n:n)||a.seq-b.seq;
}
function paintBoardHead() {
 const table=document.querySelector('[data-table="'+boardScreen()+'"]');if(!table)return;
 const head=table.querySelector('thead'), order=boardOrder(), key=[order.sort,order.dir,...Object.values(order.filters).map(values=>values.size)].join('/');
 if(table.dataset.order!==key) {
  const next=document.createElement('thead');
  next.innerHTML=T.tableHead(boardScreen(),{...order,arrow:V.icons.down,filterIcon:V.icons.filter});
  // Keep live buttons and sizing handles, including their focus and fitted ARIA values.
  for(const cell of next.querySelectorAll('th[aria-sort]')) {
   const current=head.querySelector('[data-col="'+cell.dataset.col+'"]');
   current.setAttribute('aria-sort',cell.getAttribute('aria-sort'));
   current.querySelector('[data-sort]').innerHTML=cell.querySelector('[data-sort]').innerHTML;
  }
  for(const filter of next.querySelectorAll('[data-column-filter]')) {
   const current=head.querySelector('[data-column-filter="'+filter.dataset.columnFilter+'"]');
   for(const attr of ['aria-label','aria-pressed'])current.setAttribute(attr,filter.getAttribute(attr));
  }
  table.dataset.order=key;
 }
 for(const filter of head.querySelectorAll('[data-column-filter]'))filter.setAttribute('aria-expanded',String(state.columnMenu?.column===filter.dataset.columnFilter));
 paintColumnFilter();
}
function closeColumnFilter() {
 if(!state.columnMenu)return;
 const {root,column}=state.columnMenu;root.remove();state.columnMenu=null;
 const button=document.querySelector('[data-column-filter="'+column+'"]');
 button?.setAttribute('aria-expanded','false');button?.focus({preventScroll:true});
}
function paintColumnFilter() {
 const menu=state.columnMenu;if(!menu)return;
 const selected=columnOrder().filters[menu.column], options=new Map();
 if(screen==='done') {
  for(const {value,label,count} of state.browse?.goal_options||[])options.set(value,[value,label,count]);
 } else {
  const d=boardData(), rows=boardScreen()==='board'?d.tasks:(d.goal_tasks||[...d.tasks,...(d.graph_tasks||[])]);
  for(const t of rows.filter(t=>V.taskMatches(t,state.query.toLowerCase()) && columnMatches(t,menu.column))) {
   const key=columnValue(t,menu.column), item=options.get(key)||[key,columnLabel(t,menu.column,key),0];item[2]++;options.set(key,item);
  }
 }
 for(const [key,label] of selected)if(!options.has(key))options.set(key,[key,label,0]);
 const fixed=menu.column==='status'?V.taskStatuses:null;
 menu.options=fixed?fixed.map(key=>options.get(key)||[key,V.statusName(key),0]):[...options.values()].filter(([,label])=>label.toLowerCase().includes(menu.input.value.toLowerCase()));
 menu.list.innerHTML=T.columnFilter(menu.options,selected,V.esc,V.icons.check);
 menu.index=Math.min(menu.index,menu.options.length-1);
 const active=menu.list.querySelectorAll('[role="option"]')[menu.index];
 if(active){active.classList.add('active');menu.focus.setAttribute('aria-activedescendant',active.id);active.scrollIntoView({block:'nearest'});}
 else menu.focus.removeAttribute('aria-activedescendant');
}
function openColumnFilter(button) {
 const column=button.dataset.columnFilter, same=state.columnMenu?.column===column;
 closeColumnFilter();if(same)return;
 const root=document.createElement('div');root.className='column-menu';root.setAttribute('popover','manual');
 root.innerHTML=T.columnMenu(T.columns[column].label,column==='goal');
 document.body.append(root);
 const rect=button.getBoundingClientRect();root.style.left=Math.max(8,Math.min(rect.left,window.innerWidth-288))+'px';root.style.top=rect.bottom+'px';
 const input=root.querySelector('input'), list=root.querySelector('[role="listbox"]');
 state.columnMenu={root,column,input,list,focus:input||list,options:[],index:input?-1:0};
 root.showPopover();paintColumnFilter();state.columnMenu.focus.focus();button.setAttribute('aria-expanded','true');
}
function toggleColumnValue(key) {
 const menu=state.columnMenu, selected=columnOrder().filters[menu.column], option=menu.options.find(([value])=>value===key);
 if(selected.has(key))selected.delete(key);else selected.set(key,option[1]);
 paintColumnFilter();refreshColumnRows();
}
function refreshColumnRows() {
 if(screen!=='done'){board();return;}
 state.page=1;home=listPath('/done');address(state.selected?taskAddress(state.selected):home);view(++state.serial).catch(fail);
}
function board() {
 boardTools();
 if(state.boardView==='goals')return goalBoard();
 if(state.boardView==='graph')return graphBoard();
 if (!$('board')) $('content').innerHTML=V.boardTable();
 const rows=boardData().tasks.filter(columnMatches);
 const body=$('board').querySelector('tbody'), existing=new Map([...body.querySelectorAll('tr[data-task]')].map(tr=>[tr.dataset.task,tr]));
 const focused=body.contains(document.activeElement)?document.activeElement:null;
 const focusedChip=focused?.closest('[data-running-chip]')?.dataset.runningChip;
 const focusedGroup=focused?.closest('[data-group]')?.dataset.group;
 const focusedRun=focused?.closest('[data-group-action]')?.dataset.groupAction;
 const focusedCommand=focused?.closest('[data-execution-key]')?.dataset.executionKey;
 const statuses=['running','blocked','pending'];let visible=0;
 for (const status of statuses) {
  let group=$('group-'+status);
  if (!group) {group=document.createElement('tr');group.id='group-'+status;group.className='group';group.dataset.collapsed='false';}
  const tasks=rows.filter(t=>V.taskStatus(t)===status || status==='running' && V.taskStatus(t)==='paused').sort(compareTasks), collapsed=group.dataset.collapsed==='true', html=V.groupRow(status,tasks.length,collapsed,boardColumns(),tasks.filter(t=>V.taskStatus(t)==='paused').length,state.runningChip,groupAction(status));
  if(group.innerHTML!==html)group.innerHTML=html;
  group.hidden=!tasks.length;body.append(group);
  const shown=tasks.filter(t=>status!=='running' || !state.runningChip || V.taskStatus(t)===state.runningChip);visible+=shown.length;
  for (const raw of shown) {
   const t=executionTask(raw);
   const key=V.taskKey(t), row=existing.get(key)||document.createElement('tr'), html=V.taskRow(t,boardData().tasks,boardRowsControl(t),boardEngine(),rowProject(t));
   row.dataset.task=key;row.tabIndex=0;row.setAttribute('role','button');row.setAttribute('aria-label',rowLabel(t));row.hidden=collapsed;
   if (row.innerHTML!==html) row.innerHTML=html;
   body.append(row);existing.delete(key);
  }
 }
 for (const row of existing.values()) row.remove();
  paintGroupResult();
 $('board-empty').hidden=visible>0;
 if(!visible)$('board-empty').innerHTML=V.empty(state.query||hasColumnFilter()||state.runningChip?'일치하는 Task가 없습니다.':'Task가 없습니다.',state.query||hasColumnFilter()||state.runningChip?'filter':'projects');
 paintBoardHead();
 if(focusedChip) {
  const group=$('group-running'), target=!group.hidden?(group.querySelector(`[data-running-chip="${focusedChip}"]`)||group.querySelector('[data-group]')):statuses.slice(1).map(status=>$('group-'+status)).find(group=>!group.hidden)?.querySelector('[data-group]');
  (target||$('board').closest('.table-scroll')).focus({preventScroll:true});
 }
 else if(focused && body.contains(focused))focused.focus({preventScroll:true});
 else if(focusedGroup)body.querySelector(`[data-group="${focusedGroup}"]`)?.focus({preventScroll:true});
 else if(focusedRun)groupFocus(focusedRun)?.focus({preventScroll:true});
 else if(focusedCommand)focusExecution(body,focusedCommand);
 markSelected();
}
function boardTools() {
 if(!$('page-tools').querySelector('[data-board-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="보드 보기"><button data-board-view="status">${V.icons.list}상태별</button><button data-board-view="goals">${V.icons.layers}Goal별</button><button data-board-view="graph">${V.icons.graph}그래프</button></nav>`;
 for(const button of $('page-tools').querySelectorAll('[data-board-view]')) {
  const active=button.dataset.boardView===state.boardView;
  button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active));
 }
}
function doneTools() {
 if(!$('page-tools').querySelector('[data-done-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="작업 이력 보기"><button data-done-view="goals">${V.icons.layers}Goal별</button><button data-done-view="tasks">${V.icons.list}Task별</button></nav>`;
 for(const button of $('page-tools').querySelectorAll('[data-done-view]')) {
  const active=button.dataset.doneView===state.doneView;
  button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active));
 }
}
function paintDone() {
 const root=$('content'), html=V.doneTable(state.browse,state.doneOpen,state.tableOrders.done,!!state.query||!!state.tableOrders.done.filters.goal.size);
 if(!$('prev') || html!==state.doneHTML) {
  const focused=document.activeElement?.closest('[data-done-goal]')||document.activeElement, focus=state.doneFocus||(['doneGoal','sort','columnFilter','size','task'].map(key=>[key,focused?.dataset[key]]).find(([,value])=>value)), left=root.querySelector('.table-scroll')?.scrollLeft||0;
  root.innerHTML=html;state.doneHTML=html;state.doneFocus=null;
  if(focus){const [key,value]=focus;[...root.querySelectorAll('[data-done-goal],[data-sort],[data-column-filter],[data-size],[data-task]')].find(el=>el.dataset[key]===value)?.focus({preventScroll:true});}
  const wrap=root.querySelector('.table-scroll');if(wrap)wrap.scrollLeft=left;
 }
 for(const filter of root.querySelectorAll('[data-column-filter]'))filter.setAttribute('aria-expanded',String(state.columnMenu?.column===filter.dataset.columnFilter));
 paintColumnFilter();markSelected();tableSizing.layout();
 $('prev').onclick=()=>{state.page--;navigate(listPath('/done'));};$('next').onclick=()=>{state.page++;navigate(listPath('/done'));};
}
function toggleDoneGoal(key) {
 if(state.doneOpen.has(key))state.doneOpen.delete(key);else state.doneOpen.add(key);
 paintDone();
}
function goalFold(g) {return state.goalFolds.get(V.goalKey(g)) ?? ['done','closed'].includes(g.status);}
function goalRows(id) {
 const item=state.goalTasks.get(id);
 return item && (item.done || item.snapshot===state.snapshot)?item:null;
}
async function readGoalTasks(id) {
 if(state.goalBusy.has(id))return;
 const snapshot=state.snapshot, serial=state.serial;
 state.goalBusy.add(id);
 try {
  const [project,goal]=id.split('/');
  const data=await get(sourcePath('/api/goal/'+encodeURIComponent(goal),project));
  if(serial!==state.serial)return;
  if(!state.goalFolds.get(id) || data.status==='done')state.goalTasks.set(id,{done:data.status==='done',snapshot,rows:data.tasks.map(t=>({...t,goal,project}))});
 }catch(error){
  if(error.cancelled || serial!==state.serial)return;
  fail(error);
  if(!state.goalFolds.get(id))state.goalTasks.set(id,{done:false,snapshot,rows:[],error:true});
 }finally{
  state.goalBusy.delete(id);
  if(screen==='tasks' && state.boardView==='goals')goalBoard();
 }
}
function focusExecution(root,key) {
 const button=[...root.querySelectorAll('[data-execution-key]')].find(b=>b.dataset.executionKey===key);
 const target=button?.disabled?(button.closest('tr')||root):button;
 if(target){if(target===root)target.tabIndex=-1;target.focus({preventScroll:true});}
}
function boardFocus(root,selectors) {
 const focused=document.activeElement;
 if(root.contains(focused) && focused?.dataset.executionKey)return {command:focused.dataset.executionKey};
 if(!root.contains(focused) || !focused.matches(selectors))return null;
 return {task:focused.dataset.task,group:focused.dataset.goalGroup,goal:focused.closest('[data-graph-goal]')?.dataset.graphGoal};
}
function focusBoard(root,focus,selectors) {
 if(!focus)return;
 if(focus.command){focusExecution(root,focus.command);return;}
 const target=[...root.querySelectorAll(selectors)].find(el=>(focus.task?el.dataset.task===focus.task:el.dataset.goalGroup===focus.group) && el.closest('[data-graph-goal]')?.dataset.graphGoal===focus.goal);
 target?.focus({preventScroll:true});
}
