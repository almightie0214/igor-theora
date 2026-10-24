const numericCell = (key,value,content=esc(value)) => `<td data-col="${key}" data-sort-value="${esc(value)}">${content}</td>`;
const projectProgress = d => ({total:d.goals.reduce((n,g)=>n+g.total,0),done:d.goals.reduce((n,g)=>n+g.done,0)});
export function engineLabel(engine) {
 if(!engine?.error && engine?.state==='stopped' && engine.parent_restart_required)return t('엔진 꺼짐')+' · '+t('엔진을 다시 켜야 합니다');
 return !engine || engine.error?'상태 확인 불가':engine.state==='stopped'?'엔진 꺼짐':engine.restarting?'엔진 재시작 중':'엔진 실행 중';
}
export function engineButtons(project,engine,pending=null,menu=false) {
 if(!engine || engine.error || project.error)return `<span class="muted" title="${esc(engine?.error||project.error||'')}">상태 확인 불가</span>`;
 const stopped=project.execution?.contract===0 || engine.state==='stopped', action=stopped?'engine-start':'engine-stop';
 const waiting=pending?.source===project.id;
 const label=waiting?(pending.action==='engine-start'?'켜는 중…':'끄는 중…'):stopped?'엔진 켜기':'엔진 끄기';
 const attrs=`data-source="${esc(project.id)}" ${menu?'role="menuitem"':''} class="${menu?'btn':'small-label'}${stopped?'':' menu-danger'}" ${pending?'disabled':''}`;
 const primary=actionButton(label,action,attrs+` data-user data-app-label="${esc(label)}" aria-label="${esc(project.name+' · '+label)}" title="${stopped?'엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.':'엔진 프로세스를 끕니다. 진행 중 run은 끊깁니다.'}" ${waiting?'aria-busy="true"':''}`);
 const reload=menu&&!stopped?actionButton('다시 확인','engine-reload',`data-source="${esc(project.id)}" role="menuitem" class="btn" title="설정·main·인증을 다시 확인하고 upstream을 fetch합니다."`):'';
 return reload+primary;
}
export function projects(d) {
 const rows=d.projects.map(p=>{
  const {done,total}=projectProgress({goals:d.goals.filter(g=>g.project===p.id)});
  return `<tr><td data-col="project"><a data-user data-tip="${esc(p.name)}" href="/tasks?project=${esc(p.id)}">${esc(p.name)}</a></td><td data-col="path" class="mono">${clipped(p.path)}${p.error?`<small>${esc(p.error)}</small>`:''}</td>${numericCell('progress',p.error?'':total?done/total:0,p.error?'—':`${progress(total,done)} <small>${total?Math.round(done/total*100):0}%</small>`)}<td data-col="engine" data-sort-value="${esc(engineLabel(p.engine))}"><span class="detail-actions"><small>${esc(engineLabel(p.engine))}</small>${engineButtons(p,p.engine,d.engine_pending)}</span></td>${numericCell('running',p.counts?.running,p.counts?.running??'—')}${numericCell('pending',p.counts?p.counts.pending+p.counts.ready:'',p.counts?p.counts.pending+p.counts.ready:'—')}<td data-col="detail"><span class="detail-actions"><span class="row-actions"><button class="small-label" data-project="${esc(p.id)}">Goal · 개요</button>${bulkExecution(p.execution_ui,false,true)}</span>${projectMenu(p)}</span></td></tr>`;
 }).join('');
 const bulk=d.projects.some(p=>p.execution_ui?.execution_control?.contract===1);
 return tableFrame({...tableDef('projects'),class:'project-table'+(bulk?' bulk-project-table':'')},'',rows,{arrow:icons.down});
}
export function projectPanel(d,tab='goals') {
 const {total,done}=projectProgress(d), p=d.project;
 const goals=d.goals.length?tableFrame('project-goals','',d.goals.map(g=>{
  const task=(d.goal_tasks||d.tasks||[]).find(t=>t.project===p.id && t.goal===g.id);
  return `<tr id="project-goal-${esc(g.id)}"><td data-col="goal"><span class="goal-line">${task?`<button class="goal-title" data-goal-open="${esc(taskKey(task))}">${clipped(goalLabel(g,true))}</button>`:`<strong>${clipped(goalLabel(g,true))}</strong>`}<small>${clipped(g.summary || g.id)}</small></span></td><td data-col="status" data-sort-value="${esc(statusName(g.status))}">${badge(g.status)}${goalIssueCard(g)}</td>${numericCell('progress',g.total?g.done/g.total:0,progress(g.total,g.done))}</tr>`;
 }).join(''),{arrow:icons.down}):empty('등록된 Goal이 없습니다.','goal-add');
 return `<h2 data-user>${esc(p.name)}</h2><div class="row detail-state">${d.engine?.state?badge(d.engine.restarting?'재시작 중':d.engine.state):''}<span class="chip">${progress(total,done)}</span></div><nav class="panel-tabs"><button data-project-tab="goals" class="${tab==='goals'?'active':''}">목표</button><button data-project-tab="overview" class="${tab==='overview'?'active':''}">개요</button></nav>`+(tab==='goals'?goals:`<dl class="overview-values"><dt>경로</dt><dd class="mono">${esc(p.path)}</dd><dt>Goal 접두</dt><dd class="mono">${esc(p.prefix||'G')}</dd><dt>병합 브랜치</dt><dd class="mono">${esc(p.branch||'—')}</dd><dt>설정 파일</dt><dd class="mono">${esc(p.path)}/.theora/config/theora.json</dd></dl>`);
}
export function goalIssueCard(g) {
 const link=g.issue_url, issue=g.issue ? (link && /^https:\/\//.test(link)?`<a href="${esc(link)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 const text=g.issue_close_failed?`⚠️ ${goalLabel(g)} | ${g.id}: main 병합됨, issue #${g.issue_close_failed}을 닫지 못함 — 직접 닫아 주세요`:(g.issue_wait?'issue 없음 — 대기':'');
 return `<small>${issue}</small>${text?`<small class="warning">${esc(text)}</small>`:''}`;
}
export function doneTable(data,open=new Set(),order={sort:'completed',dir:'desc'},filtered=false) {
 const grouped=data.view==='goals', count=grouped?data.groups.length:data.rows.length;
 const start=count?(data.page-1)*50+1:0, end=count?start+count-1:0;
 const row=t=>`<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(t.status||'done'))}"><td data-col="goal">${grouped?'':goalCell(t)}</td>${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="attempt" class="mono">${t.attempt??'—'}</td><td data-col="commit" class="mono" title="${esc(t.merged_commit||'—')}">${esc((t.merged_commit||'').slice(0,12)||'—')}</td><td data-col="completed" class="muted" title="${esc(stamp(t.updated_at))}">${timeTag(t.updated_at)}</td></tr>`;
 const rows=grouped?data.groups.map(g=>{
  const key=g.project+'/'+g.goal, expanded=open.has(key);
  return `<tr class="group done-goal" data-done-goal="${esc(key)}" tabindex="0" role="button" aria-expanded="${expanded}"><td data-col="goal">${chevron(!expanded)}${goalCell(g)}</td><td data-col="id" class="mono muted"></td><td data-col="task">완료 ${g.count}개</td><td data-col="attempt" class="mono">${g.attempts}</td><td data-col="commit">—</td><td data-col="completed" title="${esc(stamp(g.completed_at))}">${timeTag(g.completed_at)}</td></tr>`+(expanded?g.rows.map(row).join(''):'');
 }).join(''):data.rows.map(row).join('');
 return `${tableFrame('done','',rows,{...order,arrow:icons.down,filterIcon:icons.filter})}${count?'':empty(filtered?'일치하는 Task가 없습니다.':'완료한 Task가 없습니다.',filtered?'filter':'')}<div class="pager"><button class="small-label" id="prev" ${data.page===1?'disabled':''}>이전</button><span>${start}–${end} / ${data.total} ${grouped?'Goal':'Task'}</span><button class="small-label" id="next" ${data.page*50>=data.total?'disabled':''}>다음</button></div>`;
}
