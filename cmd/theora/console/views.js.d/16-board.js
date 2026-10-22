export function boardTable(order={}) {
 return tableFrame('board','board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<p id="board-result" role="status" hidden></p><div id="board-empty" hidden></div>';
}
export function groupRow(status,count,collapsed,columns,paused=0,selected='',action=null) {
 const chips=status==='running' && (paused || selected)?['running','paused'].map(value=>`<button class="small-label" data-running-chip="${value}" aria-pressed="${selected===value}">${statusName(value)} ${value==='paused'?paused:count-paused}</button>`).join(''):'';
 const button=`<button data-group="${status}" aria-expanded="${!collapsed}">${chevron(collapsed)}<i class="dot ${status}"></i><strong>${statusName(status)}</strong><span class="count">${count}</span></button>`;
 const run=action?`<button type="button" class="small-label group-run" data-action="group-execution" data-group-action="${esc(action.status)}" aria-label="${esc(action.name+(action.busy?' 요청 중…':''))}" title="${esc(action.title)}" ${action.disabled?'disabled':''} ${action.busy?'aria-busy="true"':''}>${esc(action.label)}</button>`:'';
 return `<td colspan="${columns}">${chips||run?`<div class="status-group-head">${button}${chips}${run}</div>`:button}</td>`;
}
export function groupConfirm(action,groups,blocked=[]) {
 const count=groups.reduce((total,group)=>total+group.tasks.length,0), stop=action==='stop';
 const note=`${stop?'일시정지':'시작'}할 Task ${count}개를 확인하세요. `+(stop?'Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.':'필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.');
 const body=groups.map(group=>`<p><strong data-user>${esc(group.name)}</strong> ${group.tasks.length}개 <span class="muted mono">${esc(group.tasks.join(', '))}</span></p>`).join('');
 const reason=blocked.length?`<p class="error-text" role="alert">${blocked.map(item=>esc(item.name+' '+item.task+' · '+item.reason)).join('<br>')}</p>`:'';
 return {note,body:body+reason};
}
export const taskEnded = t => t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '));
function heldRun(t,control,engine) {
 if(!control)return false;
 t={...t,project:''};
 return t.status==='running' && (engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t))));
}
function rowActions(t,control,engine) {
 if(taskEnded(t))return '';
 if(t.status==='blocked')return (t.execution?.selected?untilButton(t,control,engine):'')+actionButton('재시도','retry',`data-retry-ref="${esc(t.goal+'/'+t.id)}" data-source="${esc(t.project||'')}"`);
 return untilButton(t,control,engine);
}
function untilButton(t,control,engine) {
 if(t.execution)return taskExecution(t,true);
 if(!control || taskEnded(t))return '';
 t={...t,project:''};
 const key=taskKey(t), pressed=control.target===key, name=taskLabel(t,false);
 const label=engine==='stopped' || ['stopped','draining'].includes(control.mode)?'여기까지 실행':control.mode==='until' && !(control.scope||[]).includes(key)?'여기까지로 변경':'여기까지만 실행';
 const title=pressed?'여기까지 실행 중':label==='여기까지 실행'?`${name}까지 실행`:label==='여기까지로 변경'?`실행 범위를 ${name}까지로 변경`:`${name}까지만 실행하고 멈춤`;
 return `<button class="small-label until" data-action="run-until" data-target="${esc(key)}" data-seq="${t.seq}" aria-label="${label}" aria-pressed="${pressed}" title="${esc(title)}">${label}</button>`;
}
export function taskExecution(t,compact=false) {
 if(!t.execution || taskEnded(t) || t.closed || t.goal.startsWith('theora-'))return '';
 const x=t.execution, waiting=!!t.execution_busy && !x.stopping;
 // A waiting button keeps the clicked action, so its label and place do not change before the row catches up.
 const action=waiting?t.execution_pending:x.selected?'stop':'start';
 const label=x.stopping?'일시정지 중…':action==='stop'?'일시정지':'시작';
 const name=[t.project_name||t.project,t.goal_title||t.goal,taskLabel(t),waiting?label+' 요청 중…':label].filter(Boolean).join(' · ');
 const disabled=x.stopping || t.execution_busy || !t.execution_control?.available || t.status==='blocked' && !x.selected;
 const note=x.stopping?'일시정지 확인 대기':disabled && !waiting?'실행 제어 불가':'';
 const reason=note?`<small class="muted" data-tip="${esc(note)}">${esc(note)}</small>`:'';
 const icon=waiting?'spinner':action==='start'?'play':'pause';
 return `<span class="task-execution"><button type="button" data-user data-app-label="${esc(label)}" class="${compact?'icon-btn execution-icon'+(action==='start'?' btn-accent':''):'small-label'}" ${compact?`data-icon="${icon}"`:''} data-action="task-execution" data-execution-key="${esc(taskKey(t))}" data-execution-action="${action}" aria-label="${esc(name)}" aria-description="${action==='start'?'이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.':'이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.'}" ${compact?'':`title="${action==='start'?'이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.':'이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.'}"`} ${disabled?'disabled':''} ${x.stopping||t.execution_busy?'aria-busy="true"':''}>${compact?icons[icon]:label}</button>${reason}${t.execution_error?`<small class="error-text" role="status" data-tip="${esc(t.execution_error)}">${esc(t.execution_error)}</small>`:''}</span>`;
}
export function bulkExecution(t,auto=false,compact=false) {
 if(t?.execution_control?.contract!==1)return '';
 const scope=t.execution_scope, label=scope==='goal'?'Goal':'프로젝트';
 const attrs=`data-action="bulk-execution" data-execution-scope="${scope}" data-execution-source="${esc(t.project)}" data-target="${esc(t.goal||'')}"`;
 const button=(action,text,extra='')=>{const busy=!!t.execution_busy && t.execution_pending===action, icon=busy?'spinner':action==='start'?'playall':'pause';
  return `<button type="button" data-user data-app-label="${esc(text)}" class="${compact&&action!=='auto'?'icon-btn execution-icon'+(action==='start'?' btn-accent':''):'small-label'}" ${compact&&action!=='auto'?`data-icon="${icon}"`:''} ${attrs} data-execution-key="${esc(t.execution_key+'/'+action)}" data-execution-action="${action}" aria-label="${esc(t.execution_name+' · '+text+(busy?' 요청 중…':''))}" ${t.execution_busy||!t.execution_control.available?'disabled':''} ${busy?'aria-busy="true"':''} ${compact&&action!=='auto'?extra.replace('title=','aria-description='):extra}>${compact&&action!=='auto'?icons[icon]:text}</button>`;};
 return `<span class="bulk-execution" aria-label="${esc(t.execution_name)}">${button('start','전체 시작',`title="전체 시작 · 검색과 무관하게 요청 시점의 ${label} Task 전체와 필요한 미완료 선행을 시작합니다."`)}${button('stop','전체 일시정지',`title="전체 일시정지 · 이 ${label}의 Task 전체를 일시정지합니다.${scope==='project'?' 자동시작도 OFF로 바꿉니다.':''}"`)}${auto?button('auto','자동시작 '+(t.execution_control.auto_start?'ON':'OFF'),`aria-pressed="${!!t.execution_control.auto_start}" title="기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)"`):''}${t.execution_error?`<small class="error-text" role="status">${esc(t.execution_error)}</small>`:''}</span>`;
}
export function taskRow(t, tasks, control=null, engine='running', project='') {
 const hint=taskHint(t,tasks,control,engine);
 return `${taskID(t,project)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="goal">${goalCell(t)}</td><td data-col="stage">${clipped(hint,'subtext',t.status==='blocked')}</td><td data-col="actions"><span class="row-actions">${rowActions(t,control,engine)}</span></td>`;
}
function refLabel(dep, t) {
 if(!dep)return '';
 return dep.goal===t.goal?taskLabel(dep,false):`G-${dep.goal_seq} T-${dep.seq}`;
}
export function taskHint(t,tasks=[],control=null,engine='running') {
 if(t.status==='done')return '';
 const refs=ids=>ids.map(id=>refLabel(tasks.find(dep=>dep.project===t.project && dep.goal+'/'+dep.id===(id.includes('/')?id:t.goal+'/'+id)),t)||id).join(', ');
 const blocked=(t.blocked_reason||'').replace(/^needs_input: /,'').split('\n')[0];
 if(t.execution) {
  const x=t.execution;
  if(x.stopping)return executionName('stopping')+' · 중단·정리 확인 대기';
  if(x.active)return (stageName(t.stage)||statusName('running'))+' · '+processText(t.attempt,t.round);
  if(t.status==='blocked')return blocked;
  if(t.waits?.length)return '파일 대기: '+t.waits.join(', ');
  const waiting=x.selected?executionName('waiting'):'시작 대기';
  if(t.status==='paused')return statusName('paused')+' · '+waiting;
  return waiting+(t.status==='pending'?' · 선행 대기: '+refs(t.deps||[]):'');
 }
 if(t.goal_stopped && ['pending','ready'].includes(t.status))return 'Goal 종료됨 · Goal을 시작하면 진행';
 if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감';
 if(t.status==='blocked')return blocked;
 if(t.status==='running')return (stageName(t.stage)||'단계 대기')+' · '+processText(t.attempt,t.round);
 if(t.status==='pending')return '선행 대기: '+refs(t.deps||[]);
 if(t.status==='ready' && t.waits?.length)return '파일 대기: '+refs(t.waits);
 return '';
}
export function detailFacts(task) {
  const context=[task.project_name?esc(task.project_name):'',`<span class="mono">${esc(goalLabel({seq:task.goal_seq,id:task.goal}))}</span>`,esc(task.goal_title)].filter(Boolean).join(' · ');
  const hash=task.merged_commit||'', status=taskStatus(task);
  const done=task.status==='done'?`<p class="detail-done muted"><span class="mono" title="${esc(hash)}">Commit ${esc(hash.slice(0,12)||'—')}</span><span> 완료 ${timeTag(task.updated_at)}</span></p>`:'';
  return `<div data-user class="detail-context">${context}</div><div class="detail-title-line"><h2 data-user class="detail-title">${esc(task.title||taskLabel(task))}</h2><span class="mono muted">${esc(taskLabel(task,false))}</span></div><div class="detail-state"><span class="status-tag ${esc(status)}">${esc(statusName(status))}</span><span>${processText(task.attempt,task.round)}</span></div>${done}`;
}
export function detailActions(task) {
  const run=(task.status!=='blocked'||task.execution?.selected)?taskExecution(task,true):'';
  return run+(task.status==='blocked'?actionButton('재시도','retry',`data-source="${esc(task.project||'')}"`):'');
}
export function goalBoardTable(order={}) {
 return '<div id="goal-priority"></div>'+tableFrame('goals','goal-board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<div id="goal-empty" hidden></div>';
}
export function goalPriority(items,busy=false,error='',available=true) {
 const disabled=busy||!available;
 const rows=items.map(g=>g?`<div role="listitem" data-priority-item="${esc(g.id)}" data-priority-goal tabindex="${disabled?-1:0}" aria-label="${esc(goalLabel(g,true))} · Alt+↑/↓로 순서 이동">${orderHandle()}<span data-user>${esc(goalLabel(g,true))}</span></div>`:'<div role="listitem" data-priority-item="" data-priority-divider>이 위의 Goal을 먼저 처리합니다</div>').join('');
 const empty=items[0]===null?'<p class="muted">Goal을 여기로 끌어 놓으면 먼저 처리합니다 · 비어 있으면 전체 최단 순서</p>':'';
 const note=busy?'우선순위 저장 중…':!available?'실행 제어 불가':'';
 return `<fieldset class="goal-priority" ${disabled?'disabled':''} aria-busy="${busy}"><legend>우선순위</legend>${empty}<div class="priority-list" role="list">${rows}</div>${note?`<p class="muted" role="status">${note}</p>`:''}${error?`<p class="error-text" role="alert">${esc(error)}</p>`:''}</fieldset>`;
}
function goalWaitChips(waits,goals,dep='선행 G-',touches='파일 대기 G-') {
 return (waits||[]).map(w=>{const g=goals.find(g=>g.id===w.goal);return `<span class="chip goal-wait" title="${esc(g?goalLabel(g,true):`G-${w.seq}`)}">${esc(w.kind==='dep'?dep:touches)}${esc(w.seq)}</span>`;}).join('');
}
export function goalGroup(g,folded,goals=[],goalPending=null) {
 const caption=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const chip=(g.priority>0?`<span class="chip">우선 ${g.priority}</span>`:'')+(g.stopped?'<span class="chip">종료됨</span>':'');
 const pending=goalPending?.goal===g.id?goalPending.action:'', start=pending?pending==='goal-start':g.stopped;
 const label=pending?(start?'시작 중…':'종료 중…'):(start?'시작':'종료');
 const action=g.execution?.contract===1?(['done','closed'].includes(g.status)?'':bulkExecution(g.execution_ui,false,true)):['done','closed'].includes(g.status)?'':`<button data-user data-app-label="${esc(label)}" class="goal-stop icon-btn execution-icon ${start?'btn-accent':''}" aria-label="${esc([g.project_name,goalLabel(g,true),label].filter(Boolean).join(' · '))}" aria-description="${start?'이 Goal의 새 Task를 시작합니다.':'이 Goal의 새 Task를 시작하지 않습니다. 진행 중인 attempt는 끝까지 갑니다.'}" data-icon="${start?'play':'square'}" data-action="goal-${start?'start':'stop'}" data-goal="${esc(g.id)}" data-source="${esc(g.project||'')}" ${pending?'disabled aria-busy="true"':''} >${icons[start?'play':'square']}</button>`;
 return `<tr class="group"><td colspan="${columnCount('goals')}"><div class="goal-group-actions"><button data-goal-group="${esc(goalKey(g))}" aria-expanded="${!folded}">${chevron(folded)}<strong data-user class="clip" data-tip="${esc(caption)}">${esc(caption)}</strong>${goalWaitChips(g.waits_for,goals.filter(peer=>peer.project===g.project),'선행 G-','파일 대기 G-')}${badge(g.status)}${chip}<span class="count">${progress(g.total,g.done)}</span></button>${action}</div></td></tr>`;
}
export function finishedGoals(count,folded) {
 return `<tr class="group"><td colspan="${columnCount('goals')}"><button data-goal-group="@finished" aria-expanded="${!folded}">${chevron(folded)} 끝난 Goal <span class="count">${count}개</span></button></td></tr>`;
}
export function goalTaskRow(t,tasks,control=null,engine='running') {
 const status=taskStatus(t);
 return `<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(status))}">${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="status">${badge(status)}</td><td data-col="actions"><span class="row-actions">${rowActions(t,control,engine)}</span></td></tr>`;
}
export function taskMatches(t,q) {
 return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
}
