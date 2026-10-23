function folderParent(path) {
 const clean=path.replace(/[/\\]+$/,'');
 const at=Math.max(clean.lastIndexOf('/'),clean.lastIndexOf('\\'));
 if(at<0)return '';
 const parent=clean.slice(0,at);
 return /^[a-z]:$/i.test(parent)?parent+'\\':parent||'/';
}
function folderControls(dialog) {
 const root=!dialog.folder?.path;
 for(const button of dialog.querySelectorAll('[data-action]')) {
  const action=button.dataset.action;
  button.disabled=action!=='folder-cancel' && (dialog.busy || root && ['folder-up','folder-new','folder-pick'].includes(action));
 }
 dialog.querySelector('#folder-name').disabled=!!dialog.busy;
}
async function readFolder(dialog,path,initial=false) {
 const serial=++dialog.folderSerial;
 const current=()=>dialog.open && dialog.isConnected && serial===dialog.folderSerial;
 dialog.querySelector('#folder-list').setAttribute('aria-busy','true');
 dialog.querySelector('#folder-error').textContent='';
 while(current()) {
  try {
   const data=await get('/api/project/folders?path='+encodeURIComponent(path));
   if(!current())return;
   const list=dialog.querySelector('#folder-list'),focused=list.contains(document.activeElement)||dialog.querySelector('#folder-new-row').contains(document.activeElement);
   dialog.folder=data;
   dialog.querySelector('#folder-path').textContent=data.path||'드라이브';
   list.innerHTML=V.folderRows(data.folders);
   dialog.querySelector('#folder-new-row').hidden=true;
   dialog.querySelector('#folder-name').value='';
   list.setAttribute('aria-busy','false');folderControls(dialog);
   if(focused)(!dialog.busy && list.querySelector('button')||dialog.querySelector('[data-action="folder-cancel"]')).focus({preventScroll:true});
   return;
  }catch(error){
   if(!current())return;
   if(initial && path){path=folderParent(path);continue;}
   dialog.querySelector('#folder-error').textContent=error.message;
   dialog.querySelector('#folder-list').setAttribute('aria-busy','false');return;
  }
 }
}
function folderDialog(opener) {
 const project=$('project-dialog'),input=$('project-path');
 if($('folder-dialog') || !project?.open || project.busy || !input || opener.disabled)return;
 const dialog=document.createElement('dialog');dialog.id='folder-dialog';
 dialog.setAttribute('aria-label','폴더 찾기');
 dialog.innerHTML=V.dialogShell({title:'폴더 찾기',body:V.folderForm(),confirm:'선택',cancelAction:'folder-cancel',confirmAction:'folder-pick'});
 dialog.folderSerial=0;dialog.returnFocus=opener;dialog.projectInput=input;
 dialog.onclose=()=>{dialog.folderSerial++;dialog.remove();queueMicrotask(()=>returnFocus(dialog.returnFocus));};
 dialog.querySelector('#folder-name').addEventListener('keydown',event=>{
  if(event.key==='Enter' && !event.isComposing){event.preventDefault();createFolder(dialog);}
 });
 document.body.append(dialog);folderControls(dialog);dialog.showModal();
 dialog.querySelector('[data-action="folder-cancel"]').focus();
 const path=input.value.trim() || folderParent(state.projects.find(p=>p.current)?.path||'');
 readFolder(dialog,path,true);
}
async function createFolder(dialog) {
 if(dialog.busy || !dialog.folder?.path)return;
 const body={path:dialog.folder.path,name:dialog.querySelector('#folder-name').value};
 dialog.busy=true;dialog.folderSerial++;folderControls(dialog);
 dialog.querySelector('#folder-list').setAttribute('aria-busy','false');
 dialog.querySelector('#folder-error').textContent='';
 try {
  const data=await post('/project/folder',body);
  if(!dialog.open || !dialog.isConnected)return;
  const row=dialog.querySelector('#folder-new-row');row.hidden=true;
  dialog.querySelector('#folder-name').value='';
  if(row.contains(document.activeElement))dialog.querySelector('[data-action="folder-cancel"]').focus();
  await readFolder(dialog,data.path);
 }catch(error){if(dialog.open && dialog.isConnected)dialog.querySelector('#folder-error').textContent=error.message;}
 finally{dialog.busy=false;if(dialog.open && dialog.isConnected)folderControls(dialog);}
}
function folderAction(action,button) {
 const dialog=$('folder-dialog');if(!dialog?.open)return;
 if(action==='folder-cancel'){dialog.close();return;}
 if(dialog.busy || button.disabled)return;
 if(action==='folder-open'){readFolder(dialog,button.dataset.path);return;}
 if(action==='folder-up'){if(dialog.folder?.path)readFolder(dialog,dialog.folder.parent);return;}
 if(action==='folder-new'){
  if(!dialog.folder?.path)return;
  dialog.querySelector('#folder-new-row').hidden=false;dialog.querySelector('#folder-name').focus();return;
 }
 if(action==='folder-new-cancel'){dialog.querySelector('#folder-new-row').hidden=true;dialog.querySelector('[data-action="folder-new"]').focus();return;}
 if(action==='folder-create'){createFolder(dialog);return;}
 if(action==='folder-pick' && dialog.folder?.path){
  const input=dialog.projectInput;if(!input.isConnected)return;
  input.value=dialog.folder.path;input.dispatchEvent(new Event('input',{bubbles:true}));
  dialog.returnFocus=input;dialog.close();
 }
}
onAction('folder-browse',button=>folderDialog(button));
for(const action of ['folder-open','folder-up','folder-new','folder-new-cancel','folder-create','folder-pick','folder-cancel'])onAction(action,button=>folderAction(action,button));
// The project dialog remains open underneath; Escape belongs to the top dialog.
document.addEventListener('keydown',event=>{
 const dialog=$('folder-dialog');
 if(event.key!=='Escape' || event.defaultPrevented || !dialog?.open)return;
 event.preventDefault();
 if(dialog.dispatchEvent(new Event('cancel',{cancelable:true})))dialog.close();
});
