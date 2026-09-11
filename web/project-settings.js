import { recoveryStore, commandStatus } from './recovery-store.js';
import { SettingsController } from './project-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { policyDraft, defaultLimits, allowedConcurrency, timeLabel, limitsSummary, unsupportedSources } from './execution-settings.js';

export function mountProjectSettings(shell) {
  const root = shell.slot('project-settings');
  root.innerHTML = `<div class="settings-editor-body">
    <h3>실행·예산</h3>
    <p>변경 후 시작하는 작업 단계부터 적용됩니다. 누적 소비와 남은 작업은 유지됩니다.</p>
    <button type="button" data-settings-refresh disabled>새로고침</button>
    <p data-settings-freshness role="status"></p><p data-settings-authority role="status"></p>
    <p data-policy-current></p><p data-policy-support role="status"></p>
    <form data-policy-form class="task-form">
      <fieldset data-policy-fields disabled><legend>실행 제한</legend>
        <p data-policy-defaults hidden></p>
        <label for="policy-concurrency">동시 작업 수</label><input id="policy-concurrency" name="Concurrency" type="number" min="1" step="1" required>
        <p data-policy-ceiling></p>
        <label for="policy-time-mode">작업 단계별 누적 시간</label><select id="policy-time-mode" name="TimeMode"><option value="default">기본값 사용</option><option value="custom">직접 제한</option></select>
        <div data-policy-time class="execution-time" hidden><label for="policy-time-value">시간</label><input id="policy-time-value" name="TimeValue" type="number" min="0" step="any"><label for="policy-time-unit">단위</label><select id="policy-time-unit" name="TimeUnit"><option value="minutes">분</option><option value="hours">시간</option><option value="seconds">초</option></select><p>0은 실행을 금지합니다. 직접 제한을 선택했다면 값을 입력하세요.</p></div>
        <p>시간이 소진되면 진행 상태와 남은 일을 보존합니다. 한도를 늘려도 이미 사용한 시간은 차감됩니다.</p>
        <p>현재 Codex는 비용·토큰별 제한을 지원하지 않습니다. 사용량은 AI 계정에서 확인하세요.</p>
        <button type="submit" data-policy-save>실행 설정 저장</button>
        <button type="button" data-policy-default>동시 작업·시간 기본값</button>
      </fieldset>
    </form>
    <p data-policy-draft-status role="status"></p><p data-policy-compare></p><button type="button" data-policy-reapply hidden>내 입력을 최신 설정에 다시 적용</button><button type="button" data-policy-reset disabled>변경 취소</button>
    <p data-settings-validation role="alert"></p>
    <p data-settings-command role="status" aria-live="polite"></p>
    <button type="button" data-settings-retry hidden>저장 결과 다시 확인</button>
    <details><summary>기술 진단</summary>
      <pre data-policy-evidence></pre><pre data-settings-ceilings></pre><pre data-settings-command-json></pre>
      <form data-policy-query class="task-form"><label for="settings-policy-revision">과거 설정 revision</label><input id="settings-policy-revision" type="number" min="1" step="1" required><button type="submit" data-policy-query-button>저장 기록 조회</button></form><pre data-policy-history></pre>
      <form data-approval-query class="task-form"><label for="settings-approval-command">승인 command</label><input id="settings-approval-command" required><button type="submit" data-approval-query-button>승인 기록 조회</button></form><pre data-approval-evidence></pre>
    </details><p data-approval-status role="status"></p>
  </div>`;
  arrangeSettingsForm(root);
  const find = selector => root.querySelector(selector);
  let model, draftRevision = null, dirty = false, accepted, useDefaults = false, recovery;
  const showJSON = (selector, value) => { find(selector).textContent = value ? JSON.stringify(value, null, 2) : ''; };
  function reset(defaults = false) {
    const current = model.policy.Revision ? model.policy.Limits : null;
    const limits = defaults ? defaultLimits(model.context, current) : current ?? model.context.Defaults;
    find('#policy-concurrency').value = limits.Concurrency;
    const wall = limits.Budget.WallMilliseconds;
    find('#policy-time-mode').value = defaults || !model.policy.Revision || wall === model.context.Defaults.Budget.WallMilliseconds ? 'default' : 'custom';
    const scale = wall != null && wall % 60000 === 0 ? 60000 : 1000;
    find('#policy-time-value').value = wall == null ? '' : wall / scale;
    find('#policy-time-unit').value = scale === 60000 ? 'minutes' : 'seconds';
    draftRevision = model.policy.Revision;
    dirty = defaults; useDefaults = defaults;
  }
  function render() {
    if (!model) return;
    const c = model.context, p = model.policy, cmd = model.command;
    const loaded = model.freshness === 'current';
    find('[data-settings-refresh]').disabled = model.refreshing || model.busy || model.looking;
    find('[data-settings-freshness]').textContent = loaded ? '' : model.refreshing ? '실행 설정을 불러오는 중입니다.' : '설정을 불러오지 못했습니다. 연결을 확인하고 새로고침하세요.';
    find('[data-settings-authority]').textContent = c && !c.Mutations ? '읽기 전용 · 실행 설정을 저장하려면 편집 권한이 필요합니다.' : '';
    find('[data-policy-fields]').disabled = !model.canMutate;
    if (cmd.state === 'accepted' && cmd.route === '/api/flow/policy' && accepted !== cmd.payload.CommandID) { accepted = cmd.payload.CommandID; dirty = false; }
    if (p && c?.Defaults && !model.busy && cmd.state !== 'pending' && (!dirty || draftRevision === null)) reset();
    const conflict = p && draftRevision !== p.Revision;
    find('[data-policy-save]').disabled = !model.canMutate || conflict;
    find('[data-policy-reset]').disabled = !model.canMutate;
    find('[data-policy-default]').disabled = !model.canMutate;
    find('[data-policy-draft-status]').textContent = conflict ? '충돌 · 최신 설정과 내 입력을 비교한 뒤 다시 적용하세요.' : dirty ? '수정 중 · 저장하지 않은 변경이 있습니다.' : '';
    find('[data-policy-reapply]').hidden = !conflict;
    find('[data-policy-reapply]').disabled = !model.canMutate;
    find('[data-policy-compare]').textContent = conflict ? `최신: ${limitsSummary(p.Limits)} / 내 변경: 동시 ${find('#policy-concurrency').value}개 · 시간 ${find('#policy-time-mode').value === 'default' ? '기본값' : find('#policy-time-value').value + ' ' + find('#policy-time-unit').selectedOptions[0].text}` : '';
    find('[data-policy-current]').textContent = p?.Revision ? `현재 설정: ${limitsSummary(p.Limits)}` : c?.Defaults ? `시작 전 기본 설정을 저장하세요: ${limitsSummary(c.Defaults)}` : '';
    if (c?.Defaults) {
      find('[data-policy-defaults]').textContent = `적용할 설정: ${limitsSummary(defaultLimits(c, p?.Revision ? p.Limits : null))}. 기존 횟수·토큰·비용 제한은 유지됩니다.`;
      find('[data-policy-defaults]').hidden = !useDefaults;
      find('#policy-time-mode').options[0].textContent = `기본값 사용 (${timeLabel(c.Defaults.Budget.WallMilliseconds)})`;
      find('#policy-concurrency').max = allowedConcurrency(c);
      const walls = [c.CrewCeiling.Budget?.WallMilliseconds, c.ProjectCeiling.Budget?.WallMilliseconds].filter(value => value != null);
      find('[data-policy-ceiling]').textContent = `허용 동시 작업: 최대 ${allowedConcurrency(c)}개${walls.length ? ` · 시간 상한: ${timeLabel(Math.min(...walls))}` : ''}`;
    }
    const unsupported = unsupportedSources(p?.Revision ? p.Limits : null, c);
    find('[data-policy-support]').textContent = unsupported.length ? `${unsupported.join(' / ')}: 현재 Codex가 지원하지 않는 제한으로 실행이 차단됩니다. 프로젝트 관리자에게 제한 변경을 요청하세요.` : '';
    const custom = find('#policy-time-mode').value === 'custom';
    find('[data-policy-time]').hidden = !custom;
    find('#policy-time-value').required = custom;
    find('[data-settings-command]').textContent = commandStatus(model);
    find('[data-settings-retry]').hidden = !cmd.retryable;
    find('[data-settings-retry]').disabled = model.busy || model.refreshing || model.looking;
    for (const name of ['policy', 'approval']) find(`[data-${name}-query-button]`).disabled = model.busy || model.refreshing || model.looking;
    showJSON('[data-policy-evidence]', p); showJSON('[data-settings-ceilings]', c);
    showJSON('[data-settings-command-json]', cmd.payload && cmd);
    showJSON('[data-policy-history]', model.policyLookup); showJSON('[data-approval-evidence]', model.approval);
    try { recovery?.write({ dirty, draftRevision, useDefaults, fields:Object.fromEntries(['Concurrency','TimeMode','TimeValue','TimeUnit'].map(name => [name, find(`[name="${name}"]`).value])) }); } catch { find('[data-settings-validation]').textContent = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
    const a = model.approval;
    find('[data-approval-status]').textContent = model.lookupError || (a ? a.Expired || a.PolicyStale || a.ProfileStale || a.Revocations?.length ? '이 승인은 만료되거나 설정이 변경되어 사용할 수 없습니다.' : '승인 기록을 확인했습니다.' : '');
  }
  async function action(fn) {
    find('[data-settings-validation]').textContent = '';
    try { await fn(); } catch (error) { find('[data-settings-validation]').textContent = error.message; }
  }
  find('[data-settings-refresh]').onclick = () => model?.refresh();
  find('[data-settings-retry]').onclick = () => model?.retry();
  find('[data-policy-form]').oninput = () => { dirty = true; useDefaults = false; render(); };
  find('[data-policy-reapply]').onclick = () => { if (model.canMutate) { draftRevision = model.policy.Revision; dirty = true; render(); } };
  find('[data-policy-reset]').onclick = () => { if (model.canMutate) { reset(); render(); } };
  find('[data-policy-default]').onclick = () => { if (model.canMutate) { reset(true); render(); } };
  find('[data-policy-form]').onsubmit = event => {
    event.preventDefault();
    if (!model?.canMutate) return;
    dirty = true;
    void action(() => model.savePolicy(policyDraft(Object.fromEntries(new FormData(event.target)), model.context, model.policy.Revision ? model.policy.Limits : null), '사용자가 실행 설정 저장', draftRevision));
  };
  find('[data-policy-query]').onsubmit = event => { event.preventDefault(); void action(() => model.lookupPolicy(find('#settings-policy-revision').value)); };
  find('[data-approval-query]').onsubmit = event => { event.preventDefault(); void model?.lookupApproval(find('#settings-approval-command').value.trim()); };
  return { refresh: () => model?.refresh(), connect(project, api) {
    if (!model) {
      model = new SettingsController(project, api, render); recovery = recoveryStore('policy-draft', project);
      try { const saved = recovery.read(); if (saved?.dirty) { dirty = true; draftRevision = saved.draftRevision; useDefaults = saved.useDefaults; for (const name of ['Concurrency','TimeMode','TimeValue','TimeUnit']) find(`[name="${name}"]`).value = saved.fields[name]; } } catch { model.recoveryError = '저장한 초안을 읽지 못했습니다.'; }
    }
    else { model.api = api; void model.refresh(); }
    render();
  } };
}
