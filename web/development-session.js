// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
import { renderDevelopmentTriages } from './development-triage.js';
export function mountDevelopmentSession(shell) {
  const root = document.createElement('section');
  root.className = 'panel settings-body';
  root.innerHTML = `<h3>개발 세션</h3><button type="button" data-session-refresh disabled>세션 / Gate 대기 새로고침</button><p data-session-status role="status">연결 전</p><details><summary>기술 진단</summary><pre data-session-evidence></pre></details><div data-session-gates></div><div data-session-triages></div>`;
  shell.slot('project-settings').append(root);
  let project, api, authority, pending;
  const names = new Map();
  const taskName = (goal, task) => names.get(JSON.stringify([goal, task])) || '작업 이름 확인 불가';
  const find = selector => root.querySelector(selector);
  async function refresh() {
    try {
      const [state, gates, current, triages] = await Promise.all([
        api('/api/development/query', { Project: project }), api('/api/development/gates', { Project: project }), api('/api/settings/query', { Project: project }),
		api('/api/development/triages', { Project:project }),
      ]);
      authority = current;
      find('[data-session-status]').textContent = `활성 ${state.Active} · ${state.Reason}${state.LastError ? ` · 실행 오류: ${state.LastError}` : ''}${state.AdmissionError ? ` · 실행 조건 오류: ${state.AdmissionError}` : ''}`;
      if (!pending) renderGates(gates);
	  renderDevelopmentTriages(find('[data-session-triages]'),triages,project,api,value => {find('[data-session-evidence]').textContent=JSON.stringify(value,null,2);},refresh,taskName);
    } catch (error) { find('[data-session-status]').textContent = `세션 조회 실패: ${error.message}`; }
  }
  function renderGates(gates) {
    const list = find('[data-session-gates]');
    list.replaceChildren();
    for (const gate of gates) {
      const form = document.createElement('form');
	  form.dataset.gateRun = gate.Run;
      form.className = 'task-form';
      const title = document.createElement('h4');
      title.textContent = `${taskName(gate.Goal, gate.Task)} · 검증 실행 승인`;
      const evidence = document.createElement('pre');
      evidence.textContent = JSON.stringify(gate, null, 2);
      form.append(title);
      for (const [label, value] of Object.entries({ 작업경로:gate.Scope.Workspace, 임시경로:gate.Scope.Scratch, 실행프로그램:gate.Scope.GoExecutable })) {
        const line=document.createElement('p'); line.textContent=`${label}: ${value}`; line.style.overflowWrap='anywhere'; form.append(line);
      }
      for (const text of [gate.Profile.RiskNotice,gate.Profile.Limits,...gate.Scope.Commands]) {
        const line=document.createElement('p');line.textContent=text;form.append(line);
      }
      const details=document.createElement('details'),summary=document.createElement('summary');summary.textContent='기술 진단';details.append(summary,evidence);form.append(details);
      const expiryLabel = document.createElement('label');
      expiryLabel.textContent = '승인 만료 시각';
      const expiry = document.createElement('input');
      expiry.type = 'datetime-local'; expiry.required = true;
      expiryLabel.append(expiry);
      const ackLabel = document.createElement('label');
      const ack = document.createElement('input'); ack.type = 'checkbox'; ack.required = true;
      ackLabel.append(ack, document.createTextNode('표시된 작업 경로·명령과 접근 권한을 확인하고 실행을 승인합니다.'));
      const button = document.createElement('button'); button.type = 'submit'; button.textContent = '이 검증 실행 승인'; button.disabled = !authority.Mutations;
      form.append(expiryLabel, ackLabel, button);
      form.addEventListener('submit', async event => {
        event.preventDefault();
        if (!pending) {
          const expires = new Date(expiry.value);
          if (!ack.checked || !Number.isFinite(expires.valueOf()) || expires <= new Date()) return;
          const p = gate.Profile;
          pending = { Project: project, Run: gate.Run, Approval: { Project: project, Command: crypto.randomUUID(), Approver: authority.Principal, PolicyRevision: authority.AuthorityRevision, Profile: p.ID, ProfileRevision: p.Revision, Platform: p.Platform, ScopeDigest: gate.ScopeDigest, RiskRevision: p.RiskRevision, RiskDigest: p.RiskDigest, ApprovedAt: new Date().toISOString(), ExpiresAt: expires.toISOString() } };
        }
        button.disabled = true;
        find('[data-session-evidence]').textContent = JSON.stringify(pending, null, 2);
        try {
          const receipt = await api('/api/development/gate/approve', pending);
          find('[data-session-evidence]').textContent = JSON.stringify(receipt, null, 2);
          pending = null;
          await refresh();
        } catch (error) {
          find('[data-session-status]').textContent = `승인 결과를 확인하지 못했습니다. 승인 결과 다시 확인을 누르세요.`;
          button.textContent = '승인 결과 다시 확인'; button.disabled = false;
        }
      });
      list.append(form);
    }
  }
  find('[data-session-refresh]').addEventListener('click', refresh);
  return { snapshot(value) {
    names.clear();
    for (const goal of value?.Goals || []) for (const task of goal.Bundle.Tasks) names.set(JSON.stringify([goal.Bundle.ID, task.ID]), `${goal.Bundle.Objective} / ${task.Objective}`);
  }, connect(next, call) { project = next; api = call; find('[data-session-refresh]').disabled = false; } };
}
