// The six role arrays as the screen would save them: local edits, inherited parents, else the file (§18.9).
Object.assign(state,{saveRequest:null});
function readRoles() {
 return Object.fromEntries(V.roleTableOrder.map(name=>[name,roleArray(name)]));
}
function settingsPayload(kind) {
 if(kind.startsWith('role:')){const role=kind.slice(5);return {role,before:state.saveDrafts.get(kind)?.before||state.settings.roles[role]||[],entries:roleArray(role).map(r=>({...r}))};}
 if(kind==='retro')return {retro:{every:state.settings.retro.every,at:state.settings.retro.at}};
 if(kind==='limits')return {max_parallel_tasks:Number($('max-parallel-tasks').value)};
 if(kind==='cache')return {claude_ttl:document.querySelector('[data-cache]:checked')?.value||state.settings.cache?.claude_ttl||'1h'};
 if(kind==='judge')return {enabled:document.querySelector('[data-judge-enabled]').getAttribute('aria-pressed')==='true'};
 if(kind.startsWith('credits:'))return {account:kind.slice(8),allow:document.querySelector(`[data-credits="${CSS.escape(kind.slice(8))}"]`).getAttribute('aria-pressed')==='true'};
 const shown=[...(state.settings.models_shown||[])],capabilities={};
 const used=V.configuredModels(readRoles());
 const addModel=key=>{
  const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
  const live=state.settings.models[provider]?.find(m=>m.id===id),stored=state.settings.savedModels?.[provider]?.find(m=>m.id===id);
  const given=!!live && !live.capability_lookup_failed && state.settings.models.status?.[provider]?.ok!==false;
  const windowEdit=state.windowEdits.get(key), effortEdit=state.effortEdits.get(key);
  if(!given && !stored && windowEdit===undefined && effortEdit===undefined)return;
  // A provided value wins, then the typed one, then the saved one; the table value is display only (§18.9).
  const providerTokens=given?Number(live?.provider_tokens||0):0, meta=given?live:stored;
  const window=providerTokens>0?providerTokens:windowEdit!==undefined?windowEdit:Number(stored?.context_tokens||0);
  // The provider's list wins, then the typed one, then the saved one; the table value is display only (§18.9).
  const efforts=given && Array.isArray(live?.reasoning_efforts) ? live.reasoning_efforts : effortEdit!==undefined ? effortEdit : Array.isArray(stored?.reasoning_efforts) ? stored.reasoning_efforts : null;
  capabilities[key]={context_tokens:window,reasoning_efforts:efforts,service_tiers:meta?.service_tiers??null};
 };
 for(const key of shown)addModel(key);
 // A window or strength typed for a role model outside the selection joins `shown`.
 for(const key of new Set([...state.windowEdits.keys(),...state.effortEdits.keys()]))if(!shown.includes(key)&&used.has(key)){shown.push(key);addModel(key);}
 return {shown,capabilities};
}
function keepInvalidSettings(kind) {
 state.saveQueue.delete(kind);
 const payload=settingsPayload(kind);
 if(kind==='limits')payload.max_parallel_tasks=$('max-parallel-tasks').value;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);applySettingsDrafts(state.settings);
 state.settingsSerial++;
 if(!state.saveQueue.size){clearTimeout(state.saveTimer);state.saveTimer=null;}
}
function autosave(kind) {
 if(kind.startsWith('role:')&&!validRoles(kind.slice(5))){keepInvalidSettings(kind);saveMark(kind,'invalid');return;}
 if(kind==='limits'&&!$('max-parallel-tasks').validity.valid){keepInvalidSettings(kind);settingsError(kind,'병렬 수는 1~16 정수입니다.');return;}
 if(kind==='retro'&&![...document.querySelectorAll('[data-retro]')].every(input=>input.validity.valid)){keepInvalidSettings(kind);settingsError(kind,'빈도와 시각을 확인하세요.');return;}
 clearTimeout(state.saveTimer);state.saveTimer=null;
 const payload=settingsPayload(kind);state.settingsSerial++;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);
 if(kind==='retro')Object.assign(state.settings.retro,payload.retro);
 if(kind==='limits')state.settings.limits={max_parallel_tasks:payload.max_parallel_tasks};
 if(kind==='cache')state.settings.cache={claude_ttl:payload.claude_ttl};
 if(kind==='judge')state.settings.judge={...state.settings.judge,enabled:payload.enabled};
 if(kind.startsWith('credits:'))state.settings.credits={...state.settings.credits,[payload.account]:payload.allow};
 state.saveQueue.add(kind);saveMark(kind,'pending');
 if(state.dragging)return;
 state.saveTimer=setTimeout(()=>{state.saveTimer=null;flushSettings();},500);
}
// A role may be saved with every entry chosen; an optional role is valid only while switched off.
function validRoles(name) {
 const entries=roleArray(name);
 return entries.length?entries.every(r=>!!r.model):V.offRoles.includes(name);
}
async function flushSettings() {
 if(state.saveBusy)return state.saveRequest;
 if(state.dragging || !state.saveQueue.size)return;
 state.saveBusy=true;
 state.saveRequest=saveSettingsQueue();
 return state.saveRequest;
}
async function saveSettingsQueue() {
 try {
  while(state.saveQueue.size && !state.saveTimer && !state.dragging)await sendSettings();
 }finally{state.saveBusy=false;}
}
async function sendSettings() {
 const kind=state.saveQueue.values().next().value;
 state.saveQueue.delete(kind);
 if(kind.startsWith('role:')&&!validRoles(kind.slice(5))){keepInvalidSettings(kind);saveMark(kind,'invalid');return;}
 const payload=state.saveDrafts.get(kind);
 if(['retro','models'].includes(kind)&&!payload.revision)payload.revision=state.settings.revision;
 // The array this request carries is recorded as sent, so a late error names a row of it (§18.9).
 if(kind.startsWith('role:'))state.saveMarks.set(kind,{...state.saveMarks.get(kind),sent:payload.entries.map(r=>({...r}))});
 saveMark(kind,'saving');
 try {
  const path=kind.startsWith('role:')?'/settings/roles':kind==='judge'?'/judge/enabled':kind.startsWith('credits:')?'/provider/credits':'/settings/'+kind;
  const result=await post(path,['retro','models'].includes(kind)?{revision:state.settings.revision,...payload}:payload);
  if(result.status===200) {
   const beforeRoles=state.settings.roles;
   if(result.revision)state.settings.revision=result.revision;
   if(kind==='models'){
    const beforeSaved=state.settings.savedModels;
    state.settings.savedModels=Object.fromEntries(V.providers().map(p=>p.id).map(provider=>[provider,payload.shown.filter(key=>key.startsWith(provider+':')).map(key=>({id:key.slice(provider.length+1),...payload.capabilities[key]}))]));
    // Only this save's own values stop being pending; a newer selection or edit stays.
    for(const [key,value] of state.windowEdits)if(payload.shown.includes(key)&&payload.capabilities[key]?.context_tokens===value)state.windowEdits.delete(key);
    for(const [key,value] of state.effortEdits)if(payload.shown.includes(key)&&JSON.stringify(payload.capabilities[key]?.reasoning_efforts)===JSON.stringify(value))state.effortEdits.delete(key);
    state.settings.models_shown=(state.saveDrafts.get('models')||payload).shown;
    // A role row shows these stored abilities, so the roles whose values changed are drawn again from
    // the accepted ones; an untouched role keeps its rows, focus and open menu (§18.9).
    paintRoleCapabilities(beforeSaved,state.settings.savedModels);
    paintShownModels();
   }
   if(['limits','cache'].includes(kind))state.settings.revision=(await get('/api/settings')).revision;
   const newer=state.saveDrafts.get(kind);
   if(result.revision&&payload.revision&&newer&&newer!==payload&&newer.revision===payload.revision)newer.revision=result.revision;
   if(kind.startsWith('role:')) {
    if(newer&&newer!==payload&&JSON.stringify(newer.before)===JSON.stringify(payload.before))newer.before=payload.entries;
    for(const [key,draft] of state.saveDrafts)if(key.startsWith('role:')&&key!==kind)draft.before=result.roles[draft.role];
    state.settings.roles=result.roles;state.settings.roles_inherited=result.roles_inherited;
    // The accepted array replaces this role's local edit only if no newer edit arrived meanwhile.
    if(!newer||JSON.stringify(newer.entries)===JSON.stringify(payload.entries))state.roleArrays.delete(payload.role);
   }
   if(state.saveDrafts.get(kind)===payload){state.saveDrafts.delete(kind);saveMark(kind,'saved');}
   if(kind.startsWith('role:')){syncRoleCards(beforeRoles,payload.role);fillModelChoices();paintSaveMarks();}
   if(kind.startsWith('credits:'))accountQuotas();
   if(kind==='retro')updateRetroStatus((await get('/api/settings')).retro);
  } else if(result.status===409) {
   // A conflict discards local role edits so the file's arrays are drawn again.
   state.saveDrafts.clear();state.saveMarks.clear();state.roleArrays.clear();state.roleEdited.clear();
   clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();
   finishDrag(true,true);
   state.settingsSerial++;
   const data=await get('/api/settings?profiles=1');
   finishDrag(true,true);
   clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();
   data.savedModels=data.models;
   state.settings=data;
   // Stored capabilities stay in savedModels; rows stay the provider lookup, whose windows keep winning (§18.9).
   if(state.models)data.models=state.models;
   // A column gesture in flight keeps its table; the end callback reads the file again.
   if(screen==='settings' && tableSizing.active){state.settingsDirty=true;state.tablePending=true;}
   else if(screen==='settings')paintSettings(data,true);
   toast('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다','info');
  } else if(result.status===400)settingsError(kind,result.error||result.message);
  else throw new Error(result.error||result.message||String(result.status));
 } catch(error) {if(!error.cancelled)settingsError(kind,error.message);}
}
function saveMark(kind,phase,error='',row=null) {
 state.saveMarks.set(kind,{...state.saveMarks.get(kind),phase,error,row});paintSaveMarks();
}
function paintSaveMarks() {
 for(const node of document.querySelectorAll('[data-save]')) {
  const kind=node.dataset.save, mark=state.saveMarks.get(kind);if(!mark)continue;
  const {phase,error}=mark, saving=phase==='pending'||phase==='saving';
  // Only saving shows a mark; a saved setting clears it and no '저장됨' is written (UI 표준 §5.7).
  node.innerHTML=saving?V.icons.spinner:'';
  const label=saving?'저장 중':'';
  node.setAttribute('aria-label',label);node.title=label;
  const retry=()=>V.smallButton('다시 시도',`data-action="settings-retry" data-kind="${V.esc(kind)}"`);
  // A role has one mark in its head; a failure sits in the row the server named, and only while
  // the role's array is still the one that save carried. Otherwise the head's mark carries it (§18.9).
  if(kind.startsWith('role:')){
   const named=phase==='error'?mark.row:null, head=phase==='error'&&!Number.isInteger(named);
   if(head)node.innerHTML=V.esc(error)+retry();
   for(const row of node.closest('tbody[data-role]')?.querySelectorAll('tr[data-role-row]')||[]){
    const hit=Number.isInteger(named)&&Number(row.dataset.roleRow)===named;
    row.classList.toggle('save-failed',hit);
    const message=row.querySelector('.model-error');
    if(message)message.innerHTML=hit?V.esc(error)+retry():'';
   }
   continue;
  }
  const box=node.closest('.settings-section,.account-actions');
  box?.classList.toggle('save-failed',phase==='error');
  const message=box?.querySelector('.model-error');
  if(message)message.innerHTML=V.esc(error)+(error?retry():'');
 }
}
function settingsError(kind,message) {
 const match=String(message).match(/roles\.(\w+)\[(\d+)\]/);
 // The server's index names an entry of the array that was sent; it names a row of this screen only
 // while the role's array is still that one, else only the role's save mark carries it (§18.9).
 const sent=match&&state.saveMarks.get(kind)?.sent;
 const same=match&&Array.isArray(sent)&&JSON.stringify(sent)===JSON.stringify(roleArray(match[1]));
 saveMark(kind,'error',message||'저장하지 못했습니다. 다시 시도하세요.',same?Number(match[2]):null);
 if(kind==='retro'){const node=document.querySelector('#retro-card .model-error');if(node)node.innerHTML=V.esc(message)+V.smallButton('다시 시도',`data-action="settings-retry" data-kind="${V.esc(kind)}"`);}
}
// A window edit is confirmed as it is typed, so a repaint and a plain focus move both keep it.
function windowEdit(input) {
 // An unfinished number ("-", "1e") has an empty value and validity.badInput: it is not a blank.
 if(input.validity?.badInput)return;
 const value=Number(input.value||0);
 if(!Number.isInteger(value)||value<0)return;
 state.windowEdits.set(input.dataset.window,value);
 autosave('models');
}
// A strength list is edited together: the panel's boxes say which levels this model accepts.
function effortEdit(input) {
 const levels=V.effortOrder.filter(level=>document.querySelector(`[data-effort="${CSS.escape(input.dataset.effort)}"][data-level="${level}"]`)?.checked);
 state.effortEdits.set(input.dataset.effort,levels);
 autosave('models');
}
document.addEventListener('change',event=>{
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-cache]')){autosave('cache');return;}
 if(event.target.matches('[data-cache-days]')){cacheDaysChanged(event.target.value);paintSettings(state.settings);return;}
 if(event.target.matches('[data-effort]')){effortEdit(event.target);return;}
 if(!event.target.matches('[data-shown]'))return;
 // The row order and the search state stay as they are; only the pick set changes.
 const picked=event.target.dataset.shown, box=event.target.closest('tr[data-key]');
 const next=new Set(state.settings.models_shown||[]);
 if(event.target.checked)next.add(picked);else next.delete(picked);
 state.settings.models_shown=[...next];
 if(box)box.dataset.used=String(event.target.checked);
 fillModelChoices();autosave('models');
});
document.addEventListener('input',event=>{
 if(state.columnMenu && event.target===state.columnMenu.input){state.columnMenu.index=-1;paintColumnFilter();return;}
 // Typing is also an edit: it survives a repaint and needs no later change event.
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-models-search]')){state.modelsSearch=event.target.value;filterModels();return;}
 if(event.target.id==='max-parallel-tasks')autosave('limits');
});
document.addEventListener('click',event=>{
 const input=event.target.closest('[data-credits],[data-judge-enabled]');if(!input)return;
 input.setAttribute('aria-pressed',String(input.getAttribute('aria-pressed')!=='true'));
 autosave(input.matches('[data-credits]')?'credits:'+input.dataset.credits:'judge');
});
async function post(path,data,source='',form=false,signal=null) {
 const origin=addressKey;
 try {
 const response=await fetch(source?sourcePath(path,source):path,{method:'POST',keepalive:path.startsWith('/settings/'),...(signal?{signal}:{}),headers:{'Content-Type':form?'application/x-www-form-urlencoded':'application/json'},body:form?new URLSearchParams(data):JSON.stringify(data)});
 const text=await response.text();
 let result;try{result=JSON.parse(text);}catch{result={message:text};}
 if(!response.ok && !path.startsWith('/settings/') && !path.startsWith('/design/'))throw new Error(result.error||result.message||String(response.status));
 return {...result,status:response.status};
 }catch(error){if(signal?.aborted)throw Object.assign(new Error('요청 취소'),{cancelled:true});throw Object.assign(error,{address:origin});}
}
