export function boardTable(order={}) {
 return tableFrame('board','board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<p id="board-result" role="status" hidden></p><div id="board-empty" hidden></div>';
}
export function runningChips(count,paused,selected='') {
 return paused || selected?['running','paused'].map(value=>`<button class="small-label" data-running-chip="${value}" aria-pressed="${selected===value}">${statusName(value)} ${value==='paused'?paused:count-paused}</button>`).join(''):'';
}
export function groupRow(status,count,collapsed,columns,paused=0,selected='',action=null,key=status) {
 const chips=status==='running'?runningChips(count,paused,selected):'';
 const button=`<button data-group="${esc(key)}" aria-expanded="${!collapsed}">${chevron(collapsed)}<i class="dot ${status}"></i><strong>${statusName(status)}</strong><span class="count">${count}</span></button>`;
 const run=action?`<button type="button" class="small-label group-run" data-action="group-execution" data-group-action="${esc(action.key)}" aria-label="${esc(action.name+(action.busy?' 요청 중…':''))}" title="${esc(action.title)}" ${action.disabled?'disabled':''} ${action.busy?'aria-busy="true"':''}>${esc(action.label)}</button>`:'';
 return `<td colspan="${columns}">${chips||run?`<div class="status-group-head">${button}${chips}${run}</div>`:button}</td>`;
}
export function projectGroup(project,count,folded,columns) {
 return `<tr class="group"><td colspan="${columns}"><button data-project-group="${esc(project.id)}" aria-expanded="${!folded}">${chevron(folded)}<strong data-user class="clip" title="${esc(project.name)}">${esc(project.name)}</strong><span class="mono muted">${esc(project.prefix||'G')}</span><span class="count">${count}</span></button></td></tr>`;
}
export function groupConfirm(action,groups,blocked=[]) {
 const count=groups.reduce((total,group)=>total+group.tasks.length,0), stop=action==='stop';
 const note=`${stop?'일시정지':'시작'}할 Task ${count}개를 확인하세요. `+(stop?'Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.':'필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.');
 const body=groups.map(group=>`<p><strong data-user>${esc(group.name)}</strong> ${group.tasks.length}개 <span class="muted mono">${esc(group.tasks.join(', '))}</span></p>`).join('');
 const reason=blocked.length?`<p class="error-text" role="alert">${blocked.map(item=>esc(item.name+' '+item.task+' · '+item.reason)).join('<br>')}</p>`:'';
 return {note,body:body+reason};
}
export const taskEnded = t => t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '));
function rowActions(t) {
 if(taskEnded(t))return '';
 const run=t.status!=='blocked'||t.execution?.selected?taskExecution(t,true):'';
 return run+(t.status==='blocked'?actionButton('재시도','retry',`data-retry-ref="${esc(t.goal+'/'+t.id)}" data-source="${esc(t.project||'')}"`):'');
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
export function taskRow(t, tasks) {
 const hint=taskHint(t,tasks);
 const task=`<span class="goal-number"><span class="mono muted">${esc(taskLabel(t,false))}</span>${taskCell(t)}</span>`;
 return `<td data-col="goal">${goalCell(t)}</td><td data-col="task" class="task-title">${task}</td><td data-col="stage">${clipped(hint,'subtext',t.status==='blocked')}</td><td data-col="actions"><span class="row-actions">${rowActions(t)}</span></td>`;
}
function refLabel(dep, t) {
 if(!dep)return '';
 return dep.goal===t.goal?taskLabel(dep,false):`${goalLabel({project:dep.project,seq:dep.goal_seq,id:dep.goal})} ${taskLabel(dep,false)}`;
}
export function taskHint(t,tasks=[]) {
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
 if(t.status==='blocked')return blocked;
 if(t.status==='running')return (stageName(t.stage)||'단계 대기')+' · '+processText(t.attempt,t.round);
 if(t.status==='pending')return '선행 대기: '+refs(t.deps||[]);
 if(t.status==='ready' && t.waits?.length)return '파일 대기: '+refs(t.waits);
 return '';
}
export function detailFacts(task) {
  const context=[task.project_name?esc(task.project_name):'',`<span class="mono">${esc(goalLabel({project:task.project,seq:task.goal_seq,id:task.goal}))}</span>`,esc(task.goal_title)].filter(Boolean).join(' · ');
  const hash=task.merged_commit||'', status=taskStatus(task);
  const done=task.status==='done'?`<p class="detail-done muted"><span class="mono" title="${esc(hash)}">Commit ${esc(hash.slice(0,12)||'—')}</span><span> 완료 ${timeTag(task.updated_at)}</span></p>`:'';
  return `<div data-user class="detail-context">${context}</div><div class="detail-title-line"><h2 data-user class="detail-title">${esc(task.title||taskLabel(task))}</h2><span class="mono muted">${esc(taskLabel(task,false))}</span></div><div class="detail-state"><span class="status-tag ${esc(status)}">${esc(statusName(status))}</span><span>${processText(task.attempt,task.round)}</span></div>${done}`;
}
export function detailActions(task) {
  const run=(task.status!=='blocked'||task.execution?.selected)?taskExecution(task,true):'';
  return run+(task.status==='blocked'?actionButton('재시도','retry',`data-source="${esc(task.project||'')}"`):'');
}
export function goalBoardTable(order={}) {
 return tableFrame('goals','goal-board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<div id="goal-empty" hidden></div>';
}
export function goalPriority(groups) {
 const empty='<p class="muted priority-empty">넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다</p>';
 const body=groups.map(({project,items,busy,error,available})=>{
  const disabled=busy||!available;
  const rows=items.map((g,index)=>{const label=goalLabel(g,true);return `<div role="listitem" data-priority-item="${esc(g.id)}" data-priority-goal tabindex="${disabled?-1:0}" aria-label="${esc(label)} · 우선 ${index+1} · Alt+↑/↓로 순서 이동"><span class="mono muted">${index+1}</span>${orderHandle()}<span data-user class="clip" title="${esc(label)}">${esc(label)}</span><button type="button" class="icon-btn" data-priority-toggle="${esc(g.id)}" data-source="${esc(project.id)}" aria-label="${esc(label)} · 우선순위에서 빼기">${icons.x}</button></div>`;}).join('');
  return `<fieldset class="priority-project" data-priority-project="${esc(project.id)}" ${disabled?'disabled':''} aria-busy="${!!busy}"><div class="priority-group-head"><strong data-user class="clip" title="${esc(project.name)}">${esc(project.name)}</strong>${!available?'<span class="muted">실행 제어 불가</span>':''}${busy?'<span class="muted" role="status">저장 중…</span>':''}</div><div class="priority-list" role="list" aria-label="${esc(project.name)} 우선순위">${rows}</div>${items.length?'':empty}${error?`<p class="error-text" role="alert">${esc(error)}</p>`:''}</fieldset>`;
 }).join('');
 return `<h2 id="priority-title" tabindex="-1">우선순위</h2><p class="priority-description muted">위에서부터 먼저 처리합니다. 비어 있으면 끝나지 않은 후행 사슬이 긴 Task부터 처리합니다.</p>${body||empty}`;
}
function goalWaitChips(waits,goals,project) {
 return (waits||[]).map(w=>{const g=goals.find(g=>g.project===project && g.id===w.goal)||{project,seq:w.seq};return `<span class="chip goal-wait" title="${esc(goalLabel(g,!!g.title))}">${w.kind==='dep'?'선행':'파일 대기'} ${esc(goalLabel(g))}</span>`;}).join('');
}
export function goalGroup(g,folded,goals=[]) {
 const caption=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const chip=g.priority>0?`<span class="chip">우선 ${g.priority}</span>`:'';
 const eligible=!['done','closed'].includes(g.status) && !g.id.startsWith('theora-');
 const control=g.execution_ui?.execution_control, priorityName=goalLabel(g,true)+' · 우선순위'+(g.priority>0?'에서 빼기':'에 넣기');
 const rank=eligible && control?.contract===1?`<button type="button" class="icon-btn execution-icon" data-priority-toggle="${esc(g.id)}" data-source="${esc(g.project)}" aria-pressed="${g.priority>0}" aria-label="${esc(priorityName)}" ${g.priority_busy||!control.available?'disabled':''}>${icons.rank}</button>`:'';
 const action=eligible?rank+bulkExecution(g.execution_ui,false,true):'';
 return `<tr class="group"><td colspan="${columnCount('goals')}"><div class="goal-group-actions"><button data-goal-group="${esc(goalKey(g))}" aria-expanded="${!folded}">${chevron(folded)}<strong data-user class="clip" data-tip="${esc(caption)}">${esc(caption)}</strong>${goalWaitChips(g.waits_for,goals,g.project)}${badge(g.status)}${chip}<span class="count">${progress(g.total,g.done)}</span></button>${action}</div></td></tr>`;
}
export function finishedGoals(count,folded,key='@finished') {
 return `<tr class="group"><td colspan="${columnCount('goals')}"><button data-goal-group="${esc(key)}" aria-expanded="${!folded}">${chevron(folded)} 끝난 Goal <span class="count">${count}개</span></button></td></tr>`;
}
export function goalTaskRow(t) {
 const status=taskStatus(t);
 return `<tr data-task="${esc(taskKey(t))}" data-status="${esc(status)}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(status))}">${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="status">${badge(status)}</td><td data-col="actions"><span class="row-actions">${rowActions(t)}</span></td></tr>`;
}
export function taskMatches(t,q) {
 return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
}
