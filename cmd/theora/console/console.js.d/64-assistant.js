async function loadMCP() {
 const section=$('mcp-section');if(!section)return;
 try {
  const data=await get('/api/mcp');
  if(section!==$('mcp-section'))return;
  section.innerHTML=V.mcpContent(data);
  rememberSettingsForm('mcp');
 }catch(error){if(section===$('mcp-section'))section.innerHTML='<h2>MCP</h2><p class="model-error" role="alert">'+V.esc(error.message)+'</p>';}
}
function bindAssistantSettings() {
 const range=$('assistant-threshold');if(!range)return;
 const levels=[0.5,0.65,0.95],names=[t("엄격"),t("보통"),t("느슨")];
 range.value=Math.max(0,levels.indexOf(Number(range.dataset.current)));
 const paint=()=>{const at=levels.indexOf(Number(range.dataset.current)),text=at<0?t('직접 지정 ({0})',range.dataset.current):names[at];$('assistant-threshold-note').textContent=text;range.setAttribute('aria-valuetext',text);V.effortTrack(range);};
 range.oninput=()=>{range.dataset.current=levels[Number(range.value)];paint();};paint();
 $('assistant-avatar').onchange=event=>{const file=event.target.files[0];event.target.value='';if(file)assistantAvatar(file);};
 const kind=$('assistant-rule-kind'),server=$('assistant-rule-server');
 kind.onchange=()=>{const run=kind.value==='run';$('assistant-command-field').hidden=$('assistant-outside-field').hidden=!run;$('assistant-server-field').hidden=$('assistant-tool-field').hidden=run;};
 server.onchange=()=>{$('assistant-tool-list').innerHTML=(server.servers?.find(s=>s.name===server.value)?.tools||[]).map(t=>'<option value="'+V.esc(t)+'"></option>').join('');};
 get('/api/mcp').then(data=>{
  if(server!==$('assistant-rule-server'))return;
  server.servers=data.servers||[];server.innerHTML=server.servers.map(s=>'<option value="'+V.esc(s.name)+'">'+V.esc(s.name)+'</option>').join('');server.onchange();
 }).catch(error=>{if(server===$('assistant-rule-server'))$('assistant-settings-error').textContent=t("MCP 서버를 읽지 못했습니다: ")+error.message;});
}
async function assistantAvatar(file) {
 const input=$('assistant-avatar'),section=$('assistant-settings');if(state.writeBusy)return;
 state.writeBusy=true;input.disabled=true;$('assistant-settings-error').textContent='';
 try {
  if(!['image/png','image/jpeg','image/webp'].includes(file.type))throw new Error(t("PNG·JPEG·WebP 사진을 골라 주세요."));
  const image=await createImageBitmap(file),canvas=document.createElement('canvas');
  canvas.width=canvas.height=256;
  try{const side=Math.min(image.width,image.height);canvas.getContext('2d').drawImage(image,(image.width-side)/2,(image.height-side)/2,side,side,0,0,256,256);}finally{image.close();}
  const blob=await new Promise(resolve=>canvas.toBlob(resolve,'image/png'));
  if(!blob)throw new Error(t("사진을 줄이지 못했습니다. 다른 사진으로 다시 시도하세요."));
  const response=await fetch('/settings/assistant/avatar',{method:'POST',headers:{'Content-Type':'image/png'},body:blob});
  const result=await response.json();if(!response.ok)throw new Error(result.error||t("사진을 저장하지 못했습니다."));
  const data=await get('/api/settings');state.settings.assistant=data.assistant;
  if(section===$('assistant-settings')){$('assistant-profile-photo').innerHTML=V.assistantPhoto(data.assistant);section.querySelector('[data-action="assistant-avatar-delete"]').disabled=false;}
 }catch(error){if(section===$('assistant-settings'))$('assistant-settings-error').textContent=error.message;}
 finally{state.writeBusy=false;input.disabled=false;}
}
function assistantRuleTarget(text) {
 const target=[];let word='',quoted=false,started=false;
 for(const c of text){
  if(c==='"'){quoted=!quoted;started=true;}
  else if(/\s/.test(c)&&!quoted){if(started){target.push(word);word='';started=false;}}
  else{word+=c;started=true;}
 }
 if(quoted)throw new Error(t("명령의 큰따옴표를 닫아 주세요."));
 if(started)target.push(word);
 if(!target.length)throw new Error(t("명령을 입력하세요."));
 return target;
}
async function assistantSettingsAction(action,button) {
 if(state.writeBusy)return;
 const section=$('assistant-settings');if(!section)return;
 if(action==='assistant-avatar-pick'){$('assistant-avatar').click();return;}
 if(action==='assistant-folder-add'){
  const path=$('assistant-folder-new').value;
  if(path){const row=document.createElement('div');row.innerHTML=V.assistantFolder(path);$('assistant-folders').append(...row.children);$('assistant-folder-new').value='';}return;
 }
 if(action==='assistant-folder-delete'){button.closest('.assistant-folder').remove();return;}
 state.writeBusy=true;button.disabled=true;
 $('assistant-settings-error').textContent='';$('assistant-settings-notice').innerHTML=V.icons.spinner;$('assistant-settings-notice').setAttribute('aria-label',t("저장 중"));$('assistant-settings-notice').title=t("저장 중");
 try {
  const ruleAction=action.startsWith('assistant-rule-'),avatarAction=action==='assistant-avatar-delete';
  let body;
  if(ruleAction){
   const rule=action==='assistant-rule-delete'?state.settings.assistant.rules[Number(button.dataset.index)]:{kind:$('assistant-rule-kind').value,target:$('assistant-rule-kind').value==='run'?assistantRuleTarget($('assistant-rule-target').value):['mcp__'+$('assistant-rule-server').value+'__'+$('assistant-rule-tool').value.trim()],outside:$('assistant-rule-kind').value==='run'&&$('assistant-rule-outside').value==='true',action:$('assistant-rule-action').value};
   if(rule.kind==='send'&&action==='assistant-rule-add'&&(!$('assistant-rule-server').value||!$('assistant-rule-tool').value.trim()))throw new Error(t("MCP 서버와 도구 이름을 골라 주세요."));
   body={op:action==='assistant-rule-delete'?'delete':'add',rule};
  }else body=avatarAction?{}:{name:$('assistant-name').value,mode:section.querySelector('[name="assistant-mode"]:checked').value,folders:[...section.querySelectorAll('[data-assistant-folder]')].map(n=>n.value),detect_threshold:Number($('assistant-threshold').dataset.current)};
  const sentRevision=state.settings.revision;
  const result=await post(avatarAction?'/settings/assistant/avatar/delete':ruleAction?'/settings/assistant/rule':'/settings/assistant',avatarAction?body:{...body,revision:sentRevision});
  if(result.status!==200){
   const folder=result.error?.match(/^folder must be an existing absolute directory: (.*)$/);
   throw new Error(folder?t("이 폴더를 찾을 수 없습니다: ")+JSON.parse(folder[1]):result.error||t("대화 설정을 저장하지 못했습니다."));
  }
  linkSettingsRevision(result.previous_revision,result.revision);
  const data=await get('/api/settings');state.settings.assistant=data.assistant;
  if(section!==$('assistant-settings'))return;
  if(ruleAction){$('assistant-rules').innerHTML=V.assistantRules(data.assistant.rules);T.applyOrder($('assistant-rules').closest('table'));}
  else if(avatarAction){$('assistant-profile-photo').innerHTML=V.assistantPhoto(data.assistant);button.disabled=true;}
  else {const node=document.createElement('div');node.innerHTML=V.assistantSettings(data.assistant);section.replaceWith(node.firstChild);bindAssistantSettings();
   // Only replacing the whole form makes the accepted values the new baseline; a rule or photo save leaves the form's other edits (§18.9).
   rememberSettingsForm(route?.split('/')[2]||'accounts');}
  $('assistant-settings-notice').innerHTML='';$('assistant-settings-notice').setAttribute('aria-label','');$('assistant-settings-notice').title='';
  $('assistant-settings-error').textContent=(result.warnings||[]).map(w=>`${w.folder} (${w.operation}): ${w.error}`).join('\n');
 }catch(error){if($('assistant-settings-error')){$('assistant-settings-notice').innerHTML='';$('assistant-settings-notice').setAttribute('aria-label','');$('assistant-settings-notice').title='';$('assistant-settings-error').textContent=error.message;}}
 finally{state.writeBusy=false;button.disabled=action==='assistant-avatar-delete'&&!state.settings.assistant?.avatar;}
}
async function mcpAction(action,button) {
 if(state.writeBusy)return;
 if(action==='mcp-delete'&&!await askSetting(button))return;
 const section=$('mcp-section');state.writeBusy=true;button.disabled=true;
 try {
  let body={name:button.dataset.name};
  if(action==='mcp-add')body=button.dataset.preset?{preset:button.dataset.preset,...(button.dataset.preset==='github'?{token:$('mcp-pat').value}:{})}:{name:$('mcp-name').value,command:$('mcp-command').value,url:$('mcp-url').value,token:$('mcp-token').value,tools:$('mcp-tools').value};
  await post(action==='mcp-delete'?'/mcp/delete':'/mcp/add',body);
  await loadMCP();
  if(section===$('mcp-section')&&$('mcp-notice'))$('mcp-notice').textContent=t("다음 설계 턴부터 적용됩니다.")+' '+t("구현·리뷰 run에도 다음 시작부터 적용됩니다.");
 }catch(error){if(section===$('mcp-section'))$('mcp-error').textContent=error.message;}
 finally{state.writeBusy=false;button.disabled=false;}
}
function askSetting(button,details=null) {
 if($('settings-confirm'))return Promise.resolve(false);
 const remove=['judge-delete','mcp-delete'].includes(button.dataset.action), verb=remove?t("삭제"):t("해제");
 const name=button.dataset.name||t("Jev 키");
 const note=button.dataset.action==='mcp-delete'?t('{0} MCP 서버를 삭제할까요? 다음 설계 턴부터 도구가 제외됩니다.',name)+' '+t('구현·리뷰 run에도 다음 시작부터 적용됩니다.'):remove?t('{0}를 삭제할까요? 다시 쓰려면 키를 등록해야 합니다.',name):t('{0} 연결을 해제할까요? 다시 쓰려면 로그인해야 합니다.',name);
 const dialog=document.createElement('dialog');dialog.id='settings-confirm';
 dialog.innerHTML=V.dialogShell({title:details?.title||verb,note:details?.note||note,confirm:details?.title||verb,cancelAction:'settings-confirm-cancel',confirmAction:'settings-confirm-ok'});
 if(!details){const confirm=dialog.querySelector('[data-action="settings-confirm-ok"]');confirm.setAttribute('variant','danger');confirm.setAttribute('appearance','accent');confirm.classList.remove('btn-accent');confirm.classList.add('btn-danger');}
 dialog.returnFocus=button;
 return new Promise(resolve=>{
  dialog.addEventListener('close',()=>{const accepted=dialog.returnValue==='ok';dialog.remove();returnFocus(button);resolve(accepted);});
  document.body.append(dialog);dialog.showModal();
 });
}
for(const name of ['assistant-save','assistant-avatar-pick','assistant-avatar-delete','assistant-folder-add','assistant-folder-delete','assistant-rule-add','assistant-rule-delete'])
 onAction(name, button=>assistantSettingsAction(name,button));
for(const name of ['mcp-add','mcp-delete'])onAction(name, button=>mcpAction(name,button));

