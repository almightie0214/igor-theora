// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
import { mountPermissions } from './permissions.js';
export function mountDevelopmentSession(container, ownerChanged = () => {}) {
  const root = document.createElement('section');
  root.className = 'execution-attention';
  root.innerHTML = `<div data-session-gates></div><p data-session-status role="status" hidden></p>`;
  container.append(root);
  let project, api, busy = false, observation = '', timer;
  const names = new Map();
  const taskName = (goal, task) => names.get(JSON.stringify([goal, task])) || '작업 이름 확인 불가';
  const permissions = mountPermissions(root.querySelector('[data-session-gates]'), taskName, { compact: true });
  const find = selector => root.querySelector(selector);
  async function refresh() {
    if (!api || busy) return;
    busy = true;
    try {
      const state = await api('/api/development/query', { Project:project });
      const next = JSON.stringify(state);
      if (next !== observation) { observation = next; ownerChanged(); }
      await permissions.refresh(true);
      find('[data-session-status]').hidden = true;
    } catch (error) {
      find('[data-session-status]').hidden = false;
      find('[data-session-status]').textContent = '필요한 실행 동작을 확인하지 못했습니다. 연결 상태를 확인하세요.';
    } finally { busy = false; }
  }
  window.addEventListener('pagehide', () => clearInterval(timer), { once: true });
  return { refresh, snapshot(value) {
    names.clear();
    for (const goal of value?.Goals || []) for (const task of goal.Bundle.Tasks) names.set(JSON.stringify([goal.Bundle.ID, task.ID]), `${goal.Bundle.Objective} / ${task.Objective}`);
  }, connect(next, call) {
    project = next; api = call; permissions.connect(next, call); void refresh();
    clearInterval(timer); timer = setInterval(refresh, 2000);
  } };
}
