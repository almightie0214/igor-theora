 function bindForward(button) {
  const menu=$(button.getAttribute('aria-controls'));
  const chat=chatID,turn=Number(button.dataset.forwardTurn),source=data.chat.project||chatSource||chatListing.projects?.find(p=>p.current)?.id||'';
  let busy=false,last=false;
  const close=()=>menu.hidePopover();
  menu.ontoggle=()=>{
   const open=menu.matches(':popover-open');button.setAttribute('aria-expanded',String(open));
   if(!open){focusChatTrigger(button);return;}
   V.placeSurface(menu,button);
   const items=menu.querySelectorAll('[data-forward-target]');items[last?items.length-1:0]?.focus();
  };
  menu.onkeydown=event=>{if(menu.matches(':popover-open'))V.menuKeys(event,menu,button,close);};
  const open=end=>{
   if(busy)return;
   if(menu.matches(':popover-open')){close();return;}
   last=end;
   const projects=(chatListing.projects||[]).filter(p=>p.id!==source);
   menu.innerHTML=projects.map(p=>`<button role="menuitem" data-forward-target="${V.esc(p.id)}"><span data-user>${V.esc(p.name)}</span></button>`).join('')||`<p class="menu-label">${t('등록된 다른 프로젝트가 없습니다.')}</p>`;
   for(const item of menu.querySelectorAll('[data-forward-target]'))item.onclick=async()=>{
    if(busy||!menu.matches(':popover-open'))return;
    busy=true;button.disabled=true;
    for(const choice of menu.querySelectorAll('button'))choice.disabled=true;
    try {
     const result=await post('/design/forward',{chat,turn,target:item.dataset.forwardTarget},source);
     if(result.status!==200)throw new Error(result.error);
     close();await navigate(chatPath(result.chat,result.project));
    }catch(error){
     if(chatID===chat&&(data.chat.project||chatSource||source)===source){fileError=error.message;paintFiles();}
     fail(error);
    }finally{busy=false;button.disabled=false;for(const choice of menu.querySelectorAll('button'))choice.disabled=false;}
   };
   menu.showPopover({source:button});
  };
  button.onclick=()=>open(false);
  button.onkeydown=event=>{if(!event.isComposing&&['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();open(event.key==='ArrowUp');}};
 }
 function bindAssistant(root) {
  for(const button of root.querySelectorAll('[data-forward-turn]'))bindForward(button);
  for(const button of root.querySelectorAll('[data-assistant-decision]'))button.onclick=async()=>{
   const card=button.closest('.assistant-ask');
   for(const b of card.querySelectorAll('button,wa-button'))b.disabled=true;
   try {
    const result=await post('/design/decide',{run:Number(card.dataset.askRun),seq:Number(card.dataset.askSeq),decision:button.dataset.assistantDecision});
    if(result.status!==200||result.warning){fileError=result.warning||result.error;paintFiles();}
    await reload();
   }catch(error){card.querySelector('.error-text').textContent=error.message;for(const b of card.querySelectorAll('button,wa-button'))b.disabled=false;fail(error);}
  };
  for(const button of root.querySelectorAll('[data-assistant-undo]'))button.onclick=()=>{
   const turn=data.turns.find(turn=>turn.id===Number(button.dataset.assistantUndo)),source=chatSource;
   V.confirmAssistantUndo(turn,button,async()=>{
    const result=await post('/design/undo',{turn:turn.id},source);
    if(result.status!==200)throw new Error(result.error);
    undoResults.set(composeKey(turn.id,source),t('되돌림: {0}\n뒤에 바뀌어 건너뜀: {1}',result.restored.join(', ')||t('없음'),result.skipped.join(', ')||t('없음')));
   },()=>reload().catch(fail));
  };
 }
