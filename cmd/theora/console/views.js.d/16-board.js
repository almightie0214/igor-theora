export function boardTable(order={}) {
 return tableFrame('board','board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<p id="board-result" role="status" hidden></p><div id="board-empty" hidden></div>';
}
export function runningChips(count,paused,selected='') {
 return paused || selected?['running','paused'].map(value=>`<button class="small-label" data-running-chip="${value}" aria-pressed="${selected===value}">${statusName(value)} ${value==='paused'?paused:count-paused}</button>`).join(''):'';
}
export function groupRow(status,count,collapsed,columns,paused=0,selected='',action=null,key=status) {
 const chips=status==='running'?runningChips(count,paused,selected):'';
 const button=`<button data-group="${esc(key)}" aria-expanded="${!collapsed}">${chevron(collapsed)}<i class="dot ${status}"></i><strong>${statusName(status)}</strong><span class="count">${count}</span></button>`;
 const run=action?`<button type="button" class="small-label group-run" data-action="group-execution" data-group-action="${esc(action.key)}" aria-label="${esc(action.name+(action.busy?t(' 요청 중…'):''))}" title="${esc(action.title)}" ${action.disabled?'disabled':''} ${action.busy?'aria-busy="true"':''}>${esc(action.label)}</button>`:'';
 return `<td colspan="${columns}">${chips||run?`<div class="status-group-head">${button}${chips}${run}</div>`:button}</td>`;
}
export function projectGroup(project,count,folded,columns) {
 return `<tr class="group"><td colspan="${columns}"><button data-project-group="${esc(project.id)}" aria-expanded="${!folded}">${chevron(folded)}<strong data-user class="clip" title="${esc(project.name)}">${esc(project.name)}</strong><span class="mono muted">${esc(project.prefix||'G')}</span><span class="count">${count}</span></button></td></tr>`;
}
export function groupConfirm(action,groups,blocked=[],status='') {
 const count=groups.reduce((total,group)=>total+group.tasks.length,0), stop=action==='stop';
 const note=stop && status==='pending'?t('선택을 풀 Task {0}개를 확인하세요. 시작한 적 없는 Task는 대기로 돌아가고, 이미 시작했던 Task는 일시정지됩니다. 엔진과 자동시작은 끄지 않습니다.',count):(stop?t('일시정지할 Task {0}개를 확인하세요. ',count):t('시작할 Task {0}개를 확인하세요. ',count))+(stop?t('Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.'):t('필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.'));
 const body=groups.map(group=>`<p><strong data-user>${esc(group.name)}</strong> ${esc(t('{0}개',group.tasks.length))} <span class="muted mono">${esc(group.tasks.join(', '))}</span></p>`).join('');
 const reason=blocked.length?`<p class="error-text" role="alert">${blocked.map(item=>esc(item.name+' '+item.task+' · '+item.reason)).join('<br>')}</p>`:'';
 return {note,body:body+reason};
}
export const taskEnded = t => t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '));
export function taskExecution(task,compact=false) {
 if(!task.execution || taskEnded(task) || task.closed || task.goal.startsWith('theora-'))return '';
 const x=task.execution, waiting=!!task.execution_busy && !x.stopping;
 // A waiting button keeps the clicked action, so its label and place do not change before the row catches up.
 const action=waiting?task.execution_pending:task.status==='blocked'?'restart':x.selected?'stop':'start';
 const label=x.stopping?t('일시정지 중…'):action==='stop'?t('일시정지'):action==='restart'?t('다시 시작'):t('시작');
 const description=action==='restart'?t('막힘을 풀고 이 Task를 처음부터 다시 시작합니다. 남은 질문·작업은 버립니다.'):action==='start'?t('이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.'):t('이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.');
 const name=[task.project_name||task.project,task.goal_title||task.goal,taskLabel(task),waiting?label+t(' 요청 중…'):label].filter(Boolean).join(' · ');
 const disabled=x.stopping || task.execution_busy || !task.execution_control?.available;
 const note=x.stopping?t('일시정지 확인 대기'):disabled && !waiting?t('실행 제어 불가'):'';
 const reason=note?`<small class="muted" data-tip="${esc(note)}">${esc(note)}</small>`:'';
 const icon=waiting?'spinner':action==='stop'?'pause':'play';
 return `<span class="task-execution"><button type="button" data-user data-app-label="${esc(label)}" class="${compact?'icon-btn execution-icon'+(action!=='stop'?' btn-accent':''):'small-label'}" ${compact?`data-icon="${icon}"`:''} data-action="task-execution" data-execution-key="${esc(taskKey(task))}" data-execution-action="${action}" aria-label="${esc(name)}" aria-description="${esc(description)}" ${compact?'':`title="${esc(description)}"`} ${disabled?'disabled':''} ${x.stopping||task.execution_busy?'aria-busy="true"':''}>${compact?icons[icon]:label}</button>${reason}${task.execution_error?`<small class="error-text" role="status" data-tip="${esc(task.execution_error)}">${esc(task.execution_error)}</small>`:''}</span>`;
}
export function bulkExecution(task,auto=false,compact=false) {
 if(!task?.execution_control?.available)return '';
 const scope=task.execution_scope, label=scope==='goal'?'Goal':t('프로젝트');
 const attrs=`data-action="bulk-execution" data-execution-scope="${scope}" data-execution-source="${esc(task.project)}" data-target="${esc(task.goal||'')}"`;
 const button=(action,text,extra='')=>{const busy=!!task.execution_busy && task.execution_pending===action, icon=busy?'spinner':action==='start'?'playall':'pause';
  return `<button type="button" data-user data-app-label="${esc(text)}" class="${compact&&action!=='auto'?'icon-btn execution-icon'+(action==='start'?' btn-accent':''):'small-label'}" ${compact&&action!=='auto'?`data-icon="${icon}"`:''} ${attrs} data-execution-key="${esc(task.execution_key+(action==='auto'?'/auto':''))}" data-execution-action="${action}" aria-label="${esc(task.execution_name+' · '+text+(busy?t(' 요청 중…'):''))}" ${task.execution_busy||!task.execution_control.available?'disabled':''} ${busy?'aria-busy="true"':''} ${compact&&action!=='auto'?extra.replace('title=','aria-description='):extra}>${compact&&action!=='auto'?icons[icon]:text}</button>`;};
 const action=['start','stop'].includes(task.execution_pending)?task.execution_pending:task.execution_next||'start';
 const text=action==='start'?t('전체 시작'):t('전체 일시정지');
 const title=action==='start'?t('전체 시작 · 검색과 무관하게 요청 시점의 {0} Task 전체와 필요한 미완료 선행을 시작합니다.',label):t('전체 일시정지 · 이 {0}의 Task 전체를 일시정지합니다.',label)+(scope==='project'?t(' 자동시작도 OFF로 바꿉니다.'):'');
 return `<span class="bulk-execution" aria-label="${esc(task.execution_name)}">${button(action,text,`title="${esc(title)}"`)}${auto?button('auto',t('자동시작 {0}',task.execution_control.auto_start?'ON':'OFF'),`aria-pressed="${!!task.execution_control.auto_start}" title="${esc(t('기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)'))}"`):''}${task.execution_error?`<small class="error-text" role="status">${esc(task.execution_error)}</small>`:''}</span>`;
}
export function taskRow(t, tasks) {
 const hint=taskHint(t,tasks);
 const task=`<span class="goal-number"><span class="mono muted">${esc(taskLabel(t,false))}</span>${taskCell(t)}</span>`;
 const chat=taskAnswerWaiting(t)?taskGoalChat(t,t.human_questions.at(-1)):'';
 const stage=clipped(hint,'subtext',t.status==='blocked');
 return `<td data-col="goal">${goalCell(t)}</td><td data-col="task" class="task-title">${task}</td><td data-col="stage">${chat?`<span class="task-answer-wait">${stage}${chat}</span>`:stage}</td><td data-col="actions"><span class="row-actions">${taskExecution(t,true)}</span></td>`;
}
function refLabel(dep, t) {
 if(!dep)return '';
 return dep.goal===t.goal?taskLabel(dep,false):`${goalLabel({project:dep.project,seq:dep.goal_seq,id:dep.goal})} ${taskLabel(dep,false)}`;
}
export function taskHint(task,tasks=[]) {
 if(task.status==='done')return '';
 const latest=(task.pending_inputs||[]).reduce((last,input)=>!last||input.id>last.id?input:last,null);
 const prefix=latest?t(latest.kind==='human_answer'?'답 접수 · 전달 대기':latest.kind==='tell'?'지시 접수 · 전달 대기':'입력 접수 · 전달 대기'):'';
 return [prefix,taskProgress(task,tasks)].filter(Boolean).join(' · ');
}
const taskAnswerWaiting=task=>task.status==='paused'&&task.pause_reason==='answer_wait'&&task.human_questions?.length;
const taskGoalChat=(task,q)=>q.chat?`<a class="small-label" data-goal-chat href="${esc(designChatPath(q.chat,task.project))}">${esc(t('Goal 대화'))}</a>`:'';
function taskProgress(task,tasks) {
 if(taskAnswerWaiting(task))return t('답 대기');
 if(task.switch_wait)return t('엔진 교체 대기');
 const refs=ids=>ids.map(id=>refLabel(tasks.find(dep=>dep.project===task.project && dep.goal+'/'+dep.id===(id.includes('/')?id:task.goal+'/'+id)),task)||id).join(', ');
 const blocked=(task.blocked_reason||'').split('\n')[0];
 if(task.execution) {
  const x=task.execution;
  if(x.stopping)return executionName('stopping')+' · '+t('중단·정리 확인 대기');
  if(x.active)return (stageName(task.stage)||statusName('running'))+' · '+processText(task.attempt,task.round);
  if(task.status==='blocked')return blocked;
  if(task.waits?.length)return t('파일 대기: {0}',refs(task.waits));
  const waiting=x.selected?executionName('waiting'):t('시작 대기');
  if(task.status==='paused')return statusName('paused')+' · '+waiting;
  return waiting+(task.status==='pending'?' · '+t('선행 대기: {0}',refs(task.deps||[])):'');
 }
 if(task.status==='blocked')return blocked;
 if(task.status==='running')return (stageName(task.stage)||t('단계 대기'))+' · '+processText(task.attempt,task.round);
 if(task.status==='pending')return t('선행 대기: {0}',refs(task.deps||[]));
 if(task.status==='ready' && task.waits?.length)return t('파일 대기: {0}',refs(task.waits));
 return '';
}
export function detailFacts(task) {
  const goal=goalLabel({project:task.project,seq:task.goal_seq,id:task.goal});
  const context=[task.project_name?esc(task.project_name):'',`<span class="mono">${esc(goal)}</span>`,esc(task.goal_title)].filter(Boolean).join(' · ');
  const contextTitle=[task.project_name,goal,task.goal_title].filter(Boolean).join(' · ');
  const hash=task.merged_commit||'', status=taskStatus(task);
  const done=task.status==='done'?`<p class="detail-done muted"><span class="mono" title="${esc(hash)}">Commit ${esc(hash.slice(0,12)||'—')}</span><span> ${esc(t('완료'))} ${timeTag(task.updated_at)}</span></p>`:'';
  return `<div class="detail-title-line"><h2><span data-user class="detail-title" data-detail-read role="button" tabindex="0" aria-expanded="false">${esc(task.title||taskLabel(task))}</span></h2><span data-user class="mono muted">${esc(taskLabel(task,false))}</span></div><div class="detail-meta"><div data-user class="detail-context"><span class="detail-path" title="${esc(contextTitle)}">${context}</span></div><div class="detail-state"><span class="status-tag ${esc(status)}">${esc(statusName(status))}</span><span>${processText(task.attempt,task.round)}</span></div>${done}</div>`;
}
export function taskQuestions(task) {
  const questions=task.human_questions||[],first=questions[0];
  const target=first?t('답할 질문 #{0}',first.seq):task.status==='blocked'?t('막힘에 대한 지시'):t('일반 지시');
  return `<p class="muted">${esc(target)}</p>`+(!first&&task.status==='blocked'?`<p data-user>${esc(task.blocked_reason)}</p>`:'')+questions.map(q=>`<div data-question="${esc(q.seq)}"><strong>${esc(t('질문'))} #${esc(q.seq)}</strong><p data-user>${esc(q.summary)}</p><p data-user>${esc(q.instruction)}</p><p data-user>${esc(q.reason)}</p>${taskGoalChat(task,q)}</div>`).join('');
}
export function detailActions(task) {
  return taskExecution(task,true);
}
export function goalBoardTable(order={}) {
 return tableFrame('goals','goal-board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<div id="goal-empty" hidden></div>';
}
export function goalPriority(groups) {
 const empty=`<p class="muted priority-empty">${esc(t('넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다'))}</p>`;
 const body=groups.map(({project,items,busy,error,available})=>{
  const disabled=busy||!available;
  const rows=items.map((g,index)=>{const label=goalLabel(g,true);return `<div role="listitem" data-priority-item="${esc(g.id)}" data-priority-goal tabindex="${disabled?-1:0}" aria-label="${esc(label+' · '+t('우선 {0} · Alt+↑/↓로 순서 이동',index+1))}"><span class="mono muted">${index+1}</span>${orderHandle()}<span data-user class="clip" title="${esc(label)}">${esc(label)}</span><button type="button" class="icon-btn" data-priority-toggle="${esc(g.id)}" data-source="${esc(project.id)}" aria-label="${esc(label+' · '+t('우선순위에서 빼기'))}">${icons.x}</button></div>`;}).join('');
  return `<fieldset class="priority-project" data-priority-project="${esc(project.id)}" ${disabled?'disabled':''} aria-busy="${!!busy}"><div class="priority-group-head"><strong data-user class="clip" title="${esc(project.name)}">${esc(project.name)}</strong>${!available?`<span class="muted">${esc(t('실행 제어 불가'))}</span>`:''}${busy?`<span class="muted" role="status">${esc(t('저장 중…'))}</span>`:''}</div><div class="priority-list" role="list" aria-label="${esc(t('{0} 우선순위',project.name))}">${rows}</div>${items.length?'':empty}${error?`<p class="error-text" role="alert">${esc(error)}</p>`:''}</fieldset>`;
 }).join('');
 return `<h2 id="priority-title" tabindex="-1">${esc(t('우선순위'))}</h2><p class="priority-description muted">${esc(t('위에서부터 먼저 처리합니다. 비어 있으면 끝나지 않은 후행 사슬이 긴 Task부터 처리합니다.'))}</p>${body||empty}`;
}
function goalWaitChips(waits,goals,project) {
 return (waits||[]).map(w=>{const g=goals.find(g=>g.project===project && g.id===w.goal)||{project,seq:w.seq};return `<span class="chip goal-wait" title="${esc(goalLabel(g,!!g.title))}">${esc(w.kind==='dep'?t('선행'):t('파일 대기'))} ${esc(goalLabel(g))}</span>`;}).join('');
}
export function goalGroup(g,folded,goals=[]) {
 const caption=[g.project_name||projectSource()?.find(p=>p.id===g.project)?.name||g.project,goalLabel(g,true)].filter(Boolean).join(' · ');
 const chip=g.priority>0?`<span class="chip">${esc(t('우선 {0}',g.priority))}</span>`:'';
 const eligible=!['done','closed'].includes(g.status) && !g.id.startsWith('theora-');
 const control=g.execution_ui?.execution_control, priorityName=goalLabel(g,true)+' · '+(g.priority>0?t('우선순위에서 빼기'):t('우선순위에 넣기'));
 const rank=eligible && control?.available?`<button type="button" class="icon-btn execution-icon" data-priority-toggle="${esc(g.id)}" data-source="${esc(g.project)}" aria-pressed="${g.priority>0}" aria-label="${esc(priorityName)}" ${g.priority_busy||!control.available?'disabled':''}>${icons.rank}</button>`:'';
 const action=eligible?rank+bulkExecution(g.execution_ui,false,true):'';
 const title=`<strong data-user class="clip full-title${g.total?'':' read-expand'}" data-goal-read="${esc(goalKey(g))}" tabindex="0" title="${esc(g.title)}" data-tip="${esc(g.title)}"${g.total?'':' role="button" aria-expanded="false"'}>${esc(g.title)}</strong>`;
 return `<tr class="group"><td data-col="id"><button data-goal-group="${esc(goalKey(g))}" aria-expanded="${!folded}" aria-label="${esc(caption)}" data-tip="${esc(caption)}" title="${esc(caption)}">${chevron(folded)}<span data-user class="mono clip">${esc(goalLabel(g))}</span></button></td><td data-col="task"><div class="goal-group-title">${title}<span class="goal-group-meta">${goalWaitChips(g.waits_for,goals,g.project)}${chip}<span class="count">${progress(g.total,g.done)}</span></span></div></td><td data-col="status">${badge(g.status)}</td><td data-col="actions"><div class="goal-group-actions">${action}</div></td></tr>`;
}
export function finishedGoals(count,folded,key='@finished') {
 return `<tr class="group"><td colspan="${columnCount('goals')}"><button data-goal-group="${esc(key)}" aria-expanded="${!folded}">${chevron(folded)} ${esc(t('끝난 Goal'))} <span class="count">${esc(t('{0}개',count))}</span></button></td></tr>`;
}
export function goalTaskRow(t) {
 const status=taskStatus(t);
 return `<tr data-task="${esc(taskKey(t))}" data-status="${esc(status)}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(status))}">${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="status">${badge(status)}</td><td data-col="actions"><span class="row-actions">${taskExecution(t,true)}</span></td></tr>`;
}
export function taskMatches(t,q) {
 if(!q)return true;
 if(t.search_query!==undefined)return t.search_query===q && t.search_match===true;
 return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
}
