 function closeStream() {
  if(!stream)return;
  stream.source?.close();stream.node.remove();stream.jump.remove();stream=null;
 }
 function streamActive(s) {
  const active=stream===s&&s.thread.isConnected&&chatID===s.chat&&chatSource===s.project&&currentChat();
  if(!active&&stream===s)closeStream();
  return active;
 }
 function placeStream(s) {
  const column=s.root.querySelector(`[data-message="${s.turn}:answer"] .design-answer-column`);if(!column)return;
  const reply=[...s.items.values()].some(item=>item.kind==='reply');
  s.node.classList.toggle('design-bubble',reply);s.node.classList.toggle('theirs',reply);
  const copy=s.node.querySelector('[data-copy-body]');
  if(!streamCopyText(s)||s.done)copy?.parentElement.remove();
  else if(!copy){const box=document.createElement('div');box.className='design-bubble-meta';box.innerHTML=bodyCopyButton('stream',s.turn,true);s.node.append(box);}
  const line=[...column.children].filter(node=>node.matches('.assistant-ask,[data-ask-result],.assistant-blocked')).at(-1)||column.querySelector(`[data-progress="${s.turn}"]`);
  if(line&&line.nextElementSibling!==s.node)line.parentElement.insertBefore(s.node,line.nextElementSibling);
 }
 function mountStream(root) {
  const turn=data?.turns?.find(turn=>turn.delivery==='running'&&turn.run_id&&!turn.answer&&!turn.error&&!turn.stopping);
  if(!turn||data.chat.stopping){closeStream();return;}
  if(stream&&(stream.chat!==chatID||stream.turn!==turn.id||stream.run!==turn.run_id))closeStream();
  if(!stream) {
   const node=document.createElement('div');node.className='design-stream';
   node.innerHTML=`<small class="design-stream-status" role="status"></small><div class="design-stream-items"></div><button class="small-label design-stream-jump" hidden>${t("새 응답으로 이동")}</button>`;
   stream={project:chatSource,chat:chatID,turn:turn.id,run:turn.run_id,node,jump:node.querySelector('button'),root,thread:$('design-thread'),seq:0,items:new Map(),done:false};
   const s=stream;
   s.jump.onclick=()=>{if(streamActive(s)){reading.bottom=true;applyReading();paintStreamJump();}};
   connectStream(s);
  }
  if(!stream.done)changeReading(()=>{
   placeStream(stream);
   root.querySelector('.design-heading').append(stream.jump);
  });
 }
 function streamStatus(s,text) {
  if(streamActive(s))changeReading(()=>{s.node.querySelector('.design-stream-status').textContent=text;});
 }
 function paintStreamJump() {
  if(stream)stream.jump.hidden=stream.done||!!reading?.bottom||!stream.items.size;
 }
 function connectStream(s) {
  if(document.hidden)return;
  streamStatus(s,t('실시간 응답 연결 중'));
  try {
   const source=new EventSource(projectPath(`/api/design/stream/${s.chat}?turn=${s.turn}&run=${s.run}`,s.project));s.source=source;
   source.onopen=()=>{if(streamActive(s)&&!s.done)streamStatus(s,t('실시간 응답 · 미확정'));};
   source.onerror=()=>{
    if(!streamActive(s)||s.done)return;
    streamStatus(s,source.readyState===2?t('실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요'):t('실시간 연결 끊김 · 재접속 중 (마지막 표시 유지)'));
   };
   for(const kind of ['snapshot','update','terminal'])source.addEventListener(kind,event=>{
    if(!streamActive(s)||s.done)return;
    try {receiveStream(s,kind,JSON.parse(event.data),Number(event.lastEventId));}
    catch {source.close();streamStatus(s,t('실시간 응답을 읽지 못했습니다 · 화면을 새로고침하세요'));}
   });
  }catch {streamStatus(s,t('실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요'));}
 }
 // A hidden tab keeps no connection; the server refills a reopened stream from its snapshot event.
 document.addEventListener('visibilitychange',()=>document.hidden?stream?.source?.close():stream&&streamActive(stream)&&!stream.done&&connectStream(stream));
 function receiveStream(s,kind,value,seq) {
  if(kind==='terminal') {
   if(value.chat?.id!==s.chat||!value.turns?.some(turn=>turn.id===s.turn))return;
   s.done=true;s.source.close();
   // The read-only terminal omits delivery and input state, so keep the last full detail until GET succeeds.
   changeReading(()=>{s.items.clear();s.node.querySelector('.design-stream-items').replaceChildren();s.jump.remove();placeStream(s);});
   streamStatus(s,t('응답 종료 · 저장 상태 확인 중'));
   Promise.resolve(reload()).catch(error=>{
     if(error.cancelled)return;
    streamStatus(s,t('저장 상태 확인 실패 · 화면을 새로고침하세요 (이전 상태 유지)'));
    fail(error);
   });return;
  }
  if(value.chat!==s.chat||value.turn!==s.turn||value.run!==s.run||!Number.isSafeInteger(seq)||seq<0)return;
  if(seq<s.seq||(kind==='update'&&seq===s.seq))return;
  changeReading(()=>{
   if(kind==='snapshot') {
    s.items.clear();
    s.node.querySelector('.design-stream-items').replaceChildren();
    for(const event of value.items||[])foldStream(s,event,true);
   }else {
    for(const event of value.events||[])if(event.seq>s.seq&&event.seq<=seq){foldStream(s,event);s.seq=event.seq;}
   }
   const p=progress.get(s.turn);
   if(p){p.commentary=[...s.items.values()].filter(item=>item.kind==='commentary').at(-1)?.text;paintProgress(p);}
   s.seq=seq;placeStream(s);paintStreamJump();
  });
 }
 function foldStream(s,e,snapshot=false) {
  const key=`${e.request}:${e.attempt}:${e.kind}:${e.item}`;
  let item=s.items.get(key);
  if(e.op==='reset'){item?.node?.remove();s.items.delete(key);}
  else {
   if(!item) {
    item={kind:e.kind,text:snapshot?e.text||'':'',truncated:false};s.items.set(key,item);
    if(e.kind==='reply') {
     const node=document.createElement('div');node.className='design-stream-item';
     node.innerHTML='<small></small><div class="design-stream-text"></div>';item.node=node;
     s.node.querySelector('.design-stream-items').append(node);
    }
   }
   if(e.op==='append'&&!snapshot)item.text+=e.text||'';
   if(e.op==='begin')item.text=e.text||'';
   item.truncated=item.truncated||e.truncated||e.op==='truncated';
   if(item.node) {
    item.node.querySelector('.design-stream-text').textContent=item.text.trimEnd();
    item.node.querySelector('small').textContent=t('답변 작성 중 · 미확정')+(item.truncated?t(' · 미리보기 한도 도달'):'');
   }
  }
 }
