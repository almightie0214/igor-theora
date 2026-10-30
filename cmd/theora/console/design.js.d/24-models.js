 function resizeText() {changeReading(()=>{
  const input=$('design-text');if(!input||!currentEditor(editor))return;
  input.closest('.design-compose-row').toggleAttribute('data-writing',input.value!=='');
  syncPCEntry();paintSend();const surface=activeEntry();
  const scroll=surface.scrollTop;surface.style.height='auto';surface.style.height=surface.scrollHeight+'px';surface.scrollTop=scroll;
 });}
 function currentModel() {
  const first=settings?.roles.reviewer?.[0];
  if(!selected)return first||{};
  const colon=selected.indexOf(':');
  return {provider:selected.slice(0,colon),model:selected.slice(colon+1),effort,service_tier:tier,context_tokens:contextTokens};
 }
 function modelCapability(m=currentModel()) {
  const items=settings?.models;
  if(items?.status?.[m.provider]?.ok===false)return {};
  const found=items?.[m.provider]?.find(item=>item.id===m.model);
  return found?.capability_lookup_failed?{}:found||{};
 }
 const modelLevels=V.modelLevels,fastTier=V.fastTier;
 function setRoomModel(m) {
  if(!m)return;
  modelDirty=false;
  selected=m.provider+':'+m.model;effort=m.effort||'';tier=m.service_tier||'';contextTokens=m.context_tokens||0;
 }
 function saveModel() {
  modelDirty=true;
  const chat=chatID||0,source=chatSource,model={...currentModel()},change=++pickChange;
  knownStart=model;pickUnsaved=false;
  modelSaving++;
  modelWrites=modelWrites.then(()=>post('/design/model',{chat,model},source)).then(result=>{
   if(result.status!==200)throw Error(result.error||t('모델 선택을 저장하지 못했습니다.'));
   if(chatID===chat&&chatSource===source&&pickChange===change){setRoomModel(result.model);if(!chat)modelDirty=true;paintModels();}
  }).catch(error=>{if(pickChange===change)pickUnsaved=true;fail(error);}).finally(()=>{modelSaving--;});
 }
 function chooseModel(value) {
  const previous=currentModel();selected=value;
  const colon=value.indexOf(':'),provider=value.slice(0,colon),model=value.slice(colon+1);
  const saved=Object.values(settings.roles).flat().find(r=>r.provider===provider&&r.model===model);
  const c=modelCapability({provider,model}),levels=modelLevels(c);
  const stored=saved||(previous.provider===provider&&previous.model===model?previous:{});
  effort=stored.effort||previous.effort||'';
  tier=stored.service_tier||(Array.isArray(c.service_tiers)?previous.service_tier:'')||'';
  // Admission owns the window rules for a new choice, not another role's window.
  contextTokens=0;
  let changed=false;
  if(levels.length&&!levels.includes(effort)&&!stored.effort) {effort=levels.includes('high')?'high':levels[0];changed=true;}
  if(Array.isArray(c.service_tiers)&&tier&&tier!=='default'&&!c.service_tiers.some(turn=>turn.id===tier)) {tier='default';changed=true;}
  $('design-model-note').textContent=changed?t('이 모델의 지원에 맞춰 다음 전송 설정을 기본값으로 바꿨습니다.'):'';
  paintModels();modelMenu(false);saveModel();
 }
 let modelKeyboardHeight=0,modelReturnFocus=true;
 const modelTouch=()=>window.matchMedia?.('(hover: none), (pointer: coarse)')?.matches;
 const modelPC=()=>!modelTouch()&&(window.matchMedia?.('(width < 689px)')?.matches===false||(!window.matchMedia&&window.innerWidth>=689));
 let modelSideMode=false,modelModeWatched=false,modelModeMenu=null;
 function sideOpen() {return modelPC()?$('design-model-side').matches(':popover-open'):$('design-model-menu').matches(':popover-open');}
 function modelSide(open,returnFocus=true) {
  const side=$('design-model-side'),name=$('design-model-name'),menu=$('design-model-menu');
  if(!side||!modelSideMode)return;
  if(open){
   if(!menu.matches(':popover-open')||side.matches(':popover-open'))return;
   side.hidden=false;side.showPopover({source:name});name.setAttribute('aria-expanded','true');
   $('design-model-search').value='';modelIndex=0;paintModelList(true);
   $('design-model-search').focus({preventScroll:true});
  }else{
   if(side.matches(':popover-open'))side.hidePopover();
   side.hidden=true;name.setAttribute('aria-expanded','false');
   if(returnFocus&&menu.matches(':popover-open')&&name.isConnected)name.focus({preventScroll:true});
  }
 }
 function syncModelMode() {
  resizeText();
  const menu=$('design-model-menu'),side=$('design-model-side');if(!menu||!side||!currentEditor(editor))return;
  const pc=modelPC(),opened=menu.matches(':popover-open');
  if(menu===modelModeMenu&&pc===modelSideMode&&side.hasAttribute('popover')===pc&&(!opened||menu.matches('[data-docked]')===!!modelTouch()))return;
  modelModeMenu=menu;
  const search=$('design-model-search');
  if(pc)search.setAttribute('placeholder',t('모델 검색'));else search.removeAttribute('placeholder');
  const focus=document.activeElement,inList=side.contains(focus);
  const inName=focus===$('design-model-name'),inContext=focus===$('design-context-read');
  if(modelSideMode&&side.matches(':popover-open'))side.hidePopover();
  modelSideMode=pc;
  if(opened&&!modelTouch())menu.removeAttribute('data-docked');
  else if(opened&&modelTouch()&&!menu.matches('[data-docked]')){
   const visible=parseFloat(document.documentElement.style.getPropertyValue('--view-height'))||window.innerHeight;
   menu.parentElement.style.setProperty('--panel-height',(modelKeyboardHeight||visible*.4)+'px');
   menu.setAttribute('data-docked','');menu.surfaceAnchor=null;
   for(const name of ['top','left','right','bottom','--surface-room'])menu.style.removeProperty(name);
   syncDock();
  }
  if(pc){
   side.setAttribute('popover','manual');side.setAttribute('data-place','right');
   menu.setAttribute('data-reserve','');side.hidden=true;
   if(opened)V.placeSurface(menu,$('design-model'));
   if(opened&&inList){side.hidden=false;side.showPopover({source:$('design-model-name')});$('design-model-name').setAttribute('aria-expanded','true');V.placeSurface(side,menu);search.focus({preventScroll:true});}
  }else{
   side.removeAttribute('popover');side.hidden=false;side.surfaceAnchor=null;menu.removeAttribute('data-reserve');
   $('design-model-name').setAttribute('aria-expanded','false');
   if(opened&&(inList||inName))search.focus({preventScroll:true});
   else if(inContext)$('design-model').focus({preventScroll:true});
  }
  if(opened&&!pc&&!menu.matches('[data-docked]'))V.placeSurface(menu,$('design-model'));
 }
 function measureModelKeyboard() {
  const view=window.visualViewport;
  if(document.activeElement===$('design-text')&&view?.scale===1&&Number.isFinite(view.height)&&view.height>0){
   const height=window.innerHeight-view.height;
   if(Number.isFinite(height)&&height>0)modelKeyboardHeight=height;
  }
 }
 function dockClearance() {
  const nav=$('bottom-tabs');
  if(!nav||nav.parentElement!==$('workspace'))return 0;
  const height=nav.getBoundingClientRect().height;
  return Number.isFinite(height)&&height>0?height:0;
 }
 function syncDock() {
  const menu=$('design-model-menu');
  if(!menu?.matches('[data-docked]'))return;
  menu.style.setProperty('--dock-offset',dockClearance()+'px');
 }
 let dockWatched=false;
 function watchDock() {
  if(dockWatched||typeof document.addEventListener!=='function')return;
  dockWatched=true;
  // Shell moves the phone nav during the same focus event; read it after that move.
  const sync=()=>queueMicrotask(syncDock);
  document.addEventListener('focusin',sync);
  document.addEventListener('focusout',sync);
  if(typeof window.addEventListener==='function')window.addEventListener('resize',sync);
  window.matchMedia?.('(width < 689px)')?.addEventListener?.('change',sync);
 }
 function modelMenu(open,returnFocus=true) {
  const menu=$('design-model-menu'),button=$('design-model');if(!menu)return;
  if(open){
   if(menu.matches(':popover-open'))return;
   modelReturnFocus=true;syncModelMode();
   if(modelTouch()){
    measureModelKeyboard();
    const visible=parseFloat(document.documentElement.style.getPropertyValue('--view-height'))||window.innerHeight;
    const height=modelKeyboardHeight||visible*.4;
    menu.parentElement.style.setProperty('--panel-height',height+'px');menu.setAttribute('data-docked','');
    // The shell's CSS viewport values place this mode, not the trigger's rectangle.
    menu.surfaceAnchor=null;
    for(const name of ['top','left','right','bottom','--surface-room'])menu.style.removeProperty(name);
    $('design-text').blur();
    syncDock();
   }
   menu.hidden=false;menu.showPopover({source:button});button.setAttribute('aria-expanded','true');
   if(modelSideMode){
    V.placeSurface(menu,button);
    const range=$('design-reasoning');(range.disabled?$('design-model-name'):range).focus({preventScroll:true});
   }else{
    $('design-model-search').value='';paintModelList(true);
    if(!menu.matches('[data-docked]'))$('design-model-search').focus();
   }
  }else {
   modelReturnFocus=returnFocus;modelSide(false,false);
   if(menu.matches(':popover-open'))menu.hidePopover();
   menu.hidden=true;menu.removeAttribute('data-docked');button.setAttribute('aria-expanded','false');
  }
 }
 function bindModels() {
  const button=$('design-model'),search=$('design-model-search'),menu=$('design-model-menu'),side=$('design-model-side'),name=$('design-model-name');
  menu.setAttribute('data-place','above');syncModelMode();
  watchDock();
  if(!modelModeWatched){
   modelModeWatched=true;window.addEventListener('resize',syncModelMode);
   window.matchMedia?.('(hover: none), (pointer: coarse)')?.addEventListener?.('change',syncModelMode);
   window.matchMedia?.('(width < 689px)')?.addEventListener?.('change',syncModelMode);
  }
  name.onclick=event=>{event.preventDefault();if(name!==$('design-model-name')||!modelSideMode||!menu.matches(':popover-open'))return;modelSide(!side.matches(':popover-open'));};
  side.ontoggle=()=>{
   if(side!==$('design-model-side')||!modelSideMode)return;
   const open=side.matches(':popover-open');name.setAttribute('aria-expanded',String(open));
   if(!open)side.hidden=true;
  };
  menu.onbeforetoggle=event=>{if(menu===$('design-model-menu')&&event.newState==='closed')modelSide(false,false);};
  menu.ontoggle=event=>{
   if(menu!==$('design-model-menu'))return;
   if(!menu.matches(':popover-open')){
    modelSide(false,false);menu.hidden=true;menu.removeAttribute('data-docked');button.setAttribute('aria-expanded','false');
    if(modelReturnFocus)focusChatTrigger('design-model');
   }
  };
  button.onpointerdown=()=>{if(modelTouch())measureModelKeyboard();};
  button.onclick=event=>{event?.preventDefault();if(button!==$('design-model'))return;const open=menu.matches(':popover-open');modelMenu(!open);if(open)button.focus({preventScroll:true});};
  button.onkeydown=event=>{
   if(event.isComposing||button!==$('design-model'))return;
   if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();modelMenu(true);}
   if(event.key==='Escape'&&menu.matches(':popover-open')){event.preventDefault();event.stopPropagation();modelMenu(false);button.focus({preventScroll:true});}
  };
  const input=$('design-text'),closePanel=()=>{if(menu.matches('[data-docked]'))modelMenu(false,false);};
  input.addEventListener('pointerdown',closePanel);input.addEventListener('focus',closePanel);
  menu.onkeydown=event=>{
   if(menu===$('design-model-menu')&&!event.isComposing&&event.key==='Escape'&&menu.matches(':popover-open')){
    event.preventDefault();event.stopPropagation();
    if(modelSideMode&&side.matches(':popover-open')&&side.contains(event.target))modelSide(false);
    else {modelMenu(false);button.focus({preventScroll:true});}
   }
  };
  menu.addEventListener('focusout',event=>{if(menu===$('design-model-menu')&&!menu.contains(event.relatedTarget)&&event.relatedTarget!==button)modelMenu(false,false);});
  search.oninput=()=>{if(search!==$('design-model-search')||!sideOpen())return;modelIndex=0;paintModelList(true);};
  search.onkeydown=event=>{
   if(event.isComposing||search!==$('design-model-search')||!sideOpen())return;
   if(event.key==='Escape'){event.preventDefault();event.stopPropagation();if(modelSideMode)modelSide(false);else {modelMenu(false);button.focus({preventScroll:true});}return;}
   const options=$('design-model-list').querySelectorAll('[role=option]');
   if(!options.length)return;
   if(!['ArrowDown','ArrowUp','Home','End','Enter'].includes(event.key))return;
   event.preventDefault();
   if(event.key==='Enter'){chooseModel(options[modelIndex].dataset.value);button.focus();return;}
   if(event.key==='ArrowDown')modelIndex=(modelIndex+1)%options.length;
   if(event.key==='ArrowUp')modelIndex=(modelIndex+options.length-1)%options.length;
   if(event.key==='Home')modelIndex=0;
   if(event.key==='End')modelIndex=options.length-1;
   markModelOption(true);
  };
  $('design-reasoning').oninput=()=>{
   if(menu!==$('design-model-menu'))return;
   const c=modelCapability(),levels=modelLevels(c),value=levels[Number($('design-reasoning').value)];
   if(!value||$('design-reasoning').disabled)return;
   effort=value;contextTokens=0;paintModels();saveModel();
  };
  $('design-fast').onclick=()=>{
   if(menu!==$('design-model-menu'))return;
   const fast=fastTier(modelCapability());if(!fast||$('design-fast').disabled)return;
   tier=tier===fast.id?'default':fast.id;contextTokens=0;paintModels();saveModel();
  };
 }
 function paintModelList(reveal=false) {
  const query=$('design-model-search').value.toLowerCase(),list=$('design-model-list'),scroll=list.scrollTop;
  const options=modelOptions.filter(o=>o.label.toLowerCase().includes(query));
  $('design-model-count').textContent=t('{0}개',options.length);
  const groups=V.providerIDs().map(provider=>{
   const rows=options.map((option,index)=>[option,index]).filter(([option])=>option.value.startsWith(provider+':'));
   if(!rows.length)return '';
   const name=V.providerName(provider);
   return `<div role="group" aria-label="${V.esc(name)}"><div class="menu-head">${V.esc(name)}</div>${rows.map(([option,index])=>{
    const model=option.value.slice(provider.length+1),picked=option.value===selected;
    return `<button id="design-model-option-${index}" class="menu-item" role="option" tabindex="-1" data-value="${V.esc(option.value)}" aria-selected="${picked}" title="${V.esc(model)}"><span class="menu-check" aria-hidden="true">${picked?V.icons.check:''}</span><span class="menu-label">${V.esc(model)}</span></button>`;
   }).join('')}</div>`;
  }).join('');
  put(list,groups||`<p>${t("일치하는 모델 없음")}</p>`);
  list.onclick=event=>{
   const option=event.target.closest?.('[role=option]');
   if(list!==$('design-model-list')||!option||!list.contains(option)||!sideOpen())return;
   chooseModel(option.dataset.value);$('design-model').focus();
  };
  modelIndex=Math.max(0,Math.min(modelIndex,options.length-1));
  const menu=$('design-model-menu'),side=$('design-model-side');
  if(menu.matches(':popover-open')&&!menu.matches('[data-docked]'))V.placeSurface(menu,$('design-model'));
  if(modelSideMode&&side.matches(':popover-open'))V.placeSurface(side,menu);
  if(!reveal)list.scrollTop=scroll;
  markModelOption(reveal);
 }
 function markModelOption(reveal) {
  const options=$('design-model-list').querySelectorAll('[role=option]'),active=options[modelIndex];
  for(const option of options)option.classList.toggle('active',option===active);
  const search=$('design-model-search');
  if(active){search.setAttribute('aria-activedescendant',active.id);if(reveal)active.scrollIntoView({block:'nearest'});}
  else search.removeAttribute('aria-activedescendant');
 }
 function paintModels() {
  const select=$('design-model');if(!select||!settings)return;
  const items=settings.models;
  modelOptions=[];
  for(const provider of V.providerIDs()) {
   const names=new Set((items[provider]||[]).map(m=>m.id));
   if(selected.startsWith(provider+':'))names.add(selected.slice(provider.length+1));
   for(const model of [...names].sort())modelOptions.push({value:provider+':'+model,label:provider+' / '+model});
  }
  const m=currentModel(),strength=m.effort||'',name=m.model||'';
  const modelName=$('design-model-name');modelName.textContent=name||t('모델 선택');modelName.title=modelOptions.find(o=>o.value===selected)?.label||selected;
  $('design-effort-name').textContent=strength||t('선택 없음');
  select.value=selected;select.title=modelOptions.find(o=>o.value===selected)?.label||selected;
  put(select,`<span>${V.esc(name+(strength?' · '+strength:''))}</span>`);
  paintEffort();paintContext();
  const context=document.querySelector('.design-menu-context'),note=context.querySelector('.context-note').textContent;
  context.title=note;context.setAttribute('aria-description',note);
  if(!$('design-model-menu').hidden)paintModelList();
 }
 function paintEffort() {
  const select=$('design-effort');if(!select)return;
  const m=currentModel(),c=modelCapability(m),levels=modelLevels(c),range=$('design-reasoning');
  const index=levels.indexOf(m.effort),fast=fastTier(c);
  select.value=m.effort||'';select.disabled=!selected;
  range.max=String(Math.max(0,levels.length-1));range.value=String(Math.max(0,index));
  range.disabled=!levels.length;
  V.effortTrack(range);
  range.setAttribute('aria-valuetext',[m.effort||t('선택 없음'),V.effortNote(c,m.effort)].filter(Boolean).join(' · '));
  put($('design-effort-ticks'),(levels.length?levels:[m.effort]).map((e,i)=>`<option value="${i}" label="${V.esc(e)}"></option>`).join(''));
  const note=$('design-effort-note');note.textContent=range.getAttribute('aria-valuetext');
  note.toggleAttribute('data-warning',!!V.effortNote(c,m.effort));
  const button=$('design-fast'),on=!!fast&&m.service_tier===fast.id;
  button.hidden=!fast;
  button.disabled=!fast;button.setAttribute('aria-pressed',String(on));
  const reason=fast?t('Fast: 추가 사용량이 생길 수 있습니다.'):'';
  button.title=reason;
  $('design-fast-note').textContent=reason+(m.service_tier&&m.service_tier!=='default'&&!on?` · ${t('저장 선택 {0}',m.service_tier)}${fast?' ('+t('Fast 아님')+')':''}`:'');
  $('design-model').designModel={...m,context_tokens:m.context_tokens||0};
 }
