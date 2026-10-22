Object.assign(state,{modelsRequested:false,modelsFocus:''});
async function loadSettingsModels(force=false) {
 if(route!=='/settings/roles'||state.modelsBusy||state.dragging||(!force&&state.modelsRequested))return;
 const saved=state.models, requested=state.modelsRequested;
 const previous=new Set(V.providerIDs().flatMap(p=>(state.models?.[p]||[]).map(m=>p+':'+m.id)));
 state.modelsRequested=true;state.modelsBusy=true;
 if(force)state.models=null;
 paintShownModels();
 try {
  const models=await get('/api/settings/models');
  state.newModels=force?new Set(V.providerIDs().flatMap(p=>(models[p]||[]).map(m=>p+':'+m.id)).filter(key=>!previous.has(key))):new Set();
  state.models=models;state.settings.models=models;
  fillModelChoices();
 } catch(error) {if(error.cancelled){state.models=saved;state.modelsRequested=requested;}else fail(error);}
 finally {state.modelsBusy=false;paintShownModels();}
}
function paintShownModels() {
 if(state.dragging){state.modelsPaint=true;return;}
 const card=$('models-card');
 if(!card)return;
 // The typed search with its caret and the focused control survive a repaint; typed values live in windowEdits·effortEdits.
 const focus=document.activeElement, inCard=card.contains(focus), search=card.querySelector('[data-models-search]');
 const caret=focus===search?[search.selectionStart,search.selectionEnd,search.selectionDirection]:null;
 // A control that is disabled or detached after this repaint hands its place to the next one.
 const mark=!inCard?'':focus.dataset.shown?`[data-shown="${CSS.escape(focus.dataset.shown)}"]`:focus.dataset.modelEdit?`[data-model-edit="${CSS.escape(focus.dataset.modelEdit)}"][data-edit-part="${focus.dataset.editPart}"]`:focus.matches('[data-models-search]')?'[data-models-search]':focus.matches('[data-models-used]')?'[data-models-used]':focus.dataset.action?`[data-action="${focus.dataset.action}"]`:'';
 const selector=mark||(focus===document.body||focus?.isConnected===false?state.modelsFocus||'':'');
 card.outerHTML=V.shownModelsCard(state.settings.models,state.settings.models_shown||[],readRoles(),Object.fromEntries(state.windowEdits),Object.fromEntries(state.effortEdits),state.settings.savedModels,state.newModels,state.modelsBusy,{search:state.modelsSearch,usedOnly:state.modelsUsedOnly});
 // The panel sits over the table; a repaint refreshes what it shows from the same drafts.
 paintModelPanel();
 paintSaveMarks();
 filterModels();
 const next=$('models-card'), target=selector?next.querySelector(selector):null;
 state.modelsFocus=target&&target.disabled?selector:'';
 if(target&&!target.disabled)target.focus({preventScroll:true});
 // A repaint keeps the whole caret, not only the text: someone editing mid-word resumes there (§5.7).
 const nextSearch=next.querySelector('[data-models-search]');
 if(caret&&nextSearch)nextSearch.setSelectionRange(caret[0],caret[1],caret[2]);
}
// The search narrows rows and hides a provider group it empties; 쓰는 모델만 keeps checked or role-used rows (§18.9).
function filterModels() {
 const card=$('models-card');
 if(!card)return;
 const text=state.modelsSearch.trim().toLowerCase();
 let left=0;
 for(const body of card.querySelectorAll('tbody[data-provider]')) {
  let visible=0;
  for(const row of body.querySelectorAll('tr[data-key]')) {
   const hit=(!text || row.dataset.key.toLowerCase().includes(text)) && (!state.modelsUsedOnly || row.dataset.used==='true');
   row.hidden=!hit;if(hit)visible++;
  }
  body.hidden=Boolean(text) && !visible;left+=visible;
 }
 const empty=card.querySelector('[data-models-empty]');
 if(empty)empty.hidden=!(text && !left);
}
// Every role menu is redrawn with the current selection set; the open menu keeps its focused option.
function fillModelChoices() {
 if(state.dragging){state.modelsPaint=true;return;}
 for(const row of document.querySelectorAll('tr[data-role-row]')) {
  const menu=row.querySelector('.model-menu'), focused=menu.contains(document.activeElement)?document.activeElement.dataset.pick:undefined;
  const name=row.closest('tbody[data-role]').dataset.role, count=roleArray(name).length;
  menu.innerHTML=V.modelMenu(name,row.dataset.model||'',state.settings.models,state.settings.models_shown||[],V.configuredModels(readRoles()),Number(row.dataset.roleRow),count);
  if(focused!==undefined)[...menu.querySelectorAll('[data-pick]')].find(option=>option.dataset.pick===focused)?.focus();
 }
 paintShownModels();
 // A redrawn menu loses the disabled moves a sorted table draws (§18.9).
 roleOrderHint();
}
// The edit panel is a top-layer popover over the models table: only the parts the provider did not give,
// with 측정 filling them like a person's own typing (§18.9).
function modelParts(key) {
 const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
 const live=state.settings.models[provider]?.find(m=>m.id===id),status=state.settings.models.status?.[provider];
 const given=!!live && !live.capability_lookup_failed && status?.ok!==false;
 const windowPart=!given || Number(live?.provider_tokens||0)===0;
 const effortPart=!given || !Array.isArray(live?.reasoning_efforts);
 return {provider,model:id,windowPart,effortPart};
}
function modelValues(key) {
 const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
 const live=state.settings.models[provider]?.find(m=>m.id===id),stored=state.settings.savedModels?.[provider]?.find(m=>m.id===id);
 const given=!!live && !live.capability_lookup_failed && state.settings.models.status?.[provider]?.ok!==false;
 const providerWindow=given?Number(live?.provider_tokens||0):0;
 const efforts=given && Array.isArray(live?.reasoning_efforts)?live.reasoning_efforts:state.effortEdits.get(key)??(Array.isArray(stored?.reasoning_efforts)?stored.reasoning_efforts:null);
 return {windowValue:providerWindow>0?providerWindow:state.windowEdits.get(key)??Number(stored?.context_tokens||0),placeholder:Number(live?.context_tokens||0),effortList:efforts||[]};
}
function paintModelPanel() {
 const edit=state.editPanel;
 if(!edit)return;
 // The panel keeps what a person is on: a repaint must not take the caret out of a half-typed number (§5.7).
 const focus=edit.root.contains?.(document.activeElement)?document.activeElement:null;
 const mark=!focus?'':focus.dataset.window?'[data-window]':focus.dataset.level?`[data-level="${CSS.escape(focus.dataset.level)}"]`:focus.dataset.action?`[data-action="${CSS.escape(focus.dataset.action)}"]${focus.dataset.part?`[data-part="${CSS.escape(focus.dataset.part)}"]`:''}`:'';
 const number=focus?.tagName?.toLowerCase()==='input' && focus.type==='number';
 const caret=number?[focus.selectionStart,focus.selectionEnd]:null;
 edit.root.innerHTML=V.modelEditPanel({...edit,...modelParts(edit.key),...modelValues(edit.key)});
 const next=mark?edit.root.querySelector(mark):null;
 if(next && !next.disabled){next.focus({preventScroll:true});if(caret&&next.setSelectionRange)next.setSelectionRange(caret[0],caret[1]);}
}
function closeModelPanel(focus=true) {
 const edit=state.editPanel;
 if(!edit)return;
 state.editPanel=null;
 edit.request?.abort();
 if(edit.root.matches?.(':popover-open'))edit.root.hidePopover();
 edit.root.remove();
 if(!focus)return;
 // An autosave repaint replaces the cell that opened the panel, so the same key and part are looked up again.
 const opener=edit.opener?.isConnected?edit.opener:document.querySelector(`[data-model-edit="${CSS.escape(edit.key)}"][data-edit-part="${edit.part}"]`);
 (opener||document.querySelector(`[data-shown="${CSS.escape(edit.key)}"]`))?.focus({preventScroll:true});
}
function openModelPanel(button) {
 const key=button.dataset.modelEdit, part=button.dataset.editPart, same=state.editPanel?.key===key && state.editPanel?.part===part;
 closeModelPanel(false);
 if(same)return;
 const parts=modelParts(key);
 if(!parts.windowPart && !parts.effortPart)return;
 const root=document.createElement('div');root.className='model-panel';root.setAttribute('popover','manual');
 root.innerHTML=V.modelEditPanel({...parts,key,...modelValues(key),windowPart:parts.windowPart,effortPart:parts.effortPart,errors:[],busy:false});
 document.body.append(root);
 const rect=button.getBoundingClientRect(), width=window.innerWidth||1024, height=window.innerHeight||768;
 root.style.left=Math.max(8,Math.min(rect.left,width-328))+'px';
 root.style.top=Math.min(rect.bottom+4,Math.max(8,height-320))+'px';
 state.editPanel={root,key,part,opener:button,busy:false,errors:[]};
 root.showPopover();
 root.querySelector('[data-window],[data-effort]')?.focus({preventScroll:true});
}
// 창 측정·강도 측정 fill one missing part like a person's own typing, so the normal draft and autosave follow.
async function measureModel(part) {
 const edit=state.editPanel;
 if(!edit || edit.busy)return;
 const parts=modelParts(edit.key), measureWindow=part==='window'&&parts.windowPart, measureEfforts=part==='efforts'&&parts.effortPart;
 if(!measureWindow && !measureEfforts)return;
 edit.busy=part;edit.errors=[];paintModelPanel();
 const controller=new AbortController();
 edit.request=controller;
 try {
  const result=await post('/settings/models/measure',{provider:parts.provider,model:parts.model,window:measureWindow,efforts:measureEfforts},'',false,controller.signal);
  if(state.editPanel!==edit)return;
  if(result.status!==200)throw new Error(result.error||result.message||String(result.status));
  let filled=false;
  // The server reports a failed part as a zero window or an empty list beside its own error, so only a
  // part without an error becomes an edit; a failed one stays a person's to type.
  if(measureWindow && !result.window_error && typeof result.context_tokens==='number' && result.context_tokens>0){state.windowEdits.set(edit.key,result.context_tokens);filled=true;}
  if(measureEfforts && !result.efforts_error && Array.isArray(result.reasoning_efforts)){state.effortEdits.set(edit.key,[...result.reasoning_efforts]);filled=true;}
  edit.errors=[result.window_error,result.efforts_error].filter(Boolean);
  if(filled)autosave('models');
 } catch(error) {
  if(!error.cancelled && state.editPanel===edit)edit.errors=[error.message];
 } finally {
  if(state.editPanel===edit){edit.busy=false;edit.request=null;paintModelPanel();}
 }
}
// 지우기 empties the stored parts this panel edits: a zero window and no accepted strengths.
function clearModelParts() {
 const edit=state.editPanel;
 if(!edit || edit.busy)return;
 const parts=modelParts(edit.key);
 if(parts.windowPart)state.windowEdits.set(edit.key,0);
 if(parts.effortPart)state.effortEdits.set(edit.key,[]);
 edit.errors=[];
 paintModelPanel();
 autosave('models');
}
onAction('models-measure', button=>measureModel(button.dataset.part));
onAction('models-clear', ()=>clearModelParts());
onAction('models-refresh', ()=>loadSettingsModels(true));

