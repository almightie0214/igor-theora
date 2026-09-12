import { recoveryStore, commandStatus } from './recovery-store.js';
import { RoleSettingsController, roles, roleDraft } from './role-settings-model.js';
import { mountRoleCards } from './settings-summaries.js';
import { globalRoleRoute, selectedRoute, selectionIssues } from './role-model-picker.js';

export function mountRoleSettings(root) {
  root.className = 'settings-editor';
  root.innerHTML = `
    <h3>역할별 모델</h3>
    <p>모델 설정을 선택하면 바로 저장합니다. 변경 후 시작하는 작업 단계부터 적용됩니다.</p>
    <p>계정은 전역 로그인 계정에서 자동으로 선택·로테이션됩니다.</p>
    <button type="button" data-role-refresh disabled>새로고침</button>
    <p data-role-current role="status"></p>
    <p data-role-validation role="status"></p>
    <p data-role-command role="status" aria-live="polite"></p><button type="button" data-role-retry hidden>저장 결과 다시 확인</button>
    <p data-role-error role="status"></p>`;
  const find = selector => root.querySelector(selector);
  let model, acceptedCommand, recovery;
  const drafts = new Map();
  function entry(id) {
    if (!drafts.has(id)) drafts.set(id, { route: globalRoleRoute(roleDraft(model.current, id)), revision: model.current.Revision, dirty: true });
    return drafts.get(id);
  }
  async function save(id) {
    const draft = drafts.get(id);
    if (!model.canMutate || !draft || draft.revision !== model.current.Revision) return;
    const route = globalRoleRoute(draft.route);
    if (!route.Provider || selectionIssues(route, model.accounts ?? []).length) return;
    model.savedRoles = [id];
    await model.save(selectedRoute(route, model.accounts ?? []), draft.revision);
  }
  async function action(fn) { try { await fn(); } catch (error) { model.error = error.message; render(); } }
  const updateCards = mountRoleCards(root, (id, key, value) => {
    if (!model.canMutate || !model.current.Registry.Roles.some(r => r.ID === id)) return;
    const draft = entry(id);
    draft.route = globalRoleRoute(draft.route); draft.route[key] = value; draft.dirty = true;
    // Re-observe protocol after a provider change; unsupported choices stay
    // visible until the user explicitly resolves the combination.
    if (key === 'Provider') draft.route.Protocol = '';
    model.validation = null; model.error = ''; render();
    void action(() => save(id));
  }, (id, name) => {
    if (!model.canMutate) return;
    if (name === 'save') { void action(() => save(id)); return; }
    if (name === 'reset') drafts.delete(id);
    if (name === 'reapply') {
      const draft = entry(id), current = globalRoleRoute(roleDraft(model.current, id));
      for (const key of ['Provider', 'Model', 'Protocol', 'Effort', 'Tier']) current[key] = draft.route[key];
      draft.route = current; draft.revision = model.current.Revision; draft.dirty = true;
    }
    model.validation = null; model.error = ''; render();
  });
  function render() {
    if (!model) return;
    const cmd = model.command;
    if (cmd.state === 'accepted' && acceptedCommand !== cmd.payload.Command) {
      acceptedCommand = cmd.payload.Command;
      for (const id of model.savedRoles ?? []) drafts.delete(id);
    }
    updateCards(model, drafts);
    find('[data-role-refresh]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-role-current]').textContent = model.freshness !== 'current' ? '설정을 불러오지 못했습니다. 새로고침하세요.' : !model.context?.Mutations ? '읽기 전용 · 모델을 변경하려면 편집 권한이 필요합니다.' : model.busy ? '저장·확인 중입니다.' : '';
    find('[data-role-validation]').textContent = model.validation && !model.validation.Valid ? '선택한 설정을 사용할 수 없습니다. 계정 목록을 새로고침하고 지원되는 옵션을 선택하세요.' : '';
    find('[data-role-command]').textContent = commandStatus(model);
    find('[data-role-retry]').hidden = !cmd.retryable;
    find('[data-role-retry]').disabled = model.busy || model.refreshing;
    find('[data-role-error]').textContent = model.error;
    try { recovery?.write({ drafts: [...drafts], savedRoles: model.savedRoles }); } catch { find('[data-role-error]').textContent = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
  }
  async function refresh() {
    if (!model || model.busy || model.refreshing) return;
    await model.refresh();
    if (model.freshness !== 'current') return;
    await action(async () => { await model.accountChoices(); render(); });
  }
  find('[data-role-refresh]').addEventListener('click', refresh);
  find('[data-role-retry]').addEventListener('click', () => void action(() => model.retry()));
  return { refresh, connect(project, api) {
    if (model && model.project !== project) throw new Error('다른 프로젝트는 새 화면에서 연결하세요. 이 화면의 초안은 원래 프로젝트에 보존됩니다.');
    if (!model) {
      model = new RoleSettingsController(project, api, render);
      recovery = recoveryStore('role-drafts', project);
      try {
        const saved = recovery.read();
        for (const [id, draft] of saved?.drafts ?? []) if (draft.dirty && roles.some(([role]) => role === id)) drafts.set(id, draft);
        model.savedRoles = saved?.savedRoles;
      } catch { model.error = '저장한 초안을 읽지 못했습니다. 브라우저 저장 공간을 확인하세요.'; }
    } else model.api = api;
    render();
  } };
}
