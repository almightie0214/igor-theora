 function mountChoice(root) {
  const source=data?.chat.pending_choice,chat=chatID;
  if(!source){choiceState=null;return;}
  if(choiceState?.source!==source||choiceState.chat!==chat) {
   const questions=(data?.turns||[]).find(turn=>turn.id===source)?.decision?.questions||[];
   choiceState={chat,source,project:chatSource,questions,answers:questions.map(()=>null),open:0,retry:null,busy:false,closing:false,error:''};
  }
  const node=root.querySelector(`[data-choice="${source}"]`);if(!node)return;
  paintChoice(choiceState,node);
 }
 const validChoiceAnswer=answer=>!!answer?.option_id;
 const nextOpen=(state,from)=>state.answers.findIndex((answer,i)=>i>=from&&!validChoiceAnswer(answer));
 const choiceSummary=(state,i,answer)=>state.questions[i].options.find(o=>o.id===answer.option_id)?.label||'';
 function choiceFields(state,i) {
  const question=state.questions[i];
  return `<legend>${t("답을 선택하세요")}</legend>${question.description?`<p>${V.esc(question.description)}</p>`:''}${choiceRadios(state.source,question,i)}<div class="design-choice-next" data-choice-next hidden><button class="small-label" data-choice-advance></button></div>`;
 }
 function paintChoice(state,node) {
  const locked=state.busy||state.closing||!!state.retry;
  const close=node.querySelector('[data-choice-close]');
  close.disabled=state.busy||state.closing;
  close.onclick=()=>closeChoice(state);
  node.onkeydown=event=>{
   if(event.key!=='Enter'||!event.ctrlKey||event.isComposing)return;
   event.preventDefault();
   advanceChoice(state,node,Number(event.target.closest('[data-choice-question]')?.dataset.choiceQuestion??-1));
  };
  for(const card of node.querySelectorAll('section[data-choice-question]')) {
   const i=Number(card.dataset.choiceQuestion),answer=state.answers[i],shown=i===state.open;
   const fieldset=card.querySelector('[data-choice-fieldset]'),head=card.querySelector('[data-choice-head]');
   if(shown&&!fieldset.children.length)fieldset.innerHTML=choiceFields(state,i);
   fieldset.hidden=!shown;
   head.textContent=!shown&&validChoiceAnswer(answer)?`✓ ${state.questions[i].title}: ${choiceSummary(state,i,answer)}`:state.questions[i].title;
   head.setAttribute('aria-expanded',String(shown));head.disabled=locked;
   head.onclick=()=>{if(locked)return;state.open=shown?-1:i;paintChoice(state,node);};
   for(const radio of fieldset.querySelectorAll('[data-choice-option]')) {
    radio.checked=!!answer&&answer.option_id===radio.dataset.choiceOption;
    radio.disabled=locked;
    radio.onchange=()=>{
     if(locked)return;
     state.answers[i]={...state.answers[i],option_id:radio.dataset.choiceOption};
     paintChoice(state,node);
    };
   }
   if(fieldset.children.length) {
    paintChoiceNote(state,fieldset,i,locked);
    paintChoiceAdvance(state,node,card,i,locked);
   }
  }
  node.querySelector('[data-choice-error]').textContent=state.error;
  const status=node.querySelector('[data-choice-status]');
  status.textContent=state.closing?t('결정 카드 닫는 중…'):state.busy?t('답 확인 중…'):state.retry?t('같은 답 재확인 · 보내기 버튼을 다시 누르세요'):'';
  node.querySelector('.design-choice-foot').hidden=!status.textContent&&!state.error;
  paintSend();
 }
 function paintChoiceNote(state,fieldset,i,locked) {
  const selected=[...fieldset.querySelectorAll('[data-choice-option]')].find(radio=>radio.checked);
  if(!selected)return;
  let note=fieldset.querySelector('[data-choice-note]');
  if(!note) {
   note=document.createElement('textarea');
   note.setAttribute('data-choice-note','');note.setAttribute('rows','1');
   note.setAttribute('aria-label',t('덧붙이기 (선택)'));note.placeholder=t('덧붙이기 (선택)');
   note.value=state.answers[i].text||'';
  }
  const option=selected.closest('.design-choice-option');
  if(note.parentElement!==option) {
   const focused=document.activeElement===note,start=note.selectionStart,end=note.selectionEnd,direction=note.selectionDirection;
   option.append(note);
   if(focused)note.focus({preventScroll:true});
   note.setSelectionRange(start,end,direction);
  }
  note.disabled=locked;
  note.oninput=()=>{if(!locked)state.answers[i].text=note.value;};
 }
 function paintChoiceAdvance(state,node,card,i,locked) {
  const advance=card.querySelector('[data-choice-advance]'),done=choiceDone(state);
  card.querySelector('[data-choice-next]').hidden=state.open!==i||!validChoiceAnswer(state.answers[i]);
  const title=state.busy?t('답 확인 중…'):state.retry?t('같은 답 재확인'):done?t('선택 보내기 (Ctrl+Enter)'):t('다음 질문 (Ctrl+Enter)');
  advance.textContent=title.replace(' (Ctrl+Enter)','');
  advance.classList.toggle('btn-accent',done);
  advance.setAttribute('aria-label',title);advance.setAttribute('data-tip',title);
  advance.disabled=state.busy||state.closing||(!done&&locked);
  advance.onclick=()=>advanceChoice(state,node,i);
 }
 function advanceChoice(state,node,from) {
  if(choiceDone(state)){answerChoice(state,from);return;}
  if(state.busy||state.closing||state.retry)return;
  let next=nextOpen(state,state.open+1);if(next<0)next=nextOpen(state,0);
  state.open=next;paintChoice(state,node);
  node.querySelector(`[data-choice-question="${next}"]`)?.querySelector('[data-choice-head]').focus();
 }
 async function answerChoice(state,from=-1) {
  if(state!==choiceState||state.busy||state.closing||!choiceDone(state))return;
  if(!state.retry) {
   const model=modelDirty?$('design-model').designModel:null;
   const answers=state.answers.map(({option_id,text})=>({option_id,...(text?.trim()?{text}:{})}));
   state.retry={chat:state.chat,source_turn_id:state.source,request_id:crypto.randomUUID(),accepts_choices:true,answers,...(model?{model:{...model}}:{})};
  }
  if(state.open<0)state.open=from>=0?from:state.questions.length-1;
  state.busy=true;state.error='';mountChoice(document);
  try {
   const result=await post('/design/choice/answer',state.retry,state.project);
   if(result.status!==200){state.error=result.error;if(result.status<500)state.retry=null;}
   if(choiceState===state)await reload();
  }catch(error){if(error.cancelled)return;state.error=t('답 전송 결과 미확인 · 같은 답을 재확인하세요');fail(error);}
  finally{state.busy=false;if(choiceState===state)mountChoice(document);}
 }
 async function closeChoice(state) {
  if(state!==choiceState||state.busy||state.closing)return;
  state.closing=true;state.error='';mountChoice(document);
  try {
   const result=await post('/design/choice/close',{chat:state.chat,source_turn_id:state.source},state.project);
   if(result.status!==200&&result.status!==409){state.error=result.error;return;}
   if(chatID!==state.chat||chatSource!==state.project||!currentChat())return;
   await reload();
   if(result.status===200&&chatID===state.chat&&chatSource===state.project&&currentChat()&&!data?.chat.pending_choice)$('design-text')?.focus({preventScroll:true});
  }catch(error){if(!error.cancelled)state.error=error.message;}
  finally{state.closing=false;if(choiceState===state)mountChoice(document);}
 }
 const pendingTurn=()=>{
  const turns=(data?.turns||[]).filter(turn=>!turn.answer&&!turn.error),run=data?.chat.current_run;
  if(run)return turns.find(turn=>turn.run_id===run);
  const running=turns.find(turn=>turn.delivery==='running');if(running)return running;
  return turns.find(turn=>turn.delivery==='ready'||!turn.delivery);
 };
 const hasDraft=()=>!!$('design-text')?.value.trim()||!!files.length;
 const stopWaiting=()=>stopping||data?.chat.stopping||!!(stopTarget&&stopTarget.chat===data?.chat.id);
 const choiceDone=state=>!!state&&state.answers.length>0&&state.answers.every(validChoiceAnswer);
