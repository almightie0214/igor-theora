export const cacheReasons=[['compaction',t('압축')],['prefix',t('앞부분 변경')],['target',t('모델·계정 변경')],['gap_5_60',t('간격 5–60분')],['gap_60',t('간격 60분 이상')],['unknown',t('원인 불명')]];
function cacheModelRow(row) {
 const count=key=>row.counts?.[key]||0;
 const breaks=cacheReasons.reduce((sum,[key])=>sum+count(key),0);
 const average=breaks?count('reinput')/breaks:null;
 const effect=row.effect==null?'—':`${Math.abs(row.effect).toFixed(1)}% ${row.effect<0?t('절약'):t('더 씀')}`;
 const reasons=cacheReasons.filter(([key])=>count(key)>0).sort(([a],[b])=>count(b)-count(a)).map(([key,label])=>`<span class="chip">${label} ${esc(count(key).toLocaleString())}</span>`).join(' ');
 return `<tr data-cache-row="${esc(row.provider+'/'+row.model)}"><td data-col="model" data-user>${settingsRead(esc(row.model))}</td>${numericCell('effect',row.effect??'',effect)}${numericCell('breaks',breaks,breaks.toLocaleString())}${numericCell('reinput',average??'',average===null?'—':Math.round(average).toLocaleString())}<td data-col="reasons">${reasons}</td></tr>`;
}
// Keep provider controls available while statistics load or fail; an unread report is not an empty week (§18.9).
export function cacheReport(report,cache) {
 const groups=providers().map(provider=>{
  const name=providerName(provider.id), rows=(report?.rows||[]).filter(row=>row.provider===provider.id);
  const toggle=`<button type="button" class="icon-btn" data-cache="${esc(provider.id)}" aria-label="${esc(name)} Keep Alive" data-tip="${esc(name)} Keep Alive" aria-pressed="${cache?.keep_alive?.[provider.id]??(provider.id==='claude')}">${icons.power}</button>`;
  const empty=report===null?`<tr><td colspan="5" role="status">${t('불러오는 중…')}</td></tr>`:report?.error?'':`<tr><td colspan="5" class="muted">${t('최근 7일 기록 없음')}</td></tr>`;
  return `<tbody data-provider="${esc(provider.id)}"><tr class="provider-group group"><td colspan="5"><div class="group-head"><strong>${esc(name)}</strong>${toggle}</div></td></tr>${rows.length?rows.map(cacheModelRow).join(''):empty}</tbody>`;
 }).join('');
 const error=report?.error?`<p class="error-text" role="alert">${esc(report.error)}</p>`:'';
 const table=tableFrame('cache','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
 return `${error}${table}<small>${t('집계 시작 {0} · 최근 7일 · 입력 토큰 환산(모델별 캐시 읽기·쓰기 단가 배수) · 효과는 캐시 유지가 없었다면 5분 뒤 만료됐다고 보고 셉니다',report?.since?timeTag(report.since):'—')}</small>`;
}
export function cacheCard(cache,report=null) {
 return `<section class="settings-section" id="cache-section"><div class="row"><h2>${t('프롬프트 캐시')}</h2><small class="save-status" data-save="cache" role="status"></small></div><p>${t('구현자 run이 도구 실행·리뷰 대기로 멈춘 동안 4분 30초마다 캐시를 다시 읽어 5분 캐시를 이어 갑니다(round 사이 대기는 최대 60분). 켜기·끄기는 다음 캐시 유지부터 적용됩니다.')}</p><p class="model-error" role="alert"></p><div data-cache-report>${cacheReport(report,cache)}</div></section>`;
}
