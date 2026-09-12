import { recoveryStore, commandStatus } from './recovery-store.js';
import { SettingsController } from './project-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { policyDraft, defaultLimits, allowedConcurrency, limitsSummary, unsupportedSources } from './execution-settings.js';

export function mountProjectSettings(shell) {
  const root = shell.slot('project-settings');
  root.innerHTML = `<div class="settings-editor-body">
    <h3>실행·예산</h3>
    <button type="button" data-settings-refresh disabled>새로고침</button>
    <p data-settings-freshness role="status"></p><p data-settings-authority role="status"></p>
    <p data-policy-current></p><p data-policy-support role="status"></p>
    <form data-policy-form class="task-form">
      <fieldset data-policy-fields disabled><legend>실행 제한</legend>
        <p data-policy-defaults hidden></p>
        <label for="policy-concurrency">동시 작업 수</label><input id="policy-concurrency" name="Concurrency" type="number" min="1" step="1" required>
        <p data-policy-ceiling></p>
        <p>현재 Codex는 비용·토큰별 제한을 지원하지 않습니다. 사용량은 AI 계정에서 확인하세요.</p>
        <button type="submit" data-policy-save>실행 설정 저장</button>
        <button type="button" data-policy-default>동시 작업 수 기본값</button>
      </fieldset>
    </form>
    <p data-policy-draft-status role="status"></p><p data-policy-compare></p><button type="button" data-policy-reapply hidden>내 입력을 최신 설정에 다시 적용</button><button type="button" data-policy-reset disabled>변경 취소</button>
    <p data-settings-validation role="alert"></p>
    <p data-settings-command role="status" aria-live="polite"></p>
    <button type="button" data-settings-retry hidden>저장 결과 다시 확인</button>
  </div>`;
  arrangeSettingsForm(root);
  const find = selector => root.querySelector(selector);
  let model, draftRevision = null, dirty = false, accepted, useDefaults = false, recovery;
  function reset(defaults = false) {
    const current = model.policy.Revision ? model.policy.Limits : null;
    const limits = defaults ? defaultLimits(model.context, current) : current ?? model.context.Defaults;
    find('#policy-concurrency').value = limits.Concurrency;
    draftRevision = model.policy.Revision;
    dirty = defaults; useDefaults = defaults;
  }
  function render() {
    if (!model) return;
    const c = model.context, p = model.policy, cmd = model.command;
    const loaded = model.freshness === 'current';
    find('[data-settings-refresh]').disabled = model.refreshing || model.busy;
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
    find('[data-policy-compare]').textContent = conflict ? `최신: ${limitsSummary(p.Limits)} / 내 변경: 동시 ${find('#policy-concurrency').value}개` : '';
    find('[data-policy-current]').textContent = p?.Revision ? `현재 설정: ${limitsSummary(p.Limits)}` : c?.Defaults ? `시작 전 기본 설정을 저장하세요: ${limitsSummary(c.Defaults)}` : '';
    if (c?.Defaults) {
      find('[data-policy-defaults]').textContent = `적용할 설정: ${limitsSummary(defaultLimits(c, p?.Revision ? p.Limits : null))}. 기존 횟수·토큰·비용 제한은 유지됩니다.`;
      find('[data-policy-defaults]').hidden = !useDefaults;
      find('#policy-concurrency').max = allowedConcurrency(c);
      find('[data-policy-ceiling]').textContent = `허용 동시 작업: 최대 ${allowedConcurrency(c)}개`;
    }
    const unsupported = unsupportedSources(p?.Revision ? p.Limits : null, c);
    find('[data-policy-support]').textContent = unsupported.length ? `${unsupported.join(' / ')}: 현재 Codex가 지원하지 않는 제한으로 실행이 차단됩니다. 프로젝트 관리자에게 제한 변경을 요청하세요.` : '';
    find('[data-settings-command]').textContent = commandStatus(model);
    find('[data-settings-retry]').hidden = !cmd.retryable;
    find('[data-settings-retry]').disabled = model.busy || model.refreshing;
    try { recovery?.write({ dirty, draftRevision, useDefaults, fields:Object.fromEntries(['Concurrency'].map(name => [name, find(`[name="${name}"]`).value])) }); } catch { find('[data-settings-validation]').textContent = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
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
  return { refresh: () => model?.refresh(), connect(project, api) {
    if (!model) {
      model = new SettingsController(project, api, render); recovery = recoveryStore('policy-draft', project);
      try { const saved = recovery.read(); if (saved?.dirty) { dirty = true; draftRevision = saved.draftRevision; useDefaults = saved.useDefaults; for (const name of ['Concurrency']) find(`[name="${name}"]`).value = saved.fields[name]; } } catch { model.recoveryError = '저장한 초안을 읽지 못했습니다.'; }
    }
    else { model.api = api; void model.refresh(); }
    render();
  } };
}
