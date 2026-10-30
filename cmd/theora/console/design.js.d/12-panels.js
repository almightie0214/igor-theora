 const progress=new Map();
 let stream=null,choiceState=null;
 let progressTimer=null,progressValid=()=>false,engineState='stopped';
 let panel='chat',readValid=()=>false,listPlace=null,pickedChat=false;
 const narrowScreen=()=>{
  if(typeof window==='undefined')return false;
  const query=window.matchMedia?.('(width < 1000px)');
  return query?query.matches:window.innerWidth<1000;
 };
 const draftWanted=()=>draftState?draftState==='open':!!data?.drafts?.some(d=>!d.goal_id||d.ready);
 const draftOpen=()=>narrowScreen()?panel==='draft':draftWanted();
 const bodyReady=()=>!!$('design-text');
 const bodyWanted=()=>!narrowScreen()||(panel==='chat'&&bodyReady());
 const bodyPane=()=>document.querySelector('.design-layout .design-conversation');
 const bodyShown=()=>bodyWanted()&&!!bodyPane()&&!bodyPane().hidden;
 // Hidden panes lose their scroll offsets.
 const listNode=()=>document.querySelector('.design-layout .design-list');
 function saveListPlace() {const node=listNode();if(node&&!node.hidden)listPlace={top:node.scrollTop,left:node.scrollLeft};}
 function restoreListPlace() {const node=listNode();if(node&&!node.hidden&&listPlace){node.scrollTop=listPlace.top;node.scrollLeft=listPlace.left;}}
 if(typeof window!=='undefined'){
  const query=window.matchMedia?.('(width < 1000px)');
  if(query?.addEventListener)query.addEventListener('change',()=>paintPanels());
  window.matchMedia?.('(width < 689px)')?.addEventListener?.('change',()=>{
   if(!currentEditor(editor))return;
   const focusFold=focusFoldKey();
   changeReading(()=>{paintHeading();paintChatList();paintPanels();});
   applyFolds(document.querySelector('.design-layout'),focusFold);
  });
 }
 let reading=null,readingThread=null,readingClose=()=>{},readingApplied=0,readingHeight=0,readingView=0,editor=null;
 const currentEditor=e=>!!e&&editor===e&&e.input.isConnected&&$('design-text')===e.input;
 function put(node,html) {
  if(node.designHTML===html)return;
  const card=data?.chat.pending_choice&&node.matches('.design-messages')?node.querySelector(`[data-choice="${data.chat.pending_choice}"]`):null;
  if(card){putChoiceMessages(node,html,card);node.designHTML=html;return;}
  node.innerHTML=html;node.designHTML=html;
 }
 function putChoiceMessages(node,html,card) {
  // Only the question's transcript siblings change; moving the input out and back would terminate native IME.
  const staged=document.createElement('div');staged.innerHTML=html;
  const column=card.parentElement,answer=column.parentElement,article=answer.parentElement,keys=new Set();
  for(const next of [...staged.children]) {
   const key=next.dataset.threadTurn;keys.add(key);
   const current=node.querySelector(`[data-thread-turn="${key}"]`);
   if(current!==article) {if(current)current.replaceWith(next);else node.append(next);continue;}
   const nextAnswer=next.querySelector('.design-answer'),nextColumn=nextAnswer.querySelector('.design-answer-column'),nextCard=nextColumn.querySelector('[data-choice]');
   for(const [parent,keep,stagedParent,stagedKeep] of [[article,answer,next,nextAnswer],[answer,column,nextAnswer,nextColumn],[column,card,nextColumn,nextCard]]) {
    for(const child of [...parent.children])if(child!==keep)child.remove();
    for(const child of [...stagedParent.children])if(child!==stagedKeep)keep.before(child);
   }
  }
  for(const child of [...node.children])if(!keys.has(child.dataset.threadTurn))child.remove();
 }
 function applyReading() {
  // Measuring a hidden pane would overwrite the reading position with zero.
  if(!readingThread?.isConnected||!bodyShown())return;
  restoreReading(readingThread,reading);
  const next=captureReading(readingThread);next.bottom=reading.bottom;reading=next;
  readingApplied=readingThread.scrollTop;readingHeight=readingThread.scrollHeight;readingView=readingThread.clientHeight;
  paintStreamJump();
 }
 function changeReading(action) {action();applyReading();}
 function watchReading(root,position) {
  readingThread=$('design-thread');reading=position;applyReading();
  const thread=readingThread,entry=editor;
  const adjust=()=>applyReading();
  const scroll=()=>{
   if(!bodyShown())return;
   if(readingHeight!==thread.scrollHeight||readingView!==thread.clientHeight){adjust();return;}
   if(Math.abs(thread.scrollTop-readingApplied)<1)return;
   reading=captureReading(thread);readingApplied=thread.scrollTop;paintStreamJump();
  };
  const sizes=new ResizeObserver(adjust);
  for(const node of [thread,root.querySelector('.design-messages'),root.querySelector('.design-input')])sizes.observe(node);
  const leaving=new MutationObserver(()=>{if(!thread.isConnected)readingClose();});
  leaving.observe(root,{childList:true});
  thread.addEventListener('scroll',scroll);thread.addEventListener('load',adjust,true);
  readingClose=()=>{entry?.pcClose?.();closePhoto(false);chatDialog?.close();sizes.disconnect();leaving.disconnect();thread.removeEventListener('scroll',scroll);thread.removeEventListener('load',adjust,true);closeStream();clearInterval(progressTimer);progressTimer=null;readingThread=null;reading=null;};
 }
 function paintContext() {
  const node=$('design-model'),menu=document.querySelector('.design-menu-context');if(!node||!menu)return;
  const c=data?.chat,m=currentModel(),choice=m.provider+'/'+m.model;
  const window=m.context_tokens>0?m.context_tokens:modelCapability(m).context_tokens||0;
  const text=c?.context_model?(c.context_window>0?contextValue(c.context_model,c.context_used,c.context_window):`${count(c.context_used)} / ${t('창 크기 미확인')}`):window>0?`— / ${count(window)}`:t('측정값 없음');
  const percent=c?.context_model&&c.context_window>0?c.context_used/c.context_window*100:0;
  const fill=String(Math.max(0,Math.min(100,Math.round(percent)))),tone=V.quotaTone({used_percent:percent});
  const classes=tone||'';
  const ratio=c?.context_model&&c.context_window>0?`${Math.round(percent)}%`:'';
  const value=menu.querySelector('.context-value'),percentNode=menu.querySelector('.context-percent');
  if(value.textContent!==text)value.textContent=text;
  if(percentNode.textContent!==ratio)percentNode.textContent=ratio;
  if(node.className!==classes)node.className=classes;
  if(node.dataset.used!==fill){node.setAttribute('data-used',fill);node.style.setProperty('--used',fill);}
  const label=c?.context_model?`${t('마지막 완료 요청 · 턴 {0} · {1}',c.context_turn,c.context_model)}`:t('측정값 없음');
  const tip=(c?.context_model&&choice!==c.context_model?t('선택 모델 컨텍스트: 다음 요청에서 확인 · '):'')+label;
  const note=menu.querySelector('.context-note');if(note.textContent!==tip)note.textContent=tip;
  const action=$('design-action'),read=$('design-context-read');
  if(action.className!==classes)action.className=classes;
  if(action.dataset.used!==fill){action.setAttribute('data-used',fill);action.style.setProperty('--used',fill);}
  const description=t('컨텍스트')+' · '+text+(ratio?' · '+ratio:'')+' · '+tip;
  if(read.textContent!==description)read.textContent=description;
  if(read.dataset.tip!==description)read.setAttribute('data-tip',description);
  if(action.getAttribute('title')!==description)action.setAttribute('title',description);
  const name=t('모델 {0} · 추론 {1} · 컨텍스트 {2}',choice,m.effort||t('선택 없음'),text+(ratio?' · '+ratio:''));
  if(node.getAttribute('aria-label')!==name)node.setAttribute('aria-label',name);
  if(node.dataset.tip!==name)node.setAttribute('data-tip',name);
 }
 function toggleDraft(open) {
  changeReading(()=>{
   if(narrowScreen())panel=open?'draft':'chat';
   else {draftState=open?'open':'closed';try {localStorage.setItem('theora.design.draft',draftState);}catch{}}
   paintPanels();
  });
  if(open&&!$('design-draft-toggle')?.hidden)$('design-draft-toggle').focus();
  else if(!open)returnToBody('design-draft-toggle');
 }
 function paintPanels() {
  const layout=document.querySelector('.design-layout');if(!layout)return;
  const narrow=narrowScreen(),fallback=narrow&&!bodyReady();
  const list=panel==='list'||fallback,showChat=bodyWanted(),showDraft=!fallback&&draftOpen();
  if(!showChat){modelMenu(false,false);closePhoto(false);}
  saveListPlace();
  layout.classList.toggle('draft-closed',!showDraft);
  const panes=[[layout.querySelector('.design-list'),!narrow||list],[layout.querySelector('.design-conversation'),showChat],[layout.querySelector('.design-draft'),showDraft]];
  for(const [node,shown] of panes) {
   if(!node)continue;
   node.hidden=!shown;node.inert=!shown;
  }
  restoreListPlace();
  const listToggle=$('design-list-toggle'),draftToggle=$('design-draft-toggle'),back=$('design-list-back');
  if(listToggle)listToggle.hidden=!(narrow&&showChat);
  if(draftToggle)draftToggle.hidden=(narrow&&list)||fallback;
  if(back)back.hidden=!(narrow&&list&&!fallback);
  if(draftToggle){draftToggle.setAttribute('aria-expanded',String(showDraft));draftToggle.title=showDraft?t('초안 닫기'):t('초안 열기');draftToggle.setAttribute('aria-label',draftToggle.title);}
  for(const [node,shown] of panes) {
   if(!node||shown)continue;
   const menus=[...node.querySelectorAll('[popover]')];
   if(node===listNode()&&$('design-row-menu'))menus.push($('design-row-menu'));
   for(const menu of menus)if(menu.matches(':popover-open'))menu.hidePopover();
  }
  applyFolds(layout,focusFoldKey());
 }
 function focusList(node) {
  if(!node)return;
  // A browser scrolls the list to reveal a focused row; the place it showed wins.
  node.focus({preventScroll:true});
 }
 function listFocusTarget() {const node=listNode();return node?.querySelector('a.active')||node?.querySelector('[data-chat-group]');}
 function showList() {changeReading(()=>{panel='list';paintPanels();});
  focusList(listFocusTarget());}
 function markPick(event) {
  if(!narrowScreen())return;
  if(event&&(event.button>0||event.ctrlKey||event.shiftKey||event.metaKey||event.altKey))return;
  pickedChat=true;
 }
 function returnToBody(trigger) {changeReading(()=>{panel='chat';paintPanels();});
  const node=trigger&&$(trigger);if(node&&!node.hidden)node.focus();else focusEntry();
  if(narrowScreen()&&data?.chat)markRead(chatID,readValid);}
