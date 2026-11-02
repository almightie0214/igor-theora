const cacheUnavailable = () => `<span tabindex="0" title="${esc(t('수치별 제공 여부 미확인'))}" data-tip="${esc(t('수치별 제공 여부 미확인'))}">—</span>`;
// No balance API exists, so this is an estimate table, not a balance.
function judgeBudget(j) {
 const cost=j.pc_month_cost??t('미확인');
 const cap=j.cap?` / ${esc(j.cap)} · ${j.percent==null?t('미확인'):esc(j.percent)+'%'}`:'';
 return t('PC 전체 · 이번 달 (UTC) {0} (추정)',esc(cost))+cap;
}
export function judgeUsage(j) {
 if(!j)return '';
 const rows=[['today',t('오늘 (UTC)')],['month',t('이번 달 (UTC)')],['all',t('전체')]].map(([k,label])=>`<tr><td data-col="period">${label}</td>${['requests','input','output'].map(key=>numericCell(key,j[k][key],j[k][key].toLocaleString())).join('')}${numericCell('cost',String(j[k].cost).replace(/^\$/,''),esc(j[k].cost))}</tr>`).join('');
 return `<section class="judge-usage" id="judge-usage"><h3>${esc(j.name)}</h3><p>${t('프로젝트 감사 사용량')}</p>${tableFrame('jev-usage','',rows,{arrow:icons.down})}<small>${j.url?judgeBudget(j)+' · ':''}${esc(t(j.status))} · ${t('잔액은 {0}에서 확인',`<a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">${t('TypeSafe 콘솔')}</a>`) }</small></section>`;
}
export function judgeLine(j) {
 if(!j)return '';
 return `<div class="card" id="judge-line"><div class="row"><strong>Jev</strong><span class="badge ${j.status==='정상'?'':'warning'}">${esc(t(j.status))}</span></div><small>${judgeBudget(j)}</small><a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">${t('TypeSafe 콘솔')}</a></div>`;
}
