 let stopPress=null,stopPressTimer;
 function clearStopPress() {
  stopPress=null;clearTimeout(stopPressTimer);
 }
 function stopKey(event) {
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
  const button=$('design-send');if(!button)return;
  if(!pendingTurn()||sending||stopWaiting()||stopPress&&stopPress.turn!==pendingTurn().id)clearStopPress();
  if(editor?.retry&&!editor.retry.uncertain&&!editor.editing&&!editor.input.value&&!files.length)editor.retry=null;
  const timing=$('design-timing');if(timing)timing.hidden=!pendingTurn();
  for(const mode of ['queue','steer']){const node=$('design-'+mode+'-mode');if(node){node.setAttribute('aria-pressed',String((editor?.mode||'queue')===mode));node.disabled=!!data?.chat.pending_choice;}}
  const note=$('design-delivery-note');if(note)note.textContent=editor?.editing?t('대기 메시지 수정 중 · 닫아도 작성값은 남습니다'):editor?.retry?t('전송 재시도 · 같은 요청으로 결과를 확인합니다'):stopWaiting()?t('생성 정리 중'):data?.chat.queue_paused?t('대기열 자동 전송 정지 · 보내기/지금 보내기로 재개'):!!pendingTurn()&&editor?.mode==='steer'?t('현재 단계가 끝나면 반영 (호출을 강제 중단하지 않음)'):'';
  if($('design-edit-cancel'))$('design-edit-cancel').hidden=!editor?.editing;
  button.hidden=!hasDraft()&&!editor?.retry?.uncertain;
  button.disabled=sending||!!accepted||stopWaiting()||!!data?.chat.pending_choice;
  button.setAttribute('aria-label',t('보내기 (Ctrl+Enter)'));
  const input=$('design-text');
  if(input)input.placeholder='';
  const locked=!!data?.chat.pending_choice;
  for(const id of ['design-text','design-attach','design-file-input'])if($(id))$(id).disabled=locked;
  for(const node of $('design-files')?.querySelectorAll('[data-remove-file]')||[])node.disabled=locked;
  if(locked&&note)note.textContent=t('결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다');
  if(locked) {
   button.hidden=true;
   if(note&&choiceDone(choiceState))note.textContent=t('모두 답했습니다 · 선택 보내기');
  }
  const stop=$('design-stop');
  if(stop) {
   stop.hidden=!button.hidden||!pendingTurn()&&!stopWaiting();
   stop.disabled=sending||stopWaiting();
   const label=stopWaiting()?t('생성 정리 중'):t('중지');
   stop.setAttribute('aria-label',label);stop.setAttribute('data-tip',label);
  }
  if(note&&stopPress)note.textContent=t('한 번 더 누르면 중지');
  if(note){if(!note.textContent&&pendingTurn())note.textContent=t('응답 중');note.parentElement.hidden=!note.textContent;}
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
  const mode=data?.chat.queue_paused?'steer':(editor?.mode||'queue');
  const payload={chat,text,mode:pendingTurn()?mode:'send',accepts_choices:true};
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
   if(result.status!==200){fileError=result.error;paintFiles();return;}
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
