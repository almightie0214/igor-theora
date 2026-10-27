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
  dialog.innerHTML=`<div class="photo-head"><button type="button" class="photo-name" data-user aria-expanded="false"></button><span class="photo-count"></span><button type="button" class="icon-btn photo-close" aria-label="${t('닫기')}" data-tip="${t('닫기')}">${V.icons.x}</button></div><div class="photo-stage"><button type="button" class="icon-btn photo-prev" aria-label="${t('이전 사진')}" data-tip="${t('이전 사진')}">${V.icons.left||'‹'}</button><div class="photo-image"><canvas role="img"></canvas><p class="photo-status" role="status"></p></div><button type="button" class="icon-btn photo-next" aria-label="${t('다음 사진')}" data-tip="${t('다음 사진')}">${V.icons.right||'›'}</button></div>`;
  const state={dialog,items,index,trigger,source,chat,sequence:0,image:null};photo=state;
  const name=dialog.querySelector('.photo-name'),prev=dialog.querySelector('.photo-prev'),next=dialog.querySelector('.photo-next');
  name.onclick=()=>name.setAttribute('aria-expanded',String(name.getAttribute('aria-expanded')!=='true'));
  prev.onclick=()=>movePhoto(-1);next.onclick=()=>movePhoto(1);
  dialog.querySelector('.photo-close').onclick=()=>closePhoto();
  dialog.addEventListener('cancel',event=>{event.preventDefault();event.stopPropagation();closePhoto();});
  dialog.addEventListener('keydown',event=>{
   if(event.isComposing)return;
   if(event.key==='Escape'){event.preventDefault();event.stopPropagation();closePhoto();}
   else if(event.key==='ArrowLeft'||event.key==='ArrowRight'){event.preventDefault();event.stopPropagation();movePhoto(event.key==='ArrowLeft'?-1:1);}
  });
  document.body.append(dialog);dialog.showModal();
  state.sizes=new ResizeObserver(()=>drawPhoto(state));state.sizes.observe(dialog.querySelector('.photo-image'));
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
  state.image?.close();state.image=null;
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
 function drawPhoto(state) {
  if(photo!==state||!state.image)return;
  const canvas=state.dialog.querySelector('canvas'),stage=state.dialog.querySelector('.photo-image'),image=state.image;
  const width=stage.clientWidth,height=stage.clientHeight;if(!width||!height)return;
  const scale=Math.min(1,width/image.width,height/image.height),ratio=window.devicePixelRatio||1;
  const w=Math.max(1,image.width*scale),h=Math.max(1,image.height*scale);
  canvas.style.width=w+'px';canvas.style.height=h+'px';canvas.width=Math.max(1,Math.round(w*ratio));canvas.height=Math.max(1,Math.round(h*ratio));
  canvas.getContext('2d').drawImage(image,0,0,canvas.width,canvas.height);
 }
 function closePhoto(back=true) {
  const state=photo;if(!state)return;
  photo=null;state.sequence++;state.sizes?.disconnect();state.image?.close();
  if(state.dialog.open)state.dialog.close();state.dialog.remove();
  if(back&&state.chat===chatID&&state.source===chatSource&&bodyShown()) {
   const trigger=state.trigger.isConnected?state.trigger:[...document.querySelectorAll('[data-photo-id]')].find(node=>node.dataset.photoId===state.trigger.dataset.photoId);
   focusChatTrigger(trigger);applyReading();
  }
 }
