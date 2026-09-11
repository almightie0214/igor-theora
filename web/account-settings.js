import { recoveryStore, commandStatus } from './recovery-store.js';
import { AccountSettingsController } from './account-settings-model.js';

const loginStates = { waiting: '로그인 창에서 계속하세요.', verifying: '로그인을 확인하고 있습니다.', activated: '로그인 완료', failed: '로그인하지 못했습니다. 이미 연결된 계정이라면 목록에서 다시 로그인을 선택하세요.', cancelled: '로그인을 취소했습니다. 다시 로그인할 수 있습니다.', timed_out: '로그인 시간이 만료되었습니다. 다시 로그인하세요.', interrupted: '로그인이 중단되었습니다. 계정을 확인한 뒤 다시 로그인하세요.', untracked: '이전 로그인 상태를 확인할 수 없습니다.' };
const accountLabel = a => `OpenAI · ${a.Name || '로그인 계정'}`;
const date = value => value ? new Date(value).toLocaleString() : '확인 불가';

export function mountAccountSettings(shell) {
  const root = shell.slot('global-settings');
  root.classList.add('settings-editor-body');
  root.innerHTML = `<h3>AI 계정</h3>
    <p>OpenAI에 로그인하면 이 프로젝트에서 사용할 모델을 불러옵니다.</p>
    <button type="button" data-account-login disabled>OpenAI 로그인</button>
    <button type="button" data-account-refresh disabled>새로고침</button>
    <p data-account-freshness role="status"></p>
    <label for="account-choice">연결 계정</label><select id="account-choice" disabled></select>
    <p data-account-current role="status"></p>
    <div class="settings-actions"><button type="button" data-account-relogin disabled>다시 로그인</button>
    <button type="button" data-account-connect disabled>이 프로젝트에서 사용</button>
    <button type="button" data-account-observe disabled>모델·사용량 새로고침</button></div>
    <p>로그아웃하면 Theora가 보관한 연결을 해제합니다. 다른 프로젝트에서도 이 계정의 새 호출이 중지됩니다. OpenAI 웹사이트에서는 로그아웃되지 않습니다. 진행 중인 호출과 사용 이력은 보존됩니다.</p>
    <label><input id="account-confirm" type="checkbox">다른 프로젝트에도 연결 해제가 적용됨을 확인했습니다.</label>
    <button type="button" data-account-disconnect disabled>로그아웃</button>
    <p data-account-command role="status"></p><button type="button" data-account-retry hidden>로그아웃 결과 다시 확인</button>
    <p data-account-login-status role="status" aria-live="polite"></p>
    <button type="button" data-account-status disabled>로그인 상태 확인</button><button type="button" data-account-cancel disabled>로그인 취소</button>
    <section><h4>지원 모델</h4><p data-account-observation-status role="status"></p><ul data-account-models></ul></section>
    <section><h4>구독 사용량</h4><p data-account-usage></p><ul data-account-windows></ul></section>
    <p data-account-error role="status"></p>`;
  const find = selector => root.querySelector(selector);
  let model, popup, timer, selectedLogin, recovery, selectedAccount = '';
  const selected = () => model?.accounts.find(a => a.ID === find('#account-choice').value);
  const activeLogin = () => ['waiting', 'verifying'].includes(model?.login?.State);
  function render() {
    if (!model) return;
    const choice = find('#account-choice'), prior = choice.value || selectedAccount;
    const accounts = model.accounts.filter(a => a.Auth !== 'required' || a.Concurrency > 0);
    choice.replaceChildren(new Option('계정을 선택하세요', ''), ...accounts.map(a => new Option(accountLabel(a), a.ID)));
    choice.value = accounts.some(a => a.ID === prior) ? prior : model.login?.Account || accounts[0]?.ID || '';
    if (model.login?.State === 'activated' && selectedLogin !== model.login.ID && accounts.some(a => a.ID === model.login.Account)) { choice.value = model.login.Account; selectedLogin = model.login.ID; }
    if (model.freshness === 'current') selectedAccount = choice.value;
    try { recovery?.write({ selectedAccount }); } catch { model.recoveryError = '선택 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
    const a = selected(), mutable = model.canMutate, ready = a?.Active && a.Auth === 'ready';
    choice.disabled = model.busy;
    find('[data-account-refresh]').disabled = model.busy;
    find('[data-account-login]').disabled = !mutable || activeLogin();
    find('[data-account-relogin]').disabled = !mutable || !a || activeLogin();
    find('[data-account-connect]').disabled = !mutable || !ready || a.Connected;
    find('[data-account-observe]').disabled = !mutable || !ready;
    find('[data-account-disconnect]').disabled = !mutable || !a || a.Auth === 'revoked' || !find('#account-confirm').checked;
    find('[data-account-freshness]').textContent = model.freshness === 'current' ? (model.mutations ? '계정 상태를 확인했습니다.' : '읽기 전용 · 계정 관리 권한이 필요합니다.') : '계정 상태를 확인하려면 새로고침하세요.';
    find('[data-account-current]').textContent = a ? `${accountLabel(a)} · ${ready ? (a.Connected ? '이 프로젝트에서 사용 가능' : '프로젝트 연결 필요') : '다시 로그인 필요'}` : '로그인하여 계정을 연결하세요.';
    find('[data-account-command]').textContent = commandStatus(model, '저장됨 · 로그아웃했습니다. 진행 중이던 호출 결과는 별도로 확인하세요.');
    find('[data-account-retry]').hidden = !model.command.retryable;
    find('[data-account-retry]').disabled = model.busy;
    find('[data-account-login-status]').textContent = loginStates[model.login?.State] || '';
    find('[data-account-status]').disabled = model.busy || !model.login;
    find('[data-account-cancel]').disabled = model.busy || !activeLogin() || !model.mutations;
    find('[data-account-error]').textContent = model.error;
    const o = a && model.observation?.Account === a.ID && model.observation.AccountRevision === a?.Revision ? model.observation : null;
    find('[data-account-observation-status]').textContent = o ? '에이전트 설정에서 지원 모델을 선택하세요.' : '로그인 후 모델을 불러옵니다. 조회에 실패했다면 모델·사용량 새로고침을 누르세요.';
    const list = (selector, values) => find(selector).replaceChildren(...values.map(value => { const li = document.createElement('li'); li.textContent = value; return li; }));
    list('[data-account-models]', o?.Catalog.Models.map(m => m.ID) || []);
    find('[data-account-usage]').textContent = o?.Quota.Windows.length ? `마지막 확인: ${date(o.Quota.ObservedAt)}` : '확인 불가 · 서비스가 구독 사용량을 보고하지 않았거나 아직 조회하지 못했습니다.';
    list('[data-account-windows]', o?.Quota.Windows.map(w => `${w.Duration ? `${w.Duration / 60000000000}분 기간` : "기간 확인 불가"} · ${Number.isFinite(w.UsedPercent) ? `사용 ${w.UsedPercent}% / 잔여 ${Math.max(0, 100 - w.UsedPercent)}%` : "사용·잔여 확인 불가"} · 갱신 ${date(w.ResetAt)}`) || []);
  }
  async function action(fn) { try { await fn(); } catch { model.error = '계정 상태가 변경되었습니다. 새로고침 후 다시 시도하세요.'; render(); } }
  function login(relogin) {
    popup = window.open('about:blank', '_blank');
    if (!popup) { model.error = '로그인 창이 차단되었습니다. 팝업을 허용하고 다시 시도하세요.'; render(); return; }
    popup.opener = null;
    const a = relogin ? selected() : null;
    void action(async () => {
      let navigated = false;
      await model.begin(a?.ID, a?.Revision, url => { popup.location.replace(url); navigated = true; });
      if (!navigated) { popup.close(); return; }
      clearInterval(timer);
      timer = setInterval(async () => {
        if (model.busy) return;
        await model.loginAction('status');
        if (popup.closed && model.login?.State === 'waiting') await model.loginAction('cancel');
        if (!activeLogin()) clearInterval(timer);
      }, 1500);
    });
  }
  find('[data-account-login]').onclick = () => login(false);
  find('[data-account-relogin]').onclick = () => login(true);
  find('[data-account-refresh]').onclick = () => model?.refresh();
  find('#account-choice').onchange = () => { find('#account-confirm').checked = false; render(); };
  find('#account-confirm').onchange = render;
  find('[data-account-connect]').onclick = () => action(() => model.connect(selected().ID));
  find('[data-account-observe]').onclick = () => action(() => model.observe(selected().ID));
  find('[data-account-disconnect]').onclick = () => action(() => model.submit('disconnect', { Account: selected().ID, Revision: selected().Revision }));
  find('[data-account-retry]').onclick = () => model?.retry();
  find('[data-account-status]').onclick = () => model?.loginAction('status');
  find('[data-account-cancel]').onclick = () => model?.loginAction('cancel');
  return { refresh: () => model?.refresh(), connect(project, api) { if (!model) { model = new AccountSettingsController(project, api, render); recovery = recoveryStore('account-selection', project); try { selectedAccount = recovery.read()?.selectedAccount || ''; } catch {} } else { model.api = api; void model.refresh(); } render(); } };
}
