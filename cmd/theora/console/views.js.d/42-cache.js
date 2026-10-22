// cacheReasons are the break reasons in the API's row-count order (§18.9).
export const cacheReasons=[['prefix','앞부분 변경'],['target','모델·계정 변경'],['gap_5_60','간격 5–60분'],['gap_60','간격 60분 이상'],['unknown','원인 불명']];
// cacheReport lists each recorded row key with its break reasons (§18.9).
// The collection start is reported even without rows in the chosen period, so an
// empty period is distinguishable from no records at all.
export function cacheReport(report) {
 if(report===null)return '<p role="status">불러오는 중…</p>';
 if(report?.error)return `<p class="error-text" role="alert">${esc(report.error)}</p>`;
 const rows=report?.rows||[];
 // The break total and its integer percentage both come from the same counts.
 const breaks=row=>cacheReasons.reduce((sum,[key])=>sum+(row.counts?.[key]||0),0);
 const count=(row,key)=>row.counts?.[key]||0;
 const percent=row=>count(row,'follows')>0?Math.round(breaks(row)*100/count(row,'follows'))+'%':'—';
 const head=`<tr><th>provider</th><th>이어진 응답</th><th>끊김</th>${cacheReasons.map(([,label])=>`<th>${label}</th>`).join('')}<th>5–60분 간격 적중</th></tr>`;
 const body=rows.map(row=>`<tr data-cache-row="${esc(row.provider+(row.ttl?'/'+row.ttl:''))}"><td>${esc(providerName(row.provider)+(row.ttl?` ${esc(cacheTTLName(row.ttl))}`:''))}</td><td>${esc(count(row,'follows'))}</td><td>${esc(breaks(row))} (${percent(row)})</td>${cacheReasons.map(([key])=>`<td>${esc(count(row,key))}</td>`).join('')}<td>${esc(count(row,'hit_5_60'))}</td></tr>`).join('');
 const table=rows.length?`<div class="budget-table"><table><thead>${head}</thead><tbody>${body}</tbody></table></div>`:'<p class="muted">이 기간에 기록이 없습니다</p>';
 return `${table}<small>집계 시작 ${report.since?timeTag(report.since):'—'} · Claude 1시간 행의 ‘5–60분 간격 적중’은 5분이었다면 만료됐을 응답이고, Claude 5분 행의 ‘간격 5–60분’ 끊김은 1시간이었다면 만료 전이었을 응답입니다.</small>`;
}
const cacheTTLName=ttl=>ttl==='5m'?'5분':ttl==='1h'?'1시간':ttl;
// cacheCard chooses the Claude cache time and shows the periods' continuity table.
export function cacheCard(cache,days='7',report=null) {
 const ttl=cache?.claude_ttl||'1h';
 const radio=(value,label)=>`<label><input type="radio" name="cache-ttl" value="${value}" data-cache ${ttl===value?'checked':''}>${label}</label>`;
 return `<section class="settings-section" id="cache-section"><div class="row"><h2>프롬프트 캐시</h2><small class="save-status" data-save="cache" role="status"></small></div><p>Claude 캐시 유지 시간입니다. 저장하면 다음 Claude 요청부터 씁니다. 쓰기 단가는 5분 1.25배·1시간 2배이고, 캐시를 읽으면 유지 시간이 다시 시작되므로 다음 요청이 5분 안에 오면 둘 다 적중합니다. 그 밖의 provider는 provider가 정합니다.</p><div class="row cache-ttl">${radio('5m','5분')}${radio('1h','1시간')}</div><p class="model-error" role="alert"></p><div class="row"><label>기간<select data-cache-days>${[['1','1일'],['7','7일'],['30','30일']].map(([value,label])=>`<option value="${value}" ${days===value?'selected':''}>${label}</option>`).join('')}</select></label></div><div data-cache-report>${cacheReport(report)}</div></section>`;
}
