 function mountChoice(root) {
  const source=data?.chat.pending_choice,chat=chatID;
  if(!source){choiceState=null;return;}
  if(choiceState?.source!==source||choiceState.chat!==chat) {
   const questions=(data?.turns||[]).find(turn=>turn.id===source)?.decision?.questions||[];
   choiceState={chat,source,project:chatSource,questions,answers:questions.map(()=>null),open:0,retry:null,busy:false,closing:false,error:'',adding:Promise.resolve(),jobs:0};
  }
  const node=root.querySelector(`[data-choice="${source}"]`);if(!node)return;
  paintChoice(choiceState,node);
 }
 const validChoiceAnswer=answer=>!!answer&&(!!answer.option_id||!!answer.text.trim()||!!answer.attachments.length);
 const nextOpen=(state,from)=>state.answers.findIndex((answer,i)=>i>=from&&!validChoiceAnswer(answer));
 const choiceLabel=(state,i,id)=>state.questions[i].options.find(o=>o.id===id)?.label||'';
 const choiceSummary=(state,i,answer)=>{
  const text=answer.option_id?choiceLabel(state,i,answer.option_id)+(answer.text.trim()?' — '+answer.text.trim():''):answer.text;
  return text+(answer.attachments.length?t(' · 첨부 ')+answer.attachments.length:'');
 };
 function choiceFields(state,i) {
  const question=state.questions[i];
  return `<legend>${t("답을 선택하거나 직접 입력하세요")}</legend>${question.description?`<p>${V.esc(question.description)}</p>`:''}${choiceRadios(state.source,question,i)}<div class="design-choice-entry" data-choice-entry hidden><div class="design-compose"><button class="icon-btn" data-choice-attach aria-label="${t("파일 첨부")}" data-tip="${t("파일 첨부")}">${V.icons.plus}</button><textarea data-choice-note rows="1"></textarea><input type="file" data-choice-file-input multiple accept="${accept}" hidden></div><div class="design-files" data-choice-files></div></div><div class="design-choice-next" data-choice-next hidden><button class="small-label" data-choice-advance></button></div>`;
 }
 function paintChoice(state,node) {
  const locked=state.busy||state.closing||!!state.retry;
  const close=node.querySelector('[data-choice-close]');
  close.disabled=state.busy||state.closing;
  close.onclick=()=>closeChoice(state);
  node.onkeydown=event=>{
   if(event.key!=='Enter'||!event.ctrlKey||event.isComposing||event.target.designComposing)return;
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
    radio.checked=!!answer&&(answer.option_id||'')===radio.dataset.choiceOption;
    radio.disabled=locked;
    radio.onchange=()=>{
     if(locked)return;
     state.answers[i]={text:'',attachments:[],...state.answers[i],option_id:radio.dataset.choiceOption};
     paintChoice(state,node);
     if(!radio.dataset.choiceOption)fieldset.querySelector('[data-choice-note]').focus();
    };
   }
   if(fieldset.children.length)paintChoiceEntry(state,node,card,i,locked);
  }
  node.querySelector('[data-choice-error]').textContent=state.error;
  const status=node.querySelector('[data-choice-status]');
  status.textContent=state.closing?t('결정 카드 닫는 중…'):state.busy?t('답 확인 중…'):state.retry?t('같은 답 재확인 · 보내기 버튼을 다시 누르세요'):'';
  node.querySelector('.design-choice-foot').hidden=!status.textContent&&!state.error;
  paintSend();
 }
 function paintChoiceEntry(state,node,card,i,locked) {
  const answer=state.answers[i],entry=card.querySelector('[data-choice-entry]'),input=card.querySelector('[data-choice-note]');
  entry.hidden=!answer;
  if(answer) {
   const picked=[...card.querySelectorAll('[data-choice-option]')].find(radio=>radio.checked)?.closest('[data-choice-item]');
   if(picked&&entry.parentElement!==picked) {
    const focused=entry.contains(document.activeElement)?document.activeElement:null;
    picked.append(entry);focused?.focus({preventScroll:true});
   }
  }
  const label=answer?.option_id?t('덧붙이기 (선택)'):t('직접 입력');
  input.setAttribute('placeholder',label);input.setAttribute('aria-label',label);
  if(input.value!==(answer?.text||''))input.value=answer?.text||'';
  input.disabled=locked;
  input.oninput=()=>{if(locked||!answer)return;answer.text=input.value;paintChoice(state,node);};
  input.oncompositionstart=()=>{input.designComposing=true;};
  input.oncompositionend=()=>{input.designComposing=false;};
  if(answer&&state.open===i){input.style.height='auto';input.style.height=Math.min(Math.max(input.scrollHeight,28),68)+'px';}
  input.onpaste=event=>{const images=[...event.clipboardData.items].filter(item=>item.kind==='file'&&item.type.startsWith('image/')).map(item=>item.getAsFile()).filter(Boolean);if(images.length){event.preventDefault();queueChoiceFiles(state,i,images);}};
  const fileInput=card.querySelector('[data-choice-file-input]'),attach=card.querySelector('[data-choice-attach]');
  fileInput.disabled=attach.disabled=locked;
  attach.onclick=()=>fileInput.click();
  fileInput.onchange=event=>{queueChoiceFiles(state,i,[...event.target.files]);event.target.value='';};
  const chips=card.querySelector('[data-choice-files]');
  const items=answer?.attachments||[];
  for(const chip of [...chips.children])if(!items.includes(chip.choiceFile))chip.remove();
  for(const [index,file] of items.entries()) {
   let chip=[...chips.children].find(child=>child.choiceFile===file);
   if(!chip) {
    chip=document.createElement('span');chip.className='design-file';chip.choiceFile=file;
    chip.innerHTML=`${localFileLabel(file,index,'data-choice-photo')}<button data-choice-remove class="icon-btn" aria-label="${V.esc(t('{0} 제거',file.name))}" data-tip="${t("첨부 제거")}">${V.icons.x}</button>`;
    if(file.preview)chip.querySelector('[data-choice-photo]')?.prepend(file.preview);
    chips.append(chip);
   }
   const view=chip.querySelector('[data-choice-photo]');
   if(view){view.dataset.choicePhoto=String(index);bindLocalPhoto(view,items,file,answer);}
   const button=chip.querySelector('[data-choice-remove]');button.disabled=locked;
   button.onclick=()=>{
    if(locked)return;
    const focused=chip.contains(document.activeElement);
    items.splice(index,1);paintChoice(state,node);
    if(focused)(chips.children[Math.min(index,items.length-1)]?.querySelector('[data-choice-remove]')||attach).focus({preventScroll:true});
   };
  }
  paintChoiceAdvance(state,node,card,i,locked);
 }
 function paintChoiceAdvance(state,node,card,i,locked) {
  const answer=state.answers[i],advance=card.querySelector('[data-choice-advance]'),done=choiceDone(state);
  const inline=!!answer&&(!!answer.text.trim()||!!answer.attachments.length),outside=card.querySelector('[data-choice-next]');
  const focused=document.activeElement===advance;
  outside.hidden=!answer||inline;
  const target=inline?card.querySelector('.design-compose'):outside;
  if(advance.parentElement!==target) {
   target.append(advance);if(focused)advance.focus({preventScroll:true});
  }
  const title=state.busy?t('답 확인 중…'):state.retry?t('같은 답 재확인'):done?t('선택 보내기 (Ctrl+Enter)'):t('다음 질문 (Ctrl+Enter)');
  if(inline)advance.innerHTML=done?V.icons.send:V.icons.down;
  else advance.textContent=title.replace(' (Ctrl+Enter)','');
  advance.classList.toggle('icon-btn',inline);advance.classList.toggle('small-label',!inline);advance.classList.toggle('btn-accent',done);
  advance.setAttribute('aria-label',title);advance.setAttribute('data-tip',title);
  advance.disabled=state.busy||state.closing||(done?!!state.jobs:locked);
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
  if(state!==choiceState||state.busy||state.closing||state.jobs||!choiceDone(state))return;
  if(!state.retry) {
   const model=modelDirty?$('design-model').designModel:null;
   const answers=state.answers.map(answer=>{
    const text=answer.option_id?answer.text.trim():answer.text;
    return {...(answer.option_id?{option_id:answer.option_id}:{}),...(text.trim()?{text}:{}),...(answer.attachments.length?{attachments:answer.attachments.map(({name,mime,data})=>({name,mime,data}))}:{})};
   });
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
