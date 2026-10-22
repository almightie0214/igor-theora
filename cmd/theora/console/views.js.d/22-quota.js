// ponytail: reset time sits on the window's label row; one line per window plus the bar.
const quotaReset=(at,now)=>`<small class="quota-reset-time">${!dateAt(at)||Date.parse(at)<=now?'갱신 대기':timeTag(at,now)}</small>`;
export function quotaWindows(q,now=Date.now()) {
 if(q.kind==='api_key')return `<small>${esc(keyCredits(q))}</small>`;
 return (q.windows||[]).map(w=>`<div class="quota-window ${quotaTone(w)}"><div class="row"><span class="chip quota-label" tabindex="0" data-tip="${esc(w.label)}">${esc(w.label)}</span>${quotaReset(w.resets_at,now)}<strong>${Math.round(w.used_percent)}%</strong></div><progress max="100" value="${w.used_percent}"></progress></div>`).join('') || '<small>한도 정보 없음</small>';
}
export function accountBadge(a) {
 const text=a.state==='active'?'사용 중':a.state==='exhausted'?(a.reason?.startsWith('credit:')?'크레딧 소진':'한도 소진'):a.state==='rejected'?'거부됨':'대기';
 return `<span class="badge ${a.state==='exhausted'||a.state==='rejected'?'warning':''}">${esc(text)}${a.state==='rejected'&&a.reason?' · <span data-user>'+esc(a.reason.split('\n')[0])+'</span>':''}${a.state==='exhausted'&&a.until?' · '+timeTag(a.until)+'까지':''}</span>`;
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
 return Number.isFinite(number)?Math.trunc(number).toLocaleString('en-US'):String(value);
}
export function quotaDetails(q,selected) {
 const issue=['exhausted','rejected'].includes(q.state)?accountBadge({...q,reason:quotaName(q.reason)}):'';
 return `<div class="quota-account ${q.key===selected?'selected':''}" data-quota="${esc(q.key)}" tabindex="0" role="button" aria-pressed="${q.key===selected}"><span class="quota-head"><strong class="quota-name">${q.rank}. ${esc(quotaName(q.name,q.key)||'계정 '+q.rank)}</strong>${quotaTracked(q)?`<small class="quota-observed">관측 ${timeTag(q.observed_at)}</small>`:''}</span>${issue}${!q.connected?'<small class="warning">연결 안 됨 · <a href="/settings/accounts">계정 연결 설정</a></small>':''}${q.kind==='api_key'?'':`<small class="quota-meta">${esc(quotaName(q.plan)||'플랜 —')}${q.provider==='codex'?' · credits '+esc(quotaCredits(q.credits)):''}</small>`}${quotaWindows(q)}${quotaTracked(q)&&q.error?stale(q.observed_at,quotaName(q.error)):''}</div>`;
}
let source = () => [];
export const setProviderSource = fn => { source = fn; };
export const providers = () => source();
export const providerIDs = () => providers().filter(p => p.connected).map(p => p.id);
const quotaTracked = q => q.tracked !== false;
export const quotaQueryable = q => q.connected && quotaTracked(q);
export const keyCredits = q => q.credits!=null && String(q.credits).trim()!=='' ? '잔액 '+q.credits : 'API 크레딧';
export const providerName = id => providers().find(p => p.id === id)?.name || id;
const quotaTone = w => w.used_percent>=80 || w.severity && w.severity!=='normal' ? 'warning':'';
// quotaSkipChip marks a judged window at 100% or more (§8.5): skipped, or
// kept by credits when the account allows them and credits are not known absent.
const quotaSkipChip = (q,w,credits) => w.used_percent>=100 && Date.parse(w.resets_at)>Date.now() ? (credits?.[q.key] && q.credit_state!=='none' ? '<span class="chip quota-credit">크레딧</span>' : '<span class="chip quota-skip">건너뜀</span>') : '';
// Five fixed cells per window line keep every bar on the same start and end (§18.9).
export function quotaCells(q,credits) {
 const windows=q?.connected && q.kind!=='api_key'?q.windows||[]:[];
 const balance=q?.kind==='api_key'?`<small class="quota-balance">${esc(keyCredits(q))}${quotaTracked(q)?` · 관측 ${timeTag(q.observed_at)}`:''}</small>`:'';
 const error=q && quotaTracked(q) && q.error?stale(q.observed_at,quotaName(q.error)):'';
 const lines=windows.map(w=>`<div class="quota-line ${quotaTone(w)}"><span class="chip quota-label" tabindex="0" data-tip="${esc(w.label)}">${esc(w.label)}</span><progress max="100" value="${w.used_percent}"></progress><strong>${Math.round(w.used_percent)}%</strong><small class="quota-reset">${timeTag(w.resets_at,Date.now(),resetText(w.resets_at))}</small><span class="quota-mark">${quotaSkipChip(q,w,credits)}</span></div>`).join('');
 return balance+error+lines||'<small>한도 정보 없음</small>';
}
