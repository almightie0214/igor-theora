Object.assign(state,{settingsTab:'',settingsLinkPick:false,settingsDrawnNode:null,settingsDrawn:[],cacheDays:'7',cacheSerial:0});
function applySettingsDrafts(data) {
 for(const [kind,mark] of state.saveMarks)if(!state.saveDrafts.has(kind)&&['invalid','error'].includes(mark.phase))state.saveMarks.delete(kind);
 for(const [kind,payload] of state.saveDrafts){
  if(kind==='models')data.models_shown=payload.shown;
  if(kind==='retro')Object.assign(data.retro,payload.retro);
  if(kind==='limits')data.limits={max_parallel_tasks:payload.max_parallel_tasks};
  if(kind==='cache')data.cache={claude_ttl:payload.claude_ttl};
  if(kind==='judge')data.judge={...data.judge,enabled:payload.enabled};
  if(kind.startsWith('credits:')){
   if(data.accounts.some(a=>a.key===payload.account))data.credits={...data.credits,[payload.account]:payload.allow};
   else{state.saveDrafts.delete(kind);state.saveMarks.delete(kind);}
  }
 }
}
// The narrow menu is a disclosure that names the current tab; paint keeps the stored open state (§18.9).
function paintSettingsNav() {
 const toggle=document.querySelector('[data-settings-nav]'),nav=toggle?.closest('.settings-nav');
 if(!toggle||!nav)return;
 const open=!!state.settingsNav;
 toggle.setAttribute('aria-expanded',String(open));
 nav.classList.toggle('nav-open',open);
 toggle.querySelector('.chevron')?.classList.toggle('folded',!open);
 // A picked menu closes and gives the reading position back to the control that held it.
 if(state.settingsLinkPick){state.settingsLinkPick=false;toggle.focus({preventScroll:true});}
}
// Opening or closing the menu only changes the nav: it never rebuilds the form or saves (§18.9).
document.addEventListener('click',event=>{
 const toggle=event.target.closest('[data-settings-nav]');
 if(toggle){state.settingsNav=!state.settingsNav;paintSettingsNav();return;}
 // Only the open disclosure can be picked from, so only then does its trigger take the focus back.
 if(event.target.closest('.settings-nav a')){if(state.settingsNav)state.settingsLinkPick=true;state.settingsNav=false;}
});
document.addEventListener('keydown',event=>{
 if(event.key!=='Escape' || !state.settingsNav)return;
 // Only the disclosure itself gives up Escape; a palette or dialog opened from it closes first.
 if(!event.target.closest?.('.settings-nav'))return;
 event.preventDefault();state.settingsNav=false;paintSettingsNav();
 document.querySelector('[data-settings-nav]')?.focus({preventScroll:true});
});
// An explicit-save form's unsaved edit is what the person changed since it was drawn: a folder row they
// removed, a name they typed. A settings reply replacing that body would resurrect the old value, so the
// reply is compared with the live form and withheld while they differ (§18.9). Auto-saved kinds keep
// their own drafts and are not compared here; a control the reply would draw identically is not an edit.
const settingsFormField='#assistant-name,#assistant-threshold,#assistant-folders [data-assistant-folder],#assistant-folder-new,#assistant-rule-kind,#assistant-rule-outside,#assistant-rule-action,#assistant-rule-target,#assistant-rule-tool,#mcp-name,#mcp-command,#mcp-url,#mcp-token,#telegram-token,#judge-key-input';
// The rule server's options arrive after the form is drawn, so only the person's own fields are read.
function settingsFormValues(root) {
 const out=[];
 for(const node of root.querySelectorAll(settingsFormField)){
  // A range records the chosen step in its data, not in the input's position default (§5.9).
  out.push(node.tagName==='INPUT' && (node.getAttribute('type')||'').toLowerCase()==='range'?String(node.dataset.current??''):String(node.value??''));
 }
 // The mode radios carry their choice in `checked`.
 for(const node of root.querySelectorAll('#assistant-mode input'))out.push(node.checked?'1':'');
 return out;
}
// The baseline is what the currently shown body was drawn with, so a reply whose own value differs is not
// treated as an edit while a person's change is (§18.9). Another redraw of the tab makes that body its own
// baseline, because a freshly drawn form holds no edit yet.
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
 const layout=V.settings({...data,roles:readRoles(),windowEdits:Object.fromEntries(state.windowEdits),effortEdits:Object.fromEntries(state.effortEdits),modelsSearch:state.modelsSearch,modelsUsedOnly:state.modelsUsedOnly,newModels:state.newModels,modelsBusy:state.modelsBusy,roleFolds:state.roleFolds,roleEdited:state.roleEdited,cacheDays:state.cacheDays,cacheReport:state.cacheReport},tab);
 // The reply still lands in state.settings; the body keeps the edit until the form's own save or a tab move.
 if(!force && settingsFormDirty(tab)){accountQuotas();paintSettingsNav();return;}
 $('content').innerHTML=layout;
 rememberSettingsForm(tab);
 paintSettingsNav();
 if(tab==='theme'){const theme=currentTheme(savedTheme),body=document.querySelector('.settings-body');body.innerHTML=Th.settingsTheme(theme);themePaint=Th.bind(body,theme,selectTheme,(message,kind='success')=>toast(message,kind));return;}
 accountQuotas();
 // A freshly drawn table still honours this page's search and 쓰는 모델만 state.
 if(tab==='roles'){filterModels();bindRoleRows();}
 bindAssistantSettings();
 // The binder's own writes (threshold step, rule server list) belong to the drawn form, not to an edit.
 rememberSettingsForm(tab);
 syncRoleCards();paintSaveMarks();
 // A newly drawn table only carries stored widths; fit the columns to the current area.
 tableSizing.layout();
 loadSettingsModels();
 loadBudget();
 loadCache();
 loadMCP();
}
// A freshly drawn roles table binds each step slider in place.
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
// The cache table reads the store only when the tab opens or the period changes.
// Each read owns a generation: a late reply, success or failure, applies only
// while it is still the newest read for the current period.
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
  // A failed read stays a visible error instead of a zero-filled table.
  state.cacheLoaded=null;state.cacheReport={error:error.message};
 }
 const box=document.querySelector('[data-cache-report]');
 if(box)box.innerHTML=V.cacheReport(state.cacheReport);
}
// A changed period abandons the reads in flight so their replies cannot paint.
function cacheDaysChanged(value) {
 state.cacheDays=value;state.cacheLoaded=null;state.cacheReport=null;state.cacheSerial++;
}
onAction('settings-retry', async button=>{autosave(button.dataset.kind);clearTimeout(state.saveTimer);state.saveTimer=null;await flushSettings();});
for(const [name, accepted] of [['settings-confirm-ok',true],['settings-confirm-cancel',false]])
 onAction(name, ()=>$('settings-confirm')?.close(accepted?'ok':''));

