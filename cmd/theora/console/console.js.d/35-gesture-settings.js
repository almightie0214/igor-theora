function applyGestureSettings(value) {
 gesturePreferences.apply(value);
 const toggle=document.querySelector('[data-action="gesture-toggle"]');
 toggle?.setAttribute('aria-pressed',String(value.enabled));
 const list=$('gesture-bindings');
 if(list)keepFocus(list,()=>{list.innerHTML=V.gestureRows(gesturePreferences.read().bindings);},{others:['[data-action="gesture-add"]']});
 autosave('gestures');
}
function saveGestureSettings() {
 saveMark('gestures','saving');
 try {
  gesturePreferences.save();state.saveDrafts.delete('gestures');saveMark('gestures','saved');
 }catch(error){settingsError('gestures',t('현재 화면에만 적용됨. 저장하지 못했습니다.'));}
}
function gestureEditor(dialog,binding) {
 const target=$('gesture-recording'),output=$('gesture-sequence'),shape=$('gesture-shape'),line=target.querySelector('polyline'),svg=target.querySelector('svg');
 let sequence=binding?.sequence||'';
 const paint=(value=sequence,points=[])=>{
  output.textContent=value?V.gestureArrows(value):t('제스처를 그리거나 방향 버튼을 누르세요.');
  shape.innerHTML=V.gestureShape(value);
  const rect=target.getBoundingClientRect();
  svg.setAttribute('viewBox',`0 0 ${rect.width||1} ${rect.height||1}`);
  line.setAttribute('points',points.map(point=>`${point.x-rect.left},${point.y-rect.top}`).join(' '));
 };
 const clearError=()=>{target.removeAttribute('aria-invalid');$('gesture-error').textContent='';};
 const callbacks={
  progress:value=>{if(dialog.open)paint(value.sequence,value.points);},
  complete:value=>{if(!dialog.open)return;sequence=value.sequence;clearError();paint();},
  cancel:()=>paint()
 };
 let close=openMouseRecording(target,callbacks);
 dialog.addEventListener('close',()=>close());
 dialog.querySelector('form').addEventListener('click',event=>{
  const button=event.target.closest('[data-action]');
  if(!button || !['gesture-direction','gesture-erase','gesture-clear'].includes(button.dataset.action))return;
  close();
  if(button.dataset.action==='gesture-direction')sequence=G.normalizeSequence(sequence+button.dataset.direction);
  else sequence=button.dataset.action==='gesture-erase'?sequence.slice(0,-1):'';
  clearError();paint();close=openMouseRecording(target,callbacks);
 });
 $('gesture-action').addEventListener('change',()=>{$('gesture-action').removeAttribute('aria-invalid');$('gesture-action-error').textContent='';});
 paint();return ()=>sequence;
}
function gestureFieldError(field,error,message) {
 $(error).textContent=message;$(field).setAttribute('aria-invalid','true');$(field).focus({preventScroll:true});
}
function openGestureDialog(button,remove=false) {
 if($('gesture-dialog'))return;
 const sequence=button.dataset.sequence,binding=gesturePreferences.read().bindings.find(b=>b.sequence===sequence);
 if(sequence&&!binding)return;
 const dialog=document.createElement('dialog'),title=remove?t('삭제'):binding?t('매핑 편집'):t('매핑 추가');
 dialog.id='gesture-dialog';dialog.returnFocus=button;dialog.setAttribute('aria-label',title);
 dialog.innerHTML=V.dialogShell({title,note:remove?t('{0} 매핑을 삭제할까요?',V.gestureArrows(sequence)):'',body:remove?'':V.gestureForm(binding,G.actions),confirm:remove?t('삭제'):t('확정'),cancelAction:'gesture-cancel',confirmAction:'gesture-confirm'});
 if(remove)dialog.querySelector('[data-action="gesture-confirm"]').className='btn-danger';
 dialog.addEventListener('close',()=>{
  dialog.remove();
  const target=button.isConnected?button:document.querySelector('[data-action="gesture-add"]');
  if(target?.checkVisibility())target.focus({preventScroll:true});
 });
 dialog.addEventListener('cancel',event=>{event.preventDefault();dialog.close();});
 let readSequence;
 const confirm=()=>{
  const value=gesturePreferences.read(),index=value.bindings.findIndex(b=>b.sequence===sequence);
  if(remove)value.bindings.splice(index,1);
  else {
   let normalized;
   try{normalized=G.normalizeSequence(readSequence());}catch{gestureFieldError('gesture-recording','gesture-error',t('방향 조합과 제공 동작을 확인하세요.'));return;}
   const duplicate=value.bindings.find((b,i)=>i!==index&&b.sequence===normalized);
   if(duplicate){gestureFieldError('gesture-recording','gesture-error',t('같은 방향 조합이 이미 {0}에 연결되어 있습니다.',V.gestureActionNames[duplicate.action]));return;}
   const action=$('gesture-action').value;
   if(!G.actions.includes(action)){gestureFieldError('gesture-action','gesture-action-error',t('기능을 선택하세요.'));return;}
   const next={sequence:normalized,action};
   if(index<0)value.bindings.push(next);else value.bindings[index]=next;
  }
  try{applyGestureSettings(value);}catch{if($('gesture-error'))$('gesture-error').textContent=t('방향 조합과 제공 동작을 확인하세요.');return;}
  dialog.close();
 };
 dialog.confirm=confirm;
 dialog.querySelector('form')?.addEventListener('submit',event=>{event.preventDefault();confirm();});
 document.body.append(dialog);dialog.showModal();
 if(!remove)readSequence=gestureEditor(dialog,binding);
 (remove?dialog.querySelector('[data-action="gesture-cancel"]'):$('gesture-recording')).focus();
}
onAction('gesture-toggle',()=>{const value=gesturePreferences.read();value.enabled=!value.enabled;applyGestureSettings(value);});
onAction('gesture-add',button=>openGestureDialog(button));
onAction('gesture-edit',button=>openGestureDialog(button));
onAction('gesture-delete',button=>openGestureDialog(button,true));
onAction('gesture-cancel',()=>$('gesture-dialog')?.close());
onAction('gesture-confirm',()=>$('gesture-dialog')?.confirm());
