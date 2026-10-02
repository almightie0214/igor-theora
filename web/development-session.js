// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
export function mountDevelopmentSession(container) {
  const root = document.createElement('section');
  root.className = 'execution-attention';
  root.innerHTML = `<p data-session-status role="status" hidden></p>`;
  container.append(root);
  let project, api, busy = false, active = false;
  const find = selector => root.querySelector(selector);
  async function refresh() {
    if (!api || busy) return;
    busy = true;
    try {
      const state = await api('/api/development/query', { Project:project });
      active = state.Active > 0;
      find('[data-session-status]').hidden = true;
    } catch (error) {
      find('[data-session-status]').hidden = false;
      find('[data-session-status]').textContent = '필요한 실행 동작을 확인하지 못했습니다. 연결 상태를 확인하세요.';
    } finally { busy = false; }
  }
  // The workspace owns the observation cadence alongside task/control reads.
  return { refresh, pollingActive: () => active, connect(next, call) {
    project = next; api = call;
  } };
}
