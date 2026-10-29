 function updateContents(root,list,id,engine,valid,position,sameChat) {
  readValid=valid;
  const focusFold=focusFoldKey();
  const logTops=[...progress.values()].flatMap(p=>[...p.node.querySelectorAll('.design-progress-log')].map(node=>({node,top:node.scrollTop})));
  const listNode=root.querySelector('.design-list'),draftNode=root.querySelector('.design-draft');
  const listTop=listNode?.scrollTop||0,listLeft=listNode?.scrollLeft||0,draftTop=draftNode?.querySelector('.design-draft-body')?.scrollTop||0;
  const content=thread(data,engine,settings?.assistant,chatSource);
  paintChatList(list);
  paintHeading(content.heading);
  put(root.querySelector('.design-messages'),content.messages);
  const drafts=(data?.drafts||[]).filter(d=>!d.goal_id||d.ready),current=drafts.find(d=>d.id===selectedDraft)||drafts[0];
  selectedDraft=current?.id||'';
  put(draftNode,draftPanel(drafts,tab,current,chatSource));draftNode.querySelector('.design-draft-body').scrollTop=draftTop;
  if(listNode){listNode.scrollTop=listTop;listNode.scrollLeft=listLeft;}
  if(stopTarget&&stopTarget.chat===data?.chat.id&&!data.turns.some(turn=>turn.id===stopTarget.turn&&!turn.answer&&!turn.error))stopTarget=null;
  paintSend();
  if(editor)paintModels();
  mountProgress(root,engine,valid);paintQueue(root);mountChoice(root);bindAssistant(root);
  for(const {node,top} of logTops)node.scrollTop=top;
  paintContext();
  if(sameChat){reading=position;applyReading();}else watchReading(root,position);
  mountStream(root);
  applyFolds(root,focusFold);
  paintPanels();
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
    toast(t('Goal {0}를 등록했습니다.',result.goal)+(result.warning?' '+result.warning:''),'info');
    if(chatID===id&&currentChat())await reload();
   }catch(error){fail(error);}
   finally{register.disabled=false;}
  };
  markRead(id,valid);
 }
 function paintHeading(html=chatHeading(data,settings?.assistant,chatSource)) {
  const node=document.querySelector('.design-heading');if(!node)return;
  const active=document.activeElement,focused=node.contains(active),menu=$('design-chat-menu'),open=menu?.matches(':popover-open');
  const id=active?.id,action=active?.dataset.chatAction,goal=active?.dataset.designGoal,listHidden=$('design-list-toggle')?.hidden??true;
  const keepFocus=open&&menu.contains(active);
  put(node,html);bindChatMenu(keepFocus);
  $('design-list-toggle').hidden=listHidden;$('design-list-toggle').onclick=showList;
  if(stream)node.append(stream.jump);
  if(open&&bodyShown()&&!$('design-chat-menu').matches(':popover-open'))$('design-chat-menu').showPopover();
  if(focused) {
   const target=action?node.querySelector(`[data-chat-action="${action}"]`):goal?node.querySelector(`[data-design-goal="${goal}"]`):id?$(id):null;
   (target||$('design-menu-button'))?.focus({preventScroll:true});
  }
 }
 function paintChatList(list=chatListing) {
  chatListing=list;
  const node=listNode(),top=node.scrollTop,left=node.scrollLeft,active=document.activeElement;
  const focused=node.contains(active),keys=['id','href','data-chat-group','data-chat-new','data-chat-more','data-chat-menu','data-project'];
  const timeHref=active?.matches('time[data-tip]')?active.closest('a.design-chat')?.getAttribute('href'):null;
  put(node,chatList(list,chatID,chatSource,chatFolded,chatLimits));
  bindRowMenu(node);
  node.scrollTop=top;node.scrollLeft=left;
  for(const link of node.querySelectorAll('a.design-chat'))link.onclick=event=>markPick(event);
  const back=$('design-list-back');
  back.hidden=!(narrowScreen()&&panel==='list'&&bodyReady());
  back.onclick=()=>returnToBody('design-list-toggle');
  if(focused)focusList([...node.querySelectorAll('button,a,time[data-tip]')].find(next=>timeHref?next.matches('time[data-tip]')&&next.closest('a.design-chat')?.getAttribute('href')===timeHref:next.matches('button,a')&&keys.every(key=>next.getAttribute(key)===active.getAttribute(key))));
  for(const button of node.querySelectorAll('[data-chat-new]'))button.onclick=()=>{markPick();navigate(chatPath(0,button.dataset.chatNew)).catch(fail);};
  for(const button of node.querySelectorAll('[data-chat-group]'))button.onclick=()=>{
   const key=button.dataset.chatGroup;
   if(chatFolded.has(key))chatFolded.delete(key);else chatFolded.add(key);
   try {localStorage.setItem('theora.design.folded',JSON.stringify([...chatFolded]));}catch{}
   paintChatList();
   focusList([...node.querySelectorAll('[data-chat-group]')].find(b=>b.dataset.chatGroup===key));
  };
  for(const button of node.querySelectorAll('[data-chat-more]'))button.onclick=()=>{
   const key=button.dataset.chatMore,shown=new Set([...node.querySelectorAll('a.design-chat')].map(a=>a.href));
   chatLimits.set(key,(chatLimits.get(key)||5)+5);
   paintChatList();
   const added=[...node.querySelectorAll('a.design-chat')].find(a=>!shown.has(a.href));
   focusList(added||[...node.querySelectorAll('[data-chat-more]')].find(b=>b.dataset.chatMore===key));
  };
 }
 const readMarks=new Set();
 function markRead(id,valid) {
  const chat=data?.chat;
  if(!chat||chat.id!==id||chatID!==id||document.hidden||!valid()||!bodyShown())return;
  const turns=(data.turns||[]).filter(turn=>turn.unread===true).map(turn=>turn.id);
  if(!turns.length)return;
  const key=composeKey(id)+':'+turns.join(',');
  if(readMarks.has(key))return;
  readMarks.add(key);
  // Unread badges already signal failure.
  post('/design/read',{chat:id,turns}).catch(()=>{}).finally(()=>readMarks.delete(key));
 }
 function focusChatTrigger(preferred=null) {
  const target=[typeof preferred==='string'?$(preferred):preferred,$('design-menu-button'),$('design-list-back'),$('design-list-toggle'),listFocusTarget()].find(node=>node?.isConnected&&node.checkVisibility());
  target?.focus({preventScroll:true});
 }
 let rowChatTarget=null;
 const rowTrigger=()=>rowChatTarget&&[...(listNode()?.querySelectorAll('[data-chat-menu]')||[])].find(b=>Number(b.dataset.chatMenu)===rowChatTarget.chat.id&&b.dataset.project===rowChatTarget.source);
 const rowTarget=()=>rowChatTarget&&{...rowChatTarget,chat:chatListing.chats.find(c=>c.id===rowChatTarget.chat.id&&(c.project||'')===rowChatTarget.source)||rowChatTarget.chat};
 const focusRowTrigger=()=>focusChatTrigger(rowTrigger()||listFocusTarget());
 function bindRowMenu(node) {
  let menu=$('design-row-menu');
  if(!menu){menu=document.createElement('div');menu.setAttribute('id','design-row-menu');menu.className='row-menu';menu.setAttribute('popover','auto');menu.setAttribute('role','menu');menu.setAttribute('aria-label',t('대화 메뉴'));menu.innerHTML=chatActions();node.parentElement.append(menu);}
  const open=wireChatMenu(menu,rowTrigger,rowTarget,focusRowTrigger);
  for(const button of node.querySelectorAll('[data-chat-menu]')) {
   button.setAttribute('aria-expanded',String(menu.matches(':popover-open')&&button===rowTrigger()));
   const show=last=>{
    if(menu.matches(':popover-open')&&button===rowTrigger()){menu.hidePopover();return;}
    rowTrigger()?.setAttribute('aria-expanded','false');
    rowChatTarget={chat:chatListing.chats.find(c=>c.id===Number(button.dataset.chatMenu)&&(c.project||'')===button.dataset.project),source:button.dataset.project};
    open(last);
   };
   button.onclick=()=>show(false);
   button.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();show(event.key==='ArrowUp');}};
  }
  if(menu.matches(':popover-open')){paintDelete(menu,rowTarget()?.chat);V.placeSurface(menu,rowTrigger());}
 }
 function paintDelete(menu,chat) {
  const button=menu.querySelector('[data-chat-action="delete"]');
  const note=chatDeleteReason(chat),description=menu.querySelector('[data-chat-delete-note]');
  description.textContent=note;description.hidden=!note;
  if(note){button.setAttribute('aria-disabled','true');button.setAttribute('title',note);button.setAttribute('data-tip',note);button.setAttribute('aria-description',note);}
  else for(const attr of ['aria-disabled','title','data-tip','aria-description','aria-label'])button.removeAttribute(attr);
 }
 function bindChatMenu(keepFocus=false) {
  const menu=$('design-chat-menu'),opener=$('design-menu-button');if(!menu)return;
  const open=wireChatMenu(menu,()=>opener,()=>({chat:data.chat,source:chatSource}),()=>focusChatTrigger(),keepFocus);
  opener.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();open(event.key==='ArrowUp');}};
 }
 function wireChatMenu(menu,trigger,target,returnFocus,keepFocus=false) {
  let last=false;
  menu.ontoggle=()=>{
   const open=menu.matches(':popover-open');trigger()?.setAttribute('aria-expanded',String(open));
   if(!open){keepFocus=false;if(!chatDialog?.open)returnFocus();return;}
   paintDelete(menu,target()?.chat);V.placeSurface(menu,trigger());
   const items=menu.querySelectorAll('[role=menuitem]');
   if(!keepFocus)items[last?items.length-1:0]?.focus();
   keepFocus=false;last=false;
  };
  menu.onkeydown=event=>{if(menu.matches(':popover-open'))V.menuKeys(event,menu,trigger(),()=>menu.hidePopover());};
  for(const button of menu.querySelectorAll('[data-chat-action]'))button.onclick=()=>{
   if(!menu.matches(':popover-open'))return;
   const {chat,source}=target(),action=button.dataset.chatAction;
   menu.hidePopover();
   chatAction(chat,source,action,returnFocus);
  };
  return end=>{keepFocus=false;last=end;paintDelete(menu,target()?.chat);menu.showPopover();};
 }
 function chatAction(chat,source,action,returnFocus) {
  if(action==='delete'&&chatDeleteReason(chat)){toast(chatDeleteReason(chat),'info');return;}
  if(action==='compact'){changeChat(chat,source,action,{}).catch(fail);return;}
  const dialog=document.createElement('dialog');chatDialog=dialog;
  const scope=action==='scope';
  const body=scope?`<label>${t("모드")}<select id="chat-mode"><option value="sandbox" ${chat.mode==='sandbox'?'selected':''}>${t("안전 모드")}</option><option value="unrestricted" ${chat.mode==='unrestricted'?'selected':''}>${t("자유 모드")}</option></select></label><label>${t("작업 폴더 (한 줄에 하나)")}<textarea id="chat-folders" data-user>${V.esc((chat.folders||[]).join('\n'))}</textarea></label>`:'';
  dialog.innerHTML=V.dialogShell({title:scope?t('대화 설정'):action==='delete'?t('대화 삭제'):t('대화 초기화'),note:scope?t('이 대화의 범위만 바꿉니다.'):action==='delete'?t('대화·첨부·초안을 삭제할까요? Goal과 실행 기록은 남습니다.'):t('이전 완료 턴을 다음 문맥에서 빼고 checkpoint를 비울까요? 화면 기록과 초안은 남습니다.'),body:body+'<p class="error-text" role="alert"></p>',confirm:scope?t('저장'):action==='delete'?t('삭제'):t('초기화')});
  // Avoid the global settings dispatcher.
  for(const node of dialog.querySelectorAll('[data-action]')){node.setAttribute('data-chat-dialog',node.dataset.action);node.removeAttribute('data-action');}
  let busy=false;
  dialog.addEventListener('cancel',event=>{if(busy)event.preventDefault();});
  dialog.querySelector('[data-chat-dialog="dialog-cancel"]').onclick=()=>{if(!busy)dialog.close();};
  const confirm=dialog.querySelector('[data-chat-dialog="dialog-confirm"]');
  if(action==='delete'){confirm.classList.remove('btn-accent');confirm.classList.add('btn-danger');}
  confirm.onclick=async()=>{
   if(busy||!dialog.open)return;busy=true;confirm.disabled=true;
   try {
    const fields=scope?{mode:dialog.querySelector('#chat-mode').value,folders:dialog.querySelector('#chat-folders').value.split('\n').filter(s=>s!=='')}:{};
    await changeChat(chat,source,action,fields);dialog.close();
   }catch(error){dialog.querySelector('.error-text').textContent=error.message;}
   finally{busy=false;confirm.disabled=false;}
  };
  dialog.addEventListener('close',()=>{dialog.remove();if(chatDialog===dialog)chatDialog=null;returnFocus();});
  document.body.append(dialog);dialog.showModal();
 }
 async function changeChat(chat,source,action,fields) {
  const result=await post('/design/'+action,{chat:chat.id,...fields},source);
  if(result.status!==200)throw new Error(result.error);
  if(result.warnings?.length)fail(new Error(result.warnings.map(w=>w.folder+' ('+w.operation+'): '+w.error).join('\n')));
  if(action==='delete'&&chatID===chat.id&&chatSource===source&&currentChat())await navigate('/design');else await reload();
 }
