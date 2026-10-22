 function mountChoice(root) {
  const source=data?.chat.pending_choice,chat=chatID;
  if(!source){endTyping();choiceState=null;return;}
  if(choiceState?.source!==source||choiceState.chat!==chat) {
   const questions=(data?.turns||[]).find(t=>t.id===source)?.decision?.questions||[];
   choiceState={chat,source,questions,answers:questions.map(()=>null),open:0,typing:false,stash:'',retry:null,busy:false,error:''};
  }
  const node=root.querySelector(`[data-choice="${source}"]`);if(!node)return;
  paintChoice(choiceState,node);
 }
// The open question is the first unanswered one until the person opens another.
 const nextOpen=(state,from)=>state.answers.findIndex((answer,i)=>i>=from&&!answer);
 function paintChoice(state,node) {
  const open=state.open;
  for(const card of node.querySelectorAll('section[data-choice-question]')) {
   const i=Number(card.dataset.choiceQuestion),answer=state.answers[i],shown=i===open;
   const fieldset=card.querySelector('[data-choice-fieldset]'),fold=card.querySelector('[data-choice-fold]');
   if(shown&&!fieldset.children.length)fieldset.innerHTML=`<legend>답을 선택하거나 직접 입력하세요</legend>${choiceRadios(state.source,state.questions[i],i)}`;
   fieldset.hidden=!shown;
   fold.hidden=!answer||shown;
   card.classList.toggle('design-choice-folded',!!answer&&!shown);
   if(!fold.hidden)fold.textContent=`✓ ${state.questions[i].title}: ${answer.option_id?choiceLabel(state,i,answer.option_id):answer.text}`;
   fold.onclick=()=>{
    if(state.busy||state.retry)return;
    endTyping();state.open=i;paintChoice(state,node);
   };
   for(const radio of fieldset.querySelectorAll('[data-choice-option]')) {
    radio.checked=(!!answer&&(answer.option_id?answer.option_id===radio.dataset.choiceOption:radio.dataset.choiceOption===''))||(state.typing&&shown&&radio.dataset.choiceOption==='');
    radio.disabled=state.busy||!!state.retry;
    radio.onchange=()=>{
     if(state.busy||state.retry)return;
     if(radio.dataset.choiceOption){
      endTyping();
      state.answers[i]={option_id:radio.dataset.choiceOption};
      // Every answered question folds, the last one too; -1 shows none open.
      state.open=nextOpen(state,0);
      paintChoice(state,node);
      return;
     }
     startTyping(state,i);paintChoice(state,node);
     // paintSend unlocks the composer, so focus only after that pass.
     $('design-text')?.focus();
    };
   }
  }
  const error=node.querySelector?.('[data-choice-error]');
  if(error)error.textContent=state.error;
  // Folding the last answer closes every question, so the card itself names
  // the send: picking an option never posts on its own.
  const send=node.querySelector?.('[data-choice-send]');
  if(send){send.disabled=!choiceDone(state)||state.typing||state.busy;send.textContent=state.busy?'답 확인 중…':state.retry?'같은 답 재확인':'선택 보내기';send.onclick=()=>answerChoice(state);}
  paintSend();
 }
 const choiceLabel=(state,i,id)=>state.questions[i].options.find(o=>o.id===id)?.label||'';
 // Direct input moves to the chat composer: its own draft is stashed, not saved.
 function startTyping(state,i) {
  if(!state.typing)state.stash=$('design-text')?.value||'';
  state.typing=true;state.open=i;
  const input=$('design-text');
  if(input){input.value='';resizeText();}
 }
 function endTyping() {
  const state=choiceState;
  if(!state?.typing)return;
  const stash=state.stash;
  state.typing=false;state.stash='';
  // Another chat's composer must not receive this card's stashed draft.
  const input=chatID===state.chat&&currentEditor(editor)?$('design-text'):null;
  if(input){input.value=stash;resizeText();}
 }
 function setChoiceAnswer(state,text) {
  state.answers[state.open]={text};
  endTyping();
  state.open=nextOpen(state,0);
  paintChoice(state,document.querySelector(`[data-choice="${state.source}"]`)||document);
 }
 async function answerChoice(state) {
  if(state!==choiceState||state.busy)return;
  if(state.answers.some(answer=>!answer))return;
  if(!state.retry) {
   const model=modelDirty?$('design-model').designModel:null;
   state.retry={chat:state.chat,source_turn_id:state.source,request_id:crypto.randomUUID(),accepts_choices:true,answers:state.answers.map(answer=>answer.option_id?{option_id:answer.option_id}:{text:answer.text}),...(model?{model:{...model}}:{})};
  }
  state.busy=true;state.error='';mountChoice(document);
  try {
   const result=await post('/design/choice/answer',state.retry);
   if(result.status!==200){state.error=result.error;if(result.status<500)state.retry=null;}
   if(choiceState===state)await reload();
  }catch(error){if(error.cancelled)return;state.error='답 전송 결과 미확인 · 같은 답을 재확인하세요';fail(error);}
  finally{state.busy=false;if(choiceState===state)mountChoice(document);}
 }
 const pendingTurn=()=>{
  const turns=(data?.turns||[]).filter(t=>!t.answer&&!t.error),run=data?.chat.current_run;
  if(run)return turns.find(t=>t.run_id===run);
  const running=turns.find(t=>t.delivery==='running');if(running)return running;
  // Without an executing run, retain Stop-before-start for a ready input.
  return turns.find(t=>t.delivery==='ready'||!t.delivery);
 };
 const hasDraft=()=>!!$('design-text')?.value.trim()||!!files.length;
 const stopWaiting=()=>stopping||data?.chat.stopping||!!(stopTarget&&stopTarget.chat===data?.chat.id);
 const choiceDone=(state)=>!!state&&state.answers.length>0&&state.answers.every(answer=>!!answer);
