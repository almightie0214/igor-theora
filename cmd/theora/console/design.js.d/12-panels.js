 const progress=new Map();
 let stream=null,choiceState=null;
 let progressTimer=null,progressValid=()=>false,engineState='stopped';
 // A narrow screen shows one of the body, the list and the draft; the other panes
 // stay in the document, hidden and inert (§3.1). A wide screen keeps three columns.
 let panel='chat',readValid=()=>false,listPlace=null,pickedChat=false;
 const narrowScreen=()=>{
  if(typeof window==='undefined')return false;
  const query=window.matchMedia?.('(width < 1000px)');
  return query?query.matches:window.innerWidth<1000;
 };
 const draftWanted=()=>draftState?draftState==='open':!!data?.drafts?.some(d=>!d.goal_id||d.ready);
 // The stored draft choice is a wide-screen choice: on a narrow screen the open
 // pane decides, so a stored open draft never covers the body the person entered.
 const draftOpen=()=>narrowScreen()?panel==='draft':draftWanted();
 // A failed switch clears the body and its composer, so a body without one cannot
 // be entered: the list stays the only pane and the same chat is chosen again.
 const bodyReady=()=>!!$('design-text');
 // The pane the draw intends to show, and whether that pane is really displayed
 // now: measuring or restoring the reading only happens once it is (§3.1).
 const bodyWanted=()=>!narrowScreen()||(panel==='chat'&&bodyReady());
 const bodyPane=()=>document.querySelector('.design-layout .design-conversation');
 const bodyShown=()=>bodyWanted()&&!!bodyPane()&&!bodyPane().hidden;
 // A pane taken out of display loses its scroll offset, so the list keeps the
 // place it showed whenever the body or the draft covers it (§3.1, 원칙 11).
 const listNode=()=>document.querySelector('.design-layout .design-list');
 function saveListPlace() {const node=listNode();if(node&&!node.hidden)listPlace={top:node.scrollTop,left:node.scrollLeft};}
 function restoreListPlace() {const node=listNode();if(node&&!node.hidden&&listPlace){node.scrollTop=listPlace.top;node.scrollLeft=listPlace.left;}}
 // A width change repaints the panes; it never reads the list or the chat again.
 if(typeof window!=='undefined'){
  const query=window.matchMedia?.('(width < 1000px)');
  if(query?.addEventListener)query.addEventListener('change',()=>paintPanels());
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
  // Keep the live question and both ancestors connected. Only its transcript
  // siblings change; moving the input out and back would terminate native IME.
  const staged=document.createElement('div');staged.innerHTML=html;
  const answer=card.parentElement,article=answer.parentElement,keys=new Set();
  for(const next of [...staged.children]) {
   const key=next.dataset.threadTurn;keys.add(key);
   const current=node.querySelector(`[data-thread-turn="${key}"]`);
   if(current!==article) {if(current)current.replaceWith(next);else node.append(next);continue;}
   const nextAnswer=next.querySelector('.design-answer'),nextCard=nextAnswer.querySelector('[data-choice]');
   for(const child of [...article.children])if(child!==answer)child.remove();
   for(const child of [...next.children])if(child!==nextAnswer)answer.before(child);
   for(const child of [...answer.children])if(child!==card)child.remove();
   for(const child of [...nextAnswer.children])if(child!==nextCard)card.before(child);
  }
  for(const child of [...node.children])if(!keys.has(child.dataset.threadTurn))child.remove();
 }
 function applyReading() {
  // A covered body keeps the last position it showed; measuring a hidden pane
  // would overwrite it with zero sizes (§3.1).
  if(!readingThread?.isConnected||!bodyShown())return;
  restoreReading(readingThread,reading);
  const next=captureReading(readingThread);next.bottom=reading.bottom;reading=next;
  readingApplied=readingThread.scrollTop;readingHeight=readingThread.scrollHeight;readingView=readingThread.clientHeight;
  paintStreamJump();
 }
 function changeReading(action) {action();applyReading();}
 function watchReading(root,position) {
  readingThread=$('design-thread');reading=position;applyReading();
  const thread=readingThread;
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
  readingClose=()=>{chatDialog?.close();sizes.disconnect();leaving.disconnect();thread.removeEventListener('scroll',scroll);thread.removeEventListener('load',adjust,true);closeStream();clearInterval(progressTimer);progressTimer=null;readingThread=null;reading=null;};
 }
 function paintContext() {
  const node=$('design-context');if(!node)return;
  const c=data?.chat,first=settings?.roles.reviewer?.[0];
  const colon=selected.indexOf(':');
  const choice=selected?selected.slice(0,colon)+'/'+selected.slice(colon+1):first?first.provider+'/'+first.model:'';
  const observed=contextValue(c?.context_model,c?.context_used,c?.context_window);
  const label=c?.context_model?`마지막 완료 요청 · 턴 ${c.context_turn} · ${c.context_model} 컨텍스트 ${observed}`:'측정값 없음';
  const text=' · '+(c?.context_model&&choice!==c.context_model?'선택 모델 컨텍스트: 다음 요청에서 확인 · '+label:label);
  if(node.textContent!==text){node.textContent=text;node.title=text;}
 }
 // The stored draft choice belongs to the wide three-column layout. On a narrow
 // screen one pane is open, so returning to the body is not a saved preference.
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
  saveListPlace();
  layout.classList.toggle('draft-closed',!showDraft);
  for(const [node,shown] of [[layout.querySelector('.design-list'),!narrow||list],[layout.querySelector('.design-conversation'),showChat],[layout.querySelector('.design-draft'),showDraft]]) {
   if(!node)continue;
   // A hidden pane keeps its DOM and takes no focus or press until it returns.
   node.hidden=!shown;node.inert=!shown;
  }
  restoreListPlace();
  const listToggle=$('design-list-toggle'),draftToggle=$('design-draft-toggle'),back=$('design-list-back');
  if(listToggle)listToggle.hidden=!(narrow&&showChat);
  if(draftToggle)draftToggle.hidden=(narrow&&list)||fallback;
  if(back)back.hidden=!(narrow&&list&&!fallback);
  if(draftToggle){draftToggle.setAttribute('aria-expanded',String(showDraft));draftToggle.title=showDraft?'초안 닫기':'초안 열기';draftToggle.setAttribute('aria-label',draftToggle.title);}
  applyFolds(layout,focusFoldKey());
 }
 function focusList(node) {
  if(!node)return;
  // A browser scrolls the list to reveal a focused row; the place it showed wins.
  node.focus({preventScroll:true});
 }
 function showList() {changeReading(()=>{panel='list';paintPanels();});
  focusList(document.querySelector('.design-list a.active')||$('design-new'));}
 // A plain click on a chat link or 새 대화 is a person's choice, so it returns to
 // the body even when the route lands on the chat that is already open (§3.1).
 function markPick(event) {
  if(!narrowScreen())return;
  if(event&&(event.button>0||event.ctrlKey||event.shiftKey||event.metaKey||event.altKey))return;
  pickedChat=true;
 }
 // Returning from a pane lands on its trigger or the live composer and stores
 // the turns the body now shows (§3.1). A width change does neither, and on a
 // wide screen nothing covered the body, so its draw already stored them.
 function returnToBody(trigger) {changeReading(()=>{panel='chat';paintPanels();});
  const node=trigger&&$(trigger);if(node&&!node.hidden)node.focus();else $('design-text')?.focus();
  if(narrowScreen()&&data?.chat)markRead(chatID,readValid);}
