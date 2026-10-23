export const cacheReasons=[['prefix','앞부분 변경'],['target','모델·계정 변경'],['gap_5_60','간격 5–60분'],['gap_60','간격 60분 이상'],['unknown','원인 불명']];
// The collection start is reported even with no rows in the period, so an empty period is distinct from no records at all (§18.9).
export function cacheReport(report) {
 if(report===null)return '<p role="status">불러오는 중…</p>';
 if(report?.error)return `<p class="error-text" role="alert">${esc(report.error)}</p>`;
 const rows=report?.rows||[];
 const breaks=row=>cacheReasons.reduce((sum,[key])=>sum+(row.counts?.[key]||0),0);
 const count=(row,key)=>row.counts?.[key]||0;
 const percent=row=>count(row,'follows')>0?Math.round(breaks(row)*100/count(row,'follows'))+'%':'—';
 const head=`<tr><th>provider</th><th>이어진 응답</th><th>끊김</th>${cacheReasons.map(([,label])=>`<th>${label}</th>`).join('')}<th>5–60분 간격 적중</th></tr>`;
 const body=rows.map(row=>`<tr data-cache-row="${esc(row.provider+(row.ttl?'/'+row.ttl:''))}"><td>${esc(providerName(row.provider)+(row.ttl?` ${esc(cacheTTLName(row.ttl))}`:''))}</td><td>${esc(count(row,'follows'))}</td><td>${esc(breaks(row))} (${percent(row)})</td>${cacheReasons.map(([key])=>`<td>${esc(count(row,key))}</td>`).join('')}<td>${esc(count(row,'hit_5_60'))}</td></tr>`).join('');
 const table=rows.length?`<div class="budget-table"><table><thead>${head}</thead><tbody>${body}</tbody></table></div>`:'<p class="muted">이 기간에 기록이 없습니다</p>';
 return `${table}<small>집계 시작 ${report.since?timeTag(report.since):'—'} · Claude 1시간 행의 ‘5–60분 간격 적중’은 5분이었다면 만료됐을 응답이고, Claude 5분 행의 ‘간격 5–60분’ 끊김은 1시간이었다면 만료 전이었을 응답입니다.</small>`;
}
const cacheTTLName=ttl=>ttl==='5m'?'5분':ttl==='1h'?'1시간':ttl;
export function cacheCard(cache,days='7',report=null) {
 const toggles=providers().map(provider=>`<span class="row">${esc(providerName(provider.id))}<button type="button" class="icon-btn" data-cache="${esc(provider.id)}" aria-label="${esc(providerName(provider.id))} Keep Alive" aria-pressed="${cache?.keep_alive?.[provider.id]??(provider.id==='claude')}">${icons.power}</button></span>`).join('');
 return `<section class="settings-section" id="cache-section"><div class="row"><h2>프롬프트 캐시</h2><small class="save-status" data-save="cache" role="status"></small></div><p>구현자 run이 도구 실행·리뷰 대기로 멈춘 동안 4분 30초마다 캐시를 다시 읽어 5분 캐시를 이어 갑니다(round 사이 대기는 최대 60분). 켜기·끄기는 다음 캐시 유지부터 적용됩니다.</p><div class="row">${toggles}</div><p class="model-error" role="alert"></p><div class="row"><label>기간<select data-cache-days>${[['1','1일'],['7','7일'],['30','30일']].map(([value,label])=>`<option value="${value}" ${days===value?'selected':''}>${label}</option>`).join('')}</select></label></div><div data-cache-report>${cacheReport(report)}</div></section>`;
}
