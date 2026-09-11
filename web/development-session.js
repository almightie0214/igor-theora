// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
import { mountPermissions } from './permissions.js';
import { renderDevelopmentTriages } from './development-triage.js';
export function mountDevelopmentSession(shell) {
  const root = document.createElement('section');
  root.className = 'panel settings-body';
  root.innerHTML = `<h3>개발 세션</h3><button type="button" data-session-refresh disabled>세션 새로고침</button><p data-session-status role="status">연결 전</p><details><summary>기술 진단</summary><pre data-session-evidence></pre></details><div data-session-gates></div><div data-session-triages></div>`;
  shell.slot('project-settings').append(root);
  let project, api;
  const names = new Map();
  const taskName = (goal, task) => names.get(JSON.stringify([goal, task])) || '작업 이름 확인 불가';
  const permissions = mountPermissions(root.querySelector('[data-session-gates]'), taskName);
  const find = selector => root.querySelector(selector);
  async function refresh() {
    try {
      const [state, triages] = await Promise.all([
        api('/api/development/query', { Project: project }),
		api('/api/development/triages', { Project:project }),
      ]);
      find('[data-session-status]').textContent = `활성 ${state.Active} · ${state.Reason}${state.LastError ? ` · 실행 오류: ${state.LastError}` : ''}${state.AdmissionError ? ` · 실행 조건 오류: ${state.AdmissionError}` : ''}`;
      await permissions.refresh();
	  renderDevelopmentTriages(find('[data-session-triages]'),triages,project,api,value => {find('[data-session-evidence]').textContent=JSON.stringify(value,null,2);},refresh,taskName);
    } catch (error) { find('[data-session-status]').textContent = `세션 조회 실패: ${error.message}`; }
  }
  find('[data-session-refresh]').addEventListener('click', refresh);
  return { snapshot(value) {
    names.clear();
    for (const goal of value?.Goals || []) for (const task of goal.Bundle.Tasks) names.set(JSON.stringify([goal.Bundle.ID, task.ID]), `${goal.Bundle.Objective} / ${task.Objective}`);
  }, connect(next, call) { project = next; api = call; permissions.connect(next, call); find('[data-session-refresh]').disabled = false; } };
}
