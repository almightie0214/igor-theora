const compareNumber = (value,digits=1) => value==null?'–':Number(value).toFixed(digits);
const compareRole = role => role?.model?[role,...(role.fallback||[])].map(r=>[r.provider+'/'+r.model,r.effort,r.service_tier].filter(Boolean).map(esc).join(' · ')).join(' → '):'–';
const compareValue = value => value==null?'–':esc(value);
const compareFields = (row,keys) => keys.map(key=>numericCell(key,row[key]??'',compareValue(row[key]))).join('');
const compareTableRows = (name,rows) => `<div class="run-table">${tableFrame(name,'',rows,{arrow:icons.down})}</div>`;
const compareArms = arms => arms.map(a=>`<span data-user class="chip compare-arm-chip">${esc(a.name)} ${esc(a.provider)}/${esc(a.model)}</span>`).join(' ');
const compareProgress = tasks => `${progress(tasks.total,tasks.done)} ${tasks.running?badge('running')+' '+esc(tasks.running):''}`;
export function compareList(data) {
 const rows=data.compares||[];
 return rows.length?`<div class="run-table">${tableFrame('compare-list','',rows.map(c=>`<tr data-compare="${esc(c.id)}" tabindex="0"><td data-col="compare"><strong data-user>${esc(c.id)}</strong><br><small>${timeTag(c.created_at)}</small></td><td data-col="arms">${compareArms(c.arms)}</td>${numericCell('pairs',c.pairs)}${numericCell('progress',c.tasks.total?c.tasks.done/c.tasks.total:0,compareProgress(c.tasks))}<td data-col="result">${c.summary.map(s=>`<span data-user>${esc(s.arm)}</span> ${s.passed}/${s.n} · ${t('심판 pass')} ${compareValue(s.grade_passed)}`).join(' · ')}</td></tr>`).join(''),{arrow:icons.down})}</div>`:empty(t('비교가 없습니다.'),'compare-new');
}
export function compareReport(data,goalPending=null) {
 const pending=goalPending?.goal===data.goal?goalPending.action:'', start=pending?pending==='goal-start':data.stopped;
 const control=actionButton(pending?(start?t('시작 중…'):t('일시정지 중…')):(start?t('시작'):t('일시정지')),'goal-'+(start?'start':'stop'),`data-goal="${esc(data.goal)}" ${pending?'disabled aria-busy="true"':''}`);
 const project=data.project||projectSource()?.find(p=>p.current)?.id;
 const head=`<div class="detail-context">${t('비교')} · ${esc(goalLabel({project,seq:data.goal_seq,id:data.goal}))}</div><h2 data-user>${esc(data.id)}</h2><div class="row detail-state">${t('심판')}: <span data-user>${compareRole(data.grader)}</span><span class="chip">${t('쌍 {0}',data.pairs_total)}</span>${compareProgress(data.tasks)}<small>${timeTag(data.created_at)}</small><a class="btn" href="/api/compare/report/${esc(data.id)}" target="_blank" rel="noopener noreferrer">JSON</a>${control}</div>`;
 const arms=data.arms.map(a=>`<tr><td data-col="arm" data-user>${esc(a.name)}</td><td data-col="implement" data-user>${compareRole(a.implementer)}</td><td data-col="reviewer" data-user>${compareRole(a.reviewer)}</td><td data-col="without" data-user>${a.without?.length?a.without.map(esc).join(', '):'–'}</td><td data-col="contracts" data-user>${a.contracts?esc(a.contracts.slice(0,8)):'–'}</td></tr>`).join('');
 const summary=data.summary.map(s=>`<tr><td data-col="arm" data-user>${esc(s.arm)}</td>${compareFields(s,['n','passed','grade_passed','grade_blocking','r1_passed','rounds_mean','questions'])}<td data-col="outcomes">${Object.entries(s.outcomes||{}).map(([k,v])=>`${esc(k)}: ${esc(v)}`).join(' · ')||'–'}</td>${compareFields(s,['findings'])}<td data-col="cause" data-sort-value="${esc(s.cause_unresolved??'')}">${compareValue(s.cause_unresolved)}/${compareValue(s.cause_total)}</td></tr>`).join('');
 const cost=data.summary.map(s=>`<tr><td data-col="arm" data-user>${esc(s.arm)}</td>${compareFields(s,['implement_uncached','implement_output','review_uncached','review_output','other_uncached','other_output'])}${numericCell('cache_rate',s.cache_rate??'',s.cache_rate==null?'–':compareNumber(s.cache_rate*100)+'%')}${compareFields(s,['implement_mean_min','review_mean_min','gate_mean_min','wall_mean_min','lanes','lines_median','grade_uncached','grade_output'])}</tr>`).join('');
 const paired=(data.paired||[]).map(s=>`<tr><td data-col="arm" data-user>${esc(s.arm)}</td>${compareFields(s,['n','better','equal','worse','rounds_delta','wall_delta','tokens_delta','token_ratio'])}</tr>`).join('');
 const def=tableDef({name:'compare-pairs',arms:data.arms.map(a=>({name:esc(a.name)}))});
 const pairs=data.pairs.map(p=>{
  const label=p.source_seq?`${goalLabel({project,seq:p.source_seq.goal})}/${taskLabel({seq:p.source_seq.task,title:p.source_title})}`:p.source;
  return `<tr data-compare="${esc(data.id)}">${numericCell('pair',p.pair)}<td data-col="task"><button data-task="${esc(p.source)}" title="${esc(label)}"><span data-user data-tip="${esc(label)}">${esc(label)}</span></button></td>${data.arms.map(a=>`<td data-col="arm-${esc(a.name)}">${compareCell(data.goal,p.arms[a.name])}</td>`).join('')}</tr>`;
 }).join('');
 return `<section>${head}<h3>${t('arm 구성')}</h3>${compareTableRows('compare-arms',arms)}<h3>${t('arm 요약')}</h3>${compareTableRows('compare-summary',summary)}<h3>${t('비용 · 시간')}</h3>${compareTableRows('compare-cost',cost)}<h3>${t('쌍 비교')}</h3>${compareTableRows('compare-paired',paired)}<h3>${t('쌍 결과')}</h3>${compareTableRows(def,pairs)}</section>`;
}
function compareCell(goal,c) {
 if(!c)return '–';
 const grade=c.grade?`${esc(c.grade)} (${compareValue(c.grade_blocking)})`:'–';
 const result=c.finished?`${badge(c.outcome)} · ${t('심판')} ${grade} · ${processText(c.attempt,c.rounds)} · ${compareValue(c.tokens)} ${t('토큰')} · ${compareNumber(c.wall_min)}m`:badge(c.status);
 const execution=(c.finished?'':` · ${processText(c.attempt,c.rounds)}`)+(c.attempt>1||c.execution>1||!c.finished?' · '+t('실행 {0}',c.execution):'');
 return `<button data-task="${esc(goal+'/'+c.task)}">${result}${execution}${c.questions>0?' · '+t('질문 {0}',c.questions):''}</button>`;
}
export function compareDialog(id) {
 return `<form id="compare-form" class="dialog-form"><h2>${t('비교 만들기')}</h2><p class="dialog-note">${t('arm과 완료 Task를 고른 뒤 등록합니다.')}</p><div class="dialog-body"><fieldset><label>id <input name="id" value="${esc(id)}" pattern="[a-z0-9-]{1,24}" maxlength="24" required></label><h3>${t('심판')}</h3>${compareModel('grader')}<h3>arm</h3><div id="compare-arms"></div><button type="button" class="small-label" data-action="compare-arm-add">${t('arm 추가')}</button><h3>${t('Task 선택')} · <output id="compare-count">${t('선택 0개')}</output></h3><input id="compare-search" aria-label="${t('완료 Task 검색')}" placeholder="${t('id · 제목 · spec 검색')}"><div id="compare-candidates"></div><button type="button" class="small-label" id="compare-more" data-action="compare-more" hidden>${t('더 보기')}</button><p id="compare-error" class="error-text" role="alert"></p></fieldset></div><div class="dialog-actions"><button type="button" data-action="compare-cancel">${t('취소')}</button><button type="submit" class="btn-accent">${t('등록')}</button></div></form>`;
}
function compareModel(role,models={}) {
 return `<div class="row compare-arm" data-compare-role="${esc(role)}" data-model=""><div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false">${t('모델 선택')}</button><div class="model-menu" role="listbox" aria-label="${t('모델')}" hidden>${modelMenu('compare','',models)}</div></div><label>effort <select name="effort"><option value="high" selected>${t('high · 지원 미확인')}</option></select></label><button type="button" class="fast-toggle" aria-pressed="false" aria-label="${t('빠른 모드')}" hidden disabled>${icons.zap}</button>${role==='reviewer'?`<button type="button" data-action="compare-model-clear">${t('실행 설정 리뷰어 사용')}</button>`:''}</div>`;
}
export function compareWithout(tools,selected=new Set()) {
 return tools.map(name=>`<label><input type="checkbox" name="without" value="${esc(name)}" ${selected.has(name)?'checked':''}> <span data-user>${esc(name)}</span></label>`).join('');
}
export function compareArm(name,models={},tools=[]) {
 return `<section class="card compare-arm-card"><div class="row"><label>${t('이름')} <input name="arm" value="${esc(name)}" pattern="[a-z0-9]{1,12}" maxlength="12" required></label><button type="button" data-action="compare-arm-delete">${t('삭제')}</button></div><h4>${t('구현자')}</h4>${compareModel('implementer',models)}<h4>${t('리뷰어 (선택)')}</h4>${compareModel('reviewer',models)}<h4>${t('뺄 도구')}</h4><div class="compare-without">${compareWithout(tools)}</div><label>${t('계약 폴더 (선택)')} <input name="contracts" placeholder="${t('프로젝트 루트 기준 상대 경로')}"></label></section>`;
}
export function compareCandidates(rows,selected) {
 return rows.map(t=>`<label class="row"><input type="checkbox" data-compare-source="${esc(taskKey(t))}" ${selected.has(taskKey(t))?'checked':''}><span><span data-user>${esc(goalLabel({project:t.project||projectSource()?.find(p=>p.current)?.id,seq:t.goal_seq,id:t.goal}))}/${esc(taskLabel(t))}</span> · touches ${t.touches}</span></label>`).join('')||empty(t('비교 가능한 완료 Task가 없습니다'));
}
export function limitsCard(limits) {
 return `<section class="settings-section" id="limits-section"><h2>${t('최대 병렬작업 허용 설정값')}</h2><p>${t('저장하면 다음 admission부터 적용됩니다. 낮춰도 진행 중인 Task는 멈추지 않습니다.')}</p><div class="row"><input aria-label="${t('최대 병렬작업 허용 설정값')}" id="max-parallel-tasks" type="number" min="1" max="16" step="1" required value="${esc(limits?.max_parallel_tasks)}"><small class="save-status" data-save="limits" role="status"></small></div><label for="run-idle-timeout">${t('명령 무출력 한도')}</label><div class="row"><input id="run-idle-timeout" type="text" required value="${esc(limits?.run_idle_timeout??'')}"></div><p>${t('출력이 없는 동안만 셉니다. 다음 구현 run부터 적용됩니다.')}</p><p class="model-error" role="alert"></p></section><section class="settings-section" id="compaction-section"><h2>${t('작업/대화 압축 타이밍')}</h2><div class="row"><label for="compaction-percent">${t('압축 시작')}</label><input id="compaction-percent" type="range" min="50" max="95" step="5" data-current="${esc(limits?.compaction_percent??50)}" value="${esc(limits?.compaction_percent??50)}"><output for="compaction-percent" id="compaction-percent-value">${esc(limits?.compaction_percent??50)}%</output><small class="save-status" data-save="limits" role="status"></small></div><p>${t('창에서 instructions·도구 정의를 뺀 크기의 몇 %에서 대화를 압축할지 정합니다. 높을수록 압축이 드물고 호출마다 입력이 커집니다. 다음 run부터 적용됩니다.')}</p><p class="model-error" role="alert"></p></section>`;
}
