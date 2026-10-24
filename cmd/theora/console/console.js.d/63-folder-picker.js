function folderParent(path) {
 const clean=path.replace(/[/\\]+$/,'');
 const at=Math.max(clean.lastIndexOf('/'),clean.lastIndexOf('\\'));
 if(at<0)return '';
 const parent=clean.slice(0,at);
 return /^[a-z]:$/i.test(parent)?parent+'\\':parent||'/';
}
function folderActive(dialog) {return dialog.open && dialog.isConnected;}
function folderControls(dialog) {
 const empty=!dialog.folder.selected;
 for(const button of dialog.querySelectorAll('[data-action]')) {
  const action=button.dataset.action;
  button.disabled=action!=='folder-cancel' && (dialog.busy || empty && ['folder-new','folder-pick'].includes(action));
 }
 dialog.querySelector('#folder-name').disabled=!!dialog.busy;
}
function folderNode(dialog,item) {
 const nodes=dialog.folder.nodes;
 if(!nodes.has(item.path))nodes.set(item.path,{...item,children:null,open:false,loading:false,stale:false,gen:0});
 return nodes.get(item.path);
}
function folderRows(dialog) {
 const rows=[],{nodes,roots}=dialog.folder;
 const visit=(paths,level)=>{for(const path of paths){const node=nodes.get(path);rows.push({...node,level});if(node.open)visit(node.children||[],level+1);}};
 visit(roots,1);return rows;
}
function folderRow(dialog,path) {
 return [...dialog.querySelectorAll('[role=treeitem]')].find(row=>row.dataset.path===path);
}
function paintFolders(dialog,scroll=false) {
 const list=dialog.querySelector('#folder-list'),body=dialog.querySelector('.dialog-body'),focused=list.contains(document.activeElement),top=body.scrollTop;
 list.innerHTML=V.folderRows(folderRows(dialog),dialog.folder.selected);
 for(const row of list.querySelectorAll('[role=treeitem]'))row.style.setProperty('--folder-depth',Number(row.getAttribute('aria-level'))-1);
 body.scrollTop=top;
 const row=folderRow(dialog,dialog.folder.selected)||list.querySelector('[role=treeitem]');
 if(focused)row?.focus({preventScroll:true});
 if(scroll)row?.scrollIntoView({block:'nearest'});
 dialog.querySelector('#folder-path').textContent=dialog.folder.selected||t('폴더를 고르세요');folderControls(dialog);
}
function selectFolder(dialog,path) {
 dialog.folder.selected=path;
 for(const row of dialog.querySelectorAll('[role=treeitem]')) {
  const selected=row.dataset.path===path;
  row.setAttribute('aria-selected',String(selected));row.setAttribute('tabindex',selected?'0':'-1');
 }
 dialog.querySelector('#folder-path').textContent=path;folderControls(dialog);
}
function folderBelow(dialog,node,path) {
 return (node.children||[]).some(child=>child===path || folderBelow(dialog,dialog.folder.nodes.get(child),path));
}
function closeFolder(dialog,node) {
 node.open=false;
 if(folderBelow(dialog,node,dialog.folder.selected))dialog.folder.selected=node.path;
}
function folderChildren(dialog,node,items) {
 const hadSelection=folderBelow(dialog,node,dialog.folder.selected);
 node.children=items.map(item=>folderNode(dialog,item).path);
 if(hadSelection && !folderBelow(dialog,node,dialog.folder.selected))dialog.folder.selected=node.path;
}
function folderMatch(items,name) {
 const exact=items.find(item=>item.name===name);if(exact)return exact;
 const matches=items.filter(item=>item.name.toLowerCase()===name.toLowerCase());
 return matches.length===1?matches[0]:null;
}
function folderChain(dialog,chain,drives) {
 dialog.folder.roots=drives.map(item=>folderNode(dialog,item).path);
 let above=null,key='';
 for(const data of chain.reverse()) {
  const name=above?(data.path.startsWith(above.path)?data.path.slice(above.path.length).replace(/^[/\\]/,''):null):data.path;
  const match=name===null?null:folderMatch(above?above.folders:drives,name);
  const path=match?(above?key+match.path.slice(above.path.length):match.path):data.path;
  const node=folderNode(dialog,{name:match?.name||data.path,path});
  if(!match)dialog.folder.roots.push(path);
  folderChildren(dialog,node,data.folders.map(item=>({...item,path:path+item.path.slice(data.path.length)})));
  node.open=true;above=data;key=path;
 }
 dialog.folder.selected=key;
}
async function openFolders(dialog,path) {
 const serial=++dialog.folderSerial,current=()=>folderActive(dialog) && serial===dialog.folderSerial;
 const chain=[];let drives=[],data;
 dialog.querySelector('#folder-list').setAttribute('aria-busy','true');
 while(current()) {
  try {data=await get('/api/project/folders?path='+encodeURIComponent(path));if(!current())return;break;}
  catch(error){if(!current())return;if(path){path=folderParent(path);continue;}dialog.querySelector('#folder-error').textContent=error.message;}
  break;
 }
 if(!current())return;
 if(data?.path) {
  chain.push(data);
  while(data.parent && current()) {
   try {data=await get('/api/project/folders?path='+encodeURIComponent(data.parent));if(!current())return;chain.push(data);}
   catch(error){if(!current())return;dialog.querySelector('#folder-error').textContent=error.message;break;}
  }
  try {data=await get('/api/project/folders?path=');if(!current())return;drives=data.folders;}
  catch(error){if(!current())return;dialog.querySelector('#folder-error').textContent=error.message;}
 }else drives=data?.folders||[];
 folderChain(dialog,chain,drives);
 dialog.querySelector('#folder-list').setAttribute('aria-busy','false');paintFolders(dialog,true);
}
async function readFolder(dialog,node,closeOnFailure=false) {
 const gen=++node.gen,current=()=>folderActive(dialog) && node.gen===gen;
 node.loading=true;dialog.querySelector('#folder-error').textContent='';paintFolders(dialog);
 try {
  const data=await get('/api/project/folders?path='+encodeURIComponent(node.path));
  if(!current())return false;
  folderChildren(dialog,node,data.folders);node.stale=false;node.loading=false;paintFolders(dialog);return true;
 }catch(error){
  if(!current())return false;
  node.loading=false;if(closeOnFailure)closeFolder(dialog,node);
  dialog.querySelector('#folder-error').textContent=error.message;paintFolders(dialog);return false;
 }
}
async function toggleFolder(dialog,path) {
 if(dialog.busy)return;
 const node=dialog.folder.nodes.get(path);if(!node)return;
 dialog.querySelector('#folder-error').textContent='';
 if(node.open)closeFolder(dialog,node);else node.open=true;
 if(node.open && !node.loading && (node.children===null || node.stale)){await readFolder(dialog,node,true);return;}
 paintFolders(dialog);
}
function folderKey(dialog,event) {
 if(dialog.busy || event.isComposing || event.defaultPrevented)return;
 if(!['ArrowDown','ArrowUp','ArrowRight','ArrowLeft','Home','End','Enter'].includes(event.key))return;
 const rows=folderRows(dialog);if(!rows.length)return;
 const index=rows.findIndex(row=>row.path===dialog.folder.selected),node=rows[Math.max(0,index)];
 let path=node.path;
 event.preventDefault();dialog.querySelector('#folder-error').textContent='';
 switch(event.key) {
  case 'ArrowDown':path=rows[Math.min(index+1,rows.length-1)].path;break;
  case 'ArrowUp':path=rows[Math.max(0,index-1)].path;break;
  case 'Home':path=rows[0].path;break;
  case 'End':path=rows[rows.length-1].path;break;
  case 'ArrowRight':
   if(!node.open && (node.children===null || node.children.length || node.stale))toggleFolder(dialog,path);
   else if(node.open && node.children?.length)path=node.children[0];
   break;
  case 'ArrowLeft':
   if(node.open)toggleFolder(dialog,path);
   else path=rows.slice(0,Math.max(0,index)).reverse().find(row=>row.level<node.level)?.path||path;
   break;
  case 'Enter':toggleFolder(dialog,path);break;
 }
 selectFolder(dialog,path);
 const row=folderRow(dialog,path);row.focus({preventScroll:true});row.scrollIntoView({block:'nearest'});
}
function folderDialog(opener) {
 const project=$('project-dialog'),input=$('project-path');
 if($('folder-dialog') || !project?.open || project.busy || !input || opener.disabled)return;
 const dialog=document.createElement('dialog');dialog.id='folder-dialog';
 dialog.setAttribute('aria-label',t('폴더 찾기'));
 dialog.innerHTML=V.dialogShell({title:t('폴더 찾기'),body:V.folderForm(),confirm:t('선택'),cancelAction:'folder-cancel',confirmAction:'folder-pick'});
 dialog.folder={nodes:new Map(),roots:[],selected:''};dialog.folderSerial=0;dialog.returnFocus=opener;dialog.projectInput=input;
 dialog.onclose=()=>{dialog.folderSerial++;dialog.remove();queueMicrotask(()=>returnFocus(dialog.returnFocus));};
 dialog.querySelector('#folder-name').addEventListener('keydown',event=>{
  if(event.key==='Enter' && !event.isComposing){event.preventDefault();createFolder(dialog);}
 });
 dialog.querySelector('#folder-list').addEventListener('keydown',event=>folderKey(dialog,event));
 dialog.querySelector('#folder-list').addEventListener('dblclick',event=>{
  const row=event.target.closest('[role=treeitem]');if(row)toggleFolder(dialog,row.dataset.path);
 });
 document.body.append(dialog);folderControls(dialog);dialog.showModal();
 dialog.querySelector('[data-action="folder-cancel"]').focus();
 const path=input.value.trim() || folderParent(state.projects.find(p=>p.current)?.path||'');
 openFolders(dialog,path);
}
async function createFolder(dialog) {
 if(dialog.busy || !dialog.folder.selected)return;
 const node=dialog.folder.nodes.get(dialog.folder.selected),body={path:node.path,name:dialog.querySelector('#folder-name').value};
 dialog.busy=true;folderControls(dialog);dialog.querySelector('#folder-error').textContent='';
 try {
  const data=await post('/project/folder',body);if(!folderActive(dialog))return;
  const row=dialog.querySelector('#folder-new-row');row.hidden=true;dialog.querySelector('#folder-name').value='';
  if(row.contains(document.activeElement))dialog.querySelector('[data-action="folder-cancel"]').focus();
  node.stale=true;dialog.folder.selected=node.path;
  if(await readFolder(dialog,node)) {
   node.open=true;dialog.folder.selected=node.children.includes(data.path)?data.path:node.path;paintFolders(dialog,true);
  }
 }catch(error){if(folderActive(dialog))dialog.querySelector('#folder-error').textContent=error.message;}
 finally{dialog.busy=false;if(folderActive(dialog))folderControls(dialog);}
}
function folderAction(action,button) {
 const dialog=$('folder-dialog');if(!dialog?.open)return;
 if(action==='folder-cancel'){dialog.close();return;}
 if(dialog.busy || button.disabled)return;
 dialog.querySelector('#folder-error').textContent='';
 if(action==='folder-select'){selectFolder(dialog,button.dataset.path);return;}
 if(action==='folder-toggle'){toggleFolder(dialog,button.dataset.path);return;}
 if(action==='folder-new'){
  if(!dialog.folder.selected)return;
  dialog.querySelector('#folder-new-row').hidden=false;dialog.querySelector('#folder-name').focus();return;
 }
 if(action==='folder-new-cancel'){dialog.querySelector('#folder-new-row').hidden=true;dialog.querySelector('[data-action="folder-new"]').focus();return;}
 if(action==='folder-create'){createFolder(dialog);return;}
 if(action==='folder-pick' && dialog.folder.selected){
  const input=dialog.projectInput;if(!input.isConnected)return;
  input.value=dialog.folder.selected;input.dispatchEvent(new Event('input',{bubbles:true}));
  dialog.returnFocus=input;dialog.close();
 }
}
onAction('folder-browse',button=>folderDialog(button));
for(const action of ['folder-select','folder-toggle','folder-new','folder-new-cancel','folder-create','folder-pick','folder-cancel'])onAction(action,button=>folderAction(action,button));
// The project dialog remains open underneath; Escape belongs to the top dialog.
document.addEventListener('keydown',event=>{
 const dialog=$('folder-dialog');
 if(event.key!=='Escape' || event.defaultPrevented || !dialog?.open)return;
 event.preventDefault();
 if(dialog.dispatchEvent(new Event('cancel',{cancelable:true})))dialog.close();
});
