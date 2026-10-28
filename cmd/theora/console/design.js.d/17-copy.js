 let bodyCopyScope=0;
 const streamCopyText=s=>{
  const replies=[...s.items.values()].filter(item=>item.kind==='reply');
  return replies.some(item=>item.text!=='')?replies.map(item=>item.text).join('\n\n'):'';
 };
 function bodyCopyText(button) {
  const {copyBody:kind,copyId:id}=button.dataset;
  if(kind==='local') {
   const r=requests.get(id);
   return r&&r.key===composeKey()&&button.closest('[data-local]')?.dataset.local===id?r.payload.text:null;
  }
  if(kind==='stream')return stream&&String(stream.turn)===id&&stream.node.contains(button)&&streamActive(stream)&&!stream.done?streamCopyText(stream):null;
  const turn=data?.turns?.find(turn=>String(turn.id)===id&&turn.delivery!=='cancelled');
  if(!turn||button.closest('[data-thread-turn]')?.dataset.threadTurn!==id)return null;
  if(kind==='user'&&!['answer','review','revise'].includes(turn.kind))return turn.text;
  if(kind==='answer')return turn.error?t(turn.error):turn.answer;
  return null;
 }
 function bindBodyCopy(thread) {
  thread.addEventListener('click',async event=>{
   const button=event.target.closest?.('[data-copy-body]');
   if(!button||!thread.contains(button))return;
   event.preventDefault();event.stopPropagation();
   const chat=chatID,source=chatSource,e=editor,scope=bodyCopyScope;
   const active=()=>scope===bodyCopyScope&&thread.isConnected&&$('design-thread')===thread&&currentEditor(e)&&chatID===chat&&chatSource===source&&
    location.pathname===(chat?'/design/'+chat:'/design')&&(new URLSearchParams(location.search).get('source')||source)===source;
   if(!active())return;
   const text=bodyCopyText(button);if(typeof text!=='string'||text==='')return;
   try {
    if(typeof navigator?.clipboard?.writeText!=='function')throw new Error('navigator.clipboard.writeText');
    await navigator.clipboard.writeText(text);
    if(active())toast(t('복사됨'),'info');
   }catch(error) {
    if(active())fail(new Error(t('본문을 복사하지 못했습니다')+' · '+(error?.message||String(error))));
   }
  });
 }
