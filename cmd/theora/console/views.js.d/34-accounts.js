export function retroStartDialog(id) {
 const body=`<label for="retro-start-model">${t('모델')}</label><select id="retro-start-model"><option value="">${t('모델 선택')}</option></select><p>${t('추론')}</p><div id="retro-start-effort"></div><p id="retro-start-note" role="status"></p><p id="retro-start-error" class="error-text" role="alert"></p>`;
 return '<form id="retro-start-form" class="dialog-form">'+dialogShell({title:t('설계 상담 시작'),note:t('회고 카드 {0}를 상담할 모델과 추론을 고릅니다.',id),body,confirm:t('설계 시작'),cancelAction:'retro-start-cancel',confirmAction:'retro-start-submit'})+'</form>';
}
export function retroStartModels(settings,current) {
 const selected=current.provider?current.provider+':'+current.model:'';
 const choices=new Set([...(settings.models_shown||[]),...(selected?[selected]:[])]);
 return `<option value="">${t('모델 선택')}</option>`+providerIDs().map(provider=>{
  const keys=[...choices].filter(key=>key.startsWith(provider+':'));
  return keys.length?`<optgroup label="${esc(providerName(provider))}">${keys.map(key=>`<option value="${esc(key)}" ${key===selected?'selected':''}>${esc(key.slice(provider.length+1))}</option>`).join('')}</optgroup>`:'';
 }).join('');
}
export function accountRow(a,credits={},portalLogins={}) {
 const attrs=`data-provider="${esc(a.provider)}" data-account="${esc(a.key)}"`;
 const tokenAt=String(a.expires_at??'');
 const tokenPast=tokenAt && !tokenAt.startsWith('0001') && Date.parse(tokenAt)<Date.now();
 const tokenText=a.kind==='api_key'?'':tokenPast?t('토큰 만료됨 · 다음 사용 때 갱신 ({0})',stamp(a.expires_at)):t('토큰 만료 {0}',stamp(a.expires_at));
 const portal=Object.hasOwn(a,'portal'), login=portalLogins[a.key];
 const loginButton=a.kind!=='api_key'?actionButton(t('다시 로그인'),'provider-connect',attrs):portal?actionButton(login?.pending?t('브라우저에서 로그인 중…'):a.portal?t('다시 로그인'):t('포털 로그인'),'provider-portal',attrs+(login?.pending?' disabled':'')):'';
 return `<tr ${attrs} tabindex="0" aria-roledescription="${t('드래그로 순서 변경 · Alt+위/아래')}"><td data-col="account" data-sort-value="${esc(a.rank+'. '+(a.name||t('계정 {0}',a.rank)))}" title="${esc([a.account_id,tokenText].filter(Boolean).join(' · '))}"><span class="account-identity">${orderHandle()}${settingsRead(`<strong data-user>${a.rank}. ${esc(a.name||t('계정 {0}',a.rank))}</strong>`)}${accountBadge(a)}${!a.connected?`<small>${t('연결 안 됨')}</small>`:''}</span><p class="error-text">${esc(a.error)}</p>${portal && login?.error?`<p class="error-text" role="alert">${esc(login.error)}</p>`:''}</td><td data-col="usage" class="quota-use"></td><td data-col="detail" class="account-detail">${accountDetail(a)}</td><td data-col="accountActions" class="account-actions"><div class="account-action-group"><span class="account-buttons">${loginButton}${a.kind==='api_key'?'':`<button type="button" class="small-label credit-toggle" data-credits="${esc(a.key)}" aria-pressed="${!!credits[a.key]}">${t('한도 뒤 크레딧')}</button>`}${actionButton(t('연결 해제'),'provider-disconnect',attrs+' data-name="'+esc(a.name||t('계정 {0}',a.rank))+'" class="btn-danger"')}</span><small class="save-status" data-save="credits:${esc(a.key)}" role="status"></small><p class="model-error"></p></div></td></tr>`;
}
export function accountDetail(a) {
 const expired=Date.parse(a.subscription_until)<=Date.now();
 const credit=a.kind==='api_key'?'':a.credits!=null && String(a.credits).trim()!==''?t('크레딧 {0}',quotaCredits(a.credits)):a.credit_state==='usable'?t('크레딧 있음'):'';
 return (a.plan?`<p>${t('플랜 {0}',esc(a.plan))}</p>`:'')+(a.subscription_until?`<p class="${expired?'warning':''}">${t('구독 만료 {0}',timeTag(a.subscription_until))}</p>`:'')+(credit?`<p>${esc(credit)}</p>`:'');
}
export function accountDialog() {
 const choices=providers().filter(p=>!p.cli).map(p=>`<div class="account-provider"><i class="dot provider-${esc(p.id)}"></i><strong>${esc(p.name)}</strong>${p.login?actionButton(t('구독'),'provider-connect',`type="button" data-provider="${esc(p.id)}" aria-label="${esc(t('{0} 로그인',p.name))}"`):''}${p.key?actionButton(t('API'),'provider-key-open',`type="button" data-provider="${esc(p.id)}" aria-label="${esc(t('{0} API 키',p.name))}"`):''}</div>`).join('');
 return `<form id="account-form" class="dialog-form"><div class="account-heading"><button type="button" class="icon-btn" data-action="account-key-back" aria-label="${t('뒤로')}" data-tip="${t('뒤로')}" hidden>${icons.reply}</button><h2 id="account-title">${t('계정 추가')}</h2></div><p class="dialog-note">${t('공급자에 로그인하거나 API 키를 저장합니다.')}</p><div class="dialog-body"><div id="account-choices">${choices}</div><div id="claude-key-form" hidden><label for="claude-key-input">${t('API 키')}</label><div class="account-key-row"><input id="claude-key-input" type="password" autocomplete="off"><button type="button" class="icon-btn" data-action="account-key-visibility" aria-label="${t('API 키 보기')}" data-tip="${t('API 키 보기')}" aria-pressed="false">${icons.eye}</button></div><p id="account-key-error" class="error-text" role="alert"></p><div id="key-workspace"><label for="claude-workspace-input">${t('워크스페이스 ID (선택)')}</label><input id="claude-workspace-input" type="text" autocomplete="off" placeholder="wrkspc_…"><p id="account-workspace-error" class="error-text" role="alert"></p><p>${t('조직 범위 키는 Claude Console의 Workspaces에서 ID를 복사하세요. 특정 워크스페이스에 속한 키는 비워 둡니다.')}</p></div></div></div><div class="dialog-actions"><button type="button" data-action="account-cancel">${t('취소')}</button><button type="button" class="btn-accent" data-action="provider-key" hidden>${t('저장')}</button></div></form>`;
}
function accountGroup(p,meta,rows='') {
 const id=esc(p.id);
 return `<tbody data-provider="${id}"><tr class="provider-group group"><td colspan="4"><i class="dot provider-${id}"></i><strong>${esc(p.name||p.id)}</strong>${meta}</td></tr>${rows}</tbody>`;
}
function cliAccountStatus(p) {
 const status=p.connected?badge('done',t('연결됨')):badge('pending',t('연결 안 됨'));
 const note=p.connected?t('터미널에서 {0}를 실행해 로그인할 수 있습니다.',p.command):t('CLI를 설치하고 PATH에 추가한 뒤 터미널에서 {0}를 실행해 로그인하세요.',p.command);
 return `<span class="account-cli">${status}<span class="account-cli-note">${esc(note)}</span></span>`;
}
export function accountGroups(data) {
 const groups=providers().map(p=>{
  if(p.cli)return accountGroup(p,cliAccountStatus(p));
  const accounts=data.accounts.filter(a=>a.provider===p.id);
  const error=data.login_error?.provider===p.id?data.login_error:null;
  if(!accounts.length && !error)return '';
  const problem=error?`<tr class="provider-error"><td colspan="4" class="error-text" role="alert">${esc(error.message)} · ${timeTag(error.at)}</td></tr>`:'';
  return accountGroup(p,`<span class="count">${accounts.length}</span>`,problem+accounts.map(a=>accountRow(a,data.credits,data.portal_logins)).join(''));
 }).join('');
 return '<div class="row account-tools">'+actionButton(t('계정 정보 새로고침'),'accounts-refresh')+actionButton(t('계정 추가'),'account-add','class="btn-accent"')+'</div>'+tableFrame('accounts','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
}
// The API never returns the key itself (§18.9).
export function judgeKeyCard(j={},retrieval={method:'decision'}) {
 const mode=j.mode||'jev';
 return `<div class="settings-section" id="judge-key"><div class="row"><h2>${t('판정')}</h2><button type="button" class="icon-btn" aria-label="${t('판정 사용')}" data-tip="${t('판정 사용')}" data-judge-enabled aria-pressed="${!!j.enabled}">${icons.power}</button><small class="save-status" data-save="judge" role="status"></small></div><p class="model-error" role="alert"></p><div id="judge-state">${judgeState(j)}</div><p>${t('사용 안 함은 켜기·끄기로 바꿉니다. 다시 켜면 저장된 방식을 씁니다.')}</p><div id="judge-settings" class="settings-section"><label for="judge-mode">${t('판정 방식')}</label><select id="judge-mode">${[['jev','Jev (TypeSafe)'],['local',t('로컬 서버')],['chat',t('채팅 모델')],['google','Google Decision']].map(([id,name])=>`<option value="${id}" ${mode===id?'selected':''}>${esc(name)}</option>`).join('')}</select><div data-judge-mode="local" ${mode==='local'?'':'hidden'}><label for="judge-url">${t('서버 주소')}</label><input id="judge-url" type="url" value="${esc(j.url||'')}"><label for="judge-model">${t('모델 이름')}</label><input id="judge-model" value="${esc(mode==='local'?j.model:'')}"><p>${t('입력이 길면 서버가 자를 수 있음(Laya 512~1,024 토큰)')}</p></div><div data-judge-mode="chat" ${mode==='chat'?'':'hidden'}><label for="judge-chat-model">${t('채팅 모델')}</label><select id="judge-chat-model" data-current="${esc(mode==='chat'?j.provider+':'+j.model:'')}">${judgeModels(null,[],mode==='chat'?j.provider+':'+j.model:'')}</select><p id="judge-model-note" role="status"></p></div><div class="key-actions">${actionButton(t('취소'),'judge-settings-cancel')}${actionButton(t('저장'),'judge-settings-save')}</div><small class="save-status" data-save="judge-settings" role="status"></small><p class="model-error" role="alert"></p></div><div data-judge-mode="jev" ${mode==='jev'?'':'hidden'}><div class="settings-section" id="judge-cap"><label for="judge-monthly-cap">${t('월 상한 (USD)')}</label><input id="judge-monthly-cap" type="number" min="0" step="any" required value="${esc(j.monthly_usd_cap??5)}" aria-describedby="judge-cap-note"><p id="judge-cap-note">${t('PC 전체 · UTC 월 · 추정 비용입니다. 기본 $5이며 0은 무제한입니다. 다음 판정 호출부터 적용됩니다.')}</p><small class="save-status" data-save="judge-cap" role="status"></small><p class="model-error" role="alert"></p></div><label>${t('API 키')}<input id="judge-key-input" type="password" autocomplete="off" placeholder="API key" aria-describedby="judge-key-error" aria-errormessage="judge-key-error"></label><p id="judge-key-error" class="model-error" role="alert"></p><div class="key-actions"><button type="button" data-action="key-cancel" data-input="judge-key-input">${t('취소')}</button><button type="button" data-action="judge-key">${t('저장')}</button></div><div id="judge-key-status">${judgeKeyStatus(j,'typesafe')}</div></div><div class="settings-section" id="google-key"><h2>${t('Google API 키')}</h2><label for="google-key-input">${t('Google API 키')}</label><input id="google-key-input" type="password" autocomplete="off" aria-describedby="google-key-note google-key-error" aria-errormessage="google-key-error"><p id="google-key-error" class="model-error" role="alert"></p><div class="key-actions"><button type="button" data-action="key-cancel" data-input="google-key-input">${t('취소')}</button><button type="button" data-action="judge-key" data-service="google" data-input="google-key-input">${t('저장')}</button></div><div id="google-key-status">${judgeKeyStatus(j,'google')}</div><p id="google-key-note">${t('무료 등급에서는 보낸 내용을 Google이 제품 개선에 사용할 수 있습니다.')}</p></div></div>`+retrievalCard(retrieval,j);
}
export function retrievalCard(r,j) {
 const embedding=r.method==='embedding',provider=r.provider||'gemini';
 return `<div class="settings-section" id="retrieval-settings"><h2>${t('검색')}</h2><label for="retrieval-method">${t('검색 방식')}</label><select id="retrieval-method"><option value="decision" ${embedding?'':'selected'}>${t('판정기')}</option><option value="embedding" ${embedding?'selected':''}>embedding</option></select><div id="retrieval-embedding" ${embedding?'':'hidden'}><label for="retrieval-provider">${t('Embedding 공급자')}</label><select id="retrieval-provider"><option value="gemini" ${provider==='gemini'?'selected':''}>Gemini</option><option value="local" ${provider==='local'?'selected':''}>${t('로컬 Ollama')}</option></select><label for="retrieval-model">${t('모델 이름')}</label><input id="retrieval-model" value="${esc(r.model||(provider==='gemini'?'gemini-embedding-001':''))}" aria-describedby="retrieval-error"><div id="retrieval-local" ${provider==='local'?'':'hidden'}><label for="retrieval-url">${t('서버 주소')}</label><input id="retrieval-url" type="url" value="${esc(r.url||'')}" aria-describedby="retrieval-error"></div><p id="retrieval-google-key" role="status" ${provider==='gemini'?'':'hidden'}>${j.google_key?t('키 있음'):t('키 없음')}</p></div><div class="key-actions">${actionButton(t('취소'),'retrieval-cancel')}${actionButton(t('저장'),'retrieval-save')}</div><small class="save-status" data-save="retrieval" role="status"></small><p id="retrieval-error" class="model-error" role="alert"></p></div>`;
}
export function judgeKeyStatus(j,service) {
 const google=service==='google',hasKey=google?j.google_key:j.key;
 const attrs=google?'data-service="google" data-name="'+esc(t('Google API 키'))+'" ':'';
 const url=(google?j.google_console_url:j.console_url)||'',link=google?t('Google AI Studio 키 발급'):t('TypeSafe 콘솔');
 return actionButton(t('키 삭제'),'judge-delete',attrs+(hasKey?'':'disabled'))+`<p role="status">${hasKey?t('키 있음'):t('키 없음')} · <a href="${esc(url)}" target="_blank" rel="noopener noreferrer">${link}</a></p>`;
}
export function judgeState(j) {
 const status=!j.enabled?t('꺼짐'):j.ready?t('사용 중'):j.mode==='chat'?t('계정 없음'):t('키 없음');
 return `<p role="status">${esc(status)}</p>${j.unused?.length?`<p>${t('판정을 쓰지 않는 기능')}</p><ul>${j.unused.map(id=>{const message='judge.unused.'+id;return `<li data-judge-unused="${esc(id)}">${esc(t(message))}</li>`;}).join('')}</ul>`:''}`;
}
export function judgeModels(models,accounts,current) {
 const connected=providerIDs().filter(p=>!isCLIProvider(p)&&accounts.some(a=>a.provider===p&&a.connected));
 const available=connected.flatMap(p=>(models?.[p]||[]).filter(m=>m.listed!==false).map(m=>p+':'+m.id));
 const saved=current&&!isCLIProvider(current.split(':',1)[0])&&!available.includes(current)?`<option value="${esc(current)}" selected disabled>${esc(current)}</option>`:'';
 return `<option value="">${t('모델 선택')}</option>`+saved+connected.map(p=>`<optgroup label="${esc(providerName(p))}">${(models?.[p]||[]).filter(m=>m.listed!==false).map(m=>{const key=p+':'+m.id;return `<option value="${esc(key)}" ${key===current?'selected':''}>${esc(m.id)}</option>`;}).join('')}</optgroup>`).join('');
}
export function retroStatus(retro) {
 if(!retro)return '';
 const last=retro.last;
 return `<p>${retro.configured?t('역할 설정됨'):t('역할 미설정')} · ${t('다음 실행 예정: {0}',retro.next?timeTag(retro.next):t('없음'))}</p>${last?`<p>${t('지난 run {0}',esc(last.id))} · ${timeTag(last.finished_at)} · ${esc(last.trigger)} · ${esc(statusName(last.status))} · ${t('카드 {0}개',esc(last.cards))}${last.failure?' · '+esc(last.failure):''}</p>`:`<p>${t('지난 실행 없음')}</p>`}${retro.running?`<p>${t('실행 중')}</p>`:''}`;
}
export function retroCard(retro) {
 if(!retro)return '';
 return `<div class="settings-section" id="retro-card"><h2>${t('자가개선')}</h2><p>${t('빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.')}</p><label>${t('빈도')}<select data-retro="every">${['off','12h','1d','3d','7d'].map(value=>`<option value="${value}" ${retro.every===value?'selected':''}>${value}</option>`).join('')}</select></label><label>${t('시각')}<input type="time" data-retro="at" value="${esc(retro.at)}" required></label><small class="save-status" data-save="retro" role="status"></small><p class="model-error" role="alert"></p><div id="retro-status">${retroStatus(retro)}</div>${actionButton(t('지금 한 번 실행'),'retro-run')}</div>`;
}
