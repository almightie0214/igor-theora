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
 const confirm=()=>{
  const value=gesturePreferences.read(),index=value.bindings.findIndex(b=>b.sequence===sequence);
  if(remove)value.bindings.splice(index,1);
  else {
   const input=$('gesture-sequence'),error=$('gesture-error');let normalized;
   try{normalized=G.normalizeSequence(input.value);}catch{error.textContent=t('방향 조합과 제공 동작을 확인하세요.');input.setAttribute('aria-invalid','true');input.focus();return;}
   if(value.bindings.some((b,i)=>i!==index&&b.sequence===normalized)){error.textContent=t('같은 방향 조합이 이미 있습니다.');input.setAttribute('aria-invalid','true');input.focus();return;}
   const next={sequence:normalized,action:$('gesture-action').value};
   if(index<0)value.bindings.push(next);else value.bindings[index]=next;
  }
  try{applyGestureSettings(value);}catch{if($('gesture-error'))$('gesture-error').textContent=t('방향 조합과 제공 동작을 확인하세요.');return;}
  dialog.close();
 };
 dialog.confirm=confirm;
 dialog.querySelector('form')?.addEventListener('submit',event=>{event.preventDefault();confirm();});
 document.body.append(dialog);dialog.showModal();
 (remove?dialog.querySelector('[data-action="gesture-cancel"]'):$('gesture-sequence')).focus();
}
onAction('gesture-toggle',()=>{const value=gesturePreferences.read();value.enabled=!value.enabled;applyGestureSettings(value);});
onAction('gesture-add',button=>openGestureDialog(button));
onAction('gesture-edit',button=>openGestureDialog(button));
onAction('gesture-delete',button=>openGestureDialog(button,true));
onAction('gesture-cancel',()=>$('gesture-dialog')?.close());
onAction('gesture-confirm',()=>$('gesture-dialog')?.confirm());
