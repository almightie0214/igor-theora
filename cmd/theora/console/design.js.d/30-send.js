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
  if(editor?.retry&&!editor.retry.uncertain&&!editor.editing&&!editor.input.value&&!files.length)editor.retry=null;
  if($('design-edit-cancel'))$('design-edit-cancel').hidden=!editor?.editing;
  button.hidden=!!stopPress||!hasDraft()&&!editor?.retry?.uncertain;
  button.disabled=sending||!!accepted||stopWaiting()||!!data?.chat.pending_choice;
  button.setAttribute('aria-label',t('보내기 (Ctrl+Enter)'));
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
   if(result.status===200&&active()&&stream?.chat===chat&&stream.turn===turn.id){stream.done=true;stream.source?.close();stream.items.clear();stream.node.querySelector('.design-stream-items').replaceChildren();streamStatus(stream,t('생성 정지 · 저장 상태 확인 중'));}
   if(active()&&currentChat())await reload();
  }catch(error){fail(error);}
  finally{if(active()){stopping=false;paintSend();}}
 }
 async function send() {
  if(editor?.composing)return;
  if(sending || stopWaiting())return;
  if(accepted)return;
  if(data?.chat.pending_choice)return;
  const input=$('design-text'),e=editor,change=e?.change,text=input?.value||'',chat=chatID||0;
  if(!currentEditor(e))return;
   if(!chat&&$('design-project')&&!chatSource){fileError=t('프로젝트를 선택하세요');paintFiles();return;}
  const active=()=>currentEditor(e)&&chatID===chat;
  if(!e.retry?.uncertain&&new TextEncoder().encode(text).length>32768){fileError=t('메시지는 32 KiB 이하의 text여야 합니다');paintFiles();return;}
  const choice=$('design-model').value,chosenEffort=$('design-effort').value;
  const mode=data?.chat.queue_paused?'steer':pendingTurn()?'queue':'send';
  const payload={chat,text,mode,accepts_choices:true};
  if(choice&&modelDirty){const colon=choice.indexOf(':');payload.model={...$('design-model').designModel,provider:choice.slice(0,colon),model:choice.slice(colon+1),effort:chosenEffort};}
  sending=true;paintSend();
  try {
   await adding;
   if(!active())return;
   if(!e.retry?.uncertain&&!text.trim()&&!files.length){fileError=t('메시지나 첨부를 추가하세요');paintFiles();return;}
   payload.attachments=files.map(({name,mime,data})=>({name,mime,data}));
   const intent=JSON.stringify({source:chatSource,payload}),edit=e.editing;
   if(!e.retry||(!e.retry.uncertain&&e.retry.intent!==intent))e.retry={source:chatSource,intent,payload:{...payload,request_id:crypto.randomUUID()},change,files:[...files],edit};
   const request=e.retry;
   request.uncertain=true;
   const result=request.edit?await post('/design/queue/edit',{...request.payload,mode:undefined,request_id:undefined,turn:request.edit.id,edit_version:request.edit.edit_version},request.source):await post('/design/send',request.payload,request.source);
   request.uncertain=result.status>=500;
   if(result.status===200)await acceptedCompose(chat,result,request,active);
   if(!active())return;
   if(result.status!==200){fileError=result.error;paintFiles();if(request.edit&&result.status===409)await reload();return;}
   accepted={chat:result.chat,turn:result.turn};
   if(result.input){data=data||{chat:{id:result.chat},turns:[]};data.turns=data.turns.some(turn=>turn.id===result.turn)?data.turns.map(turn=>turn.id===result.turn?result.input:turn):data.turns.concat(result.input);renderQueue();}
   e.retry=null;e.editing=null;
   files=files.filter(f=>!request.files.includes(f));fileError='';paintFiles();
   if(e.change===request.change&&!e.composing){input.value='';resizeText();}
   if(request.edit)saveCompose();
   paintSend();
   if(chat)await reload().catch(error=>{if(!error.cancelled)throw error;});
   else await navigate(chatPath(result.chat,chatSource),{chat:result.chat,current:active,adopt:()=>{chatID=result.chat;}});
  } catch(error){if(currentEditor(e)){fileError=accepted?t('메시지는 수용됨 · 저장 상태를 다시 불러오세요'):t('전송 결과 미확인 · 같은 요청을 재전송하세요');paintFiles();fail(error);}}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
 return {draw,log,refreshLogs,chatIdle};
}
