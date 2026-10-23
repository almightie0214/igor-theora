Object.assign(state,{settingsTab:'',settingsLinkPick:false,settingsDrawnNode:null,settingsDrawn:[],cacheDays:'7',cacheSerial:0});
function applySettingsDrafts(data) {
 for(const [kind,mark] of state.saveMarks)if(!state.saveDrafts.has(kind)&&['invalid','error'].includes(mark.phase))state.saveMarks.delete(kind);
 for(const [kind,payload] of state.saveDrafts){
  if(kind==='models')data.models_shown=payload.shown;
  if(kind==='retro')Object.assign(data.retro,payload.retro);
  if(kind==='limits')data.limits={max_parallel_tasks:payload.max_parallel_tasks,compaction_percent:payload.compaction_percent};
  if(kind==='cache')data.cache={keep_alive:{...payload.keep_alive}};
  if(kind==='judge')data.judge={...data.judge,enabled:payload.enabled};
  if(kind.startsWith('credits:')){
   if(data.accounts.some(a=>a.key===payload.account))data.credits={...data.credits,[payload.account]:payload.allow};
   else{state.saveDrafts.delete(kind);state.saveMarks.delete(kind);}
  }
 }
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
const settingsFormField='#compaction-percent,#assistant-name,#assistant-threshold,#assistant-folders [data-assistant-folder],#assistant-folder-new,#assistant-rule-kind,#assistant-rule-outside,#assistant-rule-action,#assistant-rule-target,#assistant-rule-tool,#mcp-name,#mcp-command,#mcp-url,#mcp-token,#telegram-token,#judge-key-input';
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
 const tab=route?.split('/')[2]||'accounts';
 if(tab==='theme'&&$('theme-editor'))return;
 // A full redraw replaces the table the panel sits over, so the panel goes with it: nothing to return to.
 closeModelPanel(false);
 const layout=V.settings({...data,roles:readRoles(),windowEdits:Object.fromEntries(state.windowEdits),effortEdits:Object.fromEntries(state.effortEdits),modelsSearch:state.modelsSearch,modelsUsedOnly:state.modelsUsedOnly,modelsOpen:state.modelsOpen,newModels:state.newModels,modelsBusy:state.modelsBusy,roleFolds:state.roleFolds,roleEdited:state.roleEdited,cacheDays:state.cacheDays,cacheReport:state.cacheReport},tab);
 if(!force && settingsFormDirty(tab)){accountQuotas();paintSettingsNav();return;}
 $('content').innerHTML=layout;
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
 loadBudget();
 loadCache();
 loadMCP();
}
function bindRoleRows() {
 for(const row of document.querySelectorAll('tr[data-role-row]'))roleEffort(row);
 roleOrderHint();
}
async function loadBudget() {
 if(route!=='/settings/execution')return;
 const card=document.querySelector('.budget-card');
 try {
  const budget=await get('/api/settings/budget');
  if(route!=='/settings/execution' || card!==document.querySelector('.budget-card'))return;
  card.outerHTML=V.budgetCard(budget);
 }catch(error){if(card===document.querySelector('.budget-card'))fail(error);}
}
async function loadCache() {
 if(route!=='/settings/execution')return;
 if(!document.querySelector('[data-cache-report]'))return;
 const days=state.cacheDays||'7';
 if(state.cacheLoaded===days)return;
 const serial=++state.cacheSerial;
 const current=()=>serial===state.cacheSerial && route==='/settings/execution' && state.cacheDays===days;
 state.cacheLoaded=days;
 try {
  const report=await get('/api/settings/cache?days='+days);
  if(!current())return;
  state.cacheReport=report;
 }catch(error) {
  if(error.cancelled || !current())return;
  state.cacheLoaded=null;state.cacheReport={error:error.message};
 }
 const box=document.querySelector('[data-cache-report]');
 if(box)box.innerHTML=V.cacheReport(state.cacheReport);
}
function cacheDaysChanged(value) {
 state.cacheDays=value;state.cacheLoaded=null;state.cacheReport=null;state.cacheSerial++;
}
onAction('settings-retry', async button=>{autosave(button.dataset.kind);clearTimeout(state.saveTimer);state.saveTimer=null;await flushSettings();});
for(const [name, accepted] of [['settings-confirm-ok',true],['settings-confirm-cancel',false]])
 onAction(name, ()=>$('settings-confirm')?.close(accepted?'ok':''));

