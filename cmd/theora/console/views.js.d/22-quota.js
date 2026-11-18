const quotaReset=(at,now)=>`<small class="quota-reset-time">${!dateAt(at)||Date.parse(at)<=now?t('갱신 대기'):timeTag(at,now)}</small>`;
export function quotaWindows(q,now=Date.now()) {
 if(q.kind==='api_key')return `<small>${esc(keyCredits(q))}</small>`;
 return (q.windows||[]).map(w=>quotaBar(w,quotaReset(w.resets_at,now))).join('') || `<small>${t('한도 정보 없음')}</small>`;
}
export function quotaFill(root) {
 for(const node of root.querySelectorAll('[data-used]'))node.style.setProperty('--used',node.dataset.used);
}
export function accountBadge(a) {
 const text=a.state==='active'?t('사용 중'):a.state==='exhausted'?(a.reason?.startsWith('credit:')?t('크레딧 소진'):t('한도 소진')):a.state==='rejected'?t('거부됨'):t('대기');
 const detail=a.state==='rejected'?esc(t('다시 로그인 필요'))+(a.reason?'\n<span data-user>'+esc(a.reason)+'</span>':''):a.state==='exhausted'&&a.until?t('{0}까지',timeTag(a.until)):'';
 return `<span class="badge ${a.state==='exhausted'||a.state==='rejected'?'warning':''}${detail?' account-status read-expand':''}"${detail?' role="button" tabindex="0" aria-expanded="false"':''}><span class="account-status-name">${esc(text)}</span>${detail?'<span class="account-status-detail">'+detail+'</span>':''}</span>`;
}
export function quotaChoice(rows,choice) {
 const exact=rows.find(q=>q.key===choice);
 const accounts=rows.filter(q=>q.provider===choice);
 return exact || accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0];
}
export function quotaName(name,key) {
 if(key && name===key)return '';
 return String(name||'').replace(/([^\s@<>]+)@([^\s@<>]+)/g,(_,local,domain)=>Array.from(local).slice(0,Math.min(2,Array.from(local).length-1)).join('')+'***@'+domain);
}
export function quotaCredits(value) {
 if(value==null || String(value).trim()==='')return '—';
 const number=Number(value);
 return Number.isFinite(number)?new Intl.NumberFormat('en-US',{maximumFractionDigits:2}).format(number):String(value);
}
export function quotaDetails(q,selected) {
 const issue=['exhausted','rejected'].includes(q.state)?accountBadge({...q,reason:quotaName(q.reason)}):'';
 return `<div class="quota-account ${q.key===selected?'selected':''}" data-quota="${esc(q.key)}" tabindex="0" role="button" aria-pressed="${q.key===selected}"><span class="quota-head"><strong data-user class="quota-name">${q.rank}. ${esc(quotaName(q.name,q.key)||t('계정 {0}',q.rank))}</strong></span>${issue}${q.kind==='api_key'?'':`<small class="quota-meta">${esc(quotaName(q.plan)||t('플랜 —'))}${q.provider==='codex'?' · credits '+esc(quotaCredits(q.credits)):''}</small>`}${quotaWindows(q)}${quotaTracked(q)&&q.error?stale(q.observed_at,quotaName(q.error)):''}</div>`;
}
let source = () => [];
export const setProviderSource = fn => { source = fn; };
export const providers = () => source();
export const providerIDs = () => providers().filter(p => p.connected).map(p => p.id);
const quotaTracked = q => q.tracked !== false;
export const quotaQueryable = q => q.connected && quotaTracked(q);
export const keyCredits = q => q.credits!=null && String(q.credits).trim()!=='' ? t('잔액 {0}',quotaCredits(q.credits)) : t('API 크레딧');
const providerRow = id => providers().find(p => p.id === id);
export const providerName = id => providerRow(id)?.name || id;
const isCLIProvider = id => !!providerRow(id)?.cli;
export const quotaTone = w => {
 const p=Math.round(w.used_percent);
 return p>=90 ? 'critical' : p>=75 || w.severity && w.severity!=='normal' ? 'warning':'';
};
function quotaBar(w,reset) {
 const label=w.label_text??w.label;
 return `<div class="quota-bar ${quotaTone(w)}" data-used="${Math.max(0,Math.min(100,Math.round(w.used_percent)))}"><span class="quota-label read-expand" role="button" aria-expanded="false" tabindex="0" data-tip="${esc(label)}">${esc(label)}</span>${reset}<strong class="quota-percent">${Math.round(w.used_percent)}%</strong></div>`;
}
const quotaSkipChip = (q,w,credits) => w.used_percent>=100 && Date.parse(w.resets_at)>Date.now() ? (credits?.[q.key] && q.credit_state!=='none' ? `<span class="chip quota-credit">${t('크레딧')}</span>` : `<span class="chip quota-skip">${t('건너뜀')}</span>`) : '';
// Reserving a chip slot keeps every bar's right edge aligned (§18.9).
export function quotaCells(q,credits) {
 const windows=q?.connected && q.kind!=='api_key'?q.windows||[]:[];
 const balance=q?.kind==='api_key'?`<small class="quota-balance">${esc(keyCredits(q))}${quotaTracked(q)?' · '+t('관측 {0}',timeTag(q.observed_at)):''}</small>`:'';
 const error=q && quotaTracked(q) && q.error?stale(q.observed_at,quotaName(q.error)):'';
 const lines=windows.map(w=>`<div class="quota-line">${quotaBar(w,`<small class="quota-reset">${timeTag(w.resets_at,Date.now(),resetText(w.resets_at))}</small>`)}<span class="quota-mark">${quotaSkipChip(q,w,credits)}</span></div>`).join('');
 return balance+error+lines||`<small>${t('한도 정보 없음')}</small>`;
}
