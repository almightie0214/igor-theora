// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
import { mountPermissions } from './permissions.js';
import { renderDevelopmentTriages } from './development-triage.js';
export function mountDevelopmentSession(container) {
  const root = document.createElement('section');
  root.className = 'panel settings-body';
  root.innerHTML = `<h3>실행 상태와 필요한 승인</h3><button type="button" data-session-refresh disabled>실행 상태 새로고침</button><p data-session-status role="status">프로젝트 연결 후 확인할 수 있습니다.</p><details><summary>기술 진단</summary><pre data-session-evidence></pre></details><div data-session-gates></div><div data-session-triages></div>`;
  container.append(root);
  let project, api;
  const names = new Map();
  const taskName = (goal, task) => names.get(JSON.stringify([goal, task])) || '작업 이름 확인 불가';
  const permissions = mountPermissions(root.querySelector('[data-session-gates]'), taskName);
  const find = selector => root.querySelector(selector);
  async function refresh() {
    if (!api) return;
    try {
      const [state, triages] = await Promise.all([
        api('/api/development/query', { Project: project }),
		api('/api/development/triages', { Project:project }),
      ]);
      find('[data-session-status]').textContent = state.Active ? `${state.Active}개 작업 단계를 실행하고 있습니다.` : '현재 실행 중인 작업 단계가 없습니다.';
      if (state.LastError || state.AdmissionError) find('[data-session-status]').textContent += ' 실행 조건 또는 결과 확인이 필요합니다. 작업 상세를 확인하세요.';
      find('[data-session-evidence]').textContent = JSON.stringify(state, null, 2);
      await permissions.refresh();
	  renderDevelopmentTriages(find('[data-session-triages]'),triages,project,api,value => {find('[data-session-evidence]').textContent=JSON.stringify(value,null,2);},refresh,taskName);
    } catch (error) { find('[data-session-status]').textContent = '실행 환경을 조회하지 못했습니다. 프로젝트 실행 연결을 확인하고 다시 조회하세요.'; }
  }
  find('[data-session-refresh]').addEventListener('click', refresh);
  container.closest('details')?.addEventListener('toggle', event => { if (event.currentTarget.open) void refresh(); });
  return { refresh, snapshot(value) {
    names.clear();
    for (const goal of value?.Goals || []) for (const task of goal.Bundle.Tasks) names.set(JSON.stringify([goal.Bundle.ID, task.ID]), `${goal.Bundle.Objective} / ${task.Objective}`);
  }, connect(next, call) { project = next; api = call; permissions.connect(next, call); find('[data-session-refresh]').disabled = false; } };
}
