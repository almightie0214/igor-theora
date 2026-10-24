export function create(read,write,navigate,fail,reload,drawLogRun,toast) {
 let chatSource='',composeHome='',drawSequence=0;
 const get=(path,type,source=chatSource)=>read(path==='/api/design'||path.startsWith('/api/settings')?path:projectPath(path,source),type);
 const post=(path,body,source=chatSource)=>write(path,body,source);
 // A new draft has no project owner until it is sent.
 const composeKey=(id=chatID,source=chatSource)=>!id?0:source===composeHome?id:source+':'+id;
 let selectedDraft='',chatDialog=null;
 const folds=new Set(),chatFolded=new Set(),chatLimits=new Map();
 let chatListing=null;
 try {
  const value=JSON.parse(localStorage.getItem('theora.design.folded'));
  if(Array.isArray(value)&&value.every(id=>typeof id==='string'))for(const id of value)chatFolded.add(id);
 }catch{}
 const undoResults=new Map();
 const currentChat=()=>location.pathname==='/design/'+chatID&&(!chatSource||(new URLSearchParams(location.search).get('source')||chatSource)===chatSource);
 let data=null,tab='design',sending=false,stopping=false,stopTarget=null,accepted=null;
 let modelWrites=Promise.resolve(),modelSaving=0,modelDirty=false;
 let knownStart=null,pickChange=0,pickUnsaved=false;
 let settings=null,chatID=null,selected='',effort='high',tier='',contextTokens=0,modelOptions=[],modelIndex=0,files=[],adding=Promise.resolve(),fileError='',draftState=null;
 try {const value=localStorage.getItem('theora.design.draft');if(value==='open'||value==='closed')draftState=value;}catch{}
 // Serialization prevents late responses from overwriting newer drafts; storage failure must not clear the live composer.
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
  const key=editor.composeKey??composeKey(),value=composeValue(editor.input.value,files);
  const pending=pendingFiles.get(key);if(pending){pending.text=editor.input.value;pending.files=files;}
  composeTask(db=>composeIO(db,'readwrite',key,value)).catch(()=>{});
 }
 async function chatIdle() {
  await editor?.composeLoad;
  for(;;) {
   const attachments=adding,choices=choiceState?.adding;
   await Promise.all([attachments,choices]);
   const drafts=composeQueue;await drafts;
   if(attachments===adding && choices===choiceState?.adding && drafts===composeQueue)break;
  }
  return !!editor?.input.value || !!files.length;
 }
 async function loadCompose(e,key) {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  const change=e?.change,oldFiles=files,pending=pendingFiles.get(key);
  if(pending){e.input.value=pending.text;files=pending.files;paintFiles();resizeText();return;}
  try {
   const value=await composeTask(db=>composeIO(db,'readonly',key));
   if(!value)return;
   const loaded=await Promise.all(value.files.map(f=>readFile(new File([f.blob],f.name,{type:f.mime}))));
   if(!currentEditor(e)||composeKey()!==key||e.change!==change||files!==oldFiles||e.editing)return;
   e.input.value=value.text;files=loaded;paintFiles();resizeText();
  }catch{}
 }
 const sameFile=(a,b)=>a.name===b.name&&a.mime===b.mime&&a.bytes.length===b.bytes.length&&a.bytes.every((byte,i)=>byte===b.bytes[i]);
 function unsentFiles(items,sent) {
  const remaining=sent.slice();
  return items.filter(f=>{const index=remaining.findIndex(item=>sameFile(item,f));if(index<0)return true;remaining.splice(index,1);return false;});
 }
 async function acceptedCompose(chat,result,request,active) {
  const key=composeKey(chat,request.source),nextKey=composeKey(result.chat,request.source);
  if(request.edit)return;
  if(composeKey()===key&&!editor?.editing)await editor?.composeLoad;
  if(active()||(composeKey()===key&&currentEditor(editor)&&!editor.editing)) {
   // A shared new draft may change destination while its first send is in flight.
   if(!chat&&active()){chatSource=request.source;editor.source=request.source;}
   editor.change++;
   if(editor.input.value===request.payload.text&&!editor.composing){editor.input.value='';resizeText();}
   files=unsentFiles(files,request.files);paintFiles();
   const value=composeValue(editor.input.value,files);
   editor.composeKey=nextKey;
   const pending=pendingFiles.get(key);
   if(pending){pending.text=editor.input.value;pending.files=files;if(!chat){pending.key=nextKey;pendingFiles.delete(key);pendingFiles.set(nextKey,pending);}}
   composeTask(async db=>{await composeIO(db,'readwrite',nextKey,value);if(!chat)await composeIO(db,'readwrite',key,null);}).catch(()=>{});
  }else {
   const pending=pendingFiles.get(key);
   if(pending) {
    if(pending.text===request.payload.text)pending.text='';
    pending.files=unsentFiles(pending.files,request.files);
    if(!chat){pending.key=nextKey;pendingFiles.delete(key);pendingFiles.set(nextKey,pending);}
    const value=composeValue(pending.text,pending.files);
    composeTask(async db=>{await composeIO(db,'readwrite',nextKey,value);if(!chat)await composeIO(db,'readwrite',key,null);}).catch(()=>{});
    return;
   }
   await composeTask(async db=>{
    const value=await composeIO(db,'readonly',key)||{text:'',files:[]};
    if(value.text===request.payload.text)value.text='';
    const remaining=[],sentFiles=request.files.slice();
    for(const f of value.files) {
     const bytes=new Uint8Array(await f.blob.arrayBuffer());
     const index=sentFiles.findIndex(sent=>sent.name===f.name&&sent.mime===f.mime&&sent.bytes.length===bytes.length&&sent.bytes.every((b,i)=>b===bytes[i]));
     if(index<0)remaining.push(f);else sentFiles.splice(index,1);
    }
    value.files=remaining;await composeIO(db,'readwrite',nextKey,value);
    if(!chat)await composeIO(db,'readwrite',key,null);
   }).catch(()=>{});
  }
 }
