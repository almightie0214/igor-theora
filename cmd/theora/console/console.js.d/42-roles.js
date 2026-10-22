function selectedModel(entry) {
 const value=entry.dataset.model||'', colon=value.indexOf(':');
 return value?{provider:value.slice(0,colon),model:value.slice(colon+1)}:{provider:'',model:''};
}
// A role's array is the local edit, else the inherited parent's, else the file's (§18.9).
// The array is the authority: the table's order is presentation only (§18.4).
function roleArray(name,seen=new Set()) {
 const own=state.roleArrays.get(name);
 if(own)return own;
 const parent=state.settings?.roles_inherited?.[name];
 if(parent && !seen.has(parent))return roleArray(parent,new Set([...seen,name])).map(r=>({...r}));
 return (state.settings?.roles?.[name]||[]).map(r=>({...r}));
}
// A role edit writes the array and saves it; the rows are drawn from the array, never read back.
function roleEdit(name,change) {
 if(state.dragging)return;
 const entries=roleArray(name);
 change(entries);
 state.roleArrays.set(name,entries);
 roleChanged(name);
}
const roleRowsOf=name=>[...document.querySelectorAll(`[data-table="roles"] tbody[data-role="${name}"] tr[data-role-row]`)];
function roleView() {
 return {roles:readRoles(),models:state.settings.models,inherited:state.settings.roles_inherited,accounts:state.quotas.length?state.quotas:state.settings.accounts||[],shown:state.settings.models_shown||[],saved:state.settings.savedModels,collapsed:state.roleFolds,edited:new Set(state.roleArrays.keys())};
}
const roleTable=()=>document.querySelector('[data-table="roles"]');
// Reordering follows the saved array, so only the default order offers it (§18.9).
const roleOrderable=()=>!roleTable()?.querySelector('th[aria-sort="ascending"],th[aria-sort="descending"]');
function roleOrderHint() {
 const ordered=roleOrderable();
 for(const row of roleTable()?.querySelectorAll('tr[data-role-row]')||[]){
  row.setAttribute('aria-roledescription',ordered?'드래그로 순서 변경 · Alt+위/아래':'기본 순서에서만 순서를 바꿀 수 있습니다');
  const handle=row.querySelector('.order-handle');
  if(handle)handle.disabled=!ordered;
  // A sorted table shows another order, so its menu offers no move at all (§18.9).
  const list=[...(row.parentElement?.children||[])].filter(node=>node.matches?.('tr[data-role-row]')), at=list.indexOf(row);
  for(const move of row.querySelectorAll('[data-move="up"],[data-move="down"]'))move.disabled=!ordered||(move.dataset.move==='up'?at===0:at===list.length-1);
 }
}
// One role's rows are drawn from its array; the table keeps its remembered order (§18.4).
function paintRole(name) {
 if(state.dragging)return;
 const body=document.querySelector(`[data-table="roles"] tbody[data-role="${name}"]`);
 if(!body)return;
 const active=document.activeElement, wasFocused=active?.matches?.('[name=effort],.fast-toggle')&&body.contains(active)?active:null;
 const at=wasFocused?Number(wasFocused.closest('tr[data-role-row]')?.dataset.roleRow):null;
 body.innerHTML=V.roleRows(name,roleView());
 body.dataset.off=String(V.offRoles.includes(name)&&!roleArray(name).length);
 body.dataset.edited=String(state.roleArrays.has(name));
 for(const each of body.querySelectorAll('tr[data-role-row]'))roleEffort(each);
 if(wasFocused){
  const row=body.querySelector(`tr[data-role-row="${at}"]`), control=row?.querySelector(wasFocused.matches('[name=effort]')?'[name=effort]':'.fast-toggle');
  if(control && !control.disabled)control.focus({preventScroll:true});
 }
 T.applyOrder(roleTable());roleOrderHint();
 // A freshly drawn body has no failure line, so the role's current mark is drawn again (§18.9).
 paintSaveMarks();
}
// Stored capabilities are what a role row shows, so a save that changed one redraws the roles using it (§18.9).
function roleCapabilityChanged(name,before,now) {
 const find=(saved,provider,model)=>(saved?.[provider]||[]).find(m=>m.id===model);
 return roleArray(name).some(({provider,model})=>JSON.stringify(find(before,provider,model))!==JSON.stringify(find(now,provider,model)));
}
// A models save redraws the role rows whose stored window or strengths it changed; a drag in flight
// keeps its rows and draws them after its drop (§18.9).
function paintRoleCapabilities(before,now) {
 if(state.dragging){state.rolesPaint=true;return;}
 for(const name of V.roleTableOrder)if(roleCapabilityChanged(name,before,now))paintRole(name);
}
function pickModel(option) {
 if(option.closest('.compare-arm')){pickCompareModel(option);return;}
 const row=option.closest('tr[data-role-row]'), name=row?.closest('tbody[data-role]')?.dataset.role, value=option.dataset.pick;
 closeMenus();row?.querySelector('.model-name')?.focus();
 if(!row || state.dragging)return;
 // 끄기 empties an optional role's array; a saved empty list is how an optional role is off (§18.9).
 if(!value && V.offRoles.includes(name)){roleEdit(name,entries=>{entries.length=0;});return;}
 if(!value)return;
 const index=Number(row.dataset.roleRow), colon=value.indexOf(':');
 const provider=value.slice(0,colon), model=value.slice(colon+1);
 const fast=V.fastTier(state.settings.models?.[provider]?.find(m=>m.id===model)||{});
 roleEdit(name,entries=>{const at=entries[index]||{};entries[index]={...at,provider,model,service_tier:fast?(at.service_tier||''):''};});
}
function toggleFast(button) {
 const arm=button.closest('.compare-arm');
 if(state.dragging || button.disabled)return;
 button.setAttribute('aria-pressed',String(button.getAttribute('aria-pressed')!=='true'));
 const tier=button.getAttribute('aria-pressed')==='true'?button.dataset.tier:'default';
 if(arm){arm.dataset.tier=tier;return;}
 const row=button.closest('tr[data-role-row]');
 roleEdit(row.closest('tbody[data-role]').dataset.role,entries=>{const at=Number(row.dataset.roleRow);entries[at]={...entries[at],service_tier:tier};});
}
function closeMenus(except=null) {
 for(const menu of document.querySelectorAll('.model-menu'))if(menu!==except && !menu.hidden){
  menu.hidden=true;menu.previousElementSibling.setAttribute('aria-expanded','false');
  if(menu.matches?.(':popover-open'))menu.hidePopover();
 }
}
// A role's model list opens in the top layer, so the table's scroll box cannot clip it (§5.10, §18.9).
function openMenu(button,focus=true) {
 const menu=button.nextElementSibling;
 closeMenus(menu);
 menu.hidden=false;button.setAttribute('aria-expanded','true');
 if(menu.showPopover && !menu.matches(':popover-open'))menu.showPopover();
 const rect=button.getBoundingClientRect(), width=window.innerWidth||1024, height=window.innerHeight||768;
 // A top-layer menu is placed by the viewport; an in-flow menu keeps its own anchor (§5.10).
 if(menu.matches('.role-menu') && Number.isFinite(rect.left)){menu.style.left=Math.max(8,Math.min(rect.left,width-280))+'px';menu.style.top=Math.min(rect.bottom+4,Math.max(8,height-360))+'px';}
 if(focus)(menu.querySelector('[aria-selected=true]')||menuItems(menu)[0])?.focus();
}
function toggleMenu(button) {
 if(button.nextElementSibling.hidden)openMenu(button);else closeMenus();
}
const revealed=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return false;return true;};
const menuItems=menu=>[...menu.querySelectorAll('button:not(:disabled),input:not(:disabled)')].filter(revealed);
function moveMenuFocus(menu,step) {
 const items=menuItems(menu), at=items.indexOf(document.activeElement);
 items[at<0?(step>0?0:items.length-1):(at+step+items.length)%items.length]?.focus();
}
function menuKey(event) {
 const open=document.querySelector('.model-menu:not([hidden])');
 if(event.key==='Escape' && open){event.preventDefault();closeMenus();open.previousElementSibling.focus();return;}
 if(event.key==='ArrowDown' && event.target.matches('.model-name')){event.preventDefault();openMenu(event.target);return;}
 const menu=event.target.closest('.model-menu');
 if(!menu)return;
 if(event.key==='Home' || event.key==='End'){event.preventDefault();const items=menuItems(menu);items[event.key==='Home'?0:items.length-1]?.focus();return;}
  if(event.key==='ArrowDown' || event.key==='ArrowUp'){event.preventDefault();moveMenuFocus(menu,event.key==='ArrowDown'?1:-1);}
 if(event.key==='Enter' && event.target.matches('[data-pick]')){event.preventDefault();pickModel(event.target);}
}
function returnFocus(opener) {
  if(!opener?.isConnected)return;
  const pop=opener.closest('[popover]');
  if(pop && !pop.matches(':popover-open'))pop.showPopover();
  opener.focus();
}
function roleBadges() {
 for(const row of document.querySelectorAll('tr[data-role-row]'))row.querySelector('.entry-state').innerHTML=V.roleEntryBadge(state.quotas,selectedModel(row).provider);
}
// 모델 추가·지우기·위로/아래로 and 끄기 all change the role's array and draw from it (§18.9).
function editRole(action,button) {
 if(state.dragging)return;
 closeMenus();
 const body=button.closest('tbody[data-role]'), name=body?.dataset.role||button.dataset.roleAdd;
 if(!name)return;
 const row=button.closest('tr[data-role-row]'), index=row?Number(row.dataset.roleRow):0, count=roleArray(name).length;
 if(action==='role-add'){roleEdit(name,entries=>entries.push({provider:'',model:'',effort:'high'}));openMenu(roleRowsOf(name).at(-1)?.querySelector('.model-name'));return;}
 if(action==='role-delete'){if(count>1)roleEdit(name,entries=>entries.splice(index,1));return;}
 const next=index+(action==='role-up'?-1:1);
 if(action==='role-up'||action==='role-down'){
  // A sorted table shows another order, so its menu accepts no move either (§18.9).
  if(!roleOrderable()||next<0||next>=count)return;
  roleEdit(name,entries=>{[entries[index],entries[next]]=[entries[next],entries[index]]});
  roleRowsOf(name)[next]?.querySelector('.model-name')?.focus({preventScroll:true});
 }
}
function entryCapability(entry,models=state.settings.savedModels) {
 const r=selectedModel(entry);
 return models?.[r.provider]?.find(m=>m.id===r.model)||{};
}
function entryFast(entry,c,changed=false) {
 const button=entry.querySelector('.fast-toggle'),fast=V.fastTier(c),arm=!!entry.closest('.compare-arm');
 if(changed&&!fast)entry.dataset.tier='default';
 button.dataset.tier=fast?.id||'';button.disabled=!fast;
 // A role row keeps the cell in place for a model without Fast; the compare arm hides it (UI 표준 §5.2).
 if(arm)button.hidden=!fast;else {button.hidden=false;if(fast){button.removeAttribute('aria-hidden');button.removeAttribute('tabindex');}else{button.setAttribute('aria-hidden','true');button.setAttribute('tabindex','-1');}}
 button.setAttribute('aria-pressed',String(!!fast&&entry.dataset.tier===fast.id));
 button.title=fast?'Fast: 추가 사용량이 생길 수 있습니다.':'';
}
// The steps are drawn by the view; this binds their live track and saves the picked level (§5.9).
function roleEffort(row) {
 const range=row.querySelector('[name=effort]');
 if(!range)return;
 const c=entryCapability(row), levels=V.modelLevels(c);
 // A capability change without a redraw must still leave the right counts on the drawn control.
 range.max=Math.max(0,levels.length-1);
 range.value=Math.max(0,levels.indexOf(range.dataset.current));
 range.disabled=!levels.length;
 const paint=()=>{const text=[range.dataset.current,V.effortNote(c,range.dataset.current)].filter(Boolean).join(' · ');row.querySelector('output').textContent=text;range.setAttribute('aria-valuetext',text);V.effortTrack(range);};
 range.oninput=()=>{if(range.disabled)return;range.dataset.current=levels[range.value];paint();};
 range.onkeydown=event=>{if(range.disabled||!['ArrowLeft','ArrowRight'].includes(event.key))return;event.preventDefault();range.value=Math.max(0,Math.min(levels.length-1,Number(range.value)+(event.key==='ArrowRight'?1:-1)));range.oninput();range.onchange();};
 paint();
 range.onchange=()=>{
  const name=row.closest('tbody[data-role]').dataset.role, at=Number(row.dataset.roleRow), value=range.dataset.current;
  roleEdit(name,entries=>{entries[at]={...entries[at],effort:value};});
 };
}
function roleChanged(name) {
 state.roleEdited.add(name);
 const kind='role:'+name;
 if(!state.dragging){paintRole(name);fillModelChoices();}
 autosave(kind);
}
// A save's answer refreshes the roles the file now answers for; a role with local edits keeps them (§18.9).
function syncRoleCards(before=null,saved='') {
 for(const name of V.roleTableOrder) {
  const body=document.querySelector(`[data-table="roles"] tbody[data-role="${name}"]`);
  if(!body)continue;
  const dirty=state.saveDrafts.has('role:'+name);
  if(before&&!dirty&&JSON.stringify(before[name])===JSON.stringify((state.settings.roles||{})[name]))state.roleEdited.delete(name);
  const changed=before?JSON.stringify(before[name])!==JSON.stringify((state.settings.roles||{})[name]):!!state.settings.roles_inherited?.[name];
  if(changed && name!==saved && !dirty && !state.roleArrays.has(name))paintRole(name);
  // The inheritance note is a head fact, so every role's head follows the file even when its rows stay (§18.9).
  const parent=state.roleArrays.has(name)?'':state.settings.roles_inherited?.[name]||'';
  const note=body.querySelector('.role-inherited');
  if(note)note.textContent=parent?V.roleName(parent)+' 설정을 따름':'';
 }
 roleBadges();
}
// Every role control changes that role's array; its own name is the registered action.
for(const name of ['role-add','role-delete','role-up','role-down'])onAction(name, button=>editRole(name,button));

