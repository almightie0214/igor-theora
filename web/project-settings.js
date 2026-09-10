import { SettingsController, budgetFields, parseLimits } from './project-settings-model.js';
import { mountRoleSettings } from './role-settings.js';
import { arrangeSettingsForm } from './settings-view.js';

const budgetLabels = { MaxSteps: '최대 steps', InputTokens: '입력 tokens', OutputTokens: '출력 tokens', ReasoningTokens: '추론 tokens', CostMicros: '비용 (micros)', WallMilliseconds: '시간 (milliseconds)' };
export function mountProjectSettings(shell) {
  const root = shell.slot('project-settings');
  root.innerHTML = `
    <div class="settings-editor-body">
      <h3>Project 실행 설정</h3>
      <p>이후 새 admission에 적용합니다. 기존 Run snapshot·소비·미정산 usage와 예약은 보존하며 예산을 자동 충전하지 않습니다. 동시성 축소는 기존 Run을 취소하지 않습니다.</p>
      <button type="button" data-settings-refresh disabled>실행 설정 / 승인 상태 새로고침</button>
      <p data-settings-freshness role="status">작업 공간에서 현재 Project를 연결하세요.</p>
      <p data-settings-authority></p>
      <details><summary>현재 Crew / Project 권한 상한</summary><pre data-settings-ceilings>조회 전</pre></details>
      <form data-policy-form class="task-form">
        <fieldset data-policy-fields disabled><legend>Flow budget · concurrency</legend>
          <p>빈 budget은 unbounded 요청, 0은 해당 소비 금지입니다. 현재 권한 상한 내에서만 저장됩니다. Revision 0은 미승인이지 무제한이 아닙니다.</p>
          <label for="policy-concurrency">Project 공통 동시성</label><input id="policy-concurrency" name="Concurrency" type="number" min="1" max="9007199254740991" step="1" required>
          ${budgetFields.map(key => `<label for="policy-${key}">${budgetLabels[key]}</label><input id="policy-${key}" name="${key}" type="number" min="0" max="9007199254740991" step="1">`).join('')}
          <label for="policy-reason">변경 사유</label><input id="policy-reason" required autocomplete="off">
          <button type="submit" data-policy-save>Flow 실행 설정 저장</button>
        </fieldset>
      </form>
      <p data-policy-draft-status role="status">정책 초안 조회 전</p>
      <button type="button" data-policy-reset disabled>초안 변경을 버리고 최신 정책으로 다시 작성</button>
      <p data-policy-current>Flow 정책 조회 전</p>
      <details><summary>현재 Flow revision / receipt 원본</summary><pre data-policy-evidence></pre></details>
      <form data-policy-query class="task-form"><label for="settings-policy-revision">재접속: 기존 정책 exact revision</label><input id="settings-policy-revision" type="number" min="1" max="9007199254740991" step="1" required><button type="submit" data-policy-query-button disabled>Flow exact 정책 receipt 조회</button></form>
      <details><summary>조회한 과거 정책 receipt · 현재 설정과 별개</summary><pre data-policy-history></pre></details>
      <h3>Studio 실행 프로필 · 명시 승인</h3>
      <p>프로필 선택은 실행이 아닙니다. 승인 없는 profile로 자동 실행하거나 fallback하지 않습니다. Tool 권한·Crew deny·통합 권한을 변경하지 않으며 새 Run manifest가 exact approval을 고정해야 합니다.</p>
      <form data-profile-form class="task-form">
        <fieldset data-profile-fields disabled><legend>승인할 실행 binding</legend>
          <label for="settings-profile">지원 profile</label><select id="settings-profile"><option value="">명시적으로 선택하세요</option></select>
          <div data-profile-notice></div>
          <label for="settings-scope-digest">실행 scope digest (SHA-256 hex)</label><input id="settings-scope-digest" required pattern="[a-fA-F0-9]{64}" autocomplete="off" spellcheck="false" aria-describedby="settings-scope-help">
          <p id="settings-scope-help">신뢰된 실행 binding의 origin·workspace/scratch·process capability·유효 기간 snapshot digest를 입력하세요. Flow preview digest가 아니며 UI는 임의로 생성하지 않습니다.</p>
          <label for="settings-expires">승인 만료 시각 (현지 시간)</label><input id="settings-expires" type="datetime-local" required>
          <label><input id="settings-risk-ack" type="checkbox" required> 위 profile revision·위험 고지·제공 제한과 이 scope·만료 시각을 확인하고 trusted-local의 잔여 위험을 명시적으로 수락합니다.</label>
          <button type="submit" data-profile-approve disabled>이 binding의 profile 명시 승인</button>
        </fieldset>
      </form>
      <p data-settings-validation role="status"></p>
      <p data-settings-command role="status" aria-live="polite">설정 command 없음</p>
      <button type="button" data-settings-retry hidden>동일 원본 command 재확인</button>
      <details><summary>마지막 command / receipt 원본</summary><p>새 화면을 열기 전 미확인 command를 보존하세요. 인증 갱신은 이 화면의 원본을 유지합니다. Secret은 입력하지 마세요.</p><pre data-settings-command-json></pre></details>
      <form data-approval-query class="task-form">
        <label for="settings-approval-command">재접속: 기존 승인 Command identity</label><input id="settings-approval-command" required autocomplete="off">
        <button type="submit" data-approval-query-button disabled>Studio exact 승인 receipt 조회</button>
      </form>
      <p data-approval-status role="status">명시 승인 조회 전 · 실행 허가 없음</p>
      <details><summary>원본 승인 · 현재 만료 / stale / revocation evidence</summary><pre data-approval-evidence></pre></details>
    </div>`;
  const find = selector => root.querySelector(selector);
  arrangeSettingsForm(root);
  const roleSettings = mountRoleSettings(shell.slot('role-settings'));
  let model, shownProfiles = '', shownAuthority = '', draftRevision = null, draftDirty = false, acceptedPolicyCommand;
  function resetPolicyDraft() {
    const p = model.policy;
    if (!p) return;
    find('#policy-concurrency').value = p.Revision ? p.Limits.Concurrency : '';
    for (const key of budgetFields) find(`#policy-${key}`).value = p.Revision ? p.Limits.Budget[key] ?? '' : '';
    draftRevision = p.Revision;
    draftDirty = false;
  }
  const showJSON = (selector, value) => { find(selector).textContent = value ? JSON.stringify(value, null, 2) : '조회 전'; };
  function notice() {
    const p = model?.profiles.find(p => p.ID === find('#settings-profile').value);
    const container = find('[data-profile-notice]');
    container.replaceChildren();
    for (const value of p ? [`${p.ID} · ${p.Platform} · profile revision ${p.Revision} · risk ${p.RiskRevision}`, p.RiskNotice, p.Limits, p.Activation, `Risk digest: ${p.RiskDigest.map(n => n.toString(16).padStart(2, '0')).join('')}`] : ['프로필 미선택 · 승인하지 않습니다.']) {
      const node = document.createElement('p'); node.textContent = value; container.append(node);
    }
    find('[data-profile-approve]').disabled = !model?.canMutate || !p || !find('#settings-risk-ack').checked;
  }
  function render() {
    if (!model) return;
    find('[data-settings-refresh]').disabled = model.refreshing || model.busy || model.looking;
    find('[data-settings-freshness]').textContent = model.freshness === 'current' ? 'Owner 조회 snapshot · 정책 저장은 폼의 초안 기준 revision을 사용합니다.' : '조회 전 / 이전 설정 · 인증을 확인하고 새로고침하세요. 새 저장·승인은 잠겨 있습니다.';
    const c = model.context;
    const authority = JSON.stringify(c);
    if (shownAuthority !== authority) { shownAuthority = authority; find('#settings-risk-ack').checked = false; }
    find('[data-settings-authority]').textContent = c ? `Project ${c.Project} · 승인자 ${c.Principal} · authority revision ${c.AuthorityRevision} · ${c.Mutations ? 'mutation 허용 (owner 최종 판정)' : '읽기 전용 · 저장/승인 권한 없음'}` : '';
    showJSON('[data-settings-ceilings]', c && { CrewCeiling: c.CrewCeiling, ProjectCeiling: c.ProjectCeiling });
    find('[data-policy-fields]').disabled = !model.canMutate;
    find('[data-profile-fields]').disabled = !model.canMutate;
    const p = model.policy;
    find('[data-policy-current]').textContent = p ? `Flow revision ${p.Revision} · ${p.Revision ? `command ${p.CommandID}` : '미승인'}` : 'Flow 정책 조회 전';
    showJSON('[data-policy-evidence]', p);
    const command = model.command;
    if (command.route === '/api/flow/policy' && command.state === 'accepted' && acceptedPolicyCommand !== command.payload.CommandID) {
      acceptedPolicyCommand = command.payload.CommandID;
      draftDirty = false;
    }
    // Refresh must not silently rebase edited values onto a newer CAS revision.
    if (p && !model.busy && model.command.state !== 'pending' && (!draftDirty || draftRevision === null)) resetPolicyDraft();
    const conflict = p && draftRevision !== p.Revision;
    find('[data-policy-draft-status]').textContent = conflict ? `정책 초안 충돌 · 초안 revision ${draftRevision} / 현재 revision ${p.Revision} · 현재 receipt를 검토한 뒤 초안을 다시 작성하세요.` : `정책 초안 기준 revision ${draftRevision ?? '조회 전'}${draftDirty ? ' · 수정 중' : ''}`;
    find('[data-policy-save]').disabled = !model.canMutate || conflict;
    find('[data-policy-reset]').disabled = !model.canMutate;
    if (shownProfiles !== JSON.stringify(model.profiles)) {
      shownProfiles = JSON.stringify(model.profiles);
      const select = find('#settings-profile'); select.length = 1;
      for (const profile of model.profiles) { const option = document.createElement('option'); option.value = profile.ID; option.textContent = `${profile.ID} · ${profile.Platform} · revision ${profile.Revision}`; select.append(option); }
      find('#settings-risk-ack').checked = false;
    }
    notice();
    const cmd = model.command;
    find('[data-settings-command]').textContent = `${{ idle: '설정 command 없음', pending: '… pending · 결과 미확인', accepted: '✓ accepted · owner receipt 확인', rejected: '! rejected · owner 거부' }[cmd.state]}${cmd.payload ? ` · ${cmd.payload.CommandID ?? cmd.payload.Command}` : ''}${cmd.reason ? ` · ${cmd.reason}` : ''}`;
    showJSON('[data-settings-command-json]', cmd.payload && cmd);
    find('[data-settings-retry]').hidden = !cmd.retryable;
    find('[data-settings-retry]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-approval-query-button]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-policy-query-button]').disabled = model.busy || model.refreshing || model.looking;
    showJSON('[data-policy-history]', model.policyLookup);
    const a = model.approval;
    find('[data-approval-status]').textContent = model.lookupError || (model.looking ? 'Studio 승인 조회 중 · 이전 evidence는 현재 허가가 아닙니다.' : a ? `승인 ${a.Approval.ID} · command ${a.Approval.Payload.Command} · ${a.Expired || a.PolicyStale || a.ProfileStale || a.Revocations?.length || !Array.isArray(a.Revocations) ? '사용 불가 / 상태 확인 필요' : '조회 시점 유효 · dispatch 시 owner가 재검사'}` : '명시 승인 조회 전 · 실행 허가 없음');
    showJSON('[data-approval-evidence]', a);
  }
  async function action(fn) {
    find('[data-settings-validation]').textContent = '';
    try { await fn(); } catch (error) { find('[data-settings-validation]').textContent = error.message; }
  }
  find('[data-settings-refresh]').addEventListener('click', () => model?.refresh());
  find('[data-settings-retry]').addEventListener('click', () => model?.retry());
  find('[data-policy-form]').addEventListener('input', () => { draftDirty = true; render(); });
  find('[data-policy-reset]').addEventListener('click', () => {
    if (!model?.canMutate) return;
    resetPolicyDraft();
    render();
  });
  find('[data-policy-form]').addEventListener('submit', event => {
    event.preventDefault();
    draftDirty = true;
    void action(() => model.savePolicy(parseLimits(Object.fromEntries(new FormData(event.target))), find('#policy-reason').value, draftRevision));
  });
  find('[data-profile-form]').addEventListener('submit', event => {
    event.preventDefault();
    void action(async () => {
      await model.approveProfile({ profile: find('#settings-profile').value, scope: find('#settings-scope-digest').value.trim(), expires: find('#settings-expires').value, acknowledged: find('#settings-risk-ack').checked });
      find('#settings-risk-ack').checked = false; notice();
    });
  });
  for (const id of ['settings-profile', 'settings-scope-digest', 'settings-expires']) find(`#${id}`).addEventListener('input', () => { find('#settings-risk-ack').checked = false; notice(); });
  find('#settings-risk-ack').addEventListener('change', notice);
  find('[data-policy-query]').addEventListener('submit', event => { event.preventDefault(); void action(() => model.lookupPolicy(find('#settings-policy-revision').value)); });
  find('[data-approval-query]').addEventListener('submit', event => { event.preventDefault(); void model?.lookupApproval(find('#settings-approval-command').value.trim()); });
  return {
    refresh: () => model?.refresh(),
    refreshRoles: () => roleSettings.refresh(),
    connect(project, api) {
      roleSettings.connect(project, api);
      if (!model) model = new SettingsController(project, api, render);
      // Explicit settings queries avoid making hidden-page failures look like
      // Task projection failures. Authentication renewal rechecks known evidence.
      else void model.refresh();
      render();
    },
  };
}
