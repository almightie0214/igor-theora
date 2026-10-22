Object.assign(state,{settingsBusy:false});
async function routeDetail() {
 if(!routeTask || location.pathname!=='/task/'+routeTask)return;
 const key=(state.source||currentProject())+'/'+routeTask;
 if(state.selected!==key || state.runFocus)await openTask(key,false);
 else if(detailAddress!==addressKey) {
  detailAddress=addressKey;
  if(!state.task){await openTask(key,false);return;}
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
 if(tableSizing.active){state.tablePending=true;return;}
 if(state.doneReveal){state.doneOpen.add((state.source||currentProject())+'/'+routeTask.split('/')[0]);state.doneReveal=false;}
 paintDone();await routeDetail();
}
async function usageScreen(serial) {
 const by=state.usage;
 const data=await get('/api/usage?by='+by);
 if (serial!==state.serial) return;
 if (by!==state.usage) return;
 $('page-tools').innerHTML=`<nav class="segments" aria-label="사용량 분류">${[['goal','Goal별','layers'],['stage','역할별','users'],['model','모델별','cpu']].map(([k,v,icon])=>`<button data-usage="${k}" class="${by===k?'active':''}">${V.icons[icon]}${v}</button>`).join('')}</nav>`;
  $('page-summary').textContent=V.usageSummary(data.total);
  $('content').innerHTML=V.usage(data,state.snapshot.goals,by)+V.judgeUsage(data.judge);paintPagePanel();
}
async function settingsScreen(serial,redraw) {
  if(route==='/settings/theme'){if(redraw||!document.querySelector('#theme-editor'))paintSettings(state.settings||{});return;}
 if (state.settings && !state.settingsDirty && !state.loginPending && route==='/settings/notify' && !redraw) {
  const data=await get('/api/settings');
  if(serial!==state.serial)return;
  state.settings.telegram=data.telegram;updateRetroStatus(data.retro);
  $('telegram-state').innerHTML=V.telegramState(data.telegram);
  state.settingsDirty=false;
  return;
 }
 if (!state.settings || state.settingsDirty || state.loginPending) {
  // Snapshot wakes neither cancel this read nor start another model query.
  // Never replace the rows under a drag or a column gesture; their end re-reads the file.
  if(state.settingsBusy || state.dragging)return;
  if(tableSizing.active){state.settingsDirty=true;state.tablePending=true;return;}
  if(state.saveBusy || state.saveQueue.size)return;
  state.settingsBusy=true;
  const settingsSerial=state.settingsSerial;
  try {
   const data=await get('/api/settings?profiles=1');
   if(settingsSerial!==state.settingsSerial)return;
   // A drag that began while this read was in flight keeps its rows; the read is redone after the drop.
   if(state.dragging){state.settingsDirty=true;return;}
   // A column gesture in flight also keeps its table; the gesture's end re-reads it.
   if(tableSizing.active){state.settingsDirty=true;state.tablePending=true;return;}
   if(state.loginPending && loginDone(data)){state.loginPending=null;closeToast('login');}
   data.savedModels=data.models;
   applySettingsDrafts(data);
   state.settings=data;
   if(state.models)state.settings.models=state.models;
   if(screen==='settings')paintSettings(data);
   state.settingsDirty=false;
  } finally {
   state.settingsBusy=false;
   // Keep explicit writes and a login-completion wake that arrived mid-read.
   if(settingsSerial!==state.settingsSerial || (state.loginPending && serial!==state.serial))refresh();
  }
 } else if(redraw) {
  // A redraw also waits for a column gesture; its end callback paints the same state again.
  if(tableSizing.active)state.tablePending=true;else paintSettings(state.settings);
 }
}

