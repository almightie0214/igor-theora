 function paintFiles() {changeReading(()=>{
  if(!$('design-files'))return;
  $('design-files').innerHTML=files.map((a,i)=>`<span class="design-file"><span data-user>${V.esc(a.name)} · ${size(a.bytes.length)}</span><button data-remove-file="${i}" data-user data-app-label="${t("첨부 제거")}" class="icon-btn" aria-label="${V.esc(t('{0} 제거',a.name))}">${V.icons.x}</button></span>`).join('');
  for(const [i,chip] of [...$('design-files').children].entries())if(files[i].preview)chip.prepend(files[i].preview);
  for(const button of $('design-files').querySelectorAll('[data-remove-file]'))button.onclick=()=>{if(data?.chat.pending_choice)return;if(sending)return;files.splice(Number(button.dataset.removeFile),1);editor.change++;saveCompose();paintFiles();};
  $('design-error').textContent=fileError;resizeText();
 });}
 function queueFiles(incoming) {
  if(data?.chat.pending_choice)return;
  if(sending)return;
  const e=editor,key=e.composeKey??composeKey(),editing=e.editing;e.change++;
  // Navigation may replace the editor, but not the in-flight draft this selection belongs to.
  let draft=pendingFiles.get(key);
  if(!draft){draft={key,text:e.input.value,files,jobs:0};if(!editing)pendingFiles.set(key,draft);}
  draft.jobs++;
  const visible=()=>currentEditor(editor)&&(editor.composeKey??composeKey())===draft.key&&editor.editing===editing&&!data?.chat.pending_choice;
  adding=adding.then(async()=>{
   if(visible())fileError='';
   for(const file of incoming) {
    try {
     const a=await readFile(file);
     if(editing&&!currentEditor(e))continue;
     if(visible()){draft.text=editor.input.value;draft.files=files;}
     if(draft.files.length>=5)throw Error(t('첨부는 한 턴에 5개까지입니다'));
     const next=[...draft.files,a],total=next.reduce((n,f)=>n+f.bytes.length,0),text=next.filter(f=>f.mime==='text/plain').reduce((n,f)=>n+f.bytes.length,0);
     if(total>10*1048576||text>256*1024)throw Error(t('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다'));
     draft.files=next;
     if(visible()){files=next;editor.change++;paintFiles();saveCompose();}
     else if(!editing){const value=composeValue(draft.text,next);composeTask(db=>composeIO(db,'readwrite',draft.key,value)).catch(()=>{});}
    }catch(error){if(visible()){fileError=error.message;paintFiles();}}
   }
  }).finally(()=>{if(--draft.jobs===0&&pendingFiles.get(draft.key)===draft)pendingFiles.delete(draft.key);});
 }
 function queueChoiceFiles(state,i,incoming) {
  if(state!==choiceState||state.busy||state.retry||!state.answers[i])return;
  state.jobs++;mountChoice(document);
  state.adding=state.adding.then(async()=>{
   state.error='';
   for(const file of incoming) {
    try {
     const attachment=await readFile(file);
     if(state!==choiceState)return;
     const all=state.answers.flatMap(answer=>answer?.attachments||[]);
     if(all.length>=5)throw Error(t('첨부는 한 카드에 5개까지입니다'));
     const next=[...all,attachment],total=next.reduce((n,f)=>n+f.bytes.length,0),text=next.filter(f=>f.mime==='text/plain').reduce((n,f)=>n+f.bytes.length,0);
     if(total>10*1048576||text>256*1024)throw Error(t('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다'));
     state.answers[i].attachments.push(attachment);
    }catch(error){state.error=error.message;}
   }
  }).finally(()=>{state.jobs--;if(state===choiceState)mountChoice(document);});
 }
 async function readFile(file) {
  if(!file.name||new TextEncoder().encode(file.name).length>200||/[\/\\\x00]/.test(file.name))throw Error(t('첨부 이름은 경로 구분자 없이 1–200 byte여야 합니다'));
  let blob=file,mime=file.type;
  if(mime==='image/png'||mime==='image/jpeg') {
   const image=await createImageBitmap(file);
   try {
    const longest=Math.max(image.width,image.height);
    if(longest>2000) {
     const canvas=document.createElement('canvas');canvas.width=Math.max(1,Math.round(image.width*2000/longest));canvas.height=Math.max(1,Math.round(image.height*2000/longest));
     canvas.getContext('2d').drawImage(image,0,0,canvas.width,canvas.height);
     blob=await new Promise((resolve,reject)=>canvas.toBlob(b=>b?resolve(b):reject(Error(t('이미지를 줄이지 못했습니다'))),mime,0.9));
    }
   }finally{image.close();}
   if(blob.size>5*1048576)throw Error(t('이미지는 하나에 5 MiB까지입니다'));
  }else {
   if(!mime.startsWith('text/')&&!/\.(md|go|js|ts|json|yaml|yml|toml|sql|css|html|txt|log)$/i.test(file.name))throw Error(t('text, png, jpeg 파일만 첨부할 수 있습니다'));
   mime='text/plain';
   if(blob.size>256*1024)throw Error(t('text 합계는 256 KiB까지입니다'));
  }
  const bytes=new Uint8Array(await blob.arrayBuffer());
  if(mime==='text/plain') {
   try {new TextDecoder('utf-8',{fatal:true}).decode(bytes);}catch{throw Error(t('text 파일은 UTF-8이어야 합니다'));}
   if(bytes.includes(0))throw Error(t('text 파일에는 NUL을 넣을 수 없습니다'));
  }
  let binary='';for(const b of bytes)binary+=String.fromCharCode(b);
  const preview=mime.startsWith('image/')?await imagePreview(bytes,mime,file.name):null;
  return {name:file.name,mime,bytes,data:btoa(binary),preview};
 }
 async function imagePreview(bytes,mime,name) {
  const image=await createImageBitmap(new Blob([bytes],{type:mime}));
  try {
   const preview=document.createElement('canvas'),scale=Math.min(1,96/Math.max(image.width,image.height));
   preview.width=Math.max(1,Math.round(image.width*scale));preview.height=Math.max(1,Math.round(image.height*scale));
   preview.setAttribute('role','img');preview.setAttribute('aria-label',name);
   const context=preview.getContext('2d');
   if(!context)throw Error(t('이미지 미리보기를 만들지 못했습니다'));
   context.drawImage(image,0,0,preview.width,preview.height);
   return preview;
  }finally{image.close();}
 }
 function paintQueue(root) {
  const labels={ready:t('수용됨 · 실행 대기'),queued:t('대기열'),steer:t('반영 대기 · 현재 단계가 끝나면 반영'),running:t('반영 중 · 모델 요청 대기'),done:t('작업 종료'),cancelled:t('취소됨'),steered:t('추가 지시로 이어가는 중')};
  for(const turn of data?.turns||[]) {
   const node=root.querySelector(`[data-delivery="${turn.id}"]`),p=progress.get(turn.id);
   if(node)node.textContent=(p?.runID===turn.run_id&&p?.applied&&turn.delivery!=='steered'?t('반영됨'):labels[turn.delivery]||'')+(turn.delivery==='queued'&&data.chat.queue_paused?t(' · 자동 전송 정지'):'');
  }
  for(const button of root.querySelectorAll('[data-queue-action]')) {
   button.disabled=sending||!!accepted||!!data?.chat.registering_turn_id||(!!data?.chat.pending_choice&&button.dataset.queueAction!=='cancel');
   button.onclick=()=>queueAction(button.dataset.queueAction,Number(button.dataset.turn));
  }
 }
 function renderQueue() {
  const root=document.querySelector('.design-layout');if(!root)return;
  changeReading(()=>{const focusFold=focusFoldKey();put(root.querySelector('.design-messages'),thread(data,engineState,settings?.assistant,chatSource).messages);applyFolds(root,focusFold);mountProgress(root,engineState,progressValid);paintQueue(root);mountChoice(root);mountStream(root);});
 }
 async function editQueue(turn) {
  const e=editor,change=e.change,oldFiles=files;
  if(e.composing||e.retry?.uncertain||e.editing||e.input.value||files.length){fileError=t('작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 수정하세요');paintFiles();return;}
  sending=true;paintSend();paintQueue(document);
  try {
   await adding;
   const loaded=[];
   for(const a of turn.attachments||[]) {
    const bytes=new Uint8Array(await get('/api/design/attachment/'+a.id,'arrayBuffer',e.source));let binary='';for(const b of bytes)binary+=String.fromCharCode(b);
    const preview=a.mime.startsWith('image/')?await imagePreview(bytes,a.mime,a.name):null;
    loaded.push({name:a.name,mime:a.mime,bytes,data:btoa(binary),preview});
   }
   if(!currentEditor(e)||data?.chat.pending_choice||e.change!==change||e.composing||files!==oldFiles||files.length||e.input.value)return;
   e.retry=null;e.editing={id:turn.id,edit_version:turn.edit_version};e.input.value=turn.text;e.change++;
   files=loaded;
   fileError='';paintFiles();paintModels();e.input.focus();
  }catch(error){if(!error.cancelled && currentEditor(e)){fileError=error.message;paintFiles();}}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
 async function queueAction(action,id) {
  const e=editor,turn=data?.turns.find(turn=>turn.id===id);
  if(!currentEditor(e)||!turn||sending||accepted||(data.chat.pending_choice&&action!=='cancel'))return;
  if(action==='edit'){await editQueue(turn);return;}
  const chat=chatID;
  sending=true;paintSend();paintQueue(document);
  try {
   const result=await post('/design/queue/'+action,{chat,turn:turn.id,edit_version:turn.edit_version});
   if(!currentEditor(e)||chatID!==chat)return;
   if(result.status===200&&result.input){data.turns=data.turns.map(turn=>turn.id===result.turn?result.input:turn);renderQueue();}
   else {fileError=result.error;paintFiles();}
   await reload();
  }catch(error){if(currentEditor(e))fail(error);}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
