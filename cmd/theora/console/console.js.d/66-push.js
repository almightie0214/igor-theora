const pushState={ready:false,busy:false,active:false,device:null,subscription:null,registration:null,key:'',message:''};
function pushPaint() {
 const box=$('push-settings');if(!box)return;
 if($('push-state').textContent!==pushState.message)$('push-state').textContent=pushState.message;
 const usable=pushState.ready&&!pushState.busy;
 box.querySelector('[data-action="push-enable"]').disabled=!usable||pushState.active||window.Notification?.permission==='denied';
 box.querySelector('[data-action="push-disable"]').disabled=!usable||(!pushState.active&&!pushState.subscription&&!pushState.device);
 box.querySelector('[data-action="push-test"]').disabled=!usable||!pushState.active;
}
function pushMessage(message) {pushState.message=t(message);pushPaint();}
function pushDB() {
 return new Promise((resolve,reject)=>{
  const request=indexedDB.open('theora-push',1);
  request.onupgradeneeded=()=>request.result.createObjectStore('state');
  request.onsuccess=()=>resolve(request.result);
  request.onerror=()=>reject(request.error);
 });
}
async function pushRecord(value,write=false) {
 const db=await pushDB();
 try{return await new Promise((resolve,reject)=>{
  const tx=db.transaction('state',write?'readwrite':'readonly'), store=tx.objectStore('state');
  const request=store.get('device');
  let result;request.onsuccess=()=>{
   result=request.result;
   if(write){
    if(value){if(result?.device===value.device)value={...value,after:Math.max(value.after,result.after)};store.put(value,'device');result=value;}
    else store.delete('device');
   }
  };
  tx.oncomplete=()=>resolve(result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error||new Error('storage aborted'));
 });}finally{db.close();}
}
function pushKey(text) {
 const bytes=atob(text.replace(/-/g,'+').replace(/_/g,'/')+'='.repeat((4-text.length%4)%4));
 return Uint8Array.from(bytes,c=>c.charCodeAt(0));
}
async function pushPost(path,data) {
 const result=await post(path,data);
 if(result.status<200||result.status>=300)throw new Error(result.error||String(result.status));
 return result;
}
let pushPreparing=null;
function pushPrepare() {
 if(pushPreparing||pushState.busy)return pushPreparing;
 pushPreparing=pushLoad().finally(()=>{pushPreparing=null;});
 return pushPreparing;
}
async function pushLoad() {
 pushState.ready=false;pushPaint();
 const ios=/iPad|iPhone|iPod/.test(navigator.userAgent||'') || (navigator.platform==='MacIntel' && navigator.maxTouchPoints>1);
 if(ios&&!navigator.standalone&&!window.matchMedia?.('(display-mode: standalone)').matches){pushMessage('홈 화면에 앱을 추가한 뒤 알림을 켜세요.');return;}
 if(!('serviceWorker' in navigator)||!('PushManager' in window)||!('Notification' in window)||!('indexedDB' in window)){
  pushMessage('이 기기는 알림을 지원하지 않습니다.');return;
 }
 try {
  const saved=await pushRecord();
  const status=await get('/api/push'+(saved?.device?'?device='+encodeURIComponent(saved.device):''));
  if(!status.supported){pushMessage('이 주소에서는 알림을 지원하지 않습니다.');return;}
  await navigator.serviceWorker.register('/push-worker.js',{scope:'/'});
  const registration=await navigator.serviceWorker.ready;
  const subscription=await registration.pushManager.getSubscription();
  Object.assign(pushState,{ready:true,device:saved||null,key:status.public_key,registration,subscription,active:!!(status.active&&subscription)});
  pushMessage(Notification.permission==='denied'?'알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.':pushState.active?'이 기기에서 알림을 받습니다.':'이 기기 알림이 꺼져 있습니다.');
 }catch(error){pushMessage('알림 상태를 확인하지 못했습니다. 다시 여세요.');}
}
async function pushEnable() {
 if(!pushState.ready||pushState.busy)return;
 pushState.busy=true;pushPaint();
 try {
  const permission=await Notification.requestPermission();
  if(permission!=='granted'){pushMessage(permission==='denied'?'알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.':'알림 권한을 허용하지 않았습니다.');return;}
  const subscription=pushState.subscription||await pushState.registration.pushManager.subscribe({userVisibleOnly:true,applicationServerKey:pushKey(pushState.key)});
  pushState.subscription=subscription;
  const result=await pushPost('/settings/push/subscribe',{endpoint:subscription.endpoint});
  const record={device:result.device,after:result.after};
  try{Object.assign(record,await pushRecord(record,true));}catch(error){
   try{await pushPost('/settings/push/unsubscribe',{device:record.device});}catch{pushState.device=record;pushMessage('기기 저장과 서버 해제에 실패했습니다. 이 기기 알림 끄기를 다시 시도하세요.');return;}
   pushMessage('기기에 알림 정보를 저장하지 못해 서버 구독을 해제했습니다.');return;
  }
  pushState.device=record;pushState.active=true;pushMessage('이 기기에서 알림을 받습니다.');
 }catch(error){pushMessage('알림을 등록하지 못했습니다. 다시 시도하세요.');}
 finally{pushState.busy=false;pushPaint();}
}
async function pushDisable() {
 if(!pushState.ready||pushState.busy)return;
 pushState.busy=true;pushPaint();
 try {
  if(pushState.device)await pushPost('/settings/push/unsubscribe',{device:pushState.device.device});
  pushState.active=false;
  if(pushState.subscription){
   try{if(!await pushState.subscription.unsubscribe())throw new Error('unsubscribe failed');pushState.subscription=null;}
   catch(error){pushMessage('서버 알림은 껐지만 브라우저 구독을 해제하지 못했습니다. 다시 시도하세요.');return;}
  }
  await pushRecord(null,true);pushState.device=null;pushMessage('이 기기 알림이 꺼져 있습니다.');
 }catch(error){pushMessage('알림을 끄지 못했습니다. 다시 시도하세요.');}
 finally{pushState.busy=false;pushPaint();}
}
async function pushTest() {
 if(!pushState.active||pushState.busy)return;
 pushState.busy=true;pushPaint();
 try{await pushPost('/settings/push/test',{device:pushState.device.device});pushMessage('테스트 알림을 전송 서비스에 보냈습니다.');}
 catch(error){pushMessage('테스트 알림을 보내지 못했습니다. 다시 시도하세요.');}
 finally{pushState.busy=false;pushPaint();}
}
function askPushDisable(button) {
 if($('settings-confirm'))return;
 const dialog=document.createElement('dialog');dialog.id='settings-confirm';
 dialog.innerHTML=V.dialogShell({title:t('이 기기 알림 끄기'),note:t('이 기기의 알림을 끌까요? 다시 받으려면 이 기기에서 켜야 합니다.'),confirm:t('이 기기 알림 끄기'),cancelAction:'settings-confirm-cancel',confirmAction:'settings-confirm-ok'});
 dialog.addEventListener('close',()=>{const accepted=dialog.returnValue==='ok';dialog.remove();returnFocus(button);if(accepted)pushDisable();});
 document.body.append(dialog);dialog.showModal();
}
onAction('push-enable',pushEnable);onAction('push-disable',askPushDisable);onAction('push-test',pushTest);
let pushBox=null;
new MutationObserver(()=>{const box=$('push-settings');if(box&&box!==pushBox){pushBox=box;pushPrepare();}else pushPaint();}).observe($('content'),{childList:true,subtree:true});
pushPrepare();
