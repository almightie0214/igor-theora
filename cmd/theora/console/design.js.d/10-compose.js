export function create(read,write,navigate,fail,reload,drawLogRun,toast) {
 let chatSource='',composeHome='',drawSequence=0,listSequence=0,listPainted=0;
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
   const request=mode==='readonly'?store.get(key):value?.state||value?.text||value?.files?.length?store.put(value,key):store.delete(key);
   tx.oncomplete=()=>resolve(request.result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
  });
 }
 const composeValue=(text,items)=>({text,files:items.map(f=>({name:f.name,mime:f.mime,blob:f.blob||=new Blob([f.bytes],{type:f.mime})}))});
 function releaseCompose(draft) {
  if(!draft.jobs&&!draft.unsaved&&pendingFiles.get(draft.key)===draft)pendingFiles.delete(draft.key);
 }
 // Text changes often and attachments rarely, so each has its own record under one draft key.
 const filesKey=key=>key+':files';
 function composeWrite(draft,attachments) {
  const key=draft.key,parts=[['text',{text:draft.text}]];
  if(attachments)parts.push(['files',{files:composeValue('',draft.files).files}]);
  draft.writes ||= new Map();
  for(const [part,value] of parts)draft.writes.set(part,value);
  draft.unsaved=true;
  return async db=>{
   const results=await Promise.allSettled(parts.map(async([part,value])=>{
    // A newer change to the same part owns the record; this write is already stale.
    if(draft.key!==key||draft.writes.get(part)!==value)return;
    await composeIO(db,'readwrite',part==='text'?key:filesKey(key),value);
    if(draft.writes.get(part)===value)draft.writes.delete(part);
   }));
   draft.unsaved=draft.writes.size>0;releaseCompose(draft);
   const failed=results.find(result=>result.status==='rejected');
   if(failed)throw failed.reason;
  };
 }
 function storeCompose(draft,attachments=false) {
  return composeTask(composeWrite(draft,attachments)).then(()=>true,()=>false);
 }
 function saveCompose(attachments=false) {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  if(!currentEditor(editor)||editor.editing)return;
  const key=editor.composeKey??composeKey();
  let draft=pendingFiles.get(key);
  if(!draft){draft={key,jobs:0};pendingFiles.set(key,draft);}
  draft.text=editor.input.value;draft.files=files;
  return storeCompose(draft,attachments===true);
 }
 async function chatIdle() {
  await editor?.composeLoad;
  for(;;) {
   const attachments=adding,choices=choiceState?.adding;
   await Promise.all([attachments,choices]);
   const drafts=composeQueue;await drafts;
   if(attachments===adding && choices===choiceState?.adding && drafts===composeQueue)break;
  }
  return !!editor?.input.value || !!files.length || [...pendingFiles.values()].some(draft=>draft.unsaved);
 }
 async function loadCompose(e,key) {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  const change=e?.change,oldFiles=files,pending=pendingFiles.get(key);
  if(pending){e.input.value=pending.text;files=pending.files;paintFiles();resizeText();return;}
  try {
   const [value,attachments]=await composeTask(db=>Promise.all([composeIO(db,'readonly',key),composeIO(db,'readonly',filesKey(key))]));
   if(!value&&!attachments)return;
   const loaded=await Promise.all((attachments?.files||[]).map(f=>readFile(new File([f.blob],f.name,{type:f.mime}))));
   if(!currentEditor(e)||composeKey()!==key||e.change!==change||files!==oldFiles||e.editing)return;
   e.input.value=value?.text||'';files=loaded;paintFiles();resizeText();
  }catch{}
 }
 const requests=new Map();
 const localRequests=()=>[...requests.values()].filter(r=>r.key===composeKey()).sort((a,b)=>a.at.localeCompare(b.at));
 const uncertainSend=()=>localRequests().some(r=>r.state==='uncertain');
 const pendingSend=()=>localRequests().some(r=>r.state==='sending'||r.state==='uncertain');
 const sendKey=r=>'send:'+r.key+':'+r.payload.request_id;
 function saveRequest(r) {
  const value={state:r.state,source:r.source,chat:r.payload.chat,payload:r.payload,files:composeValue('',r.files).files,reason:r.reason,at:r.at};
  return composeTask(db=>composeIO(db,'readwrite',sendKey(r),value));
 }
 async function deleteRequest(r) {
  await composeTask(db=>composeIO(db,'readwrite',sendKey(r),null));
  requests.delete(r.payload.request_id);
  if(currentEditor(editor)&&r.key===composeKey()){paintLocal();paintSend();}
 }
 async function loadRequests(e,key) {
  try {
   const values=await composeTask(db=>new Promise((resolve,reject)=>{
    const tx=db.transaction('compose','readonly'),prefix='send:'+key+':',values=[];
    const read=tx.objectStore('compose').openCursor(IDBKeyRange.bound(prefix,prefix+'\uffff'));
    read.onsuccess=()=>{
     const cursor=read.result;if(!cursor)return;
     if(cursor.key===prefix+cursor.value.payload.request_id)values.push(cursor.value);
     cursor.continue();
    };
    tx.oncomplete=()=>resolve(values);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
   }));
   for(const value of values) {
    const id=value.payload.request_id;if(requests.has(id))continue;
    const loaded=await Promise.all(value.files.map(f=>readFile(new File([f.blob],f.name,{type:f.mime}))));
    if(!requests.has(id))requests.set(id,{...value,key,files:loaded,state:value.state==='sending'?'uncertain':value.state});
   }
   if(currentEditor(e)){reconcileRequests();paintLocal();paintSend();}
  }catch{}
 }
 function reconcileRequests() {
  const ids=new Set((data?.turns||[]).map(turn=>turn.request_id));
  for(const r of localRequests())if(ids.has(r.payload.request_id))deleteRequest(r).catch(fail);
 }
 async function acceptedCompose(result,r,e) {
  await deleteRequest(r);
  if(r.payload.chat||!currentEditor(e)||chatID!==0)return;
  await e.composeLoad;
  if(!currentEditor(e)||chatID!==0)return;
  const key=r.key,nextKey=composeKey(result.chat,r.source);
  chatSource=r.source;e.source=r.source;e.composeKey=nextKey;
  const pending=pendingFiles.get(key)||{jobs:0};
  pending.key=nextKey;pending.text=e.input.value;pending.files=files;
  pendingFiles.delete(key);pendingFiles.set(nextKey,pending);
  const remaining=localRequests();
  await composeTask(composeWrite(pending,true));
  await composeTask(db=>Promise.all([composeIO(db,'readwrite',key,null),composeIO(db,'readwrite',filesKey(key),null)]));
  for(const other of remaining) {
   const oldKey=sendKey(other);other.key=nextKey;
   await saveRequest(other);await composeTask(db=>composeIO(db,'readwrite',oldKey,null));
  }
 }
