Object.assign(state,{engineTimer:null});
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
