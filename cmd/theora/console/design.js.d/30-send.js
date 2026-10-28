 let stopPress=null,stopPressTimer;
 function clearStopPress() {
  stopPress=null;clearTimeout(stopPressTimer);
 }
 function stopKey(event) {
  queueEscape(event);
  if(event.key!=='Escape'||event.repeat||event.defaultPrevented||event.isComposing||editor?.composing)return;
  if(document.querySelector(':popover-open,dialog:modal'))return;
  const turn=pendingTurn();
  if(!turn||sending||stopWaiting())return;
  event.preventDefault();
  const gap=stopPress?event.timeStamp-stopPress.at:-1;
  if(stopPress?.turn===turn.id&&gap>=0&&gap<=1000){clearStopPress();stop();return;}
  clearStopPress();stopPress={at:event.timeStamp,turn:turn.id};
  const e=editor;
  stopPressTimer=setTimeout(()=>{clearStopPress();if(currentEditor(e))paintSend();},1000);
  paintSend();
 }
 function paintSend() {
  const button=$('design-send'),focused=document.activeElement;if(!button)return;
  if(!pendingTurn()||sending||stopWaiting()||stopPress&&stopPress.turn!==pendingTurn().id)clearStopPress();
  if($('design-edit-cancel'))$('design-edit-cancel').hidden=!editor?.editing;
  button.hidden=!!stopPress||!hasDraft()&&!uncertainSend()&&!editor?.editRequest?.uncertain;
  button.disabled=sending||pendingSend()||!!accepted||stopWaiting()||!!data?.chat.pending_choice;
  const sendLabel=uncertainSend()?t('앞 메시지의 전송 결과를 먼저 확인하세요'):t('보내기 (Ctrl+Enter)');
  button.setAttribute('aria-label',sendLabel);button.setAttribute('data-tip',sendLabel);
  const input=$('design-text');
  const locked=!!data?.chat.pending_choice;
  if(input)input.placeholder=locked?t('결정 카드에 먼저 답하세요'):'';
  for(const id of ['design-text','design-attach','design-file-input'])if($(id))$(id).disabled=locked;
  for(const node of $('design-files')?.querySelectorAll('[data-remove-file]')||[])node.disabled=locked;
  if(locked)button.hidden=true;
  const stop=$('design-stop');
  if(stop) {
   stop.hidden=!button.hidden||!pendingTurn()&&!stopWaiting();
   stop.disabled=sending||stopWaiting();
   const label=stopWaiting()?t('생성 정리 중'):t('중지');
   stop.setAttribute('aria-label',label);stop.setAttribute('data-tip',label);
   stop.setAttribute('aria-busy',String(!!stopWaiting()));
   stop.classList.toggle('design-stop-armed',!!stopPress);
   put(stop,stopWaiting()?V.icons.spinner:V.icons.square);
   if(focused===button&&button.hidden&&!stop.hidden)stop.focus({preventScroll:true});
   else if(focused===stop&&stop.hidden&&!button.hidden)button.focus({preventScroll:true});
  }
  const status=$('design-stop-status');if(status)status.textContent=stopPress?t('한 번 더 누르면 중지'):'';
 }
 async function stop() {
  const turn=pendingTurn(),chat=data?.chat.id,source=chatSource;
   const active=()=>chatSource===source&&data?.chat.id===chat;
  if(!turn||!chat||sending||stopWaiting())return;
  const target={chat,turn:turn.id};
  stopping=true;paintSend();
  try {
   const result=await post('/design/stop',target);
   if(result.status===200&&active())stopTarget=target;
   else if(active()){fileError=result.error;paintFiles();}
   if(result.status===200&&active()&&stream?.chat===chat&&stream.turn===turn.id){stream.done=true;stream.source?.close();stream.items.clear();stream.node.querySelector('.design-stream-items').replaceChildren();placeStream(stream);streamStatus(stream,t('생성 정지 · 저장 상태 확인 중'));}
   if(active()&&currentChat())await reload();
  }catch(error){fail(error);}
  finally{if(active()){stopping=false;paintSend();}}
 }
 function paintLocal() {
  const node=document.querySelector('.design-local-messages');if(!node)return;
  const active=document.activeElement,focus=active?.closest?.('[data-local]')?.dataset.local;
  const action=active?.closest?.('[data-copy-body]')?'[data-copy-body]':active?.closest?.('[data-local-photo]')?`[data-local-photo="${active.closest('[data-local-photo]').dataset.localPhoto}"]`:active?.closest?.('[data-local-action]')?'[data-local-action]':'[tabindex]';
  changeReading(()=>{
   put(node,localRequests().map(localBubble).join(''));
   for(const row of node.querySelectorAll('[data-local]')) {
    const r=requests.get(row.dataset.local);
    for(const [i,chip] of [...row.querySelectorAll('.design-file')].entries()) {
     const button=chip.querySelector('[data-local-photo]');
     if(button){if(r.files[i].preview)button.prepend(r.files[i].preview);bindLocalPhoto(button,r.files,r.files[i],r);}
    }
   }
   for(const button of node.querySelectorAll('[data-local-action]')) {
    const r=requests.get(button.dataset.localAction);button.disabled=sending||!!data?.chat.pending_choice;
    button.onclick=()=>r.state==='rejected'?restoreRequest(r,true).catch(fail):transmit(r);
   }
   if(focus&&bodyShown()) {
    const row=node.querySelector('[data-local="'+focus+'"]');
    (row?.querySelector(action)||row?.querySelector('[data-local-action],[tabindex]')||row?.querySelector('[data-copy-body]')||editor?.input)?.focus({preventScroll:true});
   }
  });
 }
 async function restoreRequest(r,explicit=false) {
  const visible=currentEditor(editor)&&r.key===composeKey();
  if(visible) {
   const e=editor;await e.composeLoad;await adding;
   if(!currentEditor(e)||r.key!==composeKey())return false;
   if(pendingFiles.has(r.key)||e.composing||e.editing||e.input.value||files.length) {
    if(explicit){fileError=t('작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 되돌리세요');paintFiles();}
    return false;
   }
   e.input.value=r.payload.text;files=[...r.files];e.change++;
   const value=composeValue(e.input.value,files);
   await composeTask(db=>composeIO(db,'readwrite',r.key,value));
   await deleteRequest(r);
   if(currentEditor(e)){fileError=r.reason||'';paintFiles();paintLocal();e.input.focus({preventScroll:true});}
   return true;
  }
  if(explicit)return false;
  return composeTask(async db=>{
   const value=await composeIO(db,'readonly',r.key);
   if(pendingFiles.has(r.key)||currentEditor(editor)&&r.key===composeKey()||value?.text||value?.files.length)return false;
   const draft={key:r.key,text:r.payload.text,files:[...r.files],jobs:0};pendingFiles.set(draft.key,draft);
   try {
    await composeIO(db,'readwrite',draft.key,composeValue(draft.text,draft.files));
    await composeIO(db,'readwrite',sendKey(r),null);requests.delete(r.payload.request_id);return true;
   }finally{if(!draft.jobs&&pendingFiles.get(draft.key)===draft)pendingFiles.delete(draft.key);}
  });
 }
 async function showAccepted(result,r,e) {
  const active=()=>currentEditor(e)&&chatID===r.chat&&chatSource===r.source;
  if(!active())return;
  accepted={chat:result.chat,turn:result.turn};fileError='';paintFiles();paintLocal();
  if(result.input){data=data||{chat:{id:result.chat},turns:[]};data.turns=data.turns.some(turn=>turn.id===result.turn)?data.turns.map(turn=>turn.id===result.turn?result.input:turn):data.turns.concat(result.input);renderQueue();}
  if(r.chat)await reload().catch(error=>{if(!error.cancelled)throw error;});
  else await navigate(chatPath(result.chat,r.source),{chat:result.chat,current:active,adopt:()=>{
   if(photo?.chat===chatID){photo.chat=result.chat;photo.source=r.source;}
   chatID=result.chat;bindProject(document,chatID,{});
  }});
 }
 async function transmit(r) {
  if(sending||r.posting||r.state==='rejected'||data?.chat.pending_choice)return;
  const e=editor;r.posting=true;r.state='sending';sending=true;paintSend();paintLocal();
  let result;
  try {
   await saveRequest(r);
   result=await post('/design/send',r.payload,r.source);
   if(result.status===200){
    await acceptedCompose(result,r,e);
    const target={chat:r.payload.chat,source:r.source};
    await showAccepted(result,target,target.chat&&r.key===composeKey()?editor:e);return;
   }
   r.reason=result.error||'';r.state=result.status>=500?'uncertain':'rejected';
   await saveRequest(r);
   if(r.state==='rejected')await restoreRequest(r);
   if(currentEditor(e)){fileError=r.reason;paintFiles();}
  }catch(error) {
   if(!result){r.state='uncertain';await saveRequest(r).catch(()=>{});}
   if(currentEditor(e)){fileError=result?.status===200?t('메시지는 수용됨 · 저장 상태를 다시 불러오세요'):result?error.message:t('전송 결과 미확인 · 같은 요청을 재전송하세요');paintFiles();fail(error);}
  }finally{
   r.posting=false;
   if(currentEditor(e))sending=false;
   if(currentEditor(editor)&&r.key===composeKey()){paintSend();paintLocal();paintQueue(document);}
  }
 }
 async function sendEdit(e,payload) {
  const request=e.editRequest?.uncertain?e.editRequest:{payload,change:e.change,files:[...files],edit:e.editing,source:e.source};
  e.editRequest=request;request.uncertain=true;
  const result=await post('/design/queue/edit',{...request.payload,mode:undefined,turn:request.edit.id,edit_version:request.edit.edit_version},request.source);
  request.uncertain=result.status>=500;
  if(!currentEditor(e))return;
  if(result.status!==200){fileError=result.error;paintFiles();if(result.status===409)await reload();return;}
  e.editRequest=null;e.editing=null;files=files.filter(f=>!request.files.includes(f));
  if(e.change===request.change&&!e.composing)e.input.value='';
  fileError='';saveCompose();paintFiles();await showAccepted(result,{chat:chatID,source:e.source},e);
 }
 async function send() {
  const e=editor;
  if(!currentEditor(e)||e.composing||sending||pendingSend()||stopWaiting()||accepted||data?.chat.pending_choice)return;
  if(!chatID&&$('design-project')&&!chatSource){fileError=t('프로젝트를 선택하세요');paintFiles();return;}
  sending=true;paintSend();
  try {
   await e.composeLoad;await adding;
   if(!currentEditor(e)||e.composing||pendingSend()||stopWaiting()||accepted||data?.chat.pending_choice)return;
   if(e.editRequest?.uncertain){await sendEdit(e,e.editRequest.payload);return;}
   const text=e.input.value,chat=chatID||0;
   if(new TextEncoder().encode(text).length>32768){fileError=t('메시지는 32 KiB 이하의 text여야 합니다');paintFiles();return;}
   if(!text.trim()&&!files.length){fileError=t('메시지나 첨부를 추가하세요');paintFiles();return;}
   const choice=$('design-model').value,mode=data?.chat.queue_paused?'steer':pendingTurn()?'queue':'send';
   const payload={chat,text,mode,accepts_choices:true,attachments:files.map(({name,mime,data})=>({name,mime,data}))};
   if(choice&&modelDirty){const colon=choice.indexOf(':');payload.model={...$('design-model').designModel,provider:choice.slice(0,colon),model:choice.slice(colon+1),effort:$('design-effort').value};}
   if(e.editing){await sendEdit(e,payload);return;}
   const r={key:composeKey(),source:chatSource,payload:{...payload,request_id:crypto.randomUUID()},files:[...files],state:'sending',at:new Date(localRequests().reduce((at,r)=>Math.max(at,Date.parse(r.at)+1),Date.now())).toISOString(),reason:''};
   const change=e.change,items=files;
   requests.set(r.payload.request_id,r);
   try{await saveRequest(r);}catch(error){requests.delete(r.payload.request_id);throw error;}
   if(!currentEditor(e)){await deleteRequest(r);return;}
   if(e.change===change&&!e.composing)e.input.value='';
   files=files===items?[]:files.filter(f=>!r.files.includes(f));
   e.change++;fileError='';saveCompose();paintFiles();paintLocal();
   sending=false;await transmit(r);
  }catch(error){if(currentEditor(e)){fileError=e.editRequest?.uncertain?t('전송 결과 미확인 · 같은 요청을 재전송하세요'):error.message;paintFiles();fail(error);}}
  finally{if(currentEditor(e)){sending=false;paintSend();paintLocal();paintQueue(document);}}
 }
 return {draw,log,refreshLogs,chatIdle};
}
