import { icon } from './lucide.js';

const element = (tag, text, className) => { const node = document.createElement(tag); if (text !== undefined) node.textContent = text; if (className) node.className = className; return node; };
export function accountTime(value) {
  const date = value ? new Date(value) : null;
  return date && Number.isFinite(date.getTime()) && date.getFullYear() > 1 ? date.toLocaleString('ko-KR', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '미확인';
}
export function quotaWindowText(window, now = Date.now()) {
  const reset = Date.parse(window.ResetAt), observed = Number(window.UsedPercent);
  const expired = Number.isFinite(reset) && new Date(reset).getFullYear() > 1 && reset <= now;
  const known = window.UsedPercent != null && Number.isFinite(observed) && observed >= 0 && observed <= 100;
  const duration = Number(window.Duration) / 3.6e12;
  const label = duration > 0 ? duration >= 24 ? `${Math.round(duration / 24)}일` : `${Number(duration.toFixed(1))}시간` : window.Name || '사용량';
  return `${label} · ${known ? `사용 ${observed}%${expired ? ' (이전 기록)' : ''}` : '사용량 미확인'} · 초기화 ${accountTime(window.ResetAt)}`;
}

// Automatic refreshes read stored observations only. The explicit button also
// refreshes provider observations; neither path changes account selection or roles.
export function mountAccountSummary(shell) {
  const root = shell.slot('account-summary');
  root.innerHTML = `<header><h2>AI 계정</h2><button type="button" class="iconbutton" data-summary-refresh title="모델·사용량 새로고침" aria-label="모델·사용량 새로고침" disabled>${icon('rotate-cw')}</button></header>
    <p class="muted" data-summary-status role="status">프로젝트 연결 후 확인할 수 있습니다.</p><div data-summary-accounts></div>
    <button type="button" class="account-manage" data-summary-manage>계정 관리${icon('chevron-right')}</button>`;
  const find = selector => root.querySelector(selector);
  let project, api, busy = false, generation = 0, timer, signature = '';
  const opened = new Set();
  find('[data-summary-manage]').onclick = () => { shell.navigate('settings'); shell.settings('accounts'); };
  find('[data-summary-refresh]').onclick = () => refresh(true);
  function render(accounts) {
    const ready = accounts.filter(account => account.Active === true && account.Auth === 'ready');
    find('[data-summary-status]').textContent = ready.length ? `연결 계정 ${ready.length}개` : '사용할 수 있는 연결 계정이 없습니다.';
    const next = JSON.stringify(ready.map(account => [account, (account.Usage?.Windows || []).map(window => quotaWindowText(window))]));
    if (next === signature) return;
    signature = next;
    const focusedAccount = document.activeElement.closest?.('[data-account-id]')?.dataset.accountId;
    find('[data-summary-accounts]').replaceChildren(...ready.map(account => {
      const details = element('details', undefined, 'account-mini'); details.open = opened.has(account.ID); details.dataset.accountId = account.ID;
      const heading = element('summary');
      const provider = account.Provider === 'openai' ? 'OpenAI' : account.Provider || 'Provider 미확인';
      heading.append(element('strong', `${provider} · ${account.Name || account.ID}`));
      const windows = account.Usage?.Windows || [];
      const first = windows[0];
      heading.append(element('small', first ? quotaWindowText(first) : '사용량 미확인'));
      details.append(heading, element('p', `ID · ${account.ID}`, 'account-id'));
      for (const window of windows) details.append(element('p', quotaWindowText(window), 'account-window'));
      details.append(element('p', `마지막 확인 · ${accountTime(account.Usage?.ObservedAt)}`, 'muted'));
      if (!windows.length) details.append(element('p', '계정 관리에서 모델·사용량을 새로고침하세요.', 'muted'));
      details.addEventListener('toggle', () => { if (details.isConnected) { if (details.open) opened.add(account.ID); else opened.delete(account.ID); } });
      return details;
    }));
    if (focusedAccount) [...root.querySelectorAll('[data-account-id]')].find(node => node.dataset.accountId === focusedAccount)?.querySelector('summary')?.focus({ preventScroll: true });
  }
  async function refresh(observe = false) {
    if (!api || busy || document.hidden) return;
    const request = ++generation; busy = true; find('[data-summary-refresh]').disabled = true;
    try {
      let result = await api('/api/studio/accounts/query', { Project: project });
      if (request !== generation) return;
      if (result?.Project !== project || !Array.isArray(result.Accounts)) throw Error('identity');
      if (observe) {
        const observations = await Promise.allSettled(result.Accounts.filter(account => account.Active === true && account.Auth === 'ready').map(account => api('/api/studio/accounts/observe', { Project: project, Account: account.ID })));
        if (request !== generation) return;
        result = await api('/api/studio/accounts/query', { Project: project });
        if (request !== generation) return;
        if (result?.Project !== project || !Array.isArray(result.Accounts)) throw Error('identity');
        render(result.Accounts);
        if (observations.some(item => item.status === 'rejected')) find('[data-summary-status]').textContent = '일부 계정의 모델·사용량을 갱신하지 못했습니다.';
        return;
      }
      render(result.Accounts);
    } catch (error) {
      if (request !== generation) return;
      signature = ''; find('[data-summary-accounts]').replaceChildren();
      find('[data-summary-status]').textContent = error.status === 403 ? '계정 조회 권한이 필요합니다.' : '계정 상태를 확인하지 못했습니다. 다시 조회하세요.';
    } finally { if (request === generation) { busy = false; find('[data-summary-refresh]').disabled = false; } }
  }
  return { refresh, connect(identity, transport) {
    project = identity; api = transport; generation++; busy = false;
    clearInterval(timer); timer = setInterval(() => { if (root.isConnected) void refresh(); else clearInterval(timer); }, 60000);
    void refresh();
  } };
}
