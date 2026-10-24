 function bindAssistant(root) {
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
