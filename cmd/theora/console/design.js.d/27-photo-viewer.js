 let photo=null;
 function openSentPhoto(button) {
  const source=chatSource,chat=chatID;
  const items=(data?.turns||[]).filter(turn=>turn.delivery!=='cancelled').flatMap(turn=>(turn.attachments||[]).filter(a=>a.mime==='image/png'||a.mime==='image/jpeg').map(a=>({id:String(a.id),name:a.name,mime:a.mime,read:()=>get('/api/design/attachment/'+a.id,'arrayBuffer',source)})));
  const index=items.findIndex(item=>item.id===button.dataset.photoId);
  if(index<0)return;
  openPhoto(items,index,button,source,chat);
 }
 function openPhoto(items,index,trigger,source,chat) {
  closePhoto(false);
  if(readingThread&&bodyShown()){const position=captureReading(readingThread);position.bottom=reading?.bottom??position.bottom;reading=position;}
  const dialog=document.createElement('dialog');dialog.className='design-photo-viewer';
  dialog.setAttribute('aria-label',t('사진 보기'));
  dialog.innerHTML=`<div class="photo-surface"><div class="photo-head"><button type="button" class="photo-name" data-user aria-expanded="false"></button><span class="photo-count"></span><button type="button" class="icon-btn photo-close" aria-label="${t('닫기')}" data-tip="${t('닫기')}">${V.icons.x}</button></div><div class="photo-stage"><button type="button" class="icon-btn photo-prev" aria-label="${t('이전 사진')}" data-tip="${t('이전 사진')}">${V.icons.down}</button><div class="photo-image"><canvas role="img"></canvas><p class="photo-status" role="status"></p></div><button type="button" class="icon-btn photo-next" aria-label="${t('다음 사진')}" data-tip="${t('다음 사진')}">${V.icons.down}</button></div><div class="photo-tools"><button type="button" class="small-label photo-zoom-out">${t('사진 축소')}</button><button type="button" class="small-label photo-zoom-in">${t('사진 확대')}</button><button type="button" class="small-label photo-fit">${t('화면 맞춤')}</button><button type="button" class="small-label photo-full" aria-pressed="false">${t('전체화면')}</button><span class="photo-full-status" role="status"></span></div></div>`;
  const state={dialog,surface:dialog.querySelector('.photo-surface'),items,index,trigger,source,chat,sequence:0,image:null,zoom:1,x:0,y:0,fit:0,points:new Map(),full:false,fullSequence:0};photo=state;
  const name=dialog.querySelector('.photo-name'),prev=dialog.querySelector('.photo-prev'),next=dialog.querySelector('.photo-next');
  name.onclick=()=>name.setAttribute('aria-expanded',String(name.getAttribute('aria-expanded')!=='true'));
  prev.onclick=()=>movePhoto(-1);next.onclick=()=>movePhoto(1);
  dialog.querySelector('.photo-close').onclick=()=>closePhoto();
  dialog.querySelector('.photo-zoom-in').onclick=()=>zoomPhoto(state,1.25);
  dialog.querySelector('.photo-zoom-out').onclick=()=>zoomPhoto(state,1/1.25);
  dialog.querySelector('.photo-fit').onclick=()=>fitPhoto(state);
  dialog.querySelector('.photo-full').onclick=()=>togglePhotoFull(state);
  dialog.addEventListener('cancel',event=>{event.preventDefault();event.stopPropagation();if(document.fullscreenElement!==state.surface)closePhoto();});
  dialog.addEventListener('keydown',event=>{
   if(event.isComposing)return;
   if(event.key==='Escape'){event.stopPropagation();if(document.fullscreenElement!==state.surface){event.preventDefault();closePhoto();}}
   else if(event.key==='ArrowLeft'||event.key==='ArrowRight'){event.preventDefault();event.stopPropagation();movePhoto(event.key==='ArrowLeft'?-1:1);}
   else if(event.key==='+'||event.key==='='||event.key==='-'){event.preventDefault();event.stopPropagation();zoomPhoto(state,event.key==='-'?1/1.25:1.25);}
  });
  const stage=dialog.querySelector('.photo-image');
  stage.addEventListener('wheel',event=>{event.preventDefault();const rect=stage.getBoundingClientRect();zoomPhoto(state,Math.exp(-event.deltaY*0.002),event.clientX-rect.left-rect.width/2,event.clientY-rect.top-rect.height/2);},{passive:false});
  stage.addEventListener('pointerdown',event=>photoPointerDown(state,event));
  stage.addEventListener('pointermove',event=>photoPointerMove(state,event));
  stage.addEventListener('pointerup',event=>photoPointerEnd(state,event));
  stage.addEventListener('pointercancel',()=>endPhotoGesture(state));
  stage.addEventListener('lostpointercapture',event=>{if(state.points.has(event.pointerId))endPhotoGesture(state);});
  state.fullChanged=()=>photoFullChanged(state);document.addEventListener('fullscreenchange',state.fullChanged);
  document.body.append(dialog);dialog.showModal();
  state.sizes=new ResizeObserver(()=>drawPhoto(state));state.sizes.observe(stage);
  dialog.querySelector('.photo-close').focus({preventScroll:true});applyReading();
  loadPhoto(state);
 }
 function movePhoto(delta) {
  if(!photo)return;
  const index=photo.index+delta;if(index<0||index>=photo.items.length)return;
  photo.index=index;loadPhoto(photo);
 }
 async function loadPhoto(state) {
  const sequence=++state.sequence,item=state.items[state.index],dialog=state.dialog;
  state.image?.close();state.image=null;fitPhoto(state);endPhotoGesture(state);
  const canvas=dialog.querySelector('canvas');canvas.width=1;canvas.height=1;canvas.hidden=true;
  const name=dialog.querySelector('.photo-name');name.textContent=item.name;name.title=item.name;name.setAttribute('aria-expanded','false');
  canvas.setAttribute('aria-label',item.name);
  dialog.querySelector('.photo-count').textContent=`${state.index+1} / ${state.items.length}`;
  const prev=dialog.querySelector('.photo-prev'),next=dialog.querySelector('.photo-next');
  prev.hidden=next.hidden=state.items.length===1;prev.disabled=state.index===0;next.disabled=state.index===state.items.length-1;
  const status=dialog.querySelector('.photo-status');status.textContent=t('사진을 읽는 중입니다');
  try {
   const bytes=await item.read();
   if(photo!==state||sequence!==state.sequence)return;
   const image=await createImageBitmap(new Blob([bytes],{type:item.mime}));
   if(photo!==state||sequence!==state.sequence){image.close();return;}
   state.image=image;status.textContent='';canvas.hidden=false;drawPhoto(state);
  }catch(error){if(photo===state&&sequence===state.sequence){state.image?.close();state.image=null;canvas.hidden=true;status.textContent=t('사진을 읽지 못했습니다');}}
 }
 function fitPhoto(state) {state.zoom=1;state.x=0;state.y=0;state.fit=0;drawPhoto(state);}
 function drawPhoto(state) {
  if(photo!==state||!state.image)return;
  const canvas=state.dialog.querySelector('canvas'),stage=state.dialog.querySelector('.photo-image'),image=state.image;
  const width=stage.clientWidth,height=stage.clientHeight;if(!width||!height)return;
  const fit=Math.min(1,width/image.width,height/image.height),ratio=window.devicePixelRatio||1;
  if(state.fit){state.x*=fit/state.fit;state.y*=fit/state.fit;}state.fit=fit;
  const scale=fit*state.zoom,w=image.width*scale,h=image.height*scale;
  state.x=Math.max(-Math.max(0,(w-width)/2),Math.min(Math.max(0,(w-width)/2),state.x));
  state.y=Math.max(-Math.max(0,(h-height)/2),Math.min(Math.max(0,(h-height)/2),state.y));
  canvas.style.width=width+'px';canvas.style.height=height+'px';canvas.width=Math.max(1,Math.round(width*ratio));canvas.height=Math.max(1,Math.round(height*ratio));
  canvas.getContext('2d').drawImage(image,(width/2+state.x-w/2)*ratio,(height/2+state.y-h/2)*ratio,w*ratio,h*ratio);
 }
 function zoomPhoto(state,factor,x=0,y=0,dx=0,dy=0) {
  if(!state.image||!Number.isFinite(factor)||factor<=0)return;
  const zoom=Math.max(1,state.zoom*factor),change=zoom/state.zoom;
  const nextX=x-(x-state.x)*change+dx,nextY=y-(y-state.y)*change+dy;
  if(![zoom,nextX,nextY,state.image.width*state.fit*zoom,state.image.height*state.fit*zoom].every(Number.isFinite))return;
  state.x=nextX;state.y=nextY;state.zoom=zoom;drawPhoto(state);
 }
 function photoGesture(state) {
  const points=[...state.points.values()];if(!points.length)return null;
  const a=points[0],b=points[1]||a;
  return {x:(a.x+b.x)/2,y:(a.y+b.y)/2,d:Math.hypot(a.x-b.x,a.y-b.y)};
 }
 function photoPointerDown(state,event) {
  if(!state.image||event.button>0)return;
  state.points.set(event.pointerId,{x:event.clientX,y:event.clientY});
  event.currentTarget.setPointerCapture(event.pointerId);state.gesture=photoGesture(state);
 }
 function photoPointerMove(state,event) {
  if(!state.points.has(event.pointerId))return;
  const before=state.gesture;state.points.set(event.pointerId,{x:event.clientX,y:event.clientY});const after=photoGesture(state);
  if(!before||!after)return;
  const rect=event.currentTarget.getBoundingClientRect();
  const factor=before.d>0&&after.d>0?after.d/before.d:1;
  zoomPhoto(state,factor,before.x-rect.left-rect.width/2,before.y-rect.top-rect.height/2,after.x-before.x,after.y-before.y);
  state.gesture=after;
 }
 function photoPointerEnd(state,event) {state.points.delete(event.pointerId);state.gesture=photoGesture(state);}
 function endPhotoGesture(state) {state.points.clear();state.gesture=null;}
 function photoFullChanged(state) {
  if(photo!==state)return;
  if(document.fullscreenElement===state.surface){state.nativeFull=true;return;}
  if(state.nativeFull){state.nativeFull=false;setPhotoFull(state,false);}
 }
 function setPhotoFull(state,full) {
  state.full=full;state.dialog.classList.toggle('photo-full-view',full);
  state.dialog.querySelector('.photo-full').setAttribute('aria-pressed',String(full));
  if(!full)state.dialog.querySelector('.photo-full-status').textContent='';
 }
 async function togglePhotoFull(state) {
  const sequence=++state.fullSequence;
  if(state.full){
   if(document.fullscreenElement===state.surface){try{await document.exitFullscreen();}catch(error){return;}}
   if(photo===state&&sequence===state.fullSequence)setPhotoFull(state,false);return;
  }
  setPhotoFull(state,true);
  try {
   if(!state.surface.requestFullscreen)throw new Error('unsupported');
   await state.surface.requestFullscreen();
   if(photo!==state||sequence!==state.fullSequence||!state.full){if(document.fullscreenElement===state.surface)await document.exitFullscreen();}
  }catch(error){if(photo===state&&sequence===state.fullSequence&&state.full)state.dialog.querySelector('.photo-full-status').textContent=t('브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다');}
 }
 function closePhoto(back=true) {
  const state=photo;if(!state)return;
  photo=null;state.sequence++;state.fullSequence++;state.sizes?.disconnect();state.image?.close();endPhotoGesture(state);
  document.removeEventListener('fullscreenchange',state.fullChanged);
  if(document.fullscreenElement===state.surface)document.exitFullscreen().catch(()=>{});
  if(state.dialog.open)state.dialog.close();state.dialog.remove();
  if(back&&state.chat===chatID&&state.source===chatSource&&bodyShown()) {
   const trigger=state.trigger.isConnected?state.trigger:[...document.querySelectorAll('[data-photo-id]')].find(node=>node.dataset.photoId===state.trigger.dataset.photoId);
   focusChatTrigger(trigger);applyReading();
  }
 }
