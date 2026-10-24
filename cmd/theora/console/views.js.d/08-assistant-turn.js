export function confirmAssistantUndo(turn,button,action,refresh) {
 const dialog=document.createElement('dialog');dialog.className='assistant-confirm';
 dialog.innerHTML=dialogShell({title:'파일 되돌리기',note:'이 턴이 바꾼 파일을 되돌릴까요? 뒤에 바뀐 파일은 건너뜁니다.',body:`<ul>${turn.undo.map(path=>`<li><code data-user>${esc(path)}</code></li>`).join('')}</ul><p class="error-text" role="alert"></p>`,confirm:'되돌리기'});
 // These controls belong to this view, not the controller's write dispatcher.
 for(const node of dialog.querySelectorAll('[data-action]')){node.setAttribute('data-assistant-confirm',node.dataset.action);node.removeAttribute('data-action');}
 document.body.append(dialog);dialog.addEventListener('close',()=>{dialog.remove();if(button.isConnected)button.focus();});
 dialog.querySelector('[data-assistant-confirm="dialog-cancel"]').onclick=()=>dialog.close();
 dialog.querySelector('[data-assistant-confirm="dialog-confirm"]').onclick=async event=>{
  event.target.disabled=true;
  try {await action();dialog.close();await refresh();}
  catch(error){dialog.querySelector('.error-text').textContent=error.message;event.target.disabled=false;}
 };
 dialog.showModal();
}
export function assistantTurn(t) {
 const code=value=>`<div class="source-box"><button type="button" class="icon-btn source-copy" aria-label="원문 복사">${icons.copy}</button><pre class="source-text"><code data-user>${esc(value)}</code></pre></div>`;
 const json=value=>JSON.stringify(value,null,2);
 const labels={allow:'이번 승인',always:'항상 허용',deny:'거부',expired:'만료 · 실행하지 않음'};
 const asks=(t.asks||[]).map(({run,request:a,status})=>{
  if(status!=='pending')return `<p data-ask-result>${esc(labels[status]||status)}</p>`;
  const kind=a.kind==='run'?'명령':a.kind==='send'?'MCP':a.tool==='edit_file'?'고치기':a.tool==='delete_file'?'지우기':a.exists?'덮어쓰기':'만들기';
  const input=a.kind==='run'?`argv ${json(a.argv)}\ncwd ${a.cwd||''}\noutside ${a.outside}`:a.kind==='send'?`${a.tool}\n${a.input}`:`${kind}\n${a.path}\n${a.bytes} 바이트\n${a.tool==='edit_file'?`old:\n${a.old??''}\nnew:\n${a.new??''}`:a.preview||''}`;
  return `<section class="assistant-ask" data-ask-run="${run}" data-ask-seq="${a.seq}"><h3>🔐 승인 요청 <span data-ask-until="${esc(new Date(Date.parse(a.at)+600000).toISOString())}"></span></h3><p>${kind}${a.outside?' · 샌드박스 밖':''}</p>${code(input)}<p data-user class="assistant-reason">${esc(a.reason)}</p>${a.rule?`<p>항상 허용 규칙</p>${code(json(a.rule))}`:''}${a.kind==='run'?'<p>웹에서 내용을 받는 명령(curl 등)은 항상 허용하지 마세요.</p>':''}<div class="assistant-actions">${['allow',...(a.rule?['always']:[]),'deny'].map(d=>smallButton(d==='allow'?'승인':d==='always'?'항상 허용':'거부',`data-assistant-decision="${d}"`)).join('')}</div><p class="error-text" role="status"></p></section>`;
 }).join('');
 const blocked=(t.blocked||[]).map(b=>`<details class="assistant-blocked"><summary>⚠ 주입 의심 표시: <span data-user>${esc(b.source)}</span></summary>${code(b.text)}</details>`).join('');
 return asks+blocked+(t.undo?.length?smallButton('되돌리기',`data-assistant-undo="${t.id}"`):'')+(t.undo_result?`<p data-user class="assistant-result">${esc(t.undo_result)}</p>`:'');
}

export function projectMenu(p) {
 const busy=p.busy||'', block=busy?` disabled title="${esc(busy)}"`:'';
 const item=(action,label,extra='')=>`<button type="button" role="menuitem" data-action="${action}" data-name="${esc(p.name)}" data-path="${esc(p.path||'')}"${extra}>${label}</button>`;
 return `<span class="project-row-menu"><button type="button" class="icon-btn" data-action="project-menu" aria-label="${t('프로젝트 메뉴')}" aria-haspopup="menu" aria-expanded="false">${icons.more}</button><div class="row-menu" popover="auto" role="menu">${item('project-rename',t('이름 수정'))}${item('project-prefix',t('Goal 접두 수정'),` data-prefix="${esc(p.prefix||'G')}"`)}${item('project-move',t('디렉터리 바꾸기'),block)}${item('project-remove',t('제거'),block)}</div></span>`;
}
export function projectForm(kind, values={}) {
 if(kind==='prefix')return `<label>${t('Goal 접두')}<input id="project-prefix" aria-label="${t('Goal 접두')}" aria-describedby="project-prefix-note" value="${esc(values.prefix||'G')}"></label><p id="project-prefix-note" class="dialog-note">${t('대문자 1~3자 · T 제외 · 다른 프로젝트와 겹칠 수 없음')}</p><p id="project-error" class="error-text" role="alert"></p>`;
 const name=kind==='move'?'':`<label>${t('이름')}<input id="project-name" aria-label="${t('이름')}" value="${esc(values.name||'')}"></label>`;
 const path=kind==='rename'?'':`<label for="project-path">${t('경로')}</label><div class="project-path-row"><input id="project-path" aria-label="${t('경로')}" required autofocus value="${esc(values.path||'')}">${smallButton(t('찾아보기'),'type="button" data-action="folder-browse"')}</div>`;
 const start=kind==='rename'?'':`<p id="project-status" role="status"></p><div id="project-start" hidden><label><input type="radio" name="project-start" value="init" checked> ${t('새 저장소')}</label><label><input type="radio" name="project-start" value="clone"> ${t('저장소 주소에서 가져오기')}</label><label id="project-clone-row" hidden>${t('주소')}<input id="project-clone" aria-label="${t('저장소 주소')}"></label></div><p id="project-actions"></p>`;
 return name+path+start+'<p id="project-error" class="error-text" role="alert"></p>';
}
export function folderForm() {
 return `<p id="folder-path" class="mono" data-user role="status">${t('폴더를 고르세요')}</p><div class="folder-tools">${smallButton(t('새 폴더'),'type="button" data-action="folder-new" disabled')}</div><div id="folder-new-row" hidden><input id="folder-name" aria-label="${t('새 폴더 이름')}">${smallButton(t('만들기'),'type="button" data-action="folder-create"')}${smallButton(t('취소'),'type="button" data-action="folder-new-cancel"')}</div><div id="folder-list" role="tree" aria-label="${t('폴더 목록')}"></div><p id="folder-error" class="error-text" role="alert"></p>`;
}
export function folderRows(rows,selected) {
 return rows.map((node,index)=>{
  const expandable=node.children===null||node.children.length>0, path=esc(node.path);
  return `<div class="folder-row" role="treeitem" data-action="folder-select" data-path="${path}" aria-level="${node.level}" aria-selected="${node.path===selected}" tabindex="${node.path===selected||(!selected&&index===0)?0:-1}"${expandable?` aria-expanded="${node.open}"`:''}${node.loading?' aria-busy="true"':''}><span aria-hidden="true"${expandable?` data-folder-toggle data-action="folder-toggle" data-path="${path}"`:''}>${expandable?chevron(!node.open):''}</span><span aria-hidden="true">${icons.folder}</span><span data-user title="${esc(node.name)}">${esc(node.name)}</span></div>`;
 }).join('');
}
