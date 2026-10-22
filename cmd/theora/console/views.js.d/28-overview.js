export function goalOverview(g, selected, issueURL='') {
 const done=g.tasks.filter(t=>t.status==='done').length;
 const until=g.run_control && g.execution?.contract!==1 && g.tasks.some(t=>!taskEnded(t)) && !['done','closed'].includes(g.status)?actionButton('이 Goal까지 실행','run-until',`data-target="${esc(g.id)}"`):'';
 const issue=g.issue?(/^https?:\/\//.test(issueURL)?`<a href="${esc(issueURL)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 return `<h2 data-user>${esc(goalLabel(g,true))}</h2><div data-user class="markdown">${md(g.summary,'goal-summary-'+g.project+'/'+g.id)}</div><div class="row">${badge(g.status)} ${issue} <span class="chip">${progress(g.tasks.length,done)}</span>${until}${!['done','closed'].includes(g.status)?bulkExecution(g.execution_ui):''}</div><ul class="goal-checklist">${g.tasks.map(t=>`<li data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}" class="${selected===taskKey({...t,goal:g.id,project:g.project})?'selected':''}"><button data-user data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}"><span class="mono">${t.status==='done'?'[x]':'[ ]'}</span> ${esc(taskLabel(t))}</button>${badge(taskStatus(t))}</li>`).join('')}</ul><section data-user class="markdown">${md(g.design || g.spec,'goal-spec-'+g.project+'/'+g.id)}</section>`;
}
export function taskOverview(t, goal) {
 return `<div id="overview-data">${taskOverviewData(t,goal)}</div>`;
}
export function taskOverviewData(t, goal={}) {
 const links=ids=>ids.map(id=>{const [goal,taskID]=id.includes('/')?id.split('/'):[t.goal,id];const task=(t.related||[]).find(r=>r.goal===goal && r.id===taskID);return task?taskLink(task)+badge(taskStatus(task)):esc(id);}).join(' ')||'없음';
 const brief=t.brief || {why:goal.summary || goal.title || t.goal_title,what:t.title,how:'spec 원문 참고'}, run=t.runs.at(-1);
 const who=roleName('implementer')+'가 구현하고 '+roleName('reviewer')+'가 검토합니다'+(run?` · ${stageName(run.stage)} · ${processText(run.attempt,run.round)} · ${statusName(run.status)}`:' · run 없음');
 const when=`선행 ${links(t.before)} 다음 · 후행 ${links(t.after)} 전 · ${badge(taskStatus(t))} · ${processText(t.attempt,t.round)}`;
 const where=`<code>theora/${esc(t.goal+'/'+t.id)}/a${esc(t.attempt)}</code> <code>goal/${esc(t.goal)}</code><br>touches: ${esc((t.touches||[]).join(', '))}<br>merged_commit: <code>${esc(t.merged_commit)||'—'}</code>`;
 const rows=[['왜',mdInline(esc(brief.why))],['무엇을',mdInline(esc(brief.what))],['어떻게',mdInline(esc(brief.how))],['누가',esc(who)],['언제',when],['어디서',where]];
 const range=t.execution?`<section class="execution-range"><h3>시작 범위</h3><p>이 Task와 필요한 미완료 선행 Task 전체를 시작합니다. 종료는 이 Task만 대상으로 합니다.</p>${(t.execution_before||[]).map(dep=>taskLink({...dep,project:t.project})+badge(taskStatus(dep))).join(' ')||'미완료 선행 없음'}</section>`:'';
 const overview=rows.map(([label,text])=>`<tr><th scope="row" data-col="item">${label}</th><td data-col="content" ${['왜','무엇을','어떻게','어디서'].includes(label)?'data-user ':''}class="markdown">${text}</td></tr>`).join('');
 const runs=t.runs.map(r=>`<tr>${numericCell('id',r.id)}${numericCell('attempt',r.attempt)}${numericCell('round',r.round)}<td data-col="stage">${esc(stageName(r.stage))}</td><td data-col="status">${esc(statusName(r.status))}</td><td data-col="failure"><span data-user>${esc(r.failure)}</span></td>${numericCell('started',dateAt(r.started_at)?.getTime()??'',timeTag(r.started_at))}${numericCell('finished',dateAt(r.finished_at)?.getTime()??'',timeTag(r.finished_at))}${numericCell('uncached',r.uncached)}${numericCell('output',r.output)}</tr>`).join('');
 return range+tableFrame('overview','',overview,{arrow:icons.down})+`<details><summary>완료 조건 · 변경 허용 경로 · spec 원문</summary><div data-user class="markdown">${md(t.spec,'task-spec-'+t.project+'/'+t.goal+'/'+t.id)}</div></details><div class="run-table">${tableFrame('runs','',runs,{arrow:icons.down})}</div>`;
}
