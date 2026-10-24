import {t,langCode} from '/static/lang.js';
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
 const engine=sourceEngine(pending.source);
 const reached=pending.sent && !!engine && (pending.action==='engine-stop'?engine.state==='stopped':engine.state==='running' && !engine.restarting);
 if(!reached && Date.now()<pending.until)return;
 clearEngineWait();
 if(!reached){const message='엔진 상태가 아직 바뀌지 않았습니다';toast(message,'error','engine');leaveError(message,'engine');}
}
function waitEngine(action, source, button) {
 state.enginePending={action,source:source||currentProject(),button,sent:false,until:Date.now()+30000};
 state.engineTimer=setTimeout(engineProgress,30000);
 header(state.snapshot);
}
function header(d) {
 $('engine-actions').setAttribute('aria-label','엔진 제어');$('quota-card').title='사용현황 · '+d.project.name;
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
function engineMenu() {
 const projects=state.project?state.projects.filter(p=>p.id===state.project):state.projects;
 const selected=projects.length===1?projects[0]:null, engine=selected?sourceEngine(selected.id):null;
 const waiting=selected && state.enginePending?.source===selected.id;
 const status=waiting?(state.enginePending.action==='engine-start'?'켜는 중…':'끄는 중…'):V.engineLabel(engine);
 const label=selected?selected.name+' · '+status:'프로젝트별 엔진';
 $('engine').hidden=false;$('engine').setAttribute('aria-label','엔진 상태 · '+label);
 $('engine').title=engine?.error || (engine?`revision ${engine.revision} · UI ${engine.ui_revision} · restarts ${engine.restarts} · last exit ${engine.last_exit} · pid ${engine.pid||'—'}`:label);
 $('engine').innerHTML=`<span class="eng-dot ${engine?.restarting?'restarting':engine?.state||'stopped'}"></span><span class="eng-label">${selected?`<span data-user>${V.esc(selected.name)}</span> · ${V.esc(status)}`:'프로젝트별 엔진'}</span>`;
 const html=projects.map(p=>`<div class="menu-label"><span data-user>${V.esc(p.name)}</span> · ${V.esc(V.engineLabel(sourceEngine(p.id)))}</div>`+V.engineButtons({...p,execution:sourceControls.get(p.id)},sourceEngine(p.id),state.enginePending,true)).join('<div class="menu-sep" role="separator"></div>')+'<div class="menu-sep" role="separator"></div>'+V.actionButton('UI 재시작','ui-restart','role="menuitem" class="btn"');
 if($('engine-menu').innerHTML!==html)$('engine-menu').innerHTML=html;
}
$('engine').onclick=()=>{
 const menu=$('engine-menu');
 if(menu.matches(':popover-open')){menu.hidePopover();return;}
 menu.showPopover();
};
$('engine-menu').addEventListener('toggle',event=>{
 $('engine').setAttribute('aria-expanded',String(event.newState==='open'));
 if(event.newState==='open'){V.placeSurface($('engine-menu'),$('engine'));$('engine-menu').querySelector('button:not(:disabled)')?.focus();}
 else $('engine').focus({preventScroll:true});
});
$('engine-menu').addEventListener('keydown',event=>V.menuKeys(event,$('engine-menu'),$('engine'),()=>$('engine-menu').hidePopover()));
for(const name of ['engine-start','engine-stop'])posted(name,{engine:true, send:button=>post('/engine/'+name.slice(7),{},button.dataset.source)});
posted('engine-reload',{send:button=>post('/engine/reload',{},button.dataset.source), note:()=>toast('엔진이 설정·main·인증을 다시 확인합니다','info')});
for(const name of ['ui-stop','ui-restart'])posted(name,{refresh:false});

const languageMenu=$('language-menu');
languageMenu.innerHTML=[['ko','한국어'],['en','English'],['ja','日本語'],['zh-Hans','简体中文'],['zh-Hant','繁體中文']].map(([code,name])=>
 '<button type="button" class="menu-item" role="menuitemradio" aria-checked="'+(code===langCode)+'" data-language="'+code+'"><span class="menu-check" aria-hidden="true">'+(code===langCode?V.icons.check:'')+'</span><span class="menu-label">'+name+'</span></button>').join('');
$('language').onclick=()=>{languageMenu.matches(':popover-open')?languageMenu.hidePopover():languageMenu.showPopover();};
languageMenu.addEventListener('toggle',event=>{
 const open=event.newState==='open';$('language').setAttribute('aria-expanded',String(open));
 if(open){V.placeSurface(languageMenu,$('language'));languageMenu.querySelector('[aria-checked="true"]')?.focus();}
 else {if($('toolbar-menu').contains($('language')) && !$('toolbar-menu').matches(':popover-open'))$('toolbar-menu').showPopover();$('language').focus({preventScroll:true});}
});
languageMenu.addEventListener('keydown',event=>V.menuKeys(event,languageMenu,$('language'),()=>languageMenu.hidePopover()));
languageMenu.addEventListener('click',event=>{
 const option=event.target.closest('[data-language]');if(!option)return;
 languageMenu.hidePopover();switchLanguage(option.dataset.language);
});
function languageDirty() {
 if(state.saveDrafts.size || document.querySelector('#stage .design-file'))return true;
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
function askLanguage() {
 return new Promise(resolve=>{
  const dialog=document.createElement('dialog');dialog.id='language-confirm';
  dialog.innerHTML=V.dialogShell({title:t('언어 변경'),note:t('언어를 바꾸면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?'),cancel:t('취소'),confirm:t('변경')});
  dialog.querySelector('[data-action="dialog-cancel"]').onclick=()=>dialog.close();
  dialog.querySelector('[data-action="dialog-confirm"]').onclick=()=>dialog.close('yes');
  dialog.onclose=()=>{const accepted=dialog.returnValue==='yes';dialog.remove();resolve(accepted);};
  document.body.append(dialog);dialog.showModal();
 });
}
async function switchLanguage(code) {
 if(code===langCode || state.languageBusy)return;
 state.languageBusy=true;const wasInert=document.body.inert;document.body.inert=true;
 try {
  if(!await leaveSettings())return;
  const chatDirty=await design.chatIdle();
  if((languageDirty() || chatDirty) && !await askLanguage())return;
  const result=await post('/settings/language',{language:code});
  if(result.status!==200)throw new Error(result.error||t('언어를 저장하지 못했습니다.'));
  location.reload();
 }catch(error){fail(error);}
 finally{state.languageBusy=false;document.body.inert=wasInert;if(!wasInert)$('language').focus({preventScroll:true});}
}
