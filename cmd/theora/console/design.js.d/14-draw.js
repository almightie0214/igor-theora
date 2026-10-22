 async function draw(root,id,engine,valid) {
  const entering=!root.querySelector('.design-layout');
  // A person's own pick returns to the body; an SSE redraw of the chat already
  // open leaves the pane they are using alone (§3.1).
  const picked=pickedChat;pickedChat=false;
  let list,detail,config;
  try {
   [list,detail,config]=await Promise.all([get('/api/design'),id?get('/api/design/'+id):null,entering?get('/api/settings'):null]);
  }catch(error) {
   if(!valid())return;
   if(!entering&&chatID!==id) {
    readingClose();editor=null;chatID=null;
    root.querySelector('.design-conversation').replaceChildren();
    root.querySelector('.design-draft').replaceChildren();
    // The body is empty until a retry succeeds, so the list stays operable and
    // the same chat can be chosen again (§3.1 failure boundary).
    if(narrowScreen()){panel='list';paintPanels();
     focusList(document.querySelector('.design-list a.active')||$('design-new'));}
   }
   throw error;
  }
  if(!valid())return;
  if(config)settings=config;
  const sameChat=chatID===id&&!entering;
  data=detail;
  for(const t of data?.turns||[])t.undo_result=undoResults.get(t.id);
  if(accepted?.chat===id&&detail?.turns.some(t=>t.id===accepted.turn))accepted=null;
  if(!sameChat) {
   chatDialog?.close();selectedDraft='';
   accepted=null;sending=false;
   chatID=id;files=[];fileError='';progress.clear();
   setRoomModel(data?.chat.model||settings?.roles.reviewer?.[0]);
  }
  if(sameChat&&!modelSaving&&!editor?.editing)setRoomModel(data?.chat.model);
  // Capture after the reads, without touching the connected composer. A hidden
  // body keeps the last position it showed instead of measuring a zero pane.
  const position=sameChat&&bodyShown()?captureReading($('design-thread')):sameChat&&reading?reading:{bottom:true,top:0};
  if(sameChat&&reading)position.bottom=reading.bottom;
  if(!sameChat) {
   // Opening a chat always lands on its body, whatever pane the list left open.
   const fromList=panel==='list';panel='chat';
   readingClose();editor=null;
   const panes=`<section class="design-conversation"><div class="design-heading"></div><div id="design-thread"><div class="design-messages"></div></div><div class="design-input">${inputPanel()}</div></section><section class="design-draft"></section>`;
   if(entering) {
    root.innerHTML=`<div class="design-layout"><button id="design-draft-toggle" class="icon-btn">${panelIcon}</button><aside class="design-list"></aside>${panes}</div>`;
    $('design-draft-toggle').onclick=()=>toggleDraft(!draftOpen());
   }else {
    const next=document.createElement('div');next.innerHTML=panes;
    for(const selector of ['.design-conversation','.design-draft'])root.querySelector(selector)?.replaceWith(next.querySelector(selector));
   }
   bindEditor();if(editor)editor.composeLoad=loadCompose(editor,id||0);
   updateContents(root,list,id,engine,valid,position,sameChat);
   if(fromList&&narrowScreen())$('design-list-toggle')?.focus();
   return;
  }
  if(picked&&narrowScreen()) {
   // The chosen chat is already open, so its panes and composer stay connected.
   panel='chat';
   updateContents(root,list,id,engine,valid,position,sameChat);
   $('design-list-toggle')?.focus();
   if(data?.chat)markRead(chatID,readValid);
   return;
  }
  updateContents(root,list,id,engine,valid,position,sameChat);
 }
 function bindEditor() {
  const input=$('design-text');if(!input)return;
  const e={input,composing:false,retry:null,editing:null,mode:'queue'};editor=e;e.change=0;
  for(const type of ['input','compositionstart','compositionend'])input.addEventListener(type,()=>{e.change++;});
  input.addEventListener('compositionstart',()=>{e.composing=true;});
  input.addEventListener('compositionend',()=>{e.composing=false;resizeText();});
  input.onkeydown=event=>{
   if(event.isComposing||e.composing)return;
   if(event.key==='Enter'&&event.ctrlKey){event.preventDefault();send();}
  };
  input.oninput=resizeText;
  input.addEventListener('input',saveCompose);
  input.onpaste=event=>{const images=[...event.clipboardData.items].filter(i=>i.kind==='file'&&i.type.startsWith('image/')).map(i=>i.getAsFile()).filter(Boolean);if(images.length){event.preventDefault();queueFiles(images);}};
  $('design-send').onclick=send;
  $('design-stop').onclick=stop;
  for(const mode of ['queue','steer'])$('design-'+mode+'-mode').onclick=()=>{e.mode=mode;paintSend();};
  $('design-edit-cancel').onclick=()=>{if(!sending&&!e.retry?.uncertain){e.editing=null;e.retry=null;fileError='';saveCompose();paintFiles();}};
  $('design-attach').onclick=()=>$('design-file-input').click();
  $('design-file-input').onchange=event=>{queueFiles([...event.target.files]);event.target.value='';};
  bindModels();
  paintFiles();resizeText();
 }
 function foldOf(node) {
  // Standard DOM parent navigation: a real element exposes parentElement/parentNode.
  for(let n=node;n;n=n.parentElement||n.parentNode)if(n.dataset?.fold)return n;
  return null;
 }
 // The trigger names the block it opens; the model fold also names the current
 // model, so a closed fold still reads what it would change (§3.2).
 const foldName=block=>block.dataset.fold==='model'?'모델 · '+(currentModel().model||''):block.dataset.foldLabel;
 // A fold belongs to this conversation, so another chat starts folded (§3.2).
 const foldKey=block=>block.dataset.fold==='model'?'model:'+(data?.chat?.id||0):block.dataset.fold;
 function foldFace(button,name,open) {
  const face=name+'\u0000'+open;
  if(button.designFoldFace===face)return;
  button.designFoldFace=face;button.innerHTML=V.chevron(!open)+`<span>${V.esc(name)}</span>`;
 }
 function applyFolds(root,focusFold) {
  const narrow=narrowScreen();
  // A wide screen shows every block; a narrow one folds it away until this page
  // opens it, and the trigger exists only while the screen is narrow (§3.2).
  for(const block of root.querySelectorAll('[data-fold]')) {
   let button=block.designFold;
   if(!narrow){button?.remove();block.designFold=null;block.removeAttribute('data-folded');block.removeAttribute('data-fold-open');continue;}
   if(!button||!button.isConnected){
    button=document.createElement('button');button.type='button';button.className='small-label design-fold';
    button.innerHTML=V.chevron(false)+`<span>${V.esc(block.dataset.foldLabel)}</span>`;
    block.append(button);block.designFold=button;
   }
   const open=folds.has(foldKey(block));
   button.setAttribute('aria-expanded',String(open));
   foldFace(button,foldName(block),open);
   // The trigger leads the block it opens; one marker folds the rest away.
   block.setAttribute('data-fold-open','');
   block.toggleAttribute('data-folded',!open);
   button.onclick=()=>{
    // Reading a block is a page choice: it never posts and never saves (§3.2).
    if(!folds.has(foldKey(block)))folds.add(foldKey(block));else folds.delete(foldKey(block));
    applyFolds(root,block.dataset.fold);
   };
  }
  // A turn the redraw removed leaves nothing to reopen later.
  for(const key of [...folds])if(key.startsWith('turn:')&&!root.querySelector(`[data-fold="${key}"]`))folds.delete(key);
  if(focusFold){const again=root.querySelector(`[data-fold="${focusFold}"]`)?.designFold;if(again)again.focus();}
 }
 // Every path that replaces the thread or heading DOM re-applies the folds with
 // the focus the person was using, so no redraw loses an open block (§3.2).
 // The focused trigger dies with the replaced DOM, so read it before the put.
 function focusFoldKey() {
  const active=document.activeElement;
  return active?.className?.split(' ')?.includes('design-fold')?foldOf(active)?.dataset.fold||null:null;
 }
