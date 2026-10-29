function accountDialog(opener) {
 if($('account-dialog'))return;
 const dialog=document.createElement('dialog');dialog.id='account-dialog';dialog.innerHTML=V.accountDialog();
 dialog.setAttribute('aria-labelledby','account-title');dialog.returnFocus=opener||document.activeElement;
 dialog.onclose=()=>{accountKeyReset(dialog);const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>{if(!$('account-dialog'))returnFocus(back);});};
 const form=dialog.querySelector('form'), submit=()=>{if(dialog.open && !dialog.querySelector('#claude-key-form').hidden)writeAction(dialog.querySelector('[data-action="provider-key"]'));};
 form.addEventListener('submit',event=>{event.preventDefault();submit();});
 form.addEventListener('compositionstart',()=>{dialog.composing=true;});
 form.addEventListener('compositionend',()=>{dialog.composing=false;});
 form.addEventListener('keydown',event=>{
  if(event.key!=='Enter')return;
  if(event.isComposing || dialog.composing || event.keyCode===229 || event.repeat){event.preventDefault();return;}
  if(event.target.matches('input,[data-action="provider-key"]')){event.preventDefault();submit();}
 });
 document.body.append(dialog);dialog.showModal();
}
function closeProjectMenus() {
 for(const menu of document.querySelectorAll('.project-row-menu .row-menu'))if(menu.matches(':popover-open')){menu.hidePopover();menu.parentElement?.querySelector('[data-action="project-menu"]')?.setAttribute('aria-expanded','false');}
}
function projectPathName(path) {
 const parts=String(path||'').split(/[/\\]/).filter(Boolean);
 return parts.length?parts[parts.length-1]:'';
}
function projectStartChoice() {
 return document.querySelector('#project-start input[value="clone"]')?.checked?'clone':'init';
}
function projectActionsText(data) {
 if(projectStartChoice()==='clone')return t('clone 뒤 결정');
 if(data?.state==='invalid' || (data?.failures||[]).length)return '';
 const plan=data?.actions||{}, files=plan.files||[];
 const parts=[];
 if(plan.init)parts.push('git init');
 const work=[...files,data?.theora?t('설정 유지'):t('설정 생성')].filter(Boolean).join('·');
 if(work)parts.push(work);
 if(plan.guide)parts.push(t('gate 없음'));
 if(plan.init || files.length)parts.push(t('{0}에 commit 1개',data?.branch||'main'));
 return parts.join(' · ');
}
function projectStatusText(data) {
 const plan=data?.actions||{}, files=plan.files||[];
 if(data?.theora && data.state==='git' && !plan.init && !files.length)return t('Theora 프로젝트 · 목록에만 추가');
 if(data?.state==='missing')return t('폴더 없음');
 if(data?.state==='empty')return t('빈 폴더');
 if(data?.state==='no_git')return t('git 없음');
 if(data?.state==='git')return t('git 있음')+(data.branch?' · '+data.branch:'');
 return '';
}
function projectExistingRepo(data) {
 return !!data?.head || (data?.branches||[]).length>0 || data?.state==='git' || data?.state==='invalid' && data?.actions?.init===false;
}
function syncProjectBranch() {
 const row=$('project-branch-row');if(!row)return;
 const data=$('project-dialog')?.inspect, existing=projectExistingRepo(data);
 row.hidden=!data || projectStartChoice()==='clone';
 $('project-branch-choice').hidden=!existing;
 $('project-branch-name-row').hidden=existing && $('project-branch-choice').value!=='';
}
function applyProjectInspect(data) {
 const status=$('project-status');if(!status)return;
 status.dataset.state=data.state||'';
 status.textContent=projectStatusText(data);
 const choice=['missing','empty','no_git'].includes(data.state);
 const start=$('project-start');if(start)start.hidden=!choice;
 if(!choice){const init=start?.querySelector('input[value="init"]');if(init)init.checked=true;const row=$('project-clone-row');if(row)row.hidden=true;}
 const branch=$('project-branch-choice');
 if(branch){
  const branches=[...(data.branches||[])];
  if(data.branch && data.branch===data.head && !branches.includes(data.branch))branches.push(data.branch);
  branch.innerHTML=branches.map(name=>`<option data-user value="${V.esc(name)}">${V.esc(name)}</option>`).join('')+`<option value="">${V.esc(t('새 브랜치…'))}</option>`;
  branch.value=branches.includes(data.branch)?data.branch:'';
  $('project-branch-name').value=projectExistingRepo(data)?'':data.branch||'main';
  syncProjectBranch();
 }
 if($('project-actions'))$('project-actions').textContent=projectActionsText(data);
 if($('project-error'))$('project-error').textContent=(data.failures||[]).join('\n');
}
function bindProjectDialog(dialog) {
 const path=$('project-path'), name=$('project-name');
 path?.addEventListener('input',()=>{
  if(name && !dialog.nameEdited)name.value=projectPathName(path.value);
  clearTimeout(dialog.inspectTimer);
  ++dialog.inspectSerial;dialog.inspect=null;dialog.inspectedPath=null;
  if(dialog.kind==='add'){
   dialog.querySelector('[data-action="project-submit"]').disabled=true;
   applyProjectInspect({state:''});
   $('project-actions').textContent='';
  }
  dialog.inspectTimer=setTimeout(()=>readProjectInspect(dialog),300);
 });
 name?.addEventListener('input',()=>{dialog.nameEdited=true;});
 const syncStart=()=>{
  const clone=projectStartChoice()==='clone', row=$('project-clone-row');
  if(row)row.hidden=!clone;
  syncProjectBranch();
  if($('project-actions'))$('project-actions').textContent=projectActionsText(dialog.inspect);
 };
 $('project-start')?.addEventListener('change',syncStart);
 $('project-start')?.addEventListener('click',syncStart);
 $('project-branch-choice')?.addEventListener('change',syncProjectBranch);
}
async function readProjectInspect(dialog) {
 const path=$('project-path');if(!path || !dialog.isConnected)return;
 const serial=++dialog.inspectSerial, requestedPath=path.value;
 if(!requestedPath.trim())return;
 try {
  const data=await get('/api/project/inspect?path='+encodeURIComponent(requestedPath));
  if(serial!==dialog.inspectSerial || path.value!==requestedPath || !dialog.isConnected || dialog.busy)return;
  dialog.inspect=data;dialog.inspectedPath=requestedPath;applyProjectInspect(data);
  if(dialog.kind==='add')dialog.querySelector('[data-action="project-submit"]').disabled=false;
 }catch(error){if(serial===dialog.inspectSerial && path.value===requestedPath && dialog.isConnected && $('project-status'))$('project-status').textContent=error.message;}
}
function projectDialog(opener, options={}) {
 if($('project-dialog'))return;
 const kind=options.kind||'add';
 const title=kind==='prefix'?t('Goal 접두 수정'):kind==='rename'?t('이름 수정'):kind==='move'?t('디렉터리 바꾸기'):t('프로젝트 추가');
 const confirm=kind==='add'?t('추가'):t('저장');
 const dialog=document.createElement('dialog');dialog.id='project-dialog';
 dialog.setAttribute('aria-label',title);
 dialog.kind=kind;dialog.projectName=options.name||'';dialog.nameEdited=kind!=='add';dialog.inspectSerial=0;
 dialog.innerHTML=V.dialogShell({title,body:V.projectForm(kind,options),confirm,cancelAction:'project-cancel',confirmAction:'project-submit'});
 dialog.returnFocus=opener||document.activeElement;
 dialog.onclose=()=>{clearTimeout(dialog.inspectTimer);dialog.projectAbort?.abort();const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(back));};
 dialog.oncancel=()=>{dialog.projectAbort?.abort();};
 document.body.append(dialog);bindProjectDialog(dialog);dialog.showModal();
 if(kind==='add')dialog.querySelector('[data-action="project-submit"]').disabled=true;
 (kind==='prefix'?$('project-prefix'):kind==='rename'?$('project-name'):$('project-path'))?.focus();
 if(kind==='move')readProjectInspect(dialog);
}
function askProjectRemove(button) {
 if($('project-confirm'))return;
 closeProjectMenus();
 const dialog=document.createElement('dialog');dialog.id='project-confirm';
 const project=state.projects.find(p=>p.name===button.dataset.name), running=project?.counts?.running||0;
 dialog.innerHTML=V.dialogShell({title:t('제거'),note:t('목록에서만 뺍니다. 폴더와 기록은 남습니다.')+' '+t('실행 중 Task {0}개를 취소하고 끝날 때까지 기다립니다.',running),confirm:t('제거'),cancelAction:'project-remove-cancel',confirmAction:'project-remove-ok'});
 dialog.projectName=button.dataset.name;
 dialog.returnFocus=button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button;
 dialog.onclose=()=>{const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(back));};
 document.body.append(dialog);dialog.showModal();
}
async function projectWrite(dialog, path, body, title) {
 if(dialog.busy||state.writeBusy)return;
 const controls=[...dialog.querySelectorAll('button,input,select')].filter(node=>node.dataset.action!=='project-cancel' && node.dataset.action!=='project-remove-cancel');
 const controller=new AbortController();
 dialog.projectAbort=controller;dialog.busy=true;state.writeBusy=true;controls.forEach(node=>node.disabled=true);
 if($('project-error'))$('project-error').textContent='';
 try {
  const result=await post(path,body,'',false,controller.signal);
  dialog.close();
  const output=document.createElement('span');output.textContent=result.output||'';
  toast(title,'info','project-add',output,result.warn===true);
  projectData(await get('/api/projects'));await view(state.serial);
 }catch(error){if(error.cancelled)return;if(dialog.open && $('project-error'))$('project-error').textContent=error.message;else fail(error);}
 finally{dialog.busy=false;state.writeBusy=false;controls.forEach(node=>node.disabled=false);}
}
function projectSubmitBody(dialog) {
 const kind=dialog.kind||'add', body={};
 if(kind==='prefix')return {name:dialog.projectName,prefix:$('project-prefix').value};
 if(kind==='rename'){body.name=dialog.projectName;body.new_name=$('project-name').value.trim();return body;}
 if(kind==='add' && (!dialog.inspect || dialog.inspectedPath!==$('project-path').value))return null;
 if(kind==='move')body.name=dialog.projectName;
 else {const name=$('project-name').value.trim();if(name)body.name=name;}
 body.path=$('project-path').value;
 if(projectStartChoice()==='clone'){
  const address=$('project-clone').value.trim();
  if(!address){$('project-error').textContent=t('저장소 주소를 입력하세요.');return null;}
  body.clone=address;
 }else if(kind==='add'){
  const choice=$('project-branch-choice'), fresh=!choice.hidden && choice.value==='';
  body.branch=choice.hidden || fresh?$('project-branch-name').value.trim():choice.value;
  body.new_branch=fresh;
  if(!body.branch){$('project-error').textContent=t('브랜치 이름을 입력하세요.');return null;}
 }
 return body;
}
function bindProjectMenu(button,menu) {
 if(menu.dataset.bound)return;
 menu.dataset.bound='1';
 menu.addEventListener('toggle',event=>{
  button.setAttribute('aria-expanded',String(event.newState==='open'));
  if(event.newState==='open')[...menu.querySelectorAll('button')].find(item=>!item.hasAttribute('disabled'))?.focus();
  else if(menu.contains(document.activeElement))button.focus();
 });
 menu.addEventListener('keydown',event=>V.menuKeys(event,menu,button,()=>menu.hidePopover()));
}
async function projectAction(action,button) {
 if(action==='project-menu'){
  const menu=button.parentElement.querySelector('.row-menu');
  bindProjectMenu(button,menu);
  const r=button.getBoundingClientRect();menu.style.top=r.bottom+'px';menu.style.right=Math.max(8,window.innerWidth-r.right)+'px';
  menu.togglePopover();return;
 }
 if(button.hasAttribute('disabled'))return;
 if(action==='project-add'){projectDialog(button,{kind:'add'});return;}
 if(action==='project-prefix'){closeProjectMenus();projectDialog(button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button,{kind:'prefix',name:button.dataset.name,prefix:button.dataset.prefix});return;}
 if(action==='project-rename'){closeProjectMenus();projectDialog(button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button,{kind:'rename',name:button.dataset.name});return;}
 if(action==='project-move'){closeProjectMenus();projectDialog(button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button,{kind:'move',name:button.dataset.name,path:button.dataset.path});return;}
 if(action==='project-remove'){askProjectRemove(button);return;}
 if(action==='project-remove-cancel'){$('project-confirm')?.close();return;}
 if(action==='project-remove-ok'){const dialog=$('project-confirm');if(dialog)await projectWrite(dialog,'/project/remove',{name:dialog.projectName},t('프로젝트 제거'));return;}
 const dialog=$('project-dialog');if(!dialog)return;
 if(action==='project-cancel'){dialog.projectAbort?.abort();dialog.close();return;}
 if(dialog.busy||state.writeBusy)return;
 const body=projectSubmitBody(dialog);if(!body)return;
 const path=dialog.kind==='prefix'?'/project/prefix':dialog.kind==='rename'?'/project/rename':dialog.kind==='move'?'/project/path':'/project/add';
 const title=dialog.kind==='prefix'?t('Goal 접두 수정'):dialog.kind==='rename'?t('이름 수정'):dialog.kind==='move'?t('디렉터리 바꾸기'):t('프로젝트 추가');
 await projectWrite(dialog,path,body,title);
}
function goalDialog(opener) {
 let dialog=$('goal-dialog');
 if(!dialog){dialog=document.createElement('dialog');dialog.id='goal-dialog';dialog.innerHTML=`<form class="dialog-form"><h2>${V.esc(t('Goal 추가'))}</h2><p class="dialog-note">${V.esc(t('Goal JSON을 붙여 넣습니다. design은 Markdown이고 최대 256 KiB입니다.'))}</p><div class="dialog-body"><label>${V.esc(t('프로젝트'))}<select id="goal-project" aria-label="${V.esc(t('프로젝트'))}"></select></label><label>Goal JSON<textarea id="goal-json" rows="16" cols="70" aria-label="Goal JSON"></textarea></label><p id="goal-error" class="error-text" role="alert"></p></div><div class="dialog-actions"><button type="button" data-action="goal-cancel">${V.esc(t('취소'))}</button><button type="button" class="btn-accent" data-action="goal-submit">${V.esc(t('추가'))}</button></div></form>`;document.body.append(dialog);dialog.addEventListener('close',()=>{const opener=dialog.returnFocus;queueMicrotask(()=>returnFocus(opener));});}
 const select=$('goal-project'), chosen=state.project;
 select.innerHTML=(chosen?'':`<option value="">${V.esc(t('프로젝트 선택'))}</option>`)+state.projects.map(p=>`<option data-user value="${V.esc(p.id)}">${V.esc(p.name)}</option>`).join('');
 select.value=state.projects.some(p=>p.id===chosen)?chosen:'';
 dialog.returnFocus=opener||document.activeElement;dialog.showModal();
}
for(const name of ['project-add','project-cancel','project-submit','project-menu','project-rename','project-prefix','project-move','project-remove','project-remove-cancel','project-remove-ok'])
 onAction(name, button=>projectAction(name,button));
onAction('goal-add', button=>goalDialog(button));
onAction('goal-cancel', ()=>{$('goal-dialog').close();});
posted('goal-submit',{goalDialog:true, send:()=>{
 const source=$('goal-project').value;
 if(!source)throw new Error(t('Goal을 등록할 프로젝트를 고르세요.'));
 return post('/goal/add',JSON.parse($('goal-json').value),source);
}});
onAction('account-add', button=>accountDialog(button));
onAction('account-cancel', ()=>{$('account-dialog').close();});
onAction('provider-key-open', button=>{
 const dialog=button.closest('dialog');if(dialog.busy)return;
 accountKeyReset(dialog);dialog.keyOpener=button;
 const provider=button.dataset.provider;
 dialog.querySelector('#claude-key-form').dataset.provider=provider;
 dialog.querySelector('#key-workspace').hidden=provider!=='claude';
 accountKeyStep(dialog,true,t('{0} API 키',V.providerName(provider)));
 dialog.querySelector('#claude-key-input').focus();
});
onAction('account-key-back',button=>{
 const dialog=button.closest('dialog');if(dialog.busy)return;
 accountKeyReset(dialog);accountKeyStep(dialog,false,t('계정 추가'));dialog.keyOpener?.focus();
});
onAction('account-key-visibility',button=>{
 const dialog=button.closest('dialog');if(dialog.busy)return;
 const input=dialog.querySelector('#claude-key-input'),show=input.getAttribute('type')==='password';
 const start=input.selectionStart,end=input.selectionEnd,direction=input.selectionDirection;
 accountKeyVisible(dialog,show);input.focus({preventScroll:true});input.setSelectionRange(start,end,direction);
});
function accountKeyStep(dialog,key,title) {
 dialog.querySelector('#account-title').textContent=title;
 dialog.querySelector('#account-choices').hidden=key;dialog.querySelector('#claude-key-form').hidden=!key;
 for(const action of ['provider-key','account-key-back'])dialog.querySelector(`[data-action="${action}"]`).hidden=!key;
}
function accountKeyVisible(dialog,show) {
 dialog.querySelector('#claude-key-input').setAttribute('type',show?'text':'password');
 const button=dialog.querySelector('[data-action="account-key-visibility"]'),label=show?t('API 키 숨기기'):t('API 키 보기');
 button.innerHTML=show?V.icons.eyeOff:V.icons.eye;button.setAttribute('aria-pressed',String(show));
 button.setAttribute('aria-label',label);button.dataset.tip=label;
}
function accountKeyReset(dialog) {
 dialog.composing=false;
 for(const id of ['claude-key-input','claude-workspace-input'])dialog.querySelector('#'+id).value='';
 accountKeyVisible(dialog,false);accountKeyErrors(dialog);
}
function accountKeyErrors(dialog,error) {
 const workspace=dialog.querySelector('#claude-key-form').dataset.provider==='claude' && [
  t('워크스페이스 ID 형식 오류'),
  t('워크스페이스 ID 형식 오류: Console의 Workspaces에서 wrkspc_로 시작하는 ID를 복사하세요'),
  t('워크스페이스 ID가 필요하거나 올바르지 않습니다. 조직 범위 키에는 Console의 Workspaces에서 확인한 ID를 입력하세요 (HTTP 400)'),
  t('워크스페이스를 찾을 수 없거나 키의 계정에 접근 권한이 없습니다. ID와 권한을 확인하세요 (HTTP 404)')
 ].includes(error?.message);
 for(const [id,field] of [['claude-key-input','key'],['claude-workspace-input','workspace']]){
  const input=dialog.querySelector('#'+id),message=dialog.querySelector('#account-'+field+'-error');
  const invalid=!!error && field===(workspace?'workspace':'key');message.textContent=invalid?error.message:'';
  if(invalid){input.setAttribute('aria-invalid','true');input.setAttribute('aria-describedby',message.id);}
  else {input.removeAttribute('aria-invalid');input.removeAttribute('aria-describedby');}
 }
}

