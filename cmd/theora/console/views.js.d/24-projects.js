const projectRead = (text,key) => `<span data-user class="clip" title="${esc(text)}" data-tip="${esc(text)}" data-detail-read="${esc(key)}" role="button" tabindex="0" aria-expanded="false">${esc(text)}</span>`;
const numericCell = (key,value,content=esc(value)) => `<td data-col="${key}" data-sort-value="${esc(value)}">${content}</td>`;
const projectProgress = d => d.goals.filter(g=>!['done','closed'].includes(g.status)).reduce((n,g)=>({total:n.total+g.total,done:n.done+g.done}),{total:d.finished?.total||0,done:d.finished?.done||0});
export function engineLabel(engine) {
 if(!engine?.error && engine?.state==='stopped' && engine.parent_restart_required)return t('엔진 꺼짐')+' · '+t('엔진을 다시 켜야 합니다');
 return !engine || engine.error?t('상태 확인 불가'):engine.state==='stopped'?t('엔진 꺼짐'):engine.restarting?t('엔진 재시작 중'):engine.state==='running' && engine.rebuild?.stage==='ready'?t('엔진 재시작 대기 중'):t('엔진 실행 중');
}
export function projects(d) {
 const rows=d.projects.map(p=>{
  const {done,total}=projectProgress({goals:d.goals.filter(g=>g.project===p.id),finished:p.finished});
  const member=p.engine?.projects?.find(item=>item.path===p.path);
  const label=p.engine?.state==='running'&&!p.engine.error?(member?.status==='running'?engineLabel(p.engine):member?.status==='leaving'?t('내보내는 중'):t('맡지 못함')):engineLabel(p.engine);
  return `<tr><td data-col="project"><a data-user data-tip="${esc(p.name)}" href="/tasks?project=${esc(p.id)}">${esc(p.name)}</a></td><td data-col="path" class="mono">${clipped(p.path)}${p.error?`<small>${esc(p.error)}</small>`:''}</td>${numericCell('progress',p.error?'':total?done/total:0,p.error?'—':`${progress(total,done)} <small>${total?Math.round(done/total*100):0}%</small>`)}<td data-col="engine" data-sort-value="${esc(label)}"><span class="project-engine-state"><small>${esc(label)}</small>${member?.reason?`<small data-user>${esc(member.reason)}</small>`:''}</span></td>${numericCell('running',p.counts?.running,p.counts?.running??'—')}${numericCell('pending',p.counts?p.counts.pending+p.counts.ready:'',p.counts?p.counts.pending+p.counts.ready:'—')}<td data-col="detail"><span class="detail-actions"><span class="row-actions"><button class="small-label" data-project="${esc(p.id)}">${t('Goal · 개요')}</button>${bulkExecution(p.execution_ui,false,true)}</span>${projectMenu(p)}</span></td></tr>`;
 }).join('');
 const bulk=d.projects.some(p=>p.execution_ui?.execution_control?.available);
 return tableFrame({...tableDef('projects'),class:'project-table'+(bulk?' bulk-project-table':'')},'',rows,{arrow:icons.down});
}
export function projectPanel(d,tab='goals') {
 const {total,done}=projectProgress(d), p=d.project;
 const waiting=d.finished?.goals && !d.finished_heads, failed=d.finished_state?.error;
 const status=waiting?`<tr><td colspan="3"${failed?' role="alert"':''}>${esc(failed?t('불러오지 못함 — 다시 펼치세요'):t('불러오는 중…'))}</td></tr>`:'';
 const goals=d.goals.length || waiting?tableFrame('project-goals','',d.goals.map(g=>{
  const task=g.first_task?{project:p.id,goal:g.id,id:g.first_task}:null;
  return `<tr id="project-goal-${esc(g.id)}"><td data-col="goal"><span class="goal-line">${task?`<button class="goal-title" data-goal-open="${esc(taskKey(task))}">${clipped(goalLabel(g,true))}</button>`:`<strong>${projectRead(goalLabel(g,true),'goal:'+g.id)}</strong>`}<small>${projectRead(g.summary || g.id,'summary:'+g.id)}</small></span></td><td data-col="status" data-sort-value="${esc(statusName(g.status))}"><span class="project-goal-state">${badge(g.status)}${goalIssueCard(g,p.repo)}</span></td>${numericCell('progress',g.total?g.done/g.total:0,progress(g.total,g.done))}</tr>`;
 }).join('')+status,{arrow:icons.down}):empty(t('등록된 Goal이 없습니다.'),'goal-add');
 return `<div class="project-heading"><h2 class="detail-title-line"><span data-user data-detail-read="title" role="button" tabindex="0" aria-expanded="false">${esc(p.name)}</span></h2><div class="row detail-state">${badge(d.engine?.restarting?t('재시작 중'):d.engine?.state||'pending',engineLabel(d.engine))}<span class="chip">${progress(total,done)}</span></div></div><nav class="panel-tabs"><button data-project-tab="goals" class="${tab==='goals'?'active':''}">${t('목표')}</button><button data-project-tab="overview" class="${tab==='overview'?'active':''}">${t('개요')}</button></nav>`+(tab==='goals'?goals:`<dl class="overview-values"><dt>${t('경로')}</dt><dd data-user class="mono">${esc(p.path)}</dd><dt>${t('Goal 접두')}</dt><dd data-user class="mono">${esc(p.prefix||'G')}</dd><dt>${t('병합 브랜치')}</dt><dd data-user class="mono">${esc(p.branch||'—')}</dd><dt>${t('설정 파일')}</dt><dd data-user class="mono">${esc(p.path)}/.theora/config/theora.json</dd></dl>`);
}
export function goalIssueURL(g,repo) {
 return g.issue && /^https:\/\//.test(repo||'')?repo+'/issues/'+g.issue:'';
}
export function goalIssueCard(g,repo) {
 const link=goalIssueURL(g,repo), issue=g.issue ? (link && /^https:\/\//.test(link)?`<a href="${esc(link)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 const text=g.issue_close_failed?t('⚠️ {0} | {1}: main 병합됨, issue #{2}을 닫지 못함 — 직접 닫아 주세요',goalLabel(g),g.id,g.issue_close_failed):'';
 return `<small>${issue}</small>${text?`<small class="warning">${esc(text)}</small>`:''}`;
}
export function doneTable(data,open=new Set(),order={sort:'completed',dir:'desc'},filtered=false) {
 const grouped=data.view==='goals', count=grouped?data.groups.length:data.rows.length;
 const start=count?(data.page-1)*50+1:0, end=count?start+count-1:0;
 const row=t=>`<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(t.status||'done'))}">${grouped?`<td data-col="goal" class="mono muted">${esc(taskLabel(t,false))}</td>`:`<td data-col="goal">${goalCell(t)}</td>${taskID(t)}`}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="attempt" class="mono">${t.attempt??'—'}</td><td data-col="commit" class="mono" title="${esc(t.merged_commit||'—')}">${esc((t.merged_commit||'').slice(0,12)||'—')}</td><td data-col="completed" class="muted" title="${esc(stamp(t.updated_at))}">${timeTag(t.updated_at)}</td></tr>`;
 const rows=grouped?data.groups.map(g=>{
  const key=g.project+'/'+g.goal, expanded=open.has(key);
  const project=g.project_name||g.project, complete=g.goal_status==='done';
  const completion=complete?timeTag(g.completed_at):`<span aria-label="${esc(progress(g.goal_total,g.goal_done))}">${g.goal_done}/${g.goal_total}</span>`;
  return `<tr class="group done-goal" data-done-goal="${esc(key)}" tabindex="0" role="button" aria-expanded="${expanded}"><td data-col="goal">${chevron(!expanded)}<span class="mono muted" tabindex="0" data-tip="${esc(project)}" title="${esc(project)}">${esc(goalLabel({project:g.project,seq:g.goal_seq,id:g.goal}))}</span></td><td data-col="task"><span class="goal-number">${clipped(g.goal_title,'full-title')}${g.closed?badge('closed'):''}</span></td><td data-col="attempt" class="mono">${g.attempts}</td><td data-col="commit">—</td><td data-col="completed"${complete?` title="${esc(stamp(g.completed_at))}"`:''}>${completion}</td></tr>`+(expanded?g.rows.map(row).join(''):'');
 }).join(''):data.rows.map(row).join('');
 return `${tableFrame(grouped?'done-goals':'done','',rows,{...order,arrow:icons.down,filterIcon:icons.filter})}${count?'':empty(filtered?t('일치하는 Task가 없습니다.'):t('완료한 Task가 없습니다.'),filtered?'filter':'')}<div class="pager"><button class="small-label" id="prev" ${data.page===1?'disabled':''}>${t('이전')}</button><span>${start}–${end} / ${data.total} ${grouped?'Goal':'Task'}</span><button class="small-label" id="next" ${data.page*50>=data.total?'disabled':''}>${t('다음')}</button></div>`;
}
