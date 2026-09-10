// Gate proposals come from the running trusted host after Prepare has produced
// an exact candidate. No future-candidate approval or browser-stored bearer.
import { renderDevelopmentTriages } from './development-triage.js';
export function mountDevelopmentSession(shell) {
  const root = document.createElement('section');
  root.className = 'panel settings-body';
  root.innerHTML = `<h3>개발 세션</h3><button type="button" data-session-refresh disabled>세션 / Gate 대기 새로고침</button><p data-session-status role="status">연결 전</p><pre data-session-evidence></pre><div data-session-gates></div><div data-session-triages></div>`;
  shell.slot('project-settings').append(root);
  let project, api, authority, pending;
  const find = selector => root.querySelector(selector);
  async function refresh() {
    try {
      const [state, gates, current, triages] = await Promise.all([
        api('/api/development/query', { Project: project }), api('/api/development/gates', { Project: project }), api('/api/settings/query', { Project: project }),
		api('/api/development/triages', { Project:project }),
      ]);
      authority = current;
      find('[data-session-status]').textContent = `활성 ${state.Active} · ${state.Reason}${state.LastError ? ` · 실행 오류: ${state.LastError}` : ''}${state.AdmissionError ? ` · admission 오류: ${state.AdmissionError}` : ''}`;
      if (!pending) renderGates(gates);
	  renderDevelopmentTriages(find('[data-session-triages]'),triages,project,api,value => {find('[data-session-evidence]').textContent=JSON.stringify(value,null,2);},refresh);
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
      title.textContent = `${gate.Goal} / ${gate.Task} · 현재 candidate Gate 승인`;
      const evidence = document.createElement('pre');
      evidence.textContent = JSON.stringify(gate, null, 2);
      form.append(title);
      for (const [label, value] of Object.entries({ Head:gate.Head, Commit:gate.Commit, Tree:gate.Tree, Workspace:gate.Scope.Workspace, Scratch:gate.Scope.Scratch, Go:gate.Scope.GoExecutable, Scope:gate.ScopeDigest.map(n=>n.toString(16).padStart(2,'0')).join('') })) {
        const line=document.createElement('p'); line.textContent=`${label}: ${value}`; line.style.overflowWrap='anywhere'; form.append(line);
      }
      for (const text of [gate.Profile.RiskNotice,gate.Profile.Limits,...gate.Scope.Commands]) {
        const line=document.createElement('p');line.textContent=text;form.append(line);
      }
      const details=document.createElement('details'),summary=document.createElement('summary');summary.textContent='현재 Gate 원본 evidence';details.append(summary,evidence);form.append(details);
      const expiryLabel = document.createElement('label');
      expiryLabel.textContent = '이 candidate 승인 만료 시각';
      const expiry = document.createElement('input');
      expiry.type = 'datetime-local'; expiry.required = true;
      expiryLabel.append(expiry);
      const ackLabel = document.createElement('label');
      const ack = document.createElement('input'); ack.type = 'checkbox'; ack.required = true;
      ackLabel.append(ack, document.createTextNode('표시된 candidate, scope, profile 위험 고지와 제한을 확인하고 승인합니다.'));
      const button = document.createElement('button'); button.type = 'submit'; button.textContent = '현재 Gate만 승인'; button.disabled = !authority.Mutations;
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
          find('[data-session-status]').textContent = `승인 응답 미확인: ${error.message}. 동일 command 재확인 또는 설정의 승인 receipt 조회를 사용하세요.`;
          button.textContent = '동일 승인 command 재확인'; button.disabled = false;
        }
      });
      list.append(form);
    }
  }
  find('[data-session-refresh]').addEventListener('click', refresh);
  return { connect(next, call) { project = next; api = call; find('[data-session-refresh]').disabled = false; } };
}
