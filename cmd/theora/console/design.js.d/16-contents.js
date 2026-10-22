 function updateContents(root,list,id,engine,valid,position,sameChat) {
  readValid=valid;
  const focusFold=focusFoldKey();
  const logTops=[...progress.values()].flatMap(p=>[...p.node.querySelectorAll('.design-progress-log')].map(node=>({node,top:node.scrollTop})));
  const listNode=root.querySelector('.design-list'),draftNode=root.querySelector('.design-draft');
  const listTop=listNode?.scrollTop||0,listLeft=listNode?.scrollLeft||0,draftTop=draftNode?.querySelector('.design-draft-body')?.scrollTop||0;
  const content=thread(data,engine,settings?.assistant);
  put(listNode,chatList(list.chats,id));
  put(root.querySelector('.design-heading'),content.heading);
  put(root.querySelector('.design-messages'),content.messages);
  const drafts=(data?.drafts||[]).filter(d=>!d.goal_id||d.ready),current=drafts.find(d=>d.id===selectedDraft)||drafts[0];
  selectedDraft=current?.id||'';
  put(draftNode,draftPanel(drafts,tab,current));draftNode.querySelector('.design-draft-body').scrollTop=draftTop;
  applyFolds(root,focusFold);
  if(listNode){listNode.scrollTop=listTop;listNode.scrollLeft=listLeft;}
  if($('design-new'))$('design-new').onclick=()=>{markPick();navigate('/design').catch(fail);};
  for(const link of listNode?.querySelectorAll('a.design-chat')||[])link.onclick=event=>markPick(event);
  if($('design-list-toggle'))$('design-list-toggle').onclick=showList;
  if($('design-list-back'))$('design-list-back').onclick=()=>returnToBody('design-list-toggle');
  if(stopTarget&&stopTarget.chat===data?.chat.id&&!data.turns.some(t=>t.id===stopTarget.turn&&!t.answer&&!t.error))stopTarget=null;
  paintSend();
  if(editor)paintModels();
  mountProgress(root,engine,valid);paintQueue(root);mountChoice(root);bindAssistant(root);bindChatMenu(root);
  for(const {node,top} of logTops)node.scrollTop=top;
  paintContext();
  if(sameChat){reading=position;applyReading();}else watchReading(root,position);
  mountStream(root);
  paintPanels();
  // Now that the body is displayed, restore the position it kept instead of
  // measuring the hidden pane (§3.1, 원칙 11).
  applyReading();
  for(const button of root.querySelectorAll('[data-draft-tab]'))button.onclick=()=>{tab=button.dataset.draftTab;reload();};
  for(const button of root.querySelectorAll('[data-draft-id]'))button.onclick=()=>{selectedDraft=button.dataset.draftId;reload().catch(fail);};
  if($('design-copy'))$('design-copy').onclick=()=>navigator.clipboard.writeText(JSON.stringify(current.body,null,2)).catch(fail);
  const register=$('design-register');
  if(register)register.onclick=async()=>{
   if(register.disabled)return;
   register.disabled=true;
   try {
    const result=await post('/design/register',{chat:id,goal:current.id,revision:current.revision});
    if(result.status!==200)throw new Error(result.error);
    toast(`Goal ${result.goal}를 등록했습니다.`+(result.warning?' '+result.warning:''),'info');
    if(chatID===id&&currentChat())await reload();
   }catch(error){fail(error);}
   finally{register.disabled=false;}
  };
  markRead(id,valid);
 }
 // Reading is stored only for turns this draw showed in a visible tab of the
 // current chat. A draw also happens in a hidden tab and for a chat the person
 // already left, so both are checked here and not by skipping the draw.
 const readMarks=new Set();
 function markRead(id,valid) {
  const chat=data?.chat;
  // The body must be the pane in view: a list or draft covering it showed nothing (§3.1).
  if(!chat||chat.id!==id||chatID!==id||document.hidden||!valid()||!bodyShown())return;
  const turns=(data.turns||[]).filter(t=>t.unread===true).map(t=>t.id);
  if(!turns.length)return;
  const key=id+':'+turns.join(',');
  if(readMarks.has(key))return;
  readMarks.add(key);
  // A failed request leaves the badges as its only sign, and the next draw asks again.
  post('/design/read',{chat:id,turns}).catch(()=>{}).finally(()=>readMarks.delete(key));
 }
 function bindChatMenu(root) {
  const menu=$('design-chat-menu'),opener=$('design-menu-button');if(!menu)return;
  let last=false;
  menu.ontoggle=event=>{
   const open=event.newState==='open';opener.setAttribute('aria-expanded',String(open));
   if(!open){if(opener.isConnected&&!chatDialog?.open)opener.focus();return;}
   const r=opener.getBoundingClientRect();
   menu.style.top=Math.max(8,Math.min(r.bottom,window.innerHeight-8-menu.getBoundingClientRect().height))+'px';
   menu.style.right=Math.max(8,Math.min(window.innerWidth-r.right,window.innerWidth-menu.getBoundingClientRect().width-8))+'px';
   const items=menu.querySelectorAll('button');items[last?items.length-1:0]?.focus();last=false;
  };
  menu.onkeydown=event=>V.menuKeys(event,menu,opener,()=>menu.hidePopover());
  opener.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();last=event.key==='ArrowUp';menu.showPopover();}};
  for(const button of root.querySelectorAll('[data-chat-action]'))button.onclick=()=>{
   const chat=data.chat,action=button.dataset.chatAction;
   $('design-chat-menu').hidePopover();
   if(action==='compact'){changeChat(chat,action,{}).catch(fail);return;}
   const dialog=document.createElement('dialog');chatDialog=dialog;
   const scope=action==='scope';
   const body=scope?`<label>모드<select id="chat-mode"><option value="sandbox" ${chat.mode==='sandbox'?'selected':''}>안전 모드</option><option value="unrestricted" ${chat.mode==='unrestricted'?'selected':''}>자유 모드</option></select></label><label>작업 폴더 (한 줄에 하나)<textarea id="chat-folders" data-user>${V.esc((chat.folders||[]).join('\n'))}</textarea></label>`:'';
   dialog.innerHTML=V.dialogShell({title:scope?'대화 설정':action==='delete'?'대화 삭제':'대화 초기화',note:scope?'이 대화의 범위만 바꿉니다.':action==='delete'?'대화·첨부·초안을 삭제할까요? Goal과 실행 기록은 남습니다.':'이전 완료 턴을 다음 문맥에서 빼고 checkpoint를 비울까요? 화면 기록과 초안은 남습니다.',body:body+'<p class="error-text" role="alert"></p>',confirm:scope?'저장':action==='delete'?'삭제':'초기화'});
   // The dialog owns its buttons, not the global settings dispatcher.
   for(const node of dialog.querySelectorAll('[data-action]')){node.setAttribute('data-chat-dialog',node.dataset.action);node.removeAttribute('data-action');}
   let busy=false;
   dialog.addEventListener('cancel',event=>{if(busy)event.preventDefault();});
   dialog.querySelector('[data-chat-dialog="dialog-cancel"]').onclick=()=>{if(!busy)dialog.close();};
   const confirm=dialog.querySelector('[data-chat-dialog="dialog-confirm"]');
   if(action==='delete'){confirm.classList.remove('btn-accent');confirm.classList.add('btn-danger');}
   confirm.onclick=async()=>{
    if(busy)return;busy=true;confirm.disabled=true;
    try {
     const fields=scope?{mode:dialog.querySelector('#chat-mode').value,folders:dialog.querySelector('#chat-folders').value.split('\n').filter(s=>s!=='')}:{};
     await changeChat(chat,action,fields);dialog.close();
    }catch(error){dialog.querySelector('.error-text').textContent=error.message;}
    finally{busy=false;confirm.disabled=false;}
   };
   dialog.addEventListener('close',()=>{dialog.remove();if(chatDialog===dialog)chatDialog=null;if(button.isConnected)$('design-menu-button')?.focus();});
   document.body.append(dialog);dialog.showModal();
  };
 }
 async function changeChat(chat,action,fields) {
  const result=await post('/design/'+action,{chat:chat.id,...fields});
  if(result.status!==200)throw new Error(result.error);
  if(result.warnings?.length)fail(new Error(result.warnings.map(w=>w.folder+' ('+w.operation+'): '+w.error).join('\n')));
  if(chatID!==chat.id||!currentChat())return;
  if(action==='delete')await navigate('/design');else await reload();
 }
