Object.assign(state,{settingsTab:'',settingsLinkPick:false,settingsDrawnNode:null,settingsDrawn:[],cacheSerial:0,judgeModelsRequest:null});
function applyJudgeDraft(judge,sent=null) {
 judge.saved_monthly_usd_cap??=judge.monthly_usd_cap;
 const draft=state.saveDrafts.get('judge-cap');
 if(draft&&draft!==sent)judge.monthly_usd_cap=draft.monthly_usd_cap;
}
function applySettingsDrafts(data) {
 if(data.judge)applyJudgeDraft(data.judge);
 for(const [kind,mark] of state.saveMarks)if(!state.saveDrafts.has(kind)&&['invalid','error'].includes(mark.phase))state.saveMarks.delete(kind);
 for(const [kind,payload] of state.saveDrafts){
  if(kind==='models')data.models_shown=payload.shown;
  if(kind==='retro')Object.assign(data.retro,payload.retro);
  if(kind==='limits'){data.limits={...data.limits,max_parallel_tasks:payload.max_parallel_tasks,compaction_percent:payload.compaction_percent,human_wait:payload.human_wait,max_fix_rounds:payload.max_fix_rounds};data.tools={...data.tools,run_idle_timeout:payload.run_idle_timeout};}
  if(kind==='cache')data.cache={chat_minutes:payload.chat_minutes};
  if(kind==='judge')data.judge={...data.judge,enabled:payload.enabled};
  if(kind==='judge-settings')Object.assign(data.judge,payload);
  if(kind==='retrieval')data.retrieval={...payload};
  if(kind.startsWith('credits:')){
   if(data.accounts.some(a=>a.key===payload.account))data.credits={...data.credits,[payload.account]:payload.allow};
   else{state.saveDrafts.delete(kind);state.saveMarks.delete(kind);}
  }
 }
}
// Only a successful writer can connect these baselines; a settings read may include an external edit.
function linkSettingsRevision(before,after,sent=null) {
 if(!before||!after)return;
 for(const id of ['judge-settings','judge-cap','retrieval-settings']){
  const form=$(id);if(form?.dataset.revision===before)form.dataset.revision=after;
 }
 for(const draft of state.saveDrafts.values())if(draft!==sent&&draft.revision===before)draft.revision=after;
 if(state.settings.revision===before)state.settings.revision=after;
}
function paintSettingsNav() {
 const toggle=document.querySelector('[data-settings-nav]'),nav=toggle?.closest('.settings-nav');
 if(!toggle||!nav)return;
 const open=!!state.settingsNav;
 toggle.setAttribute('aria-expanded',String(open));
 nav.classList.toggle('nav-open',open);
 toggle.querySelector('.chevron')?.classList.toggle('folded',!open);
 if(state.settingsLinkPick){state.settingsLinkPick=false;toggle.focus({preventScroll:true});}
}
document.addEventListener('click',event=>{
 const toggle=event.target.closest('[data-settings-nav]');
 if(toggle){state.settingsNav=!state.settingsNav;paintSettingsNav();return;}
 if(event.target.closest('.settings-nav a')){if(state.settingsNav)state.settingsLinkPick=true;state.settingsNav=false;}
});
document.addEventListener('keydown',event=>{
 if(event.key!=='Escape' || !state.settingsNav)return;
 // Only the disclosure itself gives up Escape; a palette or dialog opened from it closes first.
 if(!event.target.closest?.('.settings-nav'))return;
 event.preventDefault();state.settingsNav=false;paintSettingsNav();
 document.querySelector('[data-settings-nav]')?.focus({preventScroll:true});
});
// A reply that replaced an explicit-save form would resurrect a removed folder or a typed name, so it is withheld while the live form differs (§18.9).
// The compaction range also keeps its live node until change hands the edit to the auto-save draft.
const settingsFormField='#compaction-percent,#assistant-name,#assistant-threshold,#assistant-folders [data-assistant-folder],#assistant-folder-new,#assistant-rule-kind,#assistant-rule-outside,#assistant-rule-action,#assistant-rule-target,#assistant-rule-tool,#mcp-pat,#mcp-name,#mcp-command,#mcp-url,#mcp-token,#mcp-tools,#judge-key-input,#google-key-input,#judge-mode,#judge-url,#judge-model,#judge-chat-model,#retrieval-method,#retrieval-provider,#retrieval-model,#retrieval-url';
// The rule server's options arrive after the form is drawn, so only the person's own fields are read.
function settingsFormValues(root) {
 const out=[];
 for(const node of root.querySelectorAll(settingsFormField)){
  out.push(node.tagName==='INPUT' && (node.getAttribute('type')||'').toLowerCase()==='range'?String(node.dataset.current??''):String(node.value??''));
 }
 for(const node of root.querySelectorAll('#assistant-mode input'))out.push(node.checked?'1':'');
 return out;
}
function settingsFormDirty(tab) {
 const live=document.querySelector('#content .settings-body');
 if(!live || live.dataset.settingsTab!==tab)return false;
 if(state.settingsDrawnNode!==live){rememberSettingsForm(tab);return false;}
 return JSON.stringify(settingsFormValues(live))!==JSON.stringify(state.settingsDrawn);
}
function rememberSettingsForm(tab) {
 const live=document.querySelector('#content .settings-body');
 state.settingsDrawnNode=live?.dataset.settingsTab===tab?live:null;
 state.settingsDrawn=state.settingsDrawnNode?settingsFormValues(live):[];
}
function paintSettings(data,force=false) {
 const requested=route?.split('/')[2]||'accounts';
 const tab=V.settingsMenus.some(([key])=>key===requested)?requested:'accounts';
 if(tab==='gestures'){
  if(!$('gesture-settings')){
   $('content').innerHTML=V.settings({gestures:gesturePreferences.read()},tab);
   if(gesturePreferences.readError)$('gesture-read-error').textContent=t('제스처 설정을 읽지 못해 기본값을 사용합니다.');
  }
  paintSettingsNav();paintSaveMarks();return;
 }
 if(tab==='theme'&&$('theme-editor'))return;
 // A full redraw replaces the table the panel sits over, so the panel goes with it: nothing to return to.
 closeModelPanel(false);
 const layout=V.settings({...data,limits:{...data.limits,run_idle_timeout:data.tools?.run_idle_timeout},roles:readRoles(),windowEdits:Object.fromEntries(state.windowEdits),effortEdits:Object.fromEntries(state.effortEdits),modelsSearch:state.modelsSearch,modelsUsedOnly:state.modelsUsedOnly,modelsOpen:state.modelsOpen,newModels:state.newModels,modelsBusy:state.modelsBusy,roleFolds:state.roleFolds,roleEdited:state.roleEdited,cacheReport:state.cacheReport},tab);
 if(!force && settingsFormDirty(tab)){paintJudgeStatus(data.judge);accountQuotas();paintSettingsNav();return;}
 keepFocus($('content'),()=>{$('content').innerHTML=layout;});
 for(const id of ['judge-settings','judge-cap','retrieval-settings'])if($(id))$(id).dataset.revision=data.revision;
 rememberSettingsForm(tab);
 paintSettingsNav();
 if(tab==='theme'){const theme=currentTheme(savedTheme),body=document.querySelector('.settings-body');body.innerHTML=Th.settingsTheme(theme);themePaint=Th.bind(body,theme,selectTheme,(message,kind='success')=>toast(message,kind));return;}
 accountQuotas();
 if(tab==='roles'){filterModels();bindRoleRows();}
 bindAssistantSettings();
 // The binder's own writes (threshold step, rule server list) belong to the drawn form, not to an edit.
 rememberSettingsForm(tab);
 syncRoleCards();paintSaveMarks();
 tableSizing.layout();
 loadSettingsModels();
 loadJudgeModels();
 loadCache();
 loadMCP();
}
// Saved key availability is observable even while an independent form edit blocks replacement.
function paintJudgeStatus(judge) {
 if(!judge||!$('judge-state'))return;
 $('judge-state').innerHTML=V.judgeState(judge);
 if($('retrieval-google-key'))$('retrieval-google-key').textContent=judge.google_key?t('키 있음'):t('키 없음');
 for(const [id,service] of [['judge-key-status','typesafe'],['google-key-status','google']]){
  const box=$(id);
  if(box)keepFocus(box,()=>{box.innerHTML=V.judgeKeyStatus(judge,service);});
 }
}
function bindRoleRows() {
 for(const row of document.querySelectorAll('tr[data-role-row]'))roleEffort(row);
 roleOrderHint();
}
async function loadCache() {
 if(route!=='/settings/execution')return;
 if(!document.querySelector('[data-cache-report]'))return;
 if(state.cacheLoaded)return;
 const serial=++state.cacheSerial;
 const current=()=>serial===state.cacheSerial && route==='/settings/execution';
 state.cacheLoaded=true;
 try {
  const report=await get('/api/settings/cache');
  if(!current())return;
  state.cacheReport=report;
 }catch(error) {
  if(error.cancelled || !current())return;
  state.cacheReport={error:error.message};
 }
 const box=document.querySelector('[data-cache-report]');
 if(box){
  keepFocus(box,()=>{
   box.innerHTML=V.cacheReport(state.cacheReport);
   tableSizing.layout();
  });
 }
}
async function loadJudgeModels() {
 const form=$('judge-settings'),mode=$('judge-mode'),select=$('judge-chat-model'),note=$('judge-model-note');
 if(!form||!mode||mode.value!=='chat'||!select||!note)return;
 const active=()=>form.isConnected && $('judge-settings')===form && mode.value==='chat';
 const fill=()=>{
  if(!active())return;
  const current=select.value;
  select.innerHTML=V.judgeModels(state.models,state.settings.accounts,current);select.value=current;
  note.textContent=t('연결된 계정의 모델만 고를 수 있습니다.');
 };
 if(state.models){fill();return;}
 note.textContent=t('목록 받는 중…');
 try {
  state.judgeModelsRequest??=get('/api/settings/models');
  state.models=await state.judgeModelsRequest;state.modelsRequested=true;state.settings.models=state.models;
  fill();
 }catch(error){if(!error.cancelled&&active())note.textContent=error.message;}
 finally{state.judgeModelsRequest=null;}
}
function judgeModeFields() {
 const mode=$('judge-mode').value;
 for(const node of document.querySelectorAll('[data-judge-mode]'))node.hidden=node.dataset.judgeMode!==mode;
 loadJudgeModels();
}
function rememberJudgeForm(id='judge-settings') {
 const form=$(id),body=state.settingsDrawnNode;
 if(!form||body!==form.closest('.settings-body'))return;
 const values=settingsFormValues(body);
 [...body.querySelectorAll(settingsFormField)].forEach((node,i)=>{if(form.contains(node))state.settingsDrawn[i]=values[i];});
}
async function cancelRankingSettings(kind) {
 const id=kind==='retrieval'?'retrieval-settings':'judge-settings';
 const form=$(id),before=JSON.stringify(settingsFormValues(form)),revision=form.dataset.revision;
 const settings=state.settings,settingsRevision=settings.revision,serial=state.settingsSerial;
 const data=await get('/api/settings');
 if($(id)!==form||JSON.stringify(settingsFormValues(form))!==before||form.dataset.revision!==revision||state.settings!==settings||state.settings.revision!==settingsRevision||state.settingsSerial!==serial)return;
 // Accept one full snapshot and invalidate reads that began before this cancel.
 state.settingsSerial++;
 state.saveDrafts.delete(kind);state.saveQueue.delete(kind);state.saveMarks.delete(kind);
 data.savedModels=data.models;applySettingsDrafts(data);state.settings=data;
 if(state.models)data.models=state.models;
 form.dataset.revision=data.revision;
 if(kind==='retrieval'){
  const r=data.retrieval;
  $('retrieval-method').value=r.method;$('retrieval-provider').value=r.provider||'gemini';
  $('retrieval-model').value=r.model||($('retrieval-provider').value==='gemini'?'gemini-embedding-001':'');$('retrieval-url').value=r.url||'';
  retrievalFields();paintJudgeStatus(data.judge);paintSaveMarks();$('retrieval-method').focus({preventScroll:true});rememberJudgeForm(id);return;
 }
 const j=data.judge;
 $('judge-mode').value=j.mode;$('judge-url').value=j.url;$('judge-model').value=j.mode==='local'?j.model:'';
 const select=$('judge-chat-model');select.dataset.current=j.mode==='chat'?j.provider+':'+j.model:'';
 select.innerHTML=V.judgeModels(state.models,state.settings.accounts,select.dataset.current);select.value=select.dataset.current;
 const cap=$('judge-cap'),draft=state.saveDrafts.get('judge-cap');
 if(cap){cap.dataset.revision=draft?.revision||data.revision;if(!draft)$('judge-monthly-cap').value=j.monthly_usd_cap;}
 $('judge-state').innerHTML=V.judgeState(j);judgeModeFields();paintSaveMarks();$('judge-mode').focus({preventScroll:true});
 rememberJudgeForm();
}
onAction('judge-settings-cancel',()=>cancelRankingSettings('judge-settings'));
onAction('retrieval-cancel',()=>cancelRankingSettings('retrieval'));
onAction('retrieval-save',()=>{autosave('retrieval');rememberJudgeForm('retrieval-settings');});
function retrievalFields() {
 $('retrieval-embedding').hidden=$('retrieval-method').value!=='embedding';
 $('retrieval-local').hidden=$('retrieval-provider').value!=='local';
 $('retrieval-google-key').hidden=$('retrieval-provider').value!=='gemini';
}
document.addEventListener('change',event=>{if(['retrieval-method','retrieval-provider'].includes(event.target.id))retrievalFields();});
onAction('judge-settings-save', ()=>{autosave('judge-settings');rememberJudgeForm();});
document.addEventListener('change',event=>{if(event.target.id==='judge-mode')judgeModeFields();});
onAction('settings-retry', async button=>{autosave(button.dataset.kind);clearTimeout(state.saveTimer);state.saveTimer=null;await flushSettings();});
for(const [name, accepted] of [['settings-confirm-ok',true],['settings-confirm-cancel',false]])
 onAction(name, ()=>$('settings-confirm')?.close(accepted?'ok':''));

