export function retroStartDialog(id) {
 const body='<label for="retro-start-model">모델</label><select id="retro-start-model"><option value="">모델 선택</option></select><p>추론</p><div id="retro-start-effort"></div><p id="retro-start-note" role="status"></p><p id="retro-start-error" class="error-text" role="alert"></p>';
 return '<form id="retro-start-form" class="dialog-form">'+dialogShell({title:'설계 상담 시작',note:`retro 카드 ${id}를 상담할 모델과 추론을 고릅니다.`,body,confirm:'설계 시작',cancelAction:'retro-start-cancel',confirmAction:'retro-start-submit'})+'</form>';
}
export function retroStartModels(settings,current) {
 const selected=current.provider?current.provider+':'+current.model:'';
 const choices=new Set([...(settings.models_shown||[]),...(selected?[selected]:[])]);
 return '<option value="">모델 선택</option>'+providerIDs().map(provider=>{
  const keys=[...choices].filter(key=>key.startsWith(provider+':'));
  return keys.length?`<optgroup label="${esc(providerName(provider))}">${keys.map(key=>`<option value="${esc(key)}" ${key===selected?'selected':''}>${esc(key.slice(provider.length+1))}</option>`).join('')}</optgroup>`:'';
 }).join('');
}
export function telegramState(t) {
 return `<p>연결된 chat: ${esc(t.chat_title||'없음')}</p><p>연결 대기: ${esc(t.pending?.chat_title||'없음')}</p>${actionButton('이 chat 연결','telegram-bind',t.pending?'':'disabled')}${actionButton('테스트 메시지','telegram-test',t.chat_title?'':'disabled')}${actionButton('연결 해제','telegram-unbind',t.configured?'':'disabled')}<p class="warning">${esc(t.error)}</p>`;
}
export function accountRow(a,credits={},portalLogins={}) {
 const attrs=`data-provider="${esc(a.provider)}" data-account="${esc(a.key)}"`;
 const tokenAt=String(a.expires_at??'');
 const tokenPast=tokenAt && !tokenAt.startsWith('0001') && Date.parse(tokenAt)<Date.now();
 const tokenText=a.kind==='api_key'?'':tokenPast?`토큰 만료됨 · 다음 사용 때 갱신 (${stamp(a.expires_at)})`:`토큰 만료 ${stamp(a.expires_at)}`;
 const portal=Object.hasOwn(a,'portal'), login=portalLogins[a.key];
 const portalButton=portal?actionButton(login?.pending?'브라우저에서 로그인 중…':a.portal?'다시 로그인':'포털 로그인','provider-portal',attrs+(login?.pending?' disabled':'')):'';
 return `<tr ${attrs} tabindex="0" aria-roledescription="드래그로 순서 변경 · Alt+위/아래"><td data-col="account" data-sort-value="${esc(a.rank+'. '+(a.name||'계정 '+a.rank))}" title="${esc([a.account_id,tokenText].filter(Boolean).join(' · '))}">${orderHandle()}<strong data-user>${a.rank}. ${esc(a.name||'계정 '+a.rank)}</strong>${accountBadge(a)}${a.kind==='api_key'?'<span class="chip">API 키</span>':''}${!a.connected?'<small>연결 안 됨</small>':''}<p class="error-text">${esc(a.error)}</p>${portal && login?.error?`<p class="error-text" role="alert">${esc(login.error)}</p>`:''}</td><td data-col="usage" class="quota-use"></td><td data-col="detail" class="account-detail">${accountDetail(a)}</td><td data-col="accountActions" class="account-actions">${portalButton}${a.kind==='api_key'?'':`<button type="button" class="small-label credit-toggle" data-credits="${esc(a.key)}" aria-pressed="${!!credits[a.key]}">한도 뒤 크레딧</button><small class="save-status" data-save="credits:${esc(a.key)}" role="status"></small><p class="model-error"></p>`}${actionButton(a.kind==='api_key'?'키 삭제':'연결 해제','provider-disconnect',attrs+' data-name="'+esc(a.name||'계정 '+a.rank)+'" data-kind="'+esc(a.kind)+'" class="btn-danger"')}</td></tr>`;
}
export function accountDetail(a) {
 const expired=Date.parse(a.subscription_until)<=Date.now();
 const credit=a.kind==='api_key'?'':a.credits!=null && String(a.credits).trim()!==''?`크레딧 ${a.credits}`:a.credit_state==='usable'?'크레딧 있음':'';
 return (a.plan?`<p>플랜 ${esc(a.plan)}</p>`:'')+(a.subscription_until?`<p class="${expired?'warning':''}">구독 만료 ${timeTag(a.subscription_until)}</p>`:'')+(credit?`<p>${esc(credit)}</p>`:'');
}
export function accountDialog() {
 const choices=providers().map(p=>(p.login?actionButton(p.name+' 로그인','provider-connect',`data-provider="${p.id}"`):'')+(p.key?actionButton(p.name+' API 키','provider-key-open',`data-provider="${p.id}"`):'')).join('');
 return `<h2>계정 추가</h2><p class="dialog-note">공급자에 로그인하거나 API 키를 저장합니다.</p><div class="dialog-body"><div id="account-choices">${choices}</div><div id="claude-key-form" hidden><label>API 키<input id="claude-key-input" type="password" autocomplete="off"></label><div id="key-workspace"><label>워크스페이스 ID (선택)<input id="claude-workspace-input" type="text" autocomplete="off" placeholder="wrkspc_…"></label><p>조직 범위 키는 Claude Console의 Workspaces에서 ID를 복사하세요. 특정 워크스페이스에 속한 키는 비워 둡니다.</p></div></div></div><div class="dialog-actions"><button type="button" data-action="account-cancel">취소</button><button type="button" class="btn-accent" data-action="provider-key" hidden>저장</button></div>`;
}
export function accountGroups(data) {
 const groups=providers().map(p=>p.id).map(provider=>{
  const accounts=data.accounts.filter(a=>a.provider===provider);
  const error=data.login_error?.provider===provider?data.login_error:null;
  if(!accounts.length && !error)return '';
  return `<tbody data-provider="${provider}"><tr class="provider-group group"><td colspan="4"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><span class="count">${accounts.length}</span></td></tr>${error?`<tr class="provider-error"><td colspan="4" class="error-text" role="alert">${esc(error.message)} · ${timeTag(error.at)}</td></tr>`:''}${accounts.map(a=>accountRow(a,data.credits,data.portal_logins)).join('')}</tbody>`;
 }).join('');
 return '<div class="row account-tools">'+actionButton('계정 정보 새로고침','accounts-refresh')+actionButton('계정 추가','account-add','class="btn-accent"')+'</div>'+tableFrame('accounts','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
}
// The API never returns the key itself (§18.9).
export function judgeKeyCard(j) {
 return `<div class="settings-section" id="judge-key"><div class="row"><h2>Jev (TypeSafe)</h2><button type="button" class="icon-btn" aria-label="Jev 사용" data-tip="Jev 사용" data-judge-enabled aria-pressed="${!!j?.enabled}">${icons.power}</button><small class="save-status" data-save="judge" role="status"></small></div><p class="model-error"></p><p>판정 모델 API 키를 확인한 뒤 저장합니다. 켜기·끄기와 키 저장·삭제는 실행 중인 엔진에 바로 적용되며, 꺼져 있거나 키가 없으면 Jev 없이 진행합니다.</p><label>API 키<input id="judge-key-input" type="password" autocomplete="off" placeholder="API key"></label><div class="key-actions"><button type="button" data-action="key-cancel" data-input="judge-key-input">취소</button><button type="button" data-action="judge-key">저장</button></div>${actionButton('키 삭제','judge-delete',j?.key?'':'disabled')}<p>키 ${j?.key?'있음':'없음'} · <a href="${esc(j?.url||'')}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a></p></div>`;
}
export function budgetCard(budget) {
 if (!budget || budget.error) return `<div class="settings-section budget-card"><h2>코드 예산</h2><p class="error-text">${esc(budget?.error||'예산 정보를 읽지 못했습니다.')}</p></div>`;
 const items=[['core_lines','core 합계 줄'],['core_package_lines','최대 core 패키지 줄'],['cmd_theora_lines','cmd/theora 줄'],['core_packages','core 패키지 수'],['sqlite_tables','SQLite 테이블 수']];
 const rows=items.map(([key,title])=>{const limit=budget.limits[key], measured=budget.measured[key], rate=100*measured/limit;return `<tr class="${rate>=90?'warning':''}"><td data-col="item">${title}</td>${numericCell('limit',limit)}${numericCell('measured',measured)}${numericCell('rate',rate,rate.toFixed(1)+'%')}</tr>`;}).join('');
 return `<div class="settings-section budget-card"><h2>코드 예산</h2><p class="mono">${esc(budget.root)}</p>${tableFrame('budget','',rows,{arrow:icons.down})}<small>보기 전용 · 상한은 저장소의 theora.budget.json에서 Goal을 거쳐 바뀝니다.</small></div>`;
}
export function retroStatus(retro) {
 if(!retro)return '';
 const last=retro.last;
 return `<p>${retro.configured?'역할 설정됨':'역할 미설정'} · 다음 실행 예정: ${retro.next?timeTag(retro.next):'없음'}</p>${last?`<p>지난 run ${esc(last.id)} · ${timeTag(last.finished_at)} · ${esc(last.trigger)} · ${esc(statusName(last.status))} · 카드 ${esc(last.cards)}개${last.failure?' · '+esc(last.failure):''}</p>`:'<p>지난 실행 없음</p>'}${retro.running?'<p>실행 중</p>':''}`;
}
export function retroCard(retro) {
 if(!retro)return '';
 return `<div class="settings-section" id="retro-card"><h2>자가개선</h2><p>빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.</p><label>빈도<select data-retro="every">${['off','12h','1d','3d','7d'].map(value=>`<option value="${value}" ${retro.every===value?'selected':''}>${value}</option>`).join('')}</select></label><label>시각<input type="time" data-retro="at" value="${esc(retro.at)}" required></label><small class="save-status" data-save="retro" role="status"></small><p class="model-error" role="alert"></p><div id="retro-status">${retroStatus(retro)}</div>${actionButton('지금 한 번 실행','retro-run')}</div>`;
}
