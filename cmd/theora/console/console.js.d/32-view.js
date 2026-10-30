Object.assign(state,{settingsBusy:false});
async function routeDetail() {
 if(!routeTask || location.pathname!=='/task/'+routeTask)return;
 const key=(state.source||currentProject())+'/'+routeTask;
 if(state.selected!==key || state.runFocus)await openTask(key,false);
 else if(detailAddress!==addressKey) {
  detailAddress=addressKey;
  if(!state.task){await openTask(key,false);return;}
  decisionTabAddress();
  await refreshTask(state.serial);if(state.detailTab==='goal')await loadGoal();await loadLog();
  for(const line of $('detail-log').querySelectorAll('.event[aria-expanded="true"]'))showEventBody(line);
 }
}
async function view(serial,redraw=false) {
 if(!state.snapshot)return;
 // Let cancelled owners release busy flags before the new screen reads.
 await Promise.allSettled(retiredReads);if(serial!==state.serial)return;
 if(!state.projects.length){const data=await get('/api/projects');if(serial!==state.serial)return;state.projects=data.projects;}
 browseHeader();
 await screenByName(screen)?.draw?.(serial,redraw);
}
async function doneScreen(serial) {
 const order=doneQuery(), query=new URLSearchParams({project:state.project,q:state.query,view:state.doneView,sort:order.sort,dir:order.dir,page:String(state.page)});
 for(const value of state.tableOrders.done.filters.goal.keys())query.append('goal',value);
 const data=await get('/api/project-done?'+query);
 if (serial!==state.serial) return;
 state.projects=data.projects;state.browse=data;browseHeader(data);syncPolling();doneTools();
 if(state.doneReveal){state.doneOpen.add((state.source||currentProject())+'/'+routeTask.split('/')[0]);state.doneReveal=false;}
 paintDone();await routeDetail();
}
async function settingsScreen(serial,redraw) {
 if(route==='/settings/gestures'){paintSettings({});return;}
  if(route==='/settings/theme'){if(redraw||!document.querySelector('#theme-editor'))paintSettings(state.settings||{});return;}
 if (state.settings && !state.settingsDirty && !state.loginPending && route==='/settings/notify' && !redraw) {
  const data=await get('/api/settings');
  if(serial!==state.serial)return;
  updateRetroStatus(data.retro);
  state.settingsDirty=false;
  return;
 }
 if (!state.settings || state.settingsDirty || state.loginPending) {
  // A row drag keeps its rows until its end re-reads the file.
  if(state.settingsBusy || state.dragging)return;
  if(state.saveBusy || state.saveQueue.size)return;
  state.settingsBusy=true;
  const settingsSerial=state.settingsSerial;
  try {
   const data=await get('/api/settings?profiles=1');
   if(settingsSerial!==state.settingsSerial)return;
   if(state.dragging){state.settingsDirty=true;return;}
   if(state.loginPending && loginDone(data)){state.loginPending=null;closeToast('login');}
   data.savedModels=data.models;
   applySettingsDrafts(data);
   state.settings=data;
   if(state.models)state.settings.models=state.models;
   if(screen==='settings')paintSettings(data);
   state.settingsDirty=false;
  } finally {
   state.settingsBusy=false;
   if(settingsSerial!==state.settingsSerial || (state.loginPending && serial!==state.serial))refresh();
  }
 } else if(redraw) {
  paintSettings(state.settings);
 }
}

