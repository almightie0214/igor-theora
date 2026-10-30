 async function draw(root,id,engine,valid,options={}) {
  const sequence=++drawSequence,current=valid;
  valid=()=>sequence===drawSequence&&current();
  const source=options.source||'';
  composeHome=options.projects?.find(p=>p.current)?.id||composeHome;
  const entering=!root.querySelector('.design-layout'),starting=!id&&(entering||chatID!==0);
  const change=pickChange,writes=modelWrites,readSettings=entering||starting;
  const picked=pickedChat;pickedChat=false;
  let list,detail,config,configError;
  const configRead=readSettings?writes.then(()=>get('/api/settings')).catch(error=>{if(entering)throw error;configError=error;return null;}):null;
  try {
   [list,detail,config]=await Promise.all([get('/api/design'),id?get('/api/design/'+id,undefined,source):null,configRead]);
  }catch(error) {
   if(!valid())return;
   if(!entering&&(chatID!==id||chatSource!==source)) {
    clearStopPress();readingClose();editor=null;chatID=null;
    root.querySelector('.design-conversation').replaceChildren();
    root.querySelector('.design-draft').replaceChildren();
    if(narrowScreen()){panel='list';paintPanels();
     focusList(listFocusTarget());}
   }
   throw error;
  }
  if(!valid())return;
  if(config)settings=config;
  if(readSettings) {
   if(config&&pickChange===change&&!pickUnsaved)knownStart=config.design_model||settings?.roles.reviewer?.[0];
   else if(starting&&(configError||pickChange===change))pickUnsaved=false;
  }
  if(configError)fail(configError);
  const sameChat=chatID===id&&(chatSource===source||!id)&&!entering;
  if(!sameChat||chatSource!==source)bodyCopyScope++;
  if(sameChat){
   if(!id){if(chatSource!==source)closePhoto(false);chatSource=source;if(editor)editor.source=source;}
   bindProject(root,id,options);
  }
  data=detail;
  for(const turn of data?.turns||[])turn.undo_result=undoResults.get(composeKey(turn.id,source));
  if(accepted?.chat===id&&detail?.turns.some(turn=>turn.id===accepted.turn))accepted=null;
  if(!sameChat) {
   clearStopPress();chatDialog?.close();selectedDraft='';choiceState=null;stopTarget=null;folds.clear();
   accepted=null;sending=false;stopping=false;
   chatID=id;chatSource=source;files=[];fileError='';progress.clear();
   setRoomModel(id?data?.chat.model||settings?.roles.reviewer?.[0]:knownStart||settings?.roles.reviewer?.[0]);
   if(!id)modelDirty=true;
  }
  if(sameChat&&!modelSaving&&!editor?.editing)setRoomModel(data?.chat.model);
  // Hidden panes report zero offsets.
  const position=sameChat&&bodyShown()?captureReading($('design-thread')):sameChat&&reading?reading:{bottom:true,top:0};
  if(sameChat&&reading)position.bottom=reading.bottom;
  if(!sameChat) {
   const fromList=panel==='list';panel='chat';
   readingClose();editor=null;
   const panes=`<section class="design-conversation"><div class="design-heading"></div><div id="design-thread"><div class="design-messages"></div><div class="design-local-messages"></div></div><div class="design-input">${inputPanel()}</div></section><section class="design-draft"></section>`;
   if(entering) {
    root.innerHTML=`<div class="design-layout"><button id="design-draft-toggle" class="icon-btn">${panelIcon}</button><aside class="design-list"></aside>${panes}</div>`;
    $('design-draft-toggle').onclick=()=>toggleDraft(!draftOpen());
   }else {
    const next=document.createElement('div');next.innerHTML=panes;
    for(const selector of ['.design-conversation','.design-draft'])root.querySelector(selector)?.replaceWith(next.querySelector(selector));
   }
   bindBodyCopy($('design-thread'));
   root.querySelector('.design-conversation').onkeydown=stopKey;
   bindProject(root,id,options);bindEditor();if(editor)editor.composeLoad=Promise.all([loadCompose(editor,composeKey(id)),loadRequests(editor,composeKey(id))]);
   updateContents(root,list,id,engine,valid,position,sameChat);
   const close=readingClose;readingClose=()=>{closeQueueActions(false);close();};
   if(fromList&&narrowScreen())$('design-list-toggle')?.focus();
   return;
  }
  if(picked&&narrowScreen()) {
   panel='chat';
   updateContents(root,list,id,engine,valid,position,sameChat);
   $('design-list-toggle')?.focus();
   if(data?.chat)markRead(chatID,readValid);
   return;
  }
  updateContents(root,list,id,engine,valid,position,sameChat);
 }
 function bindProject(root,id,options) {
   const line=$('design-project-line'),existing=$('design-project');
   if(!line)return;
   if(id||!options.projects?.length){
    const picker=$('design-project-pick'),menu=$('design-project-menu');
    const focused=picker?.contains(document.activeElement);
    if(menu?.matches(':popover-open'))menu.hidePopover();
    picker?.remove();line.hidden=true;
    if(focused)focusEntry();
    return;
   }
   if(existing){paintProject(existing,options.projects);return;}
   const button=document.createElement('button'),menu=document.createElement('div');
   button.id='design-project';button.type='button';
   button.setAttribute('aria-haspopup','listbox');button.setAttribute('aria-expanded','false');button.setAttribute('aria-controls','design-project-menu');button.setAttribute('popovertarget','design-project-menu');
   menu.id='design-project-menu';menu.className='model-menu';menu.hidden=true;
   menu.setAttribute('popover','auto');menu.setAttribute('role','listbox');menu.setAttribute('aria-label',t('프로젝트 선택'));
   const picker=document.createElement('div');picker.id='design-project-pick';picker.className='model-pick';
   picker.append(button,menu);line.hidden=false;line.append(picker);
   paintProject(button,options.projects);
   let returnFocus=true;
   const focus=()=>{if($('design-project')===button&&location.pathname==='/design'&&bodyShown()&&button.checkVisibility())button.focus({preventScroll:true});};
   const close=(back=true)=>{
    returnFocus=back;
    if(menu.matches(':popover-open'))menu.hidePopover();
    menu.hidden=true;button.setAttribute('aria-expanded','false');
    if(back)focus();
   };
   const open=()=>{
    if(menu.matches(':popover-open'))return;
    returnFocus=true;menu.hidden=false;menu.showPopover({source:button});button.setAttribute('aria-expanded','true');
    V.placeSurface(menu,button);
    const active=menu.querySelector('[aria-selected="true"]')||menu.querySelector('[role=option]');
    active?.focus({preventScroll:true});active?.scrollIntoView({block:'nearest'});
   };
   menu.ontoggle=()=>{
    const shown=menu.matches(':popover-open');menu.hidden=!shown;button.setAttribute('aria-expanded',String(shown));
    if(!shown&&returnFocus)focus();
   };
   button.onclick=event=>{event.preventDefault();menu.matches(':popover-open')?close():open();};
   button.onkeydown=event=>{
    if(event.isComposing)return;
    if(['ArrowDown','ArrowUp','Enter',' '].includes(event.key)){event.preventDefault();open();}
   };
   menu.onclick=event=>{
    const option=event.target.closest?.('[role=option]');
    if(!option||!menu.contains(option)||!menu.matches(':popover-open'))return;
    const value=option.dataset.value,e=editor;
    close(value===chatSource);
    if(value===chatSource)return;
    navigate(chatPath(0,value)).then(()=>{
     if(currentEditor(e)&&chatID===0&&location.pathname==='/design'&&(new URLSearchParams(location.search).get('source')||'')===value)focus();
    }).catch(fail);
   };
   menu.onkeydown=event=>{
    if(!menu.matches(':popover-open'))return;
    if(event.isComposing){event.stopPropagation();return;}
    if(event.key==='Tab'){close(false);return;}
    if(['Enter',' '].includes(event.key)){
     const option=event.target.closest?.('[role=option]');
     if(option&&menu.contains(option)){event.preventDefault();option.click();}
     return;
    }
    V.menuKeys(event,menu,button,close);
    if(menu.contains(document.activeElement))document.activeElement.scrollIntoView({block:'nearest'});
   };
  }
  function paintProject(button,projects) {
   const menu=$('design-project-menu'),items=[{id:'',name:t('프로젝트 선택')},...projects];
   const content=items.map(p=>`<button type="button" class="menu-item" role="option" tabindex="-1" data-value="${V.esc(p.id)}" title="${V.esc(p.name)}"><span class="menu-check" aria-hidden="true"></span><span class="menu-label" data-user>${V.esc(p.name)}</span></button>`).join('');
   if(menu.projectContent!==content){
    const active=menu.contains(document.activeElement)?document.activeElement.dataset.value:null;
    menu.innerHTML=content;menu.projectContent=content;
    if(active!==null)([...menu.querySelectorAll('[role=option]')].find(option=>option.dataset.value===active)||button).focus({preventScroll:true});
   }
   const name=projects.find(p=>p.id===chatSource)?.name||t('프로젝트 선택');
   button.value=chatSource;button.setAttribute('aria-label',t('프로젝트 선택 · ')+name);button.setAttribute('data-tip',t('프로젝트 선택 · ')+name);
   button.innerHTML=`<span class="design-project-icon" aria-hidden="true">${V.icons.folder}</span><span data-user>${V.esc(name)}</span>`;
   for(const option of menu.querySelectorAll('[role=option]')){
    const picked=option.dataset.value===chatSource;option.setAttribute('aria-selected',String(picked));
    option.querySelector('.menu-check').innerHTML=picked?V.icons.check:'';
   }
  }
  function bindEditor() {
  const input=$('design-text');if(!input)return;
  const e={input,source:chatSource,composing:false,editing:null,editRequest:null};editor=e;e.change=0;
  const closePC=bindPCEntry(e),bindings=[];
  for(const surface of [input,e.pc]) {
   const valid=()=>currentEditor(e)&&!input.disabled&&(surface===input||e.pcMode);
   surface.oninput=()=>{
    if(!valid()){syncPCEntry(e);return;}
    if(surface===e.pc)readPCInput(e);
    e.change++;resizeText();saveCompose();
   };
   const start=()=>{if(valid()){e.change++;e.composing=true;}};
   const end=()=>{
    if(!currentEditor(e))return;
    if(surface===e.pc&&valid())readPCInput(e);
    e.change++;e.composing=false;resizeText();saveCompose();
   };
   surface.addEventListener('compositionstart',start);surface.addEventListener('compositionend',end);bindings.push([surface,start,end]);
  }
  e.pcClose=()=>{
   closePC();
   for(const [surface,start,end] of bindings){surface.removeEventListener('compositionstart',start);surface.removeEventListener('compositionend',end);surface.oninput=surface.onkeydown=surface.onpaste=null;}
   e.pc.onbeforeinput=e.pc.ondrop=null;
  };
  input.onkeydown=event=>{
   if(!currentEditor(e)||event.isComposing||e.composing)return;
   if(event.key==='Enter'&&event.ctrlKey){event.preventDefault();send();}
  };
  e.pc.onkeydown=input.onkeydown;
  input.onpaste=e.pc.onpaste=event=>{
   if(!currentEditor(e)||input.disabled){event.preventDefault();return;}
   const images=[...event.clipboardData.items].filter(i=>i.kind==='file'&&i.type.startsWith('image/')).map(i=>i.getAsFile()).filter(Boolean);
   if(images.length){event.preventDefault();queueFiles(images);}
  };
  e.pc.ondrop=event=>{if(!currentEditor(e)||input.disabled)event.preventDefault();};
  $('design-send').onclick=send;
  $('design-stop').onclick=stop;
  $('design-edit-cancel').onclick=()=>{if(!sending&&!pendingSend()&&!e.editRequest?.uncertain){e.editing=null;e.editRequest=null;fileError='';saveCompose();paintFiles();paintSend();paintQueue(document);focusEntry(e);}};
  $('design-attach').onclick=()=>$('design-file-input').click();
  $('design-file-input').onchange=event=>{queueFiles([...event.target.files]);event.target.value='';};
  bindModels();
  paintFiles();resizeText();
 }
 function foldOf(node) {
  for(let n=node;n;n=n.parentElement||n.parentNode)if(n.dataset?.fold)return n;
  return null;
 }
 const foldName=block=>block.dataset.foldLabel;
 const foldKey=block=>block.dataset.fold;
 function foldFace(button,name,open) {
  const face=name+'\u0000'+open;
  if(button.designFoldFace===face)return;
  button.designFoldFace=face;button.innerHTML=V.chevron(!open)+`<span>${V.esc(name)}</span>`;
 }
 function applyFolds(root,focusFold) {
  const narrow=narrowScreen();
  for(const block of root.querySelectorAll('[data-fold]')) {
   const turn=block.dataset.fold.startsWith('turn:');
   let button=block.designFold||block.querySelector('.design-fold');
   if(!narrow&&!turn){button?.remove();block.designFold=null;block.removeAttribute('data-folded');block.removeAttribute('data-fold-open');continue;}
   if(!button||!button.isConnected){
    button=document.createElement('button');button.type='button';button.className='small-label design-fold';
    button.innerHTML=V.chevron(false)+`<span>${V.esc(block.dataset.foldLabel)}</span>`;
    block.append(button);block.designFold=button;
   }
   const open=folds.has(foldKey(block));
   button.setAttribute('aria-expanded',String(open));
   if(turn)block.querySelector('[data-fold-content]').hidden=!open;
   else foldFace(button,foldName(block),open);
   block.designFold=button;
   block.setAttribute('data-fold-open','');
   block.toggleAttribute('data-folded',!open);
   button.onclick=()=>{
    if(!folds.has(foldKey(block)))folds.add(foldKey(block));else folds.delete(foldKey(block));
    applyFolds(root,block.dataset.fold);
   };
  }
  for(const key of [...folds])if(key.startsWith('turn:')&&!root.querySelector(`[data-fold="${key}"]`))folds.delete(key);
  if(focusFold){
   const copy=focusFold.match(/^copy:([^:]+):(.*)$/);
   if(copy){
    [...root.querySelectorAll('[data-copy-body]')].find(button=>button.dataset.copyBody===copy[1]&&button.dataset.copyId===copy[2])?.focus({preventScroll:true});
    return;
   }
   const queue=focusFold.match(/^queue:(\d+):(.*)$/);
   if(queue)paintQueue(root);
   const again=queue?root.querySelector(queue[2]?`[data-queue="${queue[1]}"] [data-queue-action="${queue[2]}"]`:`[data-queue-bubble="${queue[1]}"]`):root.querySelector(`[data-fold="${focusFold}"]`)?.designFold;
   if(again)again.focus({preventScroll:true});
  }
 }
 // Read focus before DOM replacement destroys the trigger.
 function focusFoldKey() {
  const active=document.activeElement,copy=active?.closest?.('[data-copy-body]');
  if(copy)return `copy:${copy.dataset.copyBody}:${copy.dataset.copyId}`;
  const action=active?.closest?.('[data-queue-action]'),bubble=active?.closest?.('[data-queue-bubble]');
  if(action||bubble)return `queue:${action?.dataset.turn||bubble.dataset.queueBubble}:${action?.dataset.queueAction||''}`;
  return active?.closest?.('.design-fold')?foldOf(active)?.dataset.fold||null:null;
 }
