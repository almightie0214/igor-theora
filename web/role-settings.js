import { RoleSettingsController, roles, roleDraft } from './role-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { mountRoleCards } from './settings-summaries.js';
import { fastOption, modelLabel, fillChoices, selectionIssues, selectedRoute } from './role-model-picker.js';

export function mountRoleSettings(root) {
  root.className = 'activity-page settings-editor';
  root.innerHTML = `
    <div class="activity-toolbar"><div><h2>프로젝트 에이전트</h2><p data-role-project>프로젝트 연결 전</p></div><button type="button" data-role-refresh disabled>새로고침</button></div>
    <p>역할별 모델을 비교하고 변경하세요. 저장한 설정은 이후 새 실행에 적용됩니다.</p>
    <p data-role-current role="status"></p>
    <form data-role-form class="task-form" hidden>
      <fieldset data-role-fields disabled><legend data-role-title></legend>
        <p data-role-requirements></p>
        <label for="role-accounts">AI 계정</label><select id="role-accounts" required></select>
        <label for="role-Model">서비스 · 모델</label><select id="role-Model" required></select>
        <label for="role-Effort">추론 수준</label><select id="role-Effort" required></select>
        <label for="role-Tier">처리 속도</label><select id="role-Tier"></select>
        <p data-role-speed-note>Fast는 같은 모델을 더 빠르게 처리하며 사용량이 증가합니다.</p>
        <p data-role-options role="status"></p>
        <details><summary>같은 설정을 다른 역할에도 적용</summary><p>선택한 역할마다 지원 여부를 검증한 뒤 함께 저장합니다. 해당 역할의 추가 요구사항은 유지합니다.</p><div data-role-copy></div></details>
        <button type="button" data-role-check>지원 여부 확인</button><button type="submit" data-role-save>변경 저장</button>
      </fieldset>
    </form>
    <p data-role-draft role="status"></p><button type="button" data-role-reset disabled>선택한 역할의 초안 버리기</button>
    <p data-role-validation role="status"></p>
    <p data-role-command role="status" aria-live="polite"></p><button type="button" data-role-retry hidden>저장 결과 다시 확인</button>
    <p data-role-error role="status"></p>`;
  arrangeSettingsForm(root);
  const find = selector => root.querySelector(selector);
  let model, selected = '', acceptedCommand;
  const drafts = new Map();
  const copyTargets = new Set();
  function entry() {
    if (!selected || !model?.current) return null;
    if (!drafts.has(selected)) drafts.set(selected, { route: roleDraft(model.current, selected), revision: model.current.Revision, dirty: false });
    return drafts.get(selected);
  }
  const updateCards = mountRoleCards(root, id => {
    selected = id; copyTargets.clear(); render();
    find('#role-accounts').focus();
  });
  function renderEditor() {
    const draft = entry();
    find('[data-role-form]').hidden = !draft;
    if (!draft) return;
    const route = draft.route, accounts = model.accounts ?? [];
    const account = accounts.find(a => a.ID === route.FixedAccount);
    const choice = account?.Models?.find(m => m.ID === route.Model);
    const fast = fastOption(choice);
    fillChoices(find('#role-accounts'), accounts.map(a => [a.ID, `${a.Name || '로그인 계정'}${a.Issue ? ' · 확인 필요' : ''}`]), route.FixedAccount, route.ApprovedPool?.length ? '기존 자동 계정 그룹 · 편집할 계정 선택' : '계정 선택');
    fillChoices(find('#role-Model'), (account?.Models ?? []).map(m => [m.ID, `OpenAI · ${modelLabel(m)}`]), route.Model, '모델 선택');
    fillChoices(find('#role-Effort'), (choice?.Efforts ?? []).map(e => [e, e]), route.Effort, '추론 수준 선택');
    fillChoices(find('#role-Tier'), [['', '표준'], ...(fast ? [[fast.ID, 'Fast']] : [])], route.Tier ?? '', '처리 속도 선택');
    find('[data-role-speed-note]').textContent = fast ? 'Fast · 같은 모델을 더 빠르게 처리하며 사용량이 증가합니다.' : 'Fast · 이 모델/계정의 현재 목록에서 지원이 확인되지 않았습니다.';
    const issues = selectionIssues(route, accounts);
    const conflict = draft.revision !== model.current.Revision;
    const registered = model.current.Registry.Roles.some(r => r.ID === selected);
    find('[data-role-title]').textContent = `${roles.find(([id]) => id === selected)[1]} · 모델 편집`;
    find('[data-role-fields]').disabled = !model.canMutate || !registered;
    find('[data-role-save]').disabled = !model.canMutate || conflict || !registered || issues.length > 0;
    find('[data-role-check]').disabled = find('[data-role-save]').disabled;
    find('[data-role-requirements]').textContent = registered ? '역할과 도구의 기존 권한은 유지됩니다.' : '등록되지 않은 역할입니다. 프로젝트의 역할 등록을 확인하세요.';
    find('[data-role-options]').textContent = issues.join(' ');
    find('[data-role-draft]').textContent = `${conflict ? '초안 충돌 · 최신 설정을 검토하고 초안을 다시 작성하세요. ' : ''}${draft.dirty ? '미저장 변경' : '저장된 설정'} · 다른 화면이나 역할로 이동해도 초안을 유지합니다.`;
    find('[data-role-reset]').disabled = !model.canMutate;
    const targets = find('[data-role-copy]'); targets.replaceChildren();
    for (const [id, label] of roles.filter(([id]) => id !== selected)) {
      const row = document.createElement('label'), checkbox = document.createElement('input');
      checkbox.type = 'checkbox'; checkbox.dataset.copyRole = id; checkbox.checked = copyTargets.has(id);
      checkbox.disabled = !model.current.Registry.Roles.some(r => r.ID === id) || drafts.get(id)?.dirty === true;
      checkbox.addEventListener('change', () => checkbox.checked ? copyTargets.add(id) : copyTargets.delete(id));
      row.append(checkbox, ` ${label}${drafts.get(id)?.dirty ? ' · 미저장 초안 있음' : ''}`); targets.append(row);
    }
  }
  function render() {
    if (!model) return;
    const cmd = model.command;
    if (cmd.state === 'accepted' && acceptedCommand !== cmd.payload.Command) {
      acceptedCommand = cmd.payload.Command;
      for (const [id, draft] of drafts) {
        const saved = cmd.payload.Routes.find(r => r.Role === id);
        // Only clear drafts actually included in this save; unrelated unsaved
        // roles retain their old base and surface a conflict after refresh.
        if (saved && model.savedRoles?.includes(id)) drafts.delete(id);
      }
    }
    for (const [id, draft] of drafts) if (!draft.dirty) drafts.delete(id);
    updateCards(model.current, !model.busy && model.command.state !== 'pending', model.accounts, drafts);
    find('[data-role-project]').textContent = `프로젝트 · ${model.project}`;
    find('[data-role-refresh]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-role-current]').textContent = `${model.freshness === 'current' ? '현재 설정' : '설정 조회 필요 · 저장 잠김'} · ${model.context?.Mutations ? '편집 가능' : '읽기 전용'}${model.busy ? ' · 저장/검증 중' : ''}`;
    renderEditor();
    const v = model.validation;
    find('[data-role-validation]').textContent = v ? v.Valid ? '지원 여부 확인 완료' : `지원 여부 확인 실패 · ${v.Issues.map(i => i.Code).join(' / ')} · 계정 목록을 새로고침하고 지원되는 옵션을 선택하세요.` : '';
    const reason = cmd.reason?.includes('role_catalog_changed') ? '모델 지원 정보가 바뀌었습니다. 계정 목록을 새로고침하고 지원되는 옵션을 다시 선택하세요.' : cmd.reason;
    find('[data-role-command]').textContent = ({ idle: '', pending: '저장 결과 미확인 · 원본을 보존했습니다.', accepted: '저장 완료', rejected: '저장 거부' }[cmd.state]) + (reason ? ` · ${reason}` : '');
    find('[data-role-retry]').hidden = !cmd.retryable;
    find('[data-role-retry]').disabled = model.busy || model.refreshing;
    find('[data-role-error]').textContent = model.error;
  }
  async function action(fn) { try { await fn(); } catch (error) { model.error = error.message; render(); } }
  async function refresh() {
    if (!model || model.busy || model.refreshing) return;
    await model.refresh();
    if (model.freshness !== 'current') return;
    await action(async () => { await model.accountChoices(); render(); });
  }
  for (const [id, key] of [['accounts', 'FixedAccount'], ['Model', 'Model'], ['Effort', 'Effort'], ['Tier', 'Tier']]) {
    find(`#role-${id}`).addEventListener('change', event => {
      if (!model.canMutate) return;
      const draft = entry(); draft.route[key] = event.target.value; draft.dirty = true;
      model.validation = null; model.error = ''; render();
    });
  }
  function readRoutes() {
    const draft = entry();
    const route = selectedRoute(draft.route, model.accounts ?? [], model.accountPolicy);
    return [route, ...[...copyTargets].map(id => ({ ...structuredClone(route), Role: id, RequiredCapabilities: roleDraft(model.current, id).RequiredCapabilities ?? [] }))];
  }
  find('[data-role-form]').addEventListener('submit', event => {
    event.preventDefault();
    void action(async () => {
      const routes = readRoutes(); model.savedRoles = routes.map(r => r.Role);
      await model.saveRoutes(routes, entry().revision);
    });
  });
  find('[data-role-check]').addEventListener('click', () => void action(() => model.check(readRoutes()[0], entry().revision)));
  find('[data-role-refresh]').addEventListener('click', refresh);
  find('[data-role-reset]').addEventListener('click', () => { if (model.canMutate) { drafts.delete(selected); model.validation = null; render(); } });
  find('[data-role-retry]').addEventListener('click', () => void model.retry());
  return { refresh, connect(project, api) {
    if (model && model.project !== project) throw new Error('다른 프로젝트는 새 화면에서 연결하세요. 이 화면의 초안은 원래 프로젝트에 보존됩니다.');
    if (!model) model = new RoleSettingsController(project, api, render);
    else model.api = api;
    render();
  } };
}
