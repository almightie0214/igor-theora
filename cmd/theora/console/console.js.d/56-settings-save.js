Object.assign(state,{saveRequest:null});
function readRoles() {
 return Object.fromEntries(V.roleTableOrder.map(name=>[name,roleArray(name)]));
}
function settingsPayload(kind) {
 if(kind==='gestures')return gesturePreferences.read();
 if(kind.startsWith('role:')){const role=kind.slice(5);return {role,before:state.saveDrafts.get(kind)?.before||state.settings.roles[role]||[],entries:roleArray(role).map(r=>({...r}))};}
 if(kind==='retro')return {retro:{every:state.settings.retro.every,at:state.settings.retro.at}};
 if(kind==='limits')return {max_parallel_tasks:Number($('max-parallel-tasks').value),compaction_percent:Number($('compaction-percent').dataset.current),run_idle_timeout:$('run-idle-timeout').value,human_wait:$('human-wait').value,max_fix_rounds:Number($('max-fix-rounds').value),revision:state.settings.revision};
 if(kind==='cache')return {chat_minutes:Number($('chat-minutes').value),revision:state.settings.revision};
 if(kind==='judge')return {enabled:document.querySelector('[data-judge-enabled]').getAttribute('aria-pressed')==='true'};
 if(kind==='judge-cap')return {monthly_usd_cap:Number($('judge-monthly-cap').value),revision:$('judge-cap').dataset.revision};
 if(kind==='retrieval'){
  const method=$('retrieval-method').value,provider=$('retrieval-provider').value;
  return {method,...(method==='embedding'?{provider,model:$('retrieval-model').value.trim(),...(provider==='local'?{url:$('retrieval-url').value.trim()}:{})}:{}),revision:$('retrieval-settings').dataset.revision};
 }
 if(kind==='judge-settings'){
  const mode=$('judge-mode').value, key=$('judge-chat-model').value, colon=key.indexOf(':');
  return {mode,...(mode==='local'?{url:$('judge-url').value.trim(),model:$('judge-model').value.trim()}:mode==='chat'?{provider:key.slice(0,colon),model:key.slice(colon+1)}:{}),revision:$('judge-settings').dataset.revision};
 }
 if(kind.startsWith('credits:'))return {account:kind.slice(8),allow:document.querySelector(`[data-credits="${CSS.escape(kind.slice(8))}"]`).getAttribute('aria-pressed')==='true'};
 const shown=[...(state.settings.models_shown||[])],capabilities={};
 const used=V.configuredModels(readRoles());
 const addModel=key=>{
  const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
  const live=state.settings.models[provider]?.find(m=>m.id===id),stored=state.settings.savedModels?.[provider]?.find(m=>m.id===id);
  const windowEdit=state.windowEdits.get(key), effortEdit=state.effortEdits.get(key);
  const {given,window,efforts,tiers}=V.modelAbility(live,state.settings.models.status?.[provider],stored,windowEdit,effortEdit);
  if(!given && !stored && windowEdit===undefined && effortEdit===undefined)return;
  capabilities[key]={context_tokens:window,reasoning_efforts:efforts,service_tiers:tiers};
 };
 for(const key of shown)addModel(key);
 for(const key of new Set([...state.windowEdits.keys(),...state.effortEdits.keys()]))if(!shown.includes(key)&&used.has(key)){shown.push(key);addModel(key);}
 return {shown,capabilities};
}
function keepInvalidSettings(kind) {
 state.saveQueue.delete(kind);
 const payload=settingsPayload(kind);
 if(kind==='limits'){payload.max_parallel_tasks=$('max-parallel-tasks').value;payload.max_fix_rounds=$('max-fix-rounds').value;}
 if(kind==='judge-cap')payload.monthly_usd_cap=$('judge-monthly-cap').value;
 if(kind==='cache')payload.chat_minutes=$('chat-minutes').value;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);applySettingsDrafts(state.settings);
 state.settingsSerial++;
 if(!state.saveQueue.size){clearTimeout(state.saveTimer);state.saveTimer=null;}
}
function autosave(kind) {
 if(kind.startsWith('role:')&&!validRoles(kind.slice(5))){keepInvalidSettings(kind);saveMark(kind,'invalid');return;}
 if(kind==='limits'&&!$('max-parallel-tasks').validity.valid){keepInvalidSettings(kind);settingsError(kind,t('병렬 수는 1~16 정수입니다.'));return;}
 if(kind==='limits'&&!$('max-fix-rounds').validity.valid){keepInvalidSettings(kind);settingsError(kind,t('수정 round 수는 양의 정수여야 합니다.'));return;}
 if(kind==='judge-cap'&&(!$('judge-monthly-cap').validity.valid||!Number.isFinite(Number($('judge-monthly-cap').value)))){keepInvalidSettings(kind);settingsError(kind,t('월 상한은 0 이상의 유한한 금액이어야 합니다.'));return;}
 if(kind==='cache'&&!$('chat-minutes').validity.valid){keepInvalidSettings(kind);settingsError(kind,t('대화 캐시 유지 시간은 1~60 정수입니다.'));return;}
 if(kind==='retro'&&![...document.querySelectorAll('[data-retro]')].every(input=>input.validity.valid)){keepInvalidSettings(kind);settingsError(kind,t('빈도와 시각을 확인하세요.'));return;}
 clearTimeout(state.saveTimer);state.saveTimer=null;
 const payload=settingsPayload(kind);state.settingsSerial++;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);
 if(kind==='retro')Object.assign(state.settings.retro,payload.retro);
 if(kind==='limits'){state.settings.limits={...state.settings.limits,max_parallel_tasks:payload.max_parallel_tasks,compaction_percent:payload.compaction_percent,human_wait:payload.human_wait,max_fix_rounds:payload.max_fix_rounds};state.settings.tools={...state.settings.tools,run_idle_timeout:payload.run_idle_timeout};}
 if(kind==='cache')state.settings.cache={chat_minutes:payload.chat_minutes};
 if(kind==='judge')state.settings.judge={...state.settings.judge,enabled:payload.enabled};
 if(kind==='judge-cap')state.settings.judge={...state.settings.judge,monthly_usd_cap:payload.monthly_usd_cap};
 if(kind.startsWith('credits:'))state.settings.credits={...state.settings.credits,[payload.account]:payload.allow};
 state.saveQueue.add(kind);saveMark(kind,'pending');
 if(state.dragging)return;
 state.saveTimer=setTimeout(()=>{state.saveTimer=null;flushSettings();},500);
}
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
 if(kind==='gestures'){saveGestureSettings();return;}
 const payload=state.saveDrafts.get(kind);
 if(['retro','models'].includes(kind)&&!payload.revision)payload.revision=state.settings.revision;
 if(kind==='judge-cap'){
  const prior=state.settings.judge.saved_monthly_usd_cap,next=payload.monthly_usd_cap;
  if(prior>0&&(next===0||next>prior)){
   const title=t('월 상한 변경'),note=t('PC 전체 Jev 월 상한을 {0}에서 {1}(으)로 바꿀까요? 비용이 늘어날 수 있습니다.', '$'+prior,next===0?t('무제한'):'$'+next);
   if(!await askSetting($('judge-monthly-cap')||document.activeElement,{title,note})){saveMark(kind,'invalid');return;}
   if(state.saveDrafts.get(kind)!==payload)return;
  }
 }
 if(kind.startsWith('role:'))state.saveMarks.set(kind,{...state.saveMarks.get(kind),sent:payload.entries.map(r=>({...r}))});
 saveMark(kind,'saving');
 try {
  const path=kind.startsWith('role:')?'/settings/roles':kind==='retrieval'?'/retrieval/save':kind==='judge-settings'?'/judge/settings':kind==='judge-cap'?'/judge/cap':kind==='judge'?'/judge/enabled':kind.startsWith('credits:')?'/provider/credits':'/settings/'+kind;
  const result=await post(path,['retro','models'].includes(kind)?{revision:state.settings.revision,...payload}:payload);
  if(result.status===200) {
   const beforeRoles=state.settings.roles;
   const previous=result.previous_revision,form=$(kind==='retrieval'?'retrieval-settings':'judge-settings'),sameForm=form?.dataset.revision===previous,sameSettings=state.settings.revision===previous;
   const snapshotCurrent=!result.snapshot_revision||result.snapshot_revision===result.revision;
   linkSettingsRevision(previous,result.revision,payload);
   if(!snapshotCurrent)state.settingsDirty=true;
   const judge=result.judge||(kind==='judge'?(await get('/api/settings')).judge:null);
   if(judge&&snapshotCurrent){
    const current=!['judge-settings','judge-cap','retrieval'].includes(kind)||sameSettings;
    if(current){state.settings.judge={...judge};applyJudgeDraft(state.settings.judge,payload);}
    if((!['judge-settings','judge-cap','retrieval'].includes(kind)||sameForm)&&$('judge-state'))paintJudgeStatus(judge);
   }
   if(result.retrieval&&snapshotCurrent&&sameSettings){
    const draft=state.saveDrafts.get('retrieval');
    state.settings.retrieval={...(draft&&draft!==payload?draft:result.retrieval)};
   }
   if(kind==='models'){
    const beforeSaved=state.settings.savedModels;
    state.settings.savedModels=Object.fromEntries(V.providers().map(p=>p.id).map(provider=>[provider,payload.shown.filter(key=>key.startsWith(provider+':')).map(key=>({id:key.slice(provider.length+1),...payload.capabilities[key]}))]));
    for(const [key,value] of state.windowEdits)if(payload.shown.includes(key)&&payload.capabilities[key]?.context_tokens===value)state.windowEdits.delete(key);
    for(const [key,value] of state.effortEdits)if(payload.shown.includes(key)&&JSON.stringify(payload.capabilities[key]?.reasoning_efforts)===JSON.stringify(value))state.effortEdits.delete(key);
    state.settings.models_shown=(state.saveDrafts.get('models')||payload).shown;
    paintRoleCapabilities(beforeSaved,state.settings.savedModels);
    paintShownModels();
   }
   const newer=state.saveDrafts.get(kind);
   if(kind.startsWith('role:')&&snapshotCurrent) {
    if(newer&&newer!==payload&&JSON.stringify(newer.before)===JSON.stringify(payload.before))newer.before=payload.entries;
    for(const [key,draft] of state.saveDrafts)if(key.startsWith('role:')&&key!==kind)draft.before=result.roles[draft.role];
    state.settings.roles=result.roles;state.settings.roles_inherited=result.roles_inherited;
    if(!newer||JSON.stringify(newer.entries)===JSON.stringify(payload.entries))state.roleArrays.delete(payload.role);
   }
   if(state.saveDrafts.get(kind)===payload){state.saveDrafts.delete(kind);saveMark(kind,'saved');}
   if(kind.startsWith('role:')){syncRoleCards(beforeRoles,payload.role);fillModelChoices();paintSaveMarks();}
   if(kind.startsWith('credits:'))accountQuotas();
   if(kind==='retro')updateRetroStatus((await get('/api/settings')).retro);
  } else if(result.status===409) {
   for(const map of [state.saveDrafts,state.saveMarks,state.saveQueue])for(const key of map.keys())if(key!=='gestures')map.delete(key);
   state.roleArrays.clear();state.roleEdited.clear();
   clearTimeout(state.saveTimer);state.saveTimer=null;
   finishDrag(true,true);
   state.settingsSerial++;
   const data=await get('/api/settings?profiles=1');
   finishDrag(true,true);
   clearTimeout(state.saveTimer);state.saveTimer=null;for(const key of state.saveQueue)if(key!=='gestures')state.saveQueue.delete(key);
   data.savedModels=data.models;applySettingsDrafts(data);
   state.settings=data;
   if(state.models)data.models=state.models;
   if(screen==='settings')paintSettings(data,true);
   toast(t('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다'),'info');
  } else if(result.status===400)settingsError(kind,result.error||result.message);
  else throw new Error(result.error||result.message||String(result.status));
 } catch(error) {if(!error.cancelled)settingsError(kind,error.message);}
}
function saveMark(kind,phase,error='',row=null) {
 state.saveMarks.set(kind,{...state.saveMarks.get(kind),phase,error,row});paintSaveMarks();
}
function paintSaveMarks() {
 for(const node of document.querySelectorAll('[data-save]')) {
  const kind=node.dataset.save, mark=state.saveMarks.get(kind)||{phase:'',error:''};
  const {phase,error}=mark, saving=phase==='pending'||phase==='saving';
  node.innerHTML=saving?V.icons.spinner:'';
  const label=saving?t('저장 중'):'';
  node.setAttribute('aria-label',label);node.title=label;
  const retry=()=>V.smallButton(t('다시 시도'),`data-action="settings-retry" data-kind="${V.esc(kind)}"`);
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
 // The server's index names a row only while the role's array is still the one that was sent; otherwise only the save mark carries it (§18.9).
 const sent=match&&state.saveMarks.get(kind)?.sent;
 const same=match&&Array.isArray(sent)&&JSON.stringify(sent)===JSON.stringify(roleArray(match[1]));
 saveMark(kind,'error',message||t('저장하지 못했습니다. 다시 시도하세요.'),same?Number(match[2]):null);
 if(kind==='retro'){const node=document.querySelector('#retro-card .model-error');if(node)node.innerHTML=V.esc(message)+V.smallButton(t('다시 시도'),`data-action="settings-retry" data-kind="${V.esc(kind)}"`);}
}
function windowEdit(input) {
 // An unfinished number ("-", "1e") has an empty value and validity.badInput: it is not a blank.
 if(input.validity?.badInput)return;
 const value=Number(input.value||0);
 if(!Number.isInteger(value)||value<0)return;
 state.windowEdits.set(input.dataset.window,value);
 autosave('models');
}
function effortEdit(input) {
 const levels=V.effortOrder.filter(level=>document.querySelector(`[data-effort="${CSS.escape(input.dataset.effort)}"][data-level="${level}"]`)?.checked);
 state.effortEdits.set(input.dataset.effort,levels);
 autosave('models');
}
document.addEventListener('change',event=>{
 if(event.target.id==='compaction-percent'){autosave('limits');rememberSettingsForm('execution');return;}
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-effort]')){effortEdit(event.target);return;}
 if(!event.target.matches('[data-shown]'))return;
 const picked=event.target.dataset.shown, box=event.target.closest('tr[data-key]');
 const next=new Set(state.settings.models_shown||[]);
 if(event.target.checked)next.add(picked);else next.delete(picked);
 state.settings.models_shown=[...next];
 if(box)box.dataset.used=String(event.target.checked);
 fillModelChoices();autosave('models');
});
document.addEventListener('input',event=>{
 if(state.columnMenu && event.target===state.columnMenu.input){state.columnMenu.index=-1;paintColumnFilter();return;}
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-models-search]')){state.modelsSearch=event.target.value;filterModels();return;}
 if(event.target.id==='compaction-percent'){
  event.target.dataset.current=event.target.value;
  $('compaction-percent-value').textContent=event.target.value+'%';
 }
 if(['max-parallel-tasks','run-idle-timeout','human-wait','max-fix-rounds'].includes(event.target.id))autosave('limits');
 if(event.target.id==='chat-minutes')autosave('cache');
 if(event.target.id==='judge-monthly-cap')autosave('judge-cap');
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
 if(!response.ok && !path.startsWith('/settings/') && !['/judge/settings','/judge/cap','/retrieval/save'].includes(path) && !path.startsWith('/design/'))throw new Error(result.error||result.message||String(response.status));
 return {...result,status:response.status};
 }catch(error){if(signal?.aborted)throw Object.assign(new Error(t('요청 취소')),{cancelled:true});throw Object.assign(error,{address:origin});}
}
