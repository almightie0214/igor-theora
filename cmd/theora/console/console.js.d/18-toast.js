function closeToast(key) {
 for(const node of [...$('toasts').children])if(node.dataset.toastKey===key)removeToast(node);
 if(key==='engine')clearAreaError();
}
function removeToast(node) { clearTimeout(node.toastTimer);node.remove(); }
function armToast(node,ms=5000) {
 clearTimeout(node.toastTimer);node.toastLeft=ms;node.toastUntil=Date.now()+ms;
 node.toastTimer=setTimeout(()=>removeToast(node),ms);
}
function pauseToast(node) {
 if(!node.toastTimer)return;
 node.toastLeft=Math.max(0,node.toastUntil-Date.now());clearTimeout(node.toastTimer);node.toastTimer=0;
}
function resumeToast(node) {
 if(node.isConnected && node.toastLeft!=null && !node.dataset.toastStay && !node.toastPointer && !node.toastFocus && node.querySelector('.toast-copy').getAttribute('aria-expanded')!=='true')armToast(node,node.toastLeft);
}
function toast(message,kind='error',key='',content=null,stay=false) {
 const old=[...$('toasts').children].find(node=>key?node.dataset.toastKey===key:kind==='error' && node.getAttribute('role')==='alert' && !node.dataset.toastKey && node.dataset.message===message);
 if(old)removeToast(old);
 const node=document.createElement('div');
 node.className='toast toast-'+kind;
 node.setAttribute('role',kind==='error'?'alert':'status');
 node.dataset.toastKey=key;node.dataset.message=message;
 if(stay||kind==='error')node.dataset.toastStay='true';
 const icon=document.createElement('span');icon.className='toast-icon';icon.setAttribute('aria-hidden','true');
 icon.innerHTML=V.icons[{error:'x',success:'check',done:'check',warn:'alert',warning:'alert',info:'alert'}[kind]||'alert'];
 const copy=document.createElement('div');copy.className='toast-copy read-expand';
 copy.setAttribute('role','button');copy.setAttribute('tabindex','0');copy.setAttribute('aria-expanded','false');
 const expand=event=>{
  if(!window.matchMedia('(width < 689px)').matches || !V.readExpansion(copy,event))return;
  if(copy.getAttribute('aria-expanded')==='true')pauseToast(node);else resumeToast(node);
 };
 copy.addEventListener('click',expand);copy.addEventListener('keydown',expand);
 const title=document.createElement('strong');title.className='toast-title';title.textContent=message;copy.append(title);
 if(content){const desc=document.createElement('div');desc.className='toast-desc';desc.append(content);copy.append(desc);}
 node.append(icon,copy);
 if(key!=='partial') {
  const button=document.createElement('button');button.type='button';button.className='icon-btn toast-close';button.setAttribute('aria-label',t('알림 닫기'));button.innerHTML=V.icons.x;
  button.onclick=()=>removeToast(node);node.append(button);
 }
 $('toasts').append(node);
 if(!stay && kind!=='error')armToast(node,5000);
 node.addEventListener('pointerenter',()=>{node.toastPointer=true;pauseToast(node);});
 node.addEventListener('pointerleave',()=>{node.toastPointer=false;resumeToast(node);});
 node.addEventListener('focusin',()=>{node.toastFocus=true;pauseToast(node);});
 node.addEventListener('focusout',event=>{if(!node.contains(event.relatedTarget)){node.toastFocus=false;resumeToast(node);}});
}
// Keep the last owner's ID after clearing so an older report cannot take its place.
let areaReadAddress=addressKey, areaErrorID=0;
const areaReadSuccess=new Map(); // Latest successful request ID per path, even if no error was visible.
function fail(error,key='') {
 if(error.cancelled)return;
 const message=error.jsonSource?'JSON · '+error.jsonSource+' · '+error.message:error.message;
 toast(message,'error',key);
 leaveError(message,key,error.address??addressKey,error.readPath,error.readID);
}
function leaveError(message,key='',origin=addressKey,readPath,id=++readID) {
 if(origin!==addressKey)return;
 if(id<=Math.max(areaErrorID,areaReadSuccess.get(readPath)??0))return;
 if(['refresh','partial','quota','login'].includes(key))return;
 let node=$('area-error');
 if([...document.querySelectorAll('.error-text,.stale')].some(el=>el!==node && el.textContent.includes(message)))return;
 if(!node){node=document.createElement('p');node.id='area-error';node.className='callout error-text';node.setAttribute('role','status');$('content').before(node);}
 areaErrorID=id;node.readPath=readPath;
 if(!node.firstChild || node.textContent!==message)node.innerHTML=`${V.icons.alert}<span>${V.esc(message)}</span>`;
}
function clearAreaError(readPath,id) {
 if(areaReadAddress!==addressKey){areaReadAddress=addressKey;areaReadSuccess.clear();areaErrorID=readID;}
 const node=$('area-error');
 if(id!==undefined){
  areaReadSuccess.set(readPath,Math.max(id,areaReadSuccess.get(readPath)??0));
  if(node?.readPath!==readPath || id<=areaErrorID)return;
 }
 node?.remove();
}
function restartToasts(engine) {
 const source='engine',name=t('엔진');
 const notices=state.engineNotices??=new Map(), previous=notices.get(source);
 const readKey='engine-read:'+source;
 if(engine.error) {
  if(previous?.error!==engine.error)toast(t('{0} · 엔진 상태 확인 실패 · {1}',name,engine.error),'error',readKey);
  notices.set(source,{...previous,error:engine.error});return;
 }
 if(previous?.error)closeToast(readKey);
 const r=engine.rebuild, messages={building:t('새 바이너리 빌드 중')};
 const message=messages[r?.stage] || (r?.stage==='failed'?t('빌드 실패 · {0} · {1}',r.head.slice(0,8),r.error):'');
 const rebuild='rebuild:'+source, restart='engine-restart:'+source, lifecycle='engine-state:'+source;
 const old=$('toasts').querySelector(`[data-toast-key="${rebuild}"]`);
 const mark=JSON.stringify(r??null), restarting=!!engine.restarting && engine.state!=='stopped';
 const say=text=>name+' · '+text;
 if(previous?.mark!==mark) {
  if(message)toast(say(message),r.stage==='failed'?'error':'info',rebuild,null,true);
  if(r?.stage==='ready' || !r && old?.getAttribute('role')!=='alert')closeToast(rebuild);
 }
 if(previous?.restarting!==restarting) {
  if(restarting)toast(say(t('엔진 재시작 중')),'info',restart,null,true);else closeToast(restart);
 }
 if(previous) {
  if(engine.last_exit && engine.last_exit!==3 && engine.last_exit!==previous.lastExit)toast(say(t('엔진 오류 · exit {0}',engine.last_exit)),'error',lifecycle);
  else if(engine.state!==previous.state)toast(say(engine.state==='stopped'?t('엔진 꺼짐'):t('엔진 실행 중')),'info',lifecycle);
  else if(!restarting && engine.state==='running' && engine.pid!==previous.pid)toast(say(t('엔진 교체 완료')),'info',lifecycle);
 }
 notices.set(source,{mark,restarting,state:engine.state,pid:engine.pid,lastExit:engine.last_exit});
}
