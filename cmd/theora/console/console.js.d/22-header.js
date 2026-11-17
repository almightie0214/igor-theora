import {t,langCode,languages} from '/static/lang.js';
Object.assign(state,{engineTimer:null,languageBusy:false});
function boardColumns(){return V.columnCount('board');}
function markSelected(){
 tableSizing.layout();
 for(const tr of document.querySelectorAll('tr[data-task]'))tr.classList.toggle('selected',tr.dataset.task===state.selected);
 paintGraphSelection();
 for(const cell of document.querySelectorAll('#board tr.group td'))cell.colSpan=boardColumns();
 const back=detailReturn;detailReturn=null;if(back)focusListTarget(back);
}
function sourceEngine(source) {
 return sourceViews.get(source)?.engine || state.engines?.[source] || (source===currentProject()?state.snapshot?.engine:null);
}
function clearEngineWait() {
 const pending=state.enginePending;
 clearTimeout(state.engineTimer);state.engineTimer=null;state.enginePending=null;
 if(pending?.button)pending.button.disabled=false;
 engineMenu();
 if(screen==='projects'){rebuildBoard();paintProjects();}
}
function engineProgress() {
 const pending=state.enginePending;
 if(!pending)return;
 const engine=state.snapshot?.engine;
 const reached=pending.sent && !!engine && (pending.action==='engine-stop'?engine.state==='stopped':engine.state==='running' && !engine.restarting);
 if(!reached && Date.now()<pending.until)return;
 clearEngineWait();
 if(!reached){const message=t('엔진 상태가 아직 바뀌지 않았습니다');toast(message,'error','engine');leaveError(message,'engine');}
}
function waitEngine(action, button) {
 state.enginePending={action,button,sent:false,until:Date.now()+30000};
 state.engineTimer=setTimeout(engineProgress,30000);
 header(state.snapshot);
}
function header(d) {
 $('engine-actions').setAttribute('aria-label',t('엔진 제어'));$('quota-card').title=t('사용현황');
 for (const key of ['running','blocked','pending']) {
  const node=document.querySelector(`#counts [data-count="${key}"] strong`);
  if (node) {node.textContent=key==='pending'?d.counts.pending+d.counts.ready:d.counts[key];document.querySelector(`#counts [data-count="${key}"] .name`).textContent=V.statusName(key);}
 }
 $('done-count').textContent=d.counts.done;
 engineProgress();engineMenu();
 if($('engine-actions').innerHTML)$('engine-actions').innerHTML='';
 paintInbox(d);
 if(state.projects.length)browseHeader();
}
function engineWorkName(stage) {
 return stage==='wiki'?V.roleName('librarian'):({card_sync:t('회고 카드 동기화'),issue:t('Goal issue 사본'),build:t('빌드')}[stage]||V.stageName(stage));
}
function engineWorkItem(work,separator=' ') {
 return work.task?work.task+' '+V.stageName(work.stage):engineWorkName(work.stage)+(work.run?separator+'run '+work.run:'');
}
function engineWorkLines(engine,projects) {
 return projects.map(project=>{
  const prefix=engine.projects.length>1?`<span data-user>${V.esc(project.name)} · </span>`:'';
  const observation=project.observation||{};
  const background=(observation.background||[]).map(work=>`<div class="menu-label">${prefix}<span>${V.esc(engineWorkItem(work,' · '))}${work.since?' · '+V.timeTag(work.since):''}</span></div>`).join('');
  const waits=observation.switch_waits||[];
  return background+(engine.rebuild?.stage==='ready' && waits.length?`<div class="menu-label">${prefix}<span>${V.esc(t('교체 대기 · {0} 기다리는 중',waits.map(work=>engineWorkItem(work)).join(', ')))}</span></div>`:'');
 }).join('');
}
function engineMenu() {
 const engine=state.snapshot?.engine, waiting=!!state.enginePending;
 const projects=engine?.state==='running' && !engine.restarting && !engine.error?(engine.projects||[]).filter(p=>p.status==='running'):[];
 const names=waiting?'':[...new Set(projects.flatMap(p=>(p.observation?.background||[]).map(work=>engineWorkName(work.stage))))].join(', ');
 const work=names?' · '+names:'';
 const status=waiting?(state.enginePending.action==='engine-start'?t('켜는 중…'):t('끄는 중…')):V.engineLabel(engine);
 $('engine').hidden=false;$('engine').setAttribute('aria-label',t('엔진 상태 · {0}',status+work));
 $('engine').title=engine?.error || (engine?`revision ${engine.revision} · UI ${engine.ui_revision} · restarts ${engine.restarts} · last exit ${engine.last_exit} · pid ${engine.pid||'—'}`:status);
 $('engine').innerHTML=`<span class="eng-dot ${engine?.restarting?'restarting':engine?.state||'stopped'}"></span><span class="eng-label">${V.esc(status)}</span>${names?`<span class="eng-work">${V.esc('· '+names)}</span>`:''}`;
 const stopped=engine?.state==='stopped', action=stopped?'engine-start':'engine-stop';
 const title=stopped?t('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.'):t('엔진 끄기');
 const controls=engine?.error?V.esc(t('상태 확인 불가')):V.actionButton(waiting?status:stopped?t('엔진 켜기'):t('엔진 끄기'),action,`role="menuitem" class="btn${stopped?'':' menu-danger'}" title="${V.esc(title)}" ${waiting?'disabled aria-busy="true"':''}`);
 const issues=(engine?.projects||[]).filter(p=>p.status!=='running').map(p=>`<div class="menu-label"><span data-user>${V.esc(p.name)}</span> · ${V.esc(p.status==='leaving'?t('내보내는 중'):t('맡지 못함'))}<br><span data-user>${V.esc(p.reason||'')}</span></div>`).join('');
 const html=controls+engineWorkLines(engine,projects)+issues+'<div class="menu-sep" role="separator"></div>'+V.actionButton(t('UI 재시작'),'ui-restart','role="menuitem" class="btn"');
 const controlsHTML=html.replaceAll('role="menuitem"','data-shell-role="menuitem"');
 if($('engine-menu').innerHTML!==controlsHTML)$('engine-menu').innerHTML=controlsHTML;
}
$('engine-menu').addEventListener('wa-show',event=>{
 if(event.target!==$('engine-menu'))return;
 $('engine').setAttribute('aria-expanded','true');shellSurfaceSpace($('engine-menu'));
 const items=[...$('engine-menu').querySelectorAll('wa-button')];
 items.forEach(node=>node.removeAttribute('autofocus'));items.find(node=>!node.disabled)?.setAttribute('autofocus','');
});
$('engine-menu').addEventListener('wa-after-show',event=>{
 if(event.target!==$('engine-menu'))return;
 [...$('engine-menu').querySelectorAll('wa-button:not([disabled])')].find(el=>!el.disabled && el.checkVisibility())?.focus();
});
$('engine-menu').addEventListener('wa-after-hide',event=>{
 if(event.target!==$('engine-menu'))return;
 $('engine').setAttribute('aria-expanded','false');$('engine').focus({preventScroll:true});
});
$('engine-menu').addEventListener('keydown',event=>V.menuKeys(event,$('engine-menu'),$('engine'),()=>$('engine-menu').hide()));
$('engine-menu').addEventListener('click',event=>{if(event.target.closest('[data-action]'))$('engine-menu').hide();});
for(const name of ['engine-start','engine-stop'])posted(name,{engine:true, send:()=>post('/engine/'+name.slice(7),{})});
for(const name of ['ui-stop','ui-restart'])posted(name,{refresh:false});

const languageMenu=$('language-menu');
languageMenu.innerHTML=languages.map(({code,name})=>
 '<wa-button appearance="plain" variant="neutral" class="menu-item" data-shell-role="menuitemradio" aria-checked="'+(code===langCode)+'" data-language="'+V.esc(code)+'"><span class="menu-check" aria-hidden="true">'+(code===langCode?'<wa-icon name="check"></wa-icon>':'')+'</span><span class="menu-label">'+V.esc(name)+'</span></wa-button>').join('');
languageMenu.addEventListener('wa-show',event=>{
 if(event.target!==languageMenu)return;
 $('language').setAttribute('aria-expanded','true');shellSurfaceSpace(languageMenu);
 languageMenu.querySelector('[aria-checked="true"]')?.setAttribute('autofocus','');
});
languageMenu.addEventListener('wa-after-show',event=>{if(event.target===languageMenu)languageMenu.querySelector('[aria-checked="true"]')?.focus();});
languageMenu.addEventListener('wa-after-hide',event=>{
 if(event.target!==languageMenu)return;
 $('language').setAttribute('aria-expanded','false');
 if($('toolbar-menu').contains($('language')) && !$('toolbar-menu').open){$('toolbar-menu').show().then(()=>$('language').focus({preventScroll:true}));return;}
 $('language').focus({preventScroll:true});
});
languageMenu.addEventListener('keydown',event=>V.menuKeys(event,languageMenu,$('language'),()=>languageMenu.hide()));
languageMenu.addEventListener('click',event=>{
 const option=event.target.closest('[data-language]');if(!option)return;
 languageMenu.hide();switchLanguage(option.dataset.language);
});
// Web Awesome 3.14.0 does not delegate host ARIA to its focused base button.
// Keep shell state writers on their hosts; only this boundary bridges semantics.
function bindShellSemantics() {
 const roots=[...document.querySelectorAll('#sidebar,#filters,#toolbar-menu,#bottom-tabs,#bottom-menu,#engine-menu,#language-menu,#detail>.detail-head,#page-detail>.detail-head,#detail-tabs>.tab-tools')];
 const names=['aria-label','aria-description','aria-pressed','aria-expanded','aria-checked','aria-haspopup'];
 const relations=[['aria-controls','ariaControlsElements'],['aria-describedby','ariaDescribedByElements']];
 const attributes=[...names,...relations.map(([name])=>name),'data-shell-role','aria-busy','loading'];
 const linked=new Map(),owns=host=>host.isConnected && roots.some(root=>root.contains(host));
 const write=(base,name,value)=>{if(value===null){if(base.hasAttribute(name))base.removeAttribute(name);}else if(base.getAttribute(name)!==value)base.setAttribute(name,value);};
 function connect(host) {
  if(!owns(host)){linked.get(host)?.watch?.disconnect();linked.delete(host);return;}
  if(!linked.has(host))linked.set(host,{serial:0});
  const link=linked.get(host),serial=++link.serial;
  customElements.whenDefined('wa-button').then(()=>host.updateComplete).then(()=>{
   if(!owns(host) || linked.get(host)!==link || link.serial!==serial)return;
   const base=host.shadowRoot?.querySelector('button[part~="base"]');if(!base)return;
   write(base,'role',host.getAttribute('data-shell-role')||'button');
   for(const name of names)write(base,name,host.getAttribute(name));
   write(base,'aria-busy',String(!!host.loading || host.getAttribute('aria-busy')==='true'));
   for(const [name,property] of relations){
    const targets=(host.getAttribute(name)||'').split(/\s+/).filter(Boolean).map(id=>document.getElementById(id)).filter(Boolean);
    const current=base[property]||[];
    if(current.length!==targets.length || targets.some((node,i)=>node!==current[i]))base[property]=targets;
   }
   if(!link.watch){link.watch=new MutationObserver(records=>{if(records.length)connect(host);});link.watch.observe(host.shadowRoot,{subtree:true,childList:true,attributes:true,attributeFilter:['role','aria-busy',...names]});}
   else link.watch.takeRecords();
  });
 }
 const visit=node=>{if(node.nodeType!==1)return;if(node.matches('wa-button'))connect(node);node.querySelectorAll('wa-button').forEach(connect);};
 const watch=new MutationObserver(records=>{
  for(const record of records){
   if(record.type==='attributes'){if(record.target.matches('wa-button'))connect(record.target);continue;}
   for(const node of record.removedNodes)visit(node);
   for(const node of record.addedNodes)visit(node);
  }
 });
 for(const root of roots){visit(root);watch.observe(root,{subtree:true,childList:true,attributes:true,attributeFilter:attributes});}
}
bindShellSemantics();
function languageDirty() {
 if(settingsFormDirty(state.settingsTab) || state.saveDrafts.size || document.querySelector('#stage .design-file'))return true;
 return [...document.querySelectorAll('#stage input,#stage textarea,#stage select,#stage [contenteditable]')].some(field=>{
  if(field.tagName==='SELECT'){
   const options=[...field.options],explicit=options.some(option=>option.defaultSelected);
   return options.some((option,i)=>option.selected!==(option.defaultSelected || !explicit && i===0));
  }
  if(field.hasAttribute('contenteditable'))return !!field.textContent;
  if(['checkbox','radio'].includes(field.type))return field.checked!==field.defaultChecked;
  return field.value!==field.defaultValue;
 });
}
function askPageLeave(options) {
 return new Promise((resolve,reject)=>{
  const dialog=document.createElement('wa-dialog');dialog.id=options.id;
  dialog.setAttribute('without-header','');dialog.setAttribute('light-dismiss','');dialog.setAttribute('label',options.title);
  let accepted=false;
  const cancel=()=>{dialog.open=false;};
  dialog.innerHTML=V.dialogShell({title:options.title,note:options.note,cancel:t('취소'),confirm:options.confirm});
  dialog.querySelector('[data-action="dialog-cancel"]').onclick=cancel;
  dialog.querySelector('[data-action="dialog-confirm"]').onclick=()=>{accepted=true;dialog.open=false;};
  dialog.addEventListener('keydown',event=>{
   if(event.key!=='Tab')return;
   const items=[...dialog.querySelectorAll('wa-button')].filter(node=>!node.disabled);
   const active=event.composedPath().find(node=>items.includes(node)),last=items.length-1;
   if(event.shiftKey?active===items[0]:active===items[last]){event.preventDefault();items[event.shiftKey?last:0]?.focus({preventScroll:true});}
  });
  dialog.addEventListener('wa-after-hide',()=>{options.signal?.removeEventListener('abort',cancel);dialog.remove();resolve(accepted);});
  document.body.append(dialog);
  options.signal?.addEventListener('abort',cancel,{once:true});
  Promise.resolve(dialog.updateComplete).then(()=>{
   if(options.signal?.aborted){dialog.remove();resolve(false);return;}
   return dialog.show();
  }).catch(error=>{options.signal?.removeEventListener('abort',cancel);dialog.remove();reject(error);});
 });
}
async function leavePage(options) {
 if(state.languageBusy || options.signal?.aborted)return;
 state.languageBusy=true;
 const wasInert=document.body.inert,focus=options.focus||document.activeElement;
 const selection=typeof focus?.setSelectionRange==='function' && typeof focus.selectionStart==='number'?[focus.selectionStart,focus.selectionEnd,focus.selectionDirection]:null;
 document.body.inert=true;
 let abort;
 const cancelled=new Promise(resolve=>{abort=()=>resolve(false);options.signal?.addEventListener('abort',abort,{once:true});});
 const current=()=>!options.signal?.aborted && (!options.current || options.current());
 const wait=promise=>Promise.race([promise,cancelled]);
 try {
  if(!await wait(leaveSettings()) || !current())return;
  const chatDirty=await wait(design.chatIdle());
  if(!current())return;
  if(languageDirty() || chatDirty){
   // The shadow dialog owns modal blocking; inherited body inert would block it too.
   document.body.inert=wasInert;
   if(!await wait(askPageLeave(options)))return;
   document.body.inert=true;
  }
  if(current())await options.commit();
 }catch(error){if(current())fail(error);}
 finally{
  options.signal?.removeEventListener('abort',abort);
  state.languageBusy=false;document.body.inert=wasInert;
  if(!wasInert && focus?.isConnected && (!options.current || options.current())){
   focus.focus({preventScroll:true});if(selection)focus.setSelectionRange(...selection);
  }
 }
}
async function switchLanguage(code) {
 if(code===langCode)return;
 await leavePage({id:'language-confirm',title:t('언어 변경'),note:t('언어를 바꾸면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?'),confirm:t('변경'),focus:$('language'),commit:async()=>{
  const result=await post('/settings/language',{language:code});
  if(result.status!==200)throw new Error(result.error||t('언어를 저장하지 못했습니다.'));
  location.reload();
 }});
}
