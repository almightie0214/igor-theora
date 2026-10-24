 function assistantClocks(root) {
  for(const clock of root.querySelectorAll('[data-ask-until]')) {
   const seconds=Math.max(0,Math.ceil((Date.parse(clock.dataset.askUntil)-Date.now())/1000));
   clock.textContent=`${t('(남은 시간 {0}:{1})',Math.floor(seconds/60),String(seconds%60).padStart(2,'0'))}`;
   if(!seconds)clock.closest('.assistant-ask').innerHTML=`<p data-ask-result>${t("만료 · 실행하지 않음")}</p>`;
  }
 }
 function bindAssistant(root) {
  assistantClocks(root);
  for(const button of root.querySelectorAll('[data-assistant-decision]'))button.onclick=async()=>{
   const card=button.closest('.assistant-ask');
   for(const b of card.querySelectorAll('button'))b.disabled=true;
   try {
    const result=await post('/design/decide',{run:Number(card.dataset.askRun),seq:Number(card.dataset.askSeq),decision:button.dataset.assistantDecision});
    if(result.status!==200||result.warning){fileError=result.warning||result.error;paintFiles();}
    await reload();
   }catch(error){card.querySelector('.error-text').textContent=error.message;for(const b of card.querySelectorAll('button'))b.disabled=false;fail(error);}
  };
  for(const button of root.querySelectorAll('[data-assistant-undo]'))button.onclick=()=>{
   const turn=data.turns.find(turn=>turn.id===Number(button.dataset.assistantUndo)),source=chatSource;
   V.confirmAssistantUndo(turn,button,async()=>{
    const result=await post('/design/undo',{turn:turn.id},source);
    if(result.status!==200)throw new Error(result.error);
    undoResults.set(composeKey(turn.id,source),t('되돌림: {0}\n뒤에 바뀌어 건너뜀: {1}',result.restored.join(', ')||t('없음'),result.skipped.join(', ')||t('없음')));
   },()=>reload().catch(fail));
  };
 }
