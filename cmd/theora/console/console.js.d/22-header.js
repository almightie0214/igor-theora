Object.assign(state,{engineHTML:'',engineTimer:null,holding:null,preview:0});
function boardColumns(){return V.columnCount('board');}
function markSelected(){
 tableSizing.layout();paintScope();
 for(const tr of document.querySelectorAll('tr[data-task]'))tr.classList.toggle('selected',tr.dataset.task===state.selected);
 paintGraphSelection();
 for(const cell of document.querySelectorAll('#board tr.group td'))cell.colSpan=boardColumns();
 const back=detailReturn;detailReturn=null;if(back)focusListTarget(back);
}
function paintScope() {
 const d=boardData();if(!d)return;
 const scope=new Set(d.control.scope), own=currentProject();
 for(const row of document.querySelectorAll('#board tr[data-task],#goal-board tr[data-task]')) {
  const task=d.tasks.concat(d.graph_tasks||[]).find(t=>V.taskKey(t)===row.dataset.task);
  // The run-scope control is read for the console's own project only, so its scope marks only those rows.
  const mine=!!task && task.project===own;
  row.classList.toggle('in-scope',mine && !task.execution && d.control.mode==='until' && scope.has(task.goal+'/'+task.id));
  row.classList.toggle('scope-preview',mine && !task.execution && !V.taskEnded(task) && state.preview>0 && task.seq<=state.preview);
 }
}
for(const name of ['pointerover','focusin'])document.addEventListener(name,event=>{
 const button=event.target.closest('[data-action="run-until"][data-seq]');if(button){state.preview=Number(button.dataset.seq);paintScope();}
});
for(const name of ['pointerout','focusout'])document.addEventListener(name,event=>{
 if(event.target.closest('[data-action="run-until"][data-seq]')){state.preview=0;paintScope();}
});
function clearEngineWait() {
 const pending=state.enginePending;
 clearTimeout(state.engineTimer);state.engineTimer=null;state.enginePending=null;
 if(pending?.button)pending.button.disabled=false;
}
function engineReached(pending, d) {
 const engine=d.engine, control=d.control;
 if(!pending.sent)return false;
 if(pending.action==='engine-stop')return engine.state==='stopped';
 if(pending.action==='engine-start')return engine.state==='running' && !engine.restarting;
 if(pending.action==='run-halt')return engine.pid!==pending.child && engine.state==='running' && !engine.restarting && control.mode==='stopped';
 if(pending.action==='run-stop')return ['draining','stopped'].includes(control.mode);
 return engine.state==='running' && !engine.restarting && control.mode===(pending.action==='run-until'?'until':'running') && (pending.action!=='run-until' || control.target===pending.target);
}
function engineProgress(d) {
 const pending=state.enginePending;
 if(!pending)return;
 const reached=engineReached(pending,d);
 if(!reached && Date.now()<pending.until)return;
 clearEngineWait();
 if(!reached){const message=pending.action==='run-halt'?`긴급종료가 아직 끝나지 않았습니다 (자식 pid ${pending.child})`:'엔진 상태가 아직 바뀌지 않았습니다';toast(message,'error','engine');leaveError(message,'engine');}
}
function waitEngine(action, target, button) {
 state.enginePending={action,target,button,sent:false,child:0,until:Date.now()+(action==='run-halt'?60000:30000)};
 state.engineTimer=setTimeout(()=>{if(state.enginePending)header(state.snapshot);},action==='run-halt'?60000:30000);
 header(state.snapshot);
}
function header(d) {
 restartToasts(d.engine);
 $('engine-actions').setAttribute('aria-label','실행 제어 · '+d.project.name);$('quota-card').title='사용현황 · '+d.project.name;
 $('engine').title='엔진 · '+d.project.name;
 for (const key of ['running','blocked','pending']) {
  const node=document.querySelector(`#counts [data-count="${key}"] strong`);
  if (node) {node.textContent=key==='pending'?d.counts.pending+d.counts.ready:d.counts[key];document.querySelector(`#counts [data-count="${key}"] .name`).textContent=V.statusName(key);}
 }
 $('done-count').textContent=d.counts.done;
 const e=d.engine;
 engineProgress(d);
 const tip=`revision ${V.esc(e.revision)} · UI ${V.esc(e.ui_revision)} · restarts ${e.restarts} · last exit ${e.last_exit} · pid ${e.pid||'—'}`;
 engineMenu(e,tip,d.execution?.contract===1);
 const ctrl=`title="${tip} · UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다."`;
 const pending=state.enginePending;
 const mode=e.state==='stopped'?'off':d.control.mode;
 const target=d.tasks.concat(d.graph_tasks||[]).find(t=>V.taskKey(t)===d.control.target) || d.goals.find(g=>g.id===d.control.target);
 const name=d.execution?.contract===1?'Task 실행 선택':mode==='off'?'엔진 꺼짐':mode==='until'?`여기까지 · ${d.control.target.includes('/')?'T-'+d.control.boundary:target?V.goalLabel(target):d.control.target}`:mode==='draining'?`종료 중 · 진행 ${d.counts.running}`:mode==='running'?'실행 중':'정지';
 let chip=$('run-mode');
 if(d.execution?.contract===1)chip?.remove();
 else {
  if(!chip){chip=document.createElement('span');chip.id='run-mode';chip.className='chip';$('toolbar-more').before(chip);}
  chip.textContent=d.project.name+' · '+name;chip.title=target?.title||d.control.target||name;
 }
 const action=pending?.action;
 const label=action==='run-halt'?'긴급종료 중…':action==='run-stop'||action==='engine-stop'?'종료 중…':'시작 중…';
 const attrs='class="btn run-toggle" '+ctrl+' disabled aria-busy="true"';
 const stopped=new Set(d.goals.filter(g=>g.stopped).map(g=>g.id)), scope=new Set(d.control.scope);
 const covered=mode==='until' && d.tasks.every(t=>V.taskEnded(t) || stopped.has(t.goal) || scope.has(V.taskKey(t)));
 let html='';
 if(d.execution?.contract!==1)html+=pending?V.actionButton(label,action,attrs):runButtons(mode,ctrl,covered);
 if(!state.holding && state.engineHTML!==html){$('engine-actions').innerHTML=html;state.engineHTML=html;bindHalt();}
 paintInbox(d);
 if(state.projects.length)browseHeader();
}
function engineMenu(e,tip,selective) {
 const pending=state.enginePending?.action, stopped=e.state==='stopped';
 const label=pending==='engine-start'?'켜는 중…':pending==='engine-stop'?'끄는 중…':stopped?'엔진 꺼짐':e.restarting?'엔진 재시작 중':'엔진 실행 중';
 $('engine').hidden=false;$('engine').title=tip;$('engine').setAttribute('aria-label','엔진 상태 · '+label);
 $('engine').innerHTML=`<span class="eng-dot ${e.restarting?'restarting':e.state}"></span><span class="eng-label">${label}</span>`;
 const primary=V.actionButton(stopped?'엔진 켜기':'엔진 끄기',stopped?'engine-start':'engine-stop',`role="menuitem" class="btn${stopped?'':' menu-danger'}" ${state.enginePending?'disabled':''} title="${stopped?(selective?'엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.':'엔진을 켜고 전체 Task를 시작합니다. UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다.'):'엔진 프로세스를 끕니다. 진행 중 run은 끊기고 다음 시작 때 이어 갑니다.'}"`);
  const restart=V.actionButton('UI 재시작','ui-restart','role="menuitem" class="btn"');
  const reload=V.actionButton('다시 확인','engine-reload','role="menuitem" class="btn" title="설정·main·인증을 다시 확인하고 upstream을 fetch합니다. 사용량은 새로고침 버튼으로 조회합니다."');
  const html=stopped?primary+restart:reload+restart+'<div class="menu-sep" role="separator"></div>'+primary;
 if($('engine-menu').innerHTML!==html)$('engine-menu').innerHTML=html;
}
$('engine').onclick=()=>{
 const menu=$('engine-menu');
 if(menu.matches(':popover-open')){menu.hidePopover();return;}
 const rect=$('engine').getBoundingClientRect();
 menu.style.top=rect.bottom+4+'px';menu.style.right=Math.max(8,document.documentElement.clientWidth-rect.right)+'px';
 menu.showPopover();
};
$('engine-menu').addEventListener('toggle',event=>{$('engine').setAttribute('aria-expanded',String(event.newState==='open'));if(event.newState==='open'){const box=$('engine-menu').getBoundingClientRect();if(box.width>8&&box.bottom>window.innerHeight-8)$('engine-menu').style.top=Math.max(8,window.innerHeight-8-box.height)+'px';$('engine-menu').querySelector('button:not(:disabled)')?.focus();}});
$('engine-menu').addEventListener('keydown',event=>V.menuKeys(event,$('engine-menu'),$('engine'),()=>$('engine-menu').hidePopover()));
function runButtons(mode,ctrl,covered) {
 const start=mode!=='running' && !covered?V.actionButton('전체 시작','run-start',`class="btn btn-accent run-toggle" ${ctrl.slice(0,-1)} · ${mode==='until'?'줄을 지우고 전부 실행':mode==='draining'?'종료를 취소하고 계속 실행':'전체 시작'}"`):'';
 let html=mode==='until'?start:'';
 if(['running','until','draining'].includes(mode))html+=V.actionButton('긴급종료','run-halt','class="btn btn-danger halt" aria-label="긴급종료 (길게 누르기)" title="0.6초 길게 누르면 진행 중인 run을 바로 끊습니다. worktree는 남고 다음 시작 때 이어 갑니다."');
 html+=['running','until'].includes(mode)?V.actionButton('종료','run-stop','class="btn run-toggle" '+ctrl):start;
 return html;
}
const HOLD_MS=600;
function cancelHalt() {
 const hold=state.holding;if(!hold)return;
 clearTimeout(hold.timer);hold.button.classList.remove('holding');state.holding=null;
 if(state.snapshot)header(state.snapshot);
}
function beginHalt(button) {
 if(state.holding || state.writeBusy || state.enginePending || button.disabled)return;
 button.classList.add('holding');
 state.holding={button,timer:setTimeout(()=>{
  state.holding=null;button.classList.remove('holding');writeAction(button);
 },HOLD_MS)};
}
function bindHalt() {
 const button=$('engine-actions').querySelector('[data-action="run-halt"]');if(!button)return;
 button.addEventListener('pointerdown',event=>{if(event.button===0){event.preventDefault();beginHalt(button);}});
 button.addEventListener('keydown',event=>{if(['Enter',' '].includes(event.key)){event.preventDefault();if(!event.repeat)beginHalt(button);}});
 for(const name of ['pointerup','pointerleave','pointercancel','keyup','blur'])button.addEventListener(name,cancelHalt);
}
// The engine menu's writes; a UI restart or stop ends the console it is in.
for(const name of ['engine-start','engine-stop'])posted(name,{engine:true, send:()=>post('/engine/'+name.slice(7),{})});
for(const name of ['run-start','run-stop','run-halt','run-until'])
 posted(name,{engine:true, send:button=>post('/run/control',{action:name.slice(4),target:button.dataset.target||''})});
posted('engine-reload',{send:()=>post('/engine/reload',{}), note:()=>toast('엔진이 설정·main·인증을 다시 확인합니다','info')});
for(const name of ['ui-stop','ui-restart'])posted(name,{refresh:false});

