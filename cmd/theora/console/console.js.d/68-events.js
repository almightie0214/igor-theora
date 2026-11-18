const tableSizing=T.bindSizing(document);
// The frame's capture listener has already set the mark when this listener updates the row hint.
document.addEventListener('click',event=>{
 const sort=event.target.closest?.('[data-sort]'), table=sort?.closest?.('[data-table]');
 if(table?.dataset.table==='accounts')accountOrderHint(table);
 if(table?.dataset.table==='roles')roleOrderHint();
},true);
document.addEventListener('click',event=>{
 const read=event.target.closest?.('.read-expand');
 if(read && (read.matches('.account-status') || window.matchMedia('(width < 689px)').matches) && V.readExpansion(read,event))return;
 const column=event.target.closest?.('[data-column-filter]');
 if(column){openColumnFilter(column);return;}
 const option=event.target.closest?.('[data-column-value]');
 if(option){toggleColumnValue(option.dataset.columnValue);state.columnMenu.focus.focus();return;}
 if(event.target.closest?.('[data-column-clear]')){columnOrder().filters[state.columnMenu.column].clear();paintColumnFilter();refreshColumnRows();state.columnMenu.focus.focus();return;}
 if(state.columnMenu && !state.columnMenu.root.contains(event.target))closeColumnFilter();
 const copy=event.target.closest?.('.source-copy');
 if(copy){event.preventDefault();const text=copy.parentElement?.querySelector('.source-text')?.textContent||'';navigator.clipboard?.writeText(text).catch(fail);return;}
 if(state.dragged){state.dragged=false;event.preventDefault();return;}
 const link=event.target.closest('a[href]');
 if(link && state.snapshot && !event.defaultPrevented && event.button===0 && !event.ctrlKey && !event.shiftKey && !event.metaKey && !event.altKey && !link.hasAttribute('target') && !link.hasAttribute('download')) {
  const url=new URL(link.href,location.href);
  if(url.origin===location.origin && (!url.search || taskRunLink(url) || ['/tasks','/done','/decisions','/projects','/usage','/usage-view'].includes(url.pathname) || url.pathname.startsWith('/task/') || url.pathname.startsWith('/design')) && !url.hash && consolePath(url.pathname)) {
   if(link.dataset.designGoal){link.closest('dialog')?.close();state.projectOpen=true;state.projectTab='goals';state.projectDetail=link.dataset.source||currentProject();}
   event.preventDefault();navigate(url.pathname+url.search).then(()=>{if(link.dataset.designGoal)document.getElementById('project-goal-'+link.dataset.designGoal)?.scrollIntoView({block:'center'});}).catch(fail);return;
  }
 }
 if(!event.target.closest('.model-pick,.model-panel')){closeMenus();if(state.editPanel && !event.target.closest('[data-model-edit]'))closeModelPanel();}
 const pick=event.target.closest('[data-pick]');if(pick){pickModel(pick);return;}
 const move=event.target.closest('[data-move]');if(move){if(!move.disabled)editRole('role-'+move.dataset.move,move);return;}
 const menuButton=event.target.closest('.model-name');if(menuButton){toggleMenu(menuButton);return;}
 const fold=event.target.closest('[data-role-fold]');
 if(fold){
  const name=fold.dataset.roleFold;
  if(state.roleFolds.has(name))state.roleFolds.delete(name);else state.roleFolds.add(name);
  fold.setAttribute('aria-expanded',String(!state.roleFolds.has(name)));
  fold.setAttribute('aria-label',V.roleName(name)+' '+(state.roleFolds.has(name)?t('펼치기'):t('접기')));
  for(const row of roleRowsOf(name))row.hidden=state.roleFolds.has(name);
  if(!state.roleFolds.has(name))bindRoleRows();
  fold.focus({preventScroll:true});return;
 }
 if(event.target.closest('[data-role-add]')){editRole('role-add',event.target.closest('[data-role-add]'));return;}
 const editCell=event.target.closest('[data-model-edit]');if(editCell){openModelPanel(editCell);return;}
 if(event.target.closest('[data-models-used]')){state.modelsUsedOnly=!state.modelsUsedOnly;const button=event.target.closest('[data-models-used]');button.setAttribute('aria-pressed',String(state.modelsUsedOnly));filterModels();return;}
 const fast=event.target.closest('.fast-toggle');if(fast){toggleFast(fast);return;}
 const priorityToggle=event.target.closest('[data-priority-panel]');if(priorityToggle){togglePriorityPanel();return;}
 const priorityGoal=event.target.closest('[data-priority-toggle]');if(priorityGoal){togglePriorityGoal(priorityGoal);return;}
 if(event.target.closest('[data-page-back]')){closeProjectPanel();return;}
 if(event.target.closest('[data-page-expand]')){$('page-detail').classList.toggle('expanded');sizePanels();return;}
 if(event.target.closest('[data-page-close]')){closeProjectPanel();return;}
 const goalLink=event.target.closest('[data-goal-open]');if(goalLink){state.detailTab='goal';openTask(goalLink.dataset.goalOpen);return;}
 const project=event.target.closest('[data-project]');if(project){openProjectPanel(project);return;}
 const projectTab=event.target.closest('[data-project-tab]');if(projectTab){
  state.projectTab=projectTab.dataset.projectTab;
  if(state.projectTab==='goals')retryProjectHeads(state.projectDetail||currentProject());
  paintPagePanel();return;
 }
 
 const doneGoal=event.target.closest('[data-done-goal]');if(doneGoal){toggleDoneGoal(doneGoal.dataset.doneGoal);return;}
 const sort=event.target.closest('[data-sort]');
 if(sort){
  if(T.tableDef(sort.closest('[data-table]')?.dataset.table)?.dom)return;
  const col=sort.dataset.sort;
  if(screen==='decisions'){state.decisionList.order=T.nextOrder(state.decisionList.order,col,'decisions');paintDecisionList();return;}
  if(screen==='tasks'){state.tableOrders[boardScreen()]=T.nextOrder(boardOrder(),col,boardScreen());board();return;}
  state.tableOrders.done=T.nextOrder(state.tableOrders.done,col,'done');state.page=1;state.doneFocus=['sort',col];home=listPath('/done');address(state.selected?taskAddress(state.selected):home);view(++state.serial).catch(fail);return;
 }
 const doneView=event.target.closest('[data-done-view]');
 if(doneView){state.doneView=doneView.dataset.doneView;state.page=1;navigate(listPath('/done'));return;}
 const boardView=event.target.closest('[data-board-view]');
 if(boardView){state.boardView=boardView.dataset.boardView;remember('boardView',state.boardView);navigate(listPath());return;}
 const projectToggle=event.target.closest('[data-board-project-groups]');
 if(projectToggle){state.boardProjectGroups=!state.boardProjectGroups;remember('boardProjectGroups',state.boardProjectGroups?'on':'off');board();return;}
 const projectGroup=event.target.closest('[data-project-group]');if(projectGroup){toggleProjectGroup(projectGroup.dataset.projectGroup);return;}
 const goalGroup=event.target.closest('[data-goal-group]');if(goalGroup){toggleGoalGroup(goalGroup.dataset.goalGroup);return;}
 const chip=event.target.closest('[data-running-chip]');if(chip){state.runningChip=state.runningChip===chip.dataset.runningChip?'':chip.dataset.runningChip;board();return;}
 const group=event.target.closest('[data-group]');if(group){const key=group.dataset.group;if(state.boardStatusFolds.has(key))state.boardStatusFolds.delete(key);else state.boardStatusFolds.add(key);board();return;}
 const clear=event.target.closest('[data-clear-filter]');if(clear){event.preventDefault();if(screen==='usage'){usageClear();return;}if(screen==='decisions'){clearDecisionFilters();return;}$('search').value='';state.query='';state.runningChip='';for(const order of Object.values(state.tableOrders))for(const values of Object.values(order.filters))values.clear();state.page=1;navigate(listPath());return;}
 const action=event.target.closest('[data-action]');if(action){if(!action.disabled&&!action.hasAttribute('disabled'))writeAction(action);return;}
 const task=event.target.closest('[data-task]');if(task&&!link){if(task.matches('tr[data-task],.graph-node'))toggleTaskDetail(task);else openTask(task.dataset.source?task.dataset.source+'/'+task.dataset.task:task.dataset.task);return;}
 if(event.target.closest('[data-graph-goal]')){state.graphPick=null;paintGraphSelection();}
 const compare=event.target.closest('tr[data-compare]');if(compare){state.pageFocus={compare:compare.dataset.compare};navigate('/compare/report/'+compare.dataset.compare).catch(fail);return;}
 const quota=event.target.closest('[data-quota]');if(quota&&!event.target.closest('a')){state.quota=quota.dataset.quota;remember('quota',state.quota);quotas();return;}

});
document.addEventListener('keydown',event=>{
 if(event.defaultPrevented)return;
 const read=event.target.closest?.('.read-expand');
 if(read && (read.matches('.account-status') || window.matchMedia('(width < 689px)').matches) && V.readExpansion(read,event))return;
 const menu=state.columnMenu;
 if(menu && event.key==='Escape'){event.preventDefault();closeColumnFilter();return;}
 if(state.editPanel && event.key==='Escape' && state.editPanel.root.contains(event.target)){event.preventDefault();closeModelPanel();return;}
 if(menu && event.target===menu.focus && ['ArrowDown','ArrowUp','Enter',' '].includes(event.key)) {
  if(menu.input && event.key===' ' && menu.index<0)return;
  event.preventDefault();
  if(event.key==='ArrowDown'||event.key==='ArrowUp'){menu.index=Math.max(0,Math.min(menu.options.length-1,menu.index+(event.key==='ArrowDown'?1:-1)));paintColumnFilter();}
  else if(menu.options[menu.index])toggleColumnValue(menu.options[menu.index][0]);
  return;
 }
 menuKey(event);
 const dialog=document.querySelector('dialog[open]');
 if(event.key==='Escape' && dialog && !event.defaultPrevented){
  event.preventDefault();
  const cancel=new Event('cancel',{cancelable:true});
  if(dialog.dispatchEvent(cancel)){const opener=dialog.returnFocus;setTimeout(()=>{dialog.close();returnFocus(opener);},0);}
  return;
 }
 if(event.key==='Escape' && !event.defaultPrevented && !$('inbox').hidden){
  showInbox(false);$('bell').focus();event.preventDefault();return;
 }
 if(event.key==='Escape' && dragPointer){finishDrag(true);return;}
 if(event.key==='Escape' && state.graphPick){state.graphPick=null;paintGraphSelection();}
 if(['Enter',' '].includes(event.key) && event.target.matches('.graph-node[data-task]')) {
  event.preventDefault();if(event.key==='Enter')toggleTaskDetail(event.target);else selectGraphNode(event.target);
 }
 const doneGoal=event.target.closest('[data-done-goal]');
 if(['Enter',' '].includes(event.key) && doneGoal){event.preventDefault();toggleDoneGoal(doneGoal.dataset.doneGoal);}
 if(event.key==='Enter'&&event.target.matches('tr[data-task]'))toggleTaskDetail(event.target);
 if(['Enter',' '].includes(event.key)&&event.target.matches('tr[data-project],[data-quota],tr[data-compare]')){event.preventDefault();event.target.click();}
 const row=event.target.closest?.('.provider-table tr[data-account]');
 if(row && event.altKey && ['ArrowUp','ArrowDown'].includes(event.key) && !state.dragging) {
  event.preventDefault();
  if(!accountOrderable(row.closest('table')))return;
  const up=event.key==='ArrowUp', other=up?row.previousElementSibling:row.nextElementSibling;
  if(other?.matches('tr[data-account]')){row.parentElement.insertBefore(up?row:other,up?other:row);accountDropped({entry:row,list:row.parentElement},true);}
  return;
 }
 const roleRow=event.target.closest?.('tr[data-role-row]');
 if(roleRow && event.altKey && ['ArrowUp','ArrowDown'].includes(event.key) && !state.dragging) {
  event.preventDefault();
  if(!roleOrderable())return;
  const body=roleRow.closest('tbody[data-role]'), name=body.dataset.role;
  const at=Number(roleRow.dataset.roleRow), next=at+(event.key==='ArrowUp'?-1:1), count=roleArray(name).length;
  if(next<0||next>=count)return;
  roleEdit(name,entries=>{[entries[at],entries[next]]=[entries[next],entries[at]]});
  roleRowsOf(name)[next]?.querySelector('.model-name')?.focus({preventScroll:true});
 }
});
$('search').oninput=()=>{state.query=$('search').value;state.page=1;const serial=++state.serial;home=listPath();address(state.selected?taskAddress(state.selected,new URL(location.href).searchParams.get('decision')||''):home,'replace');view(serial).catch(fail);};
$('project-filter').onchange=()=>{closeColumnFilter();resetTables();state.project=$('project-filter').value;state.page=1;if(screen==='decisions'){state.query='';$('search').value='';}navigate(listPath());};
