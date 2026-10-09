export const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const icon = (body) => `<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
export const icons = {
 folder: icon('<path d="M2.2 4.2h3.6l1.3 1.4h6.7v7.2H2.2z"/>'),
 board: icon('<rect x="1.8" y="2.2" width="3.2" height="11.6" rx=".6"/><rect x="6.4" y="2.2" width="3.2" height="11.6" rx=".6"/><rect x="11" y="2.2" width="3.2" height="11.6" rx=".6"/>'),
 check: icon('<path d="M3.2 8.3 6.4 11.4 12.8 4.6"/>'),
 chart: icon('<path d="M2.2 12.6 5.8 8.2 8.5 10.6 13.8 4.4"/>'),
 gear: icon('<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.5 3.5l1.4 1.4M11.1 11.1l1.4 1.4M12.5 3.5l-1.4 1.4M4.9 11.1 3.5 12.5"/>'),
 collapse: icon('<rect x="2" y="2.5" width="12" height="11" rx="1.2"/><path d="M6 2.5v11M10.2 6.2 8.2 8l2 1.8"/>'),
 moon: icon('<path d="M9.6 2.2a5.2 5.2 0 1 0 4.2 7.6A4.2 4.2 0 0 1 9.6 2.2z"/>'),
 bell: icon('<path d="M8 2.3a3.6 3.6 0 0 1 3.6 3.6v2.1l1.1 1.7H3.3l1.1-1.7V5.9A3.6 3.6 0 0 1 8 2.3z"/><path d="M6.6 12.2a1.4 1.4 0 0 0 2.8 0"/>'),
 expand: icon('<path d="M9.2 2.4h4.4V6.8M6.8 13.6H2.4V9.2M13.6 2.4 9.4 6.6M2.4 13.6l4.2-4.2"/>'),
 close: icon('<path d="M4 4l8 8M12 4 4 12"/>'),
 refresh: icon('<path d="M13 8.2A5 5 0 1 1 11.4 4"/><path d="M13 2.4V5.6H9.8"/>'),
};
export const empty = text => `<div class="empty">${esc(text)}</div>`;
export const badge = status => `<span class="badge ${esc(status)}">${esc(status)}</span>`;
export const pendingButton = (text, title='다음 단계에서 연결할 쓰기 동작') => `<button disabled title="${esc(title)}">${esc(text)}</button>`;
export const actionButton = (text, action, attrs='') => `<button data-action="${esc(action)}" ${attrs}>${esc(text)}</button>`;
export const relative = value => {
 const seconds = Math.floor((Date.now()-Date.parse(value))/1000);
 if (!Number.isFinite(seconds) || String(value).startsWith('0001')) return '관측 없음';
 const ahead = seconds < 0, abs = Math.abs(seconds), tail = ahead ? '후' : '전';
 if (abs < 60) return ahead ? '1m 이내' : '방금';
 if (abs < 3600) return `${Math.floor(abs/60)}m ${tail}`;
 if (abs < 86400) {
  const hours = Math.floor(abs/3600), minutes = Math.floor((abs%3600)/60);
  return (minutes ? `${hours}h ${minutes}m` : `${hours}h`) + ` ${tail}`;
 }
 return `${Math.floor(abs/86400)}일 ${tail}`;
};
export const stamp = value => !value || String(value).startsWith('0001') ? '—' : new Date(value).toLocaleString();
export const taskKey = t => `${t.goal}/${t.id}`;
export function taskLabel(task, withTitle=true) {
 const number = task.seq ? `T-${task.seq}` : task.id;
 return withTitle ? `${number} | ${task.title}` : number;
}
export function goalLabel(goal, withTitle=false) {
 const number = goal.seq ? `G-${goal.seq}` : goal.id;
 return withTitle ? `${number} | ${goal.title}` : number;
}
export const taskLink = (task, withTitle=true) => `<button data-task="${esc(taskKey(task))}" title="${esc(taskLabel(task))}">${esc(taskLabel(task,withTitle))}</button>`;
const clipped = (text, cls='') => `<span class="clip ${cls}" title="${esc(text)}">${esc(text)}</span>`;
function goalCell(t) {
 return `${clipped(t.goal_title)}<small class="goal-number"><span class="mono clip" title="${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}">${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}</span>${t.closed?badge('closed'):''}</small>`;
}
export function boardTable() {
 return `<table id="board" class="task-table"><thead><tr>${['Goal','ID','제목','상태','Attempt','Touches','갱신'].map((x,i)=>`<th class="${i>3?'col-extra':''}">${x}</th>`).join('')}</tr></thead><tbody></tbody></table><div id="board-empty" class="empty" hidden>Task가 없습니다.</div>`;
}
export function groupRow(status,count,collapsed,columns) {
 return `<td colspan="${columns}"><button data-group="${status}" aria-expanded="${!collapsed}"><span>${collapsed?'▸':'▾'}</span><i class="dot ${status}"></i><strong>${status[0].toUpperCase()+status.slice(1)}</strong><span class="count">${count}</span></button></td>`;
}
export function taskRow(t, tasks) {
 let hint = '다음 선택 예정';
 if (t.status==='blocked') hint = (t.blocked_reason||'').replace(/^needs_input: /,'').split('\n')[0];
 if (t.status==='running') hint = `${t.stage || 'stage 대기'} · r${t.round}`;
 if (t.status==='pending') hint = '대기: '+t.deps.map(id=>{const dep=tasks.find(d=>d.goal===t.goal && d.id===id);return dep?taskLabel(dep,false):id;}).join(', ');
 return `<td>${goalCell(t)}</td><td class="mono">${clipped(taskLabel(t,false))}</td><td class="task-title">${clipped(t.title)}</td><td>${t.status==='blocked'?'<span class="blocked-mark">!</span>':''}${badge(t.status)}${clipped(hint,'subtext')}</td><td class="col-extra mono">${t.attempt}</td><td class="col-extra mono muted">${clipped((t.touches||[]).join(', '))}</td><td class="col-extra muted" title="${esc(stamp(t.updated_at))}">${relative(t.updated_at)}</td>`;
}
export function detailFacts(task) {
 const actions=task.status==='blocked'?actionButton('재시도','retry')+((task.blocked_reason||'').startsWith('needs_input:')?actionButton('답변','answer','class="btn-accent"'):''):task.status==='running'?actionButton('지시','tell'):'';
 return `<div class="detail-context"><i class="dot ${esc(task.status)}"></i><span class="mono">${esc(goalLabel({seq:task.goal_seq,id:task.goal}))}</span> · ${esc(task.goal_title)}</div><h2>${esc(taskLabel(task))}</h2><div class="row detail-state">${badge(task.status)}<span class="chip mono">attempt ${task.attempt}</span><span class="detail-actions">${actions}</span></div>`;
}
export function eventChip(e) {
 let tone='tool';
 if(e.kind==='stage_start')tone='start';
 if(['model_request','model_response'].includes(e.kind))tone='model';
 if(e.kind==='note')tone='note';
 if(e.kind==='needs_input'||e.label==='needs_input'||/fail|error/.test(e.kind)||/fail|error/.test(e.label))tone='error';
 return `<span class="kind-chip kind-${tone}" title="${esc(e.kind)}">${esc(e.label)}</span>`;
}
export function quotaWindows(q) {
 return (q.windows||[]).map(w=>`<div class="quota-window ${w.used_percent>=80 || w.severity && w.severity!=='normal' ? 'warning':''}"><div class="row"><span class="badge">${esc(w.label)}</span><strong>${w.used_percent}%</strong></div><progress max="100" value="${w.used_percent}"></progress><small title="${esc(stamp(w.resets_at))}">리셋 ${relative(w.resets_at)}</small></div>`).join('') || '<small>한도 정보 없음</small>';
}
export function accountBadge(a) {
 const text=a.state==='active'?'사용 중':a.state==='exhausted'?`한도 소진${a.until?' · '+stamp(a.until)+'까지':''}`:a.state==='rejected'?`거부됨${a.reason?' · '+a.reason.split('\n')[0]:''}`:'대기';
 return `<span class="badge ${a.state==='exhausted'||a.state==='rejected'?'warning':''}">${esc(text)}</span>`;
}
export function quotaChoice(rows,provider) {
 const accounts=rows.filter(q=>q.provider===provider);
 return accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0];
}
export function quotaDetails(q) {
 return `<div class="card" data-account="${esc(q.key)}"><div class="row"><strong>${esc(q.provider)} · ${q.rank}. ${esc(q.name || q.key)}</strong>${accountBadge(q)}<span>${q.connected?'● 연결됨':'○ 연결 안 됨'}</span></div><small>${esc(q.key)}</small>${quotaWindows(q)}<small>플랜 ${esc(q.plan||'—')}${q.provider==='codex'?' · credits '+esc(q.credits||'—'):''}</small><small>관측 ${relative(q.observed_at)}</small>${(q.windows||[]).map(w=>`<small>${esc(w.label)} 리셋 ${esc(stamp(w.resets_at))}</small>`).join('')}<p class="warning">${esc(q.error)}</p>${q.error?`<small>오류 ${stamp(q.error_at)}</small>`:''}${!q.connected?'<a href="/settings/accounts">계정 연결 설정 →</a>':''}</div>`;
}
export function accountUsage(rows) {
 return ['codex','claude','xai'].map(provider=>`<section><h2>${esc(provider)}</h2>${rows.filter(q=>q.provider===provider).map(quotaDetails).join('')}</section>`).join('');
}
export function projects(d) {
 const total=d.goals.reduce((n,g)=>n+g.total,0), done=d.goals.reduce((n,g)=>n+g.done,0);
 return `<div class="row"><h2>프로젝트</h2>${actionButton('Goal 추가','goal-add')}</div><div class="split"><div class="card"><table><thead><tr><th>이름 · 경로</th><th>진행</th><th>실행</th><th>대기</th></tr></thead><tbody><tr><td>${esc(d.project.name)}<small>${esc(d.project.path)}</small></td><td>${done}/${total} (${total?Math.round(done/total*100):0}%)</td><td>${d.counts.running}</td><td>${d.counts.pending+d.counts.ready}</td></tr></tbody></table></div><div class="card"><h2>Goals</h2>${d.goals.length?`<table><thead><tr><th>제목 · id</th><th>상태</th><th>진행</th></tr></thead><tbody>${d.goals.map(g=>`<tr><td>${esc(g.title)}<small>${esc(g.id)}</small></td><td>${badge(g.status)}</td><td>${g.done}/${g.total}</td></tr>`).join('')}</tbody></table>`:empty('등록된 Goal이 없습니다.')}</div></div>${releaseCard(d.release, d.project)}`;
}
const releaseStepOrder = ['push', 'gate', 'pr', 'review', 'comment', 'merge'];
const releaseStepNames = {push: '브랜치 올리는 중', gate: 'gate 검사 중', pr: 'PR 준비 중', review: '리뷰 중', comment: '리뷰 결과 기록 중', merge: '병합 중'};
export function releaseChipHref() { return '/projects#release'; }
function releaseShown(r, now) {
  if (!r) return false;
  if (r.state === 'running') return true;
  if (r.fix_status === 'open' || r.fix_status === 'blocked') return true;
  const finished = Date.parse(r.finished_at || '');
  if (!Number.isFinite(finished)) return false;
  const age = now - finished;
  return age >= 0 && age < 24 * 60 * 60 * 1000;
}
function releaseElapsed(started, now) {
  const minutes = Math.floor(Math.max(0, now - Date.parse(started || '')) / 60000);
  if (minutes < 60) return minutes + '분';
  return Math.floor(minutes / 60) + '시간 ' + (minutes % 60) + '분';
}
function releaseHead(r) { return r.pr ? 'Release #' + r.pr : 'Release'; }
function releaseStepLabel(step) { return releaseStepNames[step] || '시작 중'; }
export function releasePhrase(r, project, now = Date.now()) {
  const head = releaseHead(r), when = relative(r.finished_at), branch = project && project.release_branch || '';
  if (r.state === 'running') return {tone: 'accent live', text: head + ' · ' + releaseStepLabel(r.step) + ' · ' + releaseElapsed(r.started_at, now)};
  if (r.state === 'fix_goal' && (r.fix_status === 'open' || r.fix_status === 'blocked')) return {tone: r.fix_status === 'blocked' ? 'warning' : 'accent', text: head + ' · 수정 중 ' + (r.detail || '')};
  if (r.state === 'fix_goal') return {tone: '', text: head + ' · 수정 끝, 다시 release 대기 · ' + when};
  if (r.state === 'merged') return {tone: 'success', text: head + ' · ' + branch + '에 병합됨 · ' + when};
  if (r.state === 'head_moved') return {tone: '', text: head + ' · head가 바뀌어 다음 release가 다시 리뷰 · ' + when};
  if (r.state === 'fix_limit') return {tone: 'warning', text: head + ' · 수정 한도 — 확인 필요 · ' + when};
  if (r.state === 'nothing_to_release') return {tone: '', text: 'Release · 보낼 변경 없음 · ' + when};
  if (r.state === 'failed') return {tone: 'warning', text: head + ' · 실패 ' + (r.detail || '') + ' · ' + when};
  if (r.state === 'interrupted') return {tone: '', text: head + ' · 중단됨, 엔진 재시작 때 다시 함 · ' + when};
  return {tone: '', text: head};
}
export function releaseChip(r, project, now = Date.now()) { return releaseShown(r, now) ? releasePhrase(r, project, now) : null; }
function releaseMark(name, r) {
  const steps = r.steps || [], at = releaseStepOrder.indexOf(r.step || ''), i = releaseStepOrder.indexOf(name);
  if (name === r.step) return r.state === 'running' ? '●' : (r.state === 'failed' || r.state === 'interrupted') ? '✕' : '✓';
  if (steps.includes(name)) return '✓';
  return i < at ? '—' : '○';
}
export function releaseCard(r, project) {
  if (!r) return '';
  const phrase = releasePhrase(r, project);
  const branch = esc((project && project.branch) || '') + ' → ' + esc((project && project.release_branch) || '');
  const lines = releaseStepOrder.map(name => '<li>' + releaseMark(name, r) + ' ' + esc(releaseStepNames[name]) + '</li>').join('');
  const pr = r.url && /^https?:\/\//.test(r.url) ? '<a href="' + esc(r.url) + '" target="_blank" rel="noopener noreferrer">PR 열기</a>' : '';
  const log = '<a href="/task/' + esc(r.goal) + '/' + esc(r.task) + '">로그 보기</a>';
  const end = r.finished_at ? ' · ' + stamp(r.finished_at) : '';
  const fix = r.state === 'fix_goal' ? '<p>fix goal ' + esc(r.detail) + ' ' + badge(r.fix_status) + '</p>' : '';
  const title = r.pr ? 'Release #' + r.pr : 'Release';
  return '<section class="card" id="release"><h2>' + esc(title) + '</h2><p>' + branch + '</p><p>' + esc(phrase.text) + '</p><ul>' + lines + '</ul><p>' + pr + ' ' + log + '</p><small>' + stamp(r.started_at) + end + '</small>' + fix + '</section>';
}
export function doneTable(data) {
 const start=data.rows.length?(data.page-1)*50+1:0, end=data.rows.length?start+data.rows.length-1:0;
 return `${data.rows.length?`<table class="task-table done-table"><thead><tr><th>Goal</th><th>ID</th><th>제목</th><th class="detail-only">상태</th><th class="col-extra">Attempt</th><th class="col-extra">Commit</th><th class="col-extra">완료</th></tr></thead><tbody>${data.rows.map(t=>`<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button"><td>${goalCell(t)}</td><td class="mono">${taskLink(t,false)}</td><td class="task-title">${clipped(t.title)}</td><td class="detail-only">${badge(t.status)}</td><td class="col-extra mono">${t.attempt}</td><td class="col-extra mono" title="${esc(t.merged_commit)}">${esc(t.merged_commit.slice(0,12))}</td><td class="col-extra muted" title="${esc(stamp(t.updated_at))}">${relative(t.updated_at)}</td></tr>`).join('')}</tbody></table>`:empty('완료한 Task가 없습니다.')}<div class="pager"><button id="prev" ${data.page===1?'disabled':''}>이전</button><span>${start}–${end} / ${data.total}</span><button id="next" ${data.page*50>=data.total?'disabled':''}>다음</button></div>`;
}
export function usageSummary(totals) {
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],['responses' in totals?'responses':'runs','responses' in totals?'응답 수':'run 수']];
 return `<div class="summary card">${cols.map(([key,label])=>`<div><small>${label}</small><strong>${totals[key].toLocaleString()}</strong></div>`).join('')}</div>`;
}
export function usage(data) {
 const model='responses' in data.total;
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],[model?'responses':'runs',model?'응답 수':'run 수']];
 const max=Math.max(1,...data.rows.map(r=>r.uncached));
 return `${usageSummary(data.total)}${data.rows.length?`<div class="card"><table><thead><tr><th>ID</th>${cols.map(([,label])=>`<th>${label}</th>`).join('')}${model?'':'<th>실패</th>'}</tr></thead><tbody>${data.rows.map(r=>`<tr><td>${esc(r.id)}</td><td>${r.uncached.toLocaleString()}<progress value="${r.uncached}" max="${max}"></progress></td><td>${r.input.toLocaleString()}</td><td>${r.output.toLocaleString()}</td><td>${model?r.responses:r.runs}</td>${model?'':`<td>${r.failed}</td>`}</tr>`).join('')}</tbody></table></div>`:empty('사용량이 없습니다.')}`;
}
export function taskOverview(t) {
 return `<div id="overview-data">${taskOverviewData(t)}</div><div class="goal-close"><label>Goal 닫기 사유<textarea id="close-reason" placeholder="사유"></textarea></label>${actionButton('Goal 닫기','goal-close','class="btn-danger"')}</div>`;
}
export function taskOverviewData(t) {
 const links=ids=>ids.map(id=>{const task=(t.related||[]).find(r=>r.goal===t.goal && r.id===id);return task?taskLink(task):esc(id);}).join(' ')||'없음';
 return `<dl class="overview-values"><dt>Task</dt><dd class="mono task-slug">${esc(taskKey(t))}</dd><dt>선행</dt><dd>${links(t.before)}</dd><dt>후행</dt><dd>${links(t.after)}</dd><dt>touches</dt><dd class="mono">${esc((t.touches||[]).join(', '))||'없음'}</dd><dt>merged_commit</dt><dd class="mono">${esc(t.merged_commit)||'—'}</dd><dt>spec</dt><dd><details><summary>spec 원문</summary><pre>${esc(t.spec)}</pre></details></dd></dl><div class="run-table"><table><thead><tr>${['id','attempt','round','stage','status','failure','시작','종료','uncached 입력','출력'].map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${t.runs.map(r=>`<tr>${[r.id,r.attempt,r.round,r.stage,r.status,r.failure,stamp(r.started_at),stamp(r.finished_at),r.uncached,r.output].map(x=>`<td>${esc(x)}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;
}
export function roleEntryBadge(accounts,provider,now=Date.now()) {
 const rows=accounts.filter(a=>a.provider===provider && a.connected);
 if(!rows.length)return '';
 if(rows.every(a=>a.state==='rejected'))return '<span class="badge warning">거부됨</span>';
 if(rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)) {
  const until=rows.reduce((first,a)=>Date.parse(a.until)<Date.parse(first)?a.until:first,rows[0].until);
  return `<span class="badge warning">한도 소진 · ${esc(stamp(until))}까지</span>`;
 }
 return '';
}
export function roleEntry(name,r,index,count,models,accounts) {
 const attrs=`data-index="${index}"`, list=`models-${name}-${index}`;
 return `<div class="card role-entry" data-index="${index}"><div class="entry-state">${roleEntryBadge(accounts,r.provider)}</div><label>Provider<select name="provider">${['codex','claude','xai'].map(p=>`<option ${r.provider===p?'selected':''}>${p}</option>`).join('')}</select></label><label>모델<input name="model" list="${list}" value="${esc(r.model)}"><datalist id="${list}">${(models[r.provider]||[]).map(m=>`<option value="${esc(m)}">`).join('')}</datalist></label><label>effort <output>${esc(r.effort)}</output><input name="effort" type="range" min="0" max="0" value="0" data-current="${esc(r.effort)}"></label><label><input name="fast" type="checkbox" ${r.service_tier==='priority'?'checked':''} ${r.provider!=='codex'?'disabled':''}> fast mode (priority)</label><details><summary>고급</summary><label>context_tokens (0 = 자동)<input name="context_tokens" type="number" min="0" value="${r.context_tokens||0}"></label></details>${actionButton('↑','role-up',`${attrs} ${index===0?'disabled':''}`)}${actionButton('↓','role-down',`${attrs} ${index===count-1?'disabled':''}`)}${count>1?actionButton('삭제','role-delete',attrs):''}</div>`;
}
export function roleCards(roles,models,inherited={},accounts=[]) {
 const descriptions={implementer:'Task worktree에서 구현',reviewer:'독립 diff 검토',maestro:'Goal 조정',briefer:'Telegram 브리핑'};
 return `<div class="role-grid">${Object.keys(descriptions).map(name=>`<section class="card role" data-role="${name}"><h2>${name==='briefer'?'Briefer — Telegram 브리핑':esc(name)}</h2><small>${descriptions[name]}</small><small class="role-inherited">${inherited[name]?esc(inherited[name])+' 설정을 따름':''}</small><div class="role-entries">${roles[name].map((r,i)=>roleEntry(name,r,i,roles[name].length,models,accounts)).join('')}</div>${actionButton('모델 추가','role-add')}</section>`).join('')}</div><p><code>.theora/config/theora.json</code></p><p>실행 중인 엔진에는 다음 시작이나 재빌드 교체 때 적용</p>${actionButton('저장','roles','id="save-roles" disabled')}`;
}
export function telegramState(t) {
 return `<p>연결된 chat: ${esc(t.chat_title||'없음')}</p><p>연결 대기: ${esc(t.pending?.chat_title||'없음')}</p>${actionButton('이 chat 연결','telegram-bind',t.pending?'':'disabled')}${actionButton('테스트 메시지','telegram-test',t.chat_title?'':'disabled')}${actionButton('연결 해제','telegram-unbind',t.configured?'':'disabled')}<p class="warning">${esc(t.error)}</p>`;
}
export function accountRow(a,index,count) {
 const attrs=`data-provider="${esc(a.provider)}" data-account="${esc(a.key)}"`;
 const expired=Date.parse(a.subscription_until)<=Date.now();
 const tokenAt=String(a.expires_at??'');
 const tokenPast=tokenAt && !tokenAt.startsWith('0001') && Date.parse(tokenAt)<Date.now();
 const tokenText=tokenPast?`토큰 만료됨 · 다음 사용 때 갱신 (${esc(stamp(a.expires_at))})`:`토큰 만료 ${esc(stamp(a.expires_at))}`;
 return `<div class="card" data-account="${esc(a.key)}"><div class="row"><strong>${a.rank}. ${esc(a.name)}</strong>${accountBadge(a)}</div><small>${esc(a.key)} · ${esc(a.account_id)} · ${a.connected?'● 연결됨':'○ 연결 안 됨'}</small><p>${tokenText}</p>${a.provider==='codex'?`<p class="${expired?'warning':''}">구독 만료 ${esc(stamp(a.subscription_until))}</p>`:''}<p class="warning">${esc(a.error)}</p>${actionButton('↑','provider-order',`${attrs} data-step="-1" ${index===0?'disabled':''}`)}${actionButton('↓','provider-order',`${attrs} data-step="1" ${index===count-1?'disabled':''}`)}${actionButton('연결 해제','provider-disconnect',attrs)}</div>`;
}
export function accountGroups(data) {
 return actionButton('계정 정보 새로고침','accounts-refresh')+['codex','claude','xai'].map(provider=>{
  const accounts=data.accounts.filter(a=>a.provider===provider);
  const error=data.login_error?.provider===provider?data.login_error:null;
  return `<section data-provider="${provider}"><h2>${esc(provider)}</h2>${accounts.map((a,i)=>accountRow(a,i,accounts.length)).join('')||empty('연결 안 됨')}${actionButton('계정 추가','provider-connect',`data-provider="${provider}"`)}${error?`<p class="warning" role="alert">${esc(error.message)} · ${esc(stamp(error.at))}</p>`:''}</section>`;
 }).join('');
}
export function settings(data,tab) {
 let body='';
 if (tab==='accounts') body=accountGroups(data);
 if (tab==='roles') body=roleCards(data.roles,data.models,data.roles_inherited,data.accounts);
 if (tab==='notify') body=`<div class="card"><h2>Telegram</h2><p>@BotFather의 토큰을 확인한 뒤 봇에게 개인 메시지를 보내세요.</p><label>봇 토큰<input id="telegram-token" type="password" autocomplete="off" placeholder="Bot token"></label>${actionButton('확인','telegram-token')}<div id="telegram-state">${telegramState(data.telegram)}</div></div>`;
 return `<div class="settings-layout"><nav><a href="/settings/accounts">Provider 계정</a><a href="/settings/roles">Role·모델</a><a href="/settings/notify">알림</a></nav><div>${body}<hr>${actionButton('UI 종료','ui-stop')}</div></div>`;
}
