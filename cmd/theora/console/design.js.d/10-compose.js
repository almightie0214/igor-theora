// One console owns the current draft and outstanding chat actions.
export function create(get,post,navigate,fail,reload,drawLogRun,toast) {
 let selectedDraft='',chatDialog=null;
 // A fold is page memory, not a stored choice: opening a block never posts, and
 // a new conversation starts with its secondary blocks folded (§3.2).
 const folds=new Set();
 const undoResults=new Map();
 const currentChat=()=>location.pathname==='/design/'+chatID;
 let data=null,tab='design',sending=false,stopping=false,stopTarget=null,accepted=null;
 let modelWrites=Promise.resolve(),modelChange=0,modelSaving=0,modelDirty=false;
 let settings=null,chatID=null,selected='',effort='high',tier='',contextTokens=0,modelOptions=[],modelIndex=0,files=[],adding=Promise.resolve(),fileError='',draftState=null;
 try {const value=localStorage.getItem('theora.design.draft');if(value==='open'||value==='closed')draftState=value;}catch{}
 // Serialize reads, writes and accepted-send edits so a late response cannot
 // overwrite a newer draft. Storage failures never change the live composer.
 const pendingFiles=new Map();
 let composeDB,composeQueue=Promise.resolve();
 function composeTask(action) {
  const result=composeQueue.then(async()=>{
   if(!composeDB)composeDB=new Promise((resolve,reject)=>{
    const open=indexedDB.open('theora-design',1);
    open.onupgradeneeded=()=>open.result.createObjectStore('compose');
    open.onsuccess=()=>resolve(open.result);open.onerror=()=>reject(open.error);
   });
   return action(await composeDB);
  });
  composeQueue=result.catch(()=>{});return result;
 }
 function composeIO(db,mode,key,value) {
  return new Promise((resolve,reject)=>{
   const tx=db.transaction('compose',mode),store=tx.objectStore('compose');
   const request=mode==='readonly'?store.get(key):value?.text||value?.files.length?store.put(value,key):store.delete(key);
   tx.oncomplete=()=>resolve(request.result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
  });
 }
 const composeValue=(text,items)=>({text,files:items.map(f=>({name:f.name,mime:f.mime,blob:new Blob([f.bytes],{type:f.mime})}))});
 function saveCompose() {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  if(!currentEditor(editor)||editor.editing)return;
  const key=editor.composeKey??(chatID||0),value=composeValue(editor.input.value,files);
  const pending=pendingFiles.get(key);if(pending){pending.text=editor.input.value;pending.files=files;}
  composeTask(db=>composeIO(db,'readwrite',key,value)).catch(()=>{});
 }
 async function loadCompose(e,key) {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  const change=e?.change,oldFiles=files,pending=pendingFiles.get(key);
  if(pending){e.input.value=pending.text;files=pending.files;paintFiles();resizeText();return;}
  try {
   const value=await composeTask(db=>composeIO(db,'readonly',key));
   if(!value)return;
   const loaded=await Promise.all(value.files.map(f=>readFile(new File([f.blob],f.name,{type:f.mime}))));
   if(!currentEditor(e)||(chatID||0)!==key||e.change!==change||files!==oldFiles||e.editing)return;
   e.input.value=value.text;files=loaded;paintFiles();resizeText();
  }catch{}
 }
 const sameFile=(a,b)=>a.name===b.name&&a.mime===b.mime&&a.bytes.length===b.bytes.length&&a.bytes.every((byte,i)=>byte===b.bytes[i]);
 function unsentFiles(items,sent) {
  const remaining=sent.slice();
  return items.filter(f=>{const index=remaining.findIndex(item=>sameFile(item,f));if(index<0)return true;remaining.splice(index,1);return false;});
 }
 async function acceptedCompose(chat,result,request,active) {
  if(request.edit)return;
  if((chatID||0)===chat&&!editor?.editing)await editor?.composeLoad;
  if(active()||((chatID||0)===chat&&currentEditor(editor)&&!editor.editing)) {
   editor.change++;
   if(editor.input.value===request.payload.text&&!editor.composing){editor.input.value='';resizeText();}
   files=unsentFiles(files,request.files);paintFiles();
   const value=composeValue(editor.input.value,files);
   editor.composeKey=result.chat;
   const pending=pendingFiles.get(chat);
   if(pending){pending.text=editor.input.value;pending.files=files;if(!chat){pending.key=result.chat;pendingFiles.delete(0);pendingFiles.set(result.chat,pending);}}
   composeTask(async db=>{await composeIO(db,'readwrite',result.chat,value);if(!chat)await composeIO(db,'readwrite',0,null);}).catch(()=>{});
  }else {
   const pending=pendingFiles.get(chat);
   if(pending) {
    if(pending.text===request.payload.text)pending.text='';
    pending.files=unsentFiles(pending.files,request.files);
    if(!chat){pending.key=result.chat;pendingFiles.delete(0);pendingFiles.set(result.chat,pending);}
    const value=composeValue(pending.text,pending.files);
    composeTask(async db=>{await composeIO(db,'readwrite',result.chat,value);if(!chat)await composeIO(db,'readwrite',0,null);}).catch(()=>{});
    return;
   }
   await composeTask(async db=>{
    const value=await composeIO(db,'readonly',chat)||{text:'',files:[]};
    if(value.text===request.payload.text)value.text='';
    const remaining=[],sentFiles=request.files.slice();
    for(const f of value.files) {
     const bytes=new Uint8Array(await f.blob.arrayBuffer());
     const index=sentFiles.findIndex(sent=>sent.name===f.name&&sent.mime===f.mime&&sent.bytes.length===bytes.length&&sent.bytes.every((b,i)=>b===bytes[i]));
     if(index<0)remaining.push(f);else sentFiles.splice(index,1);
    }
    value.files=remaining;await composeIO(db,'readwrite',result.chat,value);
    if(!chat)await composeIO(db,'readwrite',0,null);
   }).catch(()=>{});
  }
 }
