export function goalOverview(g, selected, issueURL='') {
 const done=g.tasks.filter(t=>t.status==='done').length;
 const issue=g.issue?(/^https?:\/\//.test(issueURL)?`<a href="${esc(issueURL)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 return `<h2 data-user>${esc(goalLabel(g,true))}</h2><div data-user class="markdown">${md(g.summary,'goal-summary-'+g.project+'/'+g.id,g.project)}</div><div class="row">${badge(g.status)} ${issue} <span class="chip">${progress(g.tasks.length,done)}</span>${!['done','closed'].includes(g.status)?bulkExecution(g.execution_ui):''}</div><ul class="goal-checklist">${g.tasks.map(t=>`<li data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}" class="${selected===taskKey({...t,goal:g.id,project:g.project})?'selected':''}"><button data-user data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}"><span class="mono">${t.status==='done'?'[x]':'[ ]'}</span> ${esc(taskLabel(t))}</button>${badge(taskStatus(t))}</li>`).join('')}</ul><section data-user class="markdown">${md(g.design || g.spec,'goal-spec-'+g.project+'/'+g.id,g.project)}</section>`;
}
export function taskOverview(t, goal) {
 return `<div id="overview-data">${taskOverviewData(t,goal)}</div>`;
}
export function taskOverviewData(task, goal={}) {
 const links=ids=>ids.map(id=>{const [goal,taskID]=id.includes('/')?id.split('/'):[task.goal,id];const related=(task.related||[]).find(r=>r.goal===goal && r.id===taskID);return related?taskLink(related)+badge(taskStatus(related)):esc(id);}).join(' ')||t('없음');
 const brief=task.brief || {why:goal.summary || goal.title || task.goal_title,what:task.title,how:t('spec 원문 참고')}, run=task.runs.at(-1);
 const who=t('{0}가 구현하고 {1}가 검토합니다',roleName('implementer'),roleName('reviewer'))+(run?` · ${stageName(run.stage)} · ${processText(run.attempt,run.round)} · ${statusName(run.status)}`:' · '+t('run 없음'));
 const when=t('선행 {0} 다음 · 후행 {1} 전 · {2} · {3}',links(task.before),links(task.after),badge(taskStatus(task)),processText(task.attempt,task.round));
 const where=`<code>theora/${esc(task.goal+'/'+task.id)}/a${esc(task.attempt)}</code> <code>goal/${esc(task.goal)}</code><br>touches: ${esc((task.touches||[]).join(', '))}<br>merged_commit: <code>${esc(task.merged_commit)||'—'}</code>`;
 const rows=[['why',t('왜'),mdInline(esc(brief.why),task.project)],['what',t('무엇을'),mdInline(esc(brief.what),task.project)],['how',t('어떻게'),mdInline(esc(brief.how),task.project)],['who',t('누가'),esc(who)],['when',t('언제'),when],['where',t('어디서'),where]];
 const range=task.execution?`<section class="execution-range"><h3>${t('시작 범위')}</h3><p>${t('이 Task와 필요한 미완료 선행 Task 전체를 시작합니다. 종료는 이 Task만 대상으로 합니다.')}</p>${(task.execution_before||[]).map(dep=>taskLink({...dep,project:task.project})+badge(taskStatus(dep))).join(' ')||t('미완료 선행 없음')}</section>`:'';
 const overview=rows.map(([key,label,text])=>`<tr><th scope="row" data-col="item">${label}</th><td data-col="content" ${['why','what','how','where'].includes(key)?'data-user ':''}class="markdown">${text}</td></tr>`).join('');
 const runs=task.runs.map(r=>`<tr>${numericCell('id',r.id)}${numericCell('attempt',r.attempt)}${numericCell('round',r.round)}<td data-col="stage">${esc(stageName(r.stage))}</td><td data-col="status">${esc(statusName(r.status))}</td><td data-col="failure"><span data-user>${esc(r.failure)}</span></td>${numericCell('started',dateAt(r.started_at)?.getTime()??'',timeTag(r.started_at))}${numericCell('finished',dateAt(r.finished_at)?.getTime()??'',timeTag(r.finished_at))}${numericCell('uncached',r.uncached)}${numericCell('output',r.output)}</tr>`).join('');
 return range+tableFrame('overview','',overview,{arrow:icons.down})+`<details><summary>${t('완료 조건 · 변경 허용 경로 · spec 원문')}</summary><div data-user class="markdown">${md(task.spec,'task-spec-'+task.project+'/'+task.goal+'/'+task.id,task.project)}</div></details><div class="run-table">${tableFrame('runs','',runs,{arrow:icons.down})}</div>`;
}
