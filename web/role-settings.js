import { RoleSettingsController, roles, roleDraft } from './role-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { mountRoleCards } from './settings-summaries.js';

export function mountRoleSettings(root) {
  root.innerHTML = `
    <h3>Project 역할별 모델</h3>
    <p>Implementer / 독립 Reviewer / Fixer / Conductor의 이후 새 NodeRun admission에 적용합니다. 기존 Run snapshot·invocation binding은 바뀌지 않습니다. 모델 capability는 Tool 권한이 아니며 Flow budget·concurrency 및 Studio 실행 프로필 명시 승인과 별개입니다.</p>
    <button type="button" data-role-refresh disabled>Crew 역할 설정 새로고침</button>
    <p data-role-current role="status">현재 Project 연결 후 조회하세요.</p>
    <form data-role-form class="task-form">
      <fieldset data-role-fields disabled><legend>역할 route 편집 · 자동 fallback 없음</legend>
        <label for="role-choice">역할</label><select id="role-choice">${roles.map(([id, label]) => `<option value="${id}">${label}</option>`).join('')}</select>
        <p data-role-requirements></p>
        ${[['Provider', 'Provider'], ['Model', 'Model ID'], ['Protocol', '관측 protocol'], ['Effort', 'Reasoning effort'], ['Tier', 'Service tier (빈 값 허용)'], ['RequiredCapabilities', '추가 capability (쉼표 구분)']].map(([id, label]) => `<label for="role-${id}">${label}</label><input id="role-${id}" autocomplete="off" spellcheck="false" ${['Provider', 'Model', 'Protocol', 'Effort'].includes(id) ? 'required' : ''}>`).join('')}
        <label for="role-reserve">명시적 local reserve tokens</label><input id="role-reserve" type="number" min="1" max="9007199254740991" step="1" required>
        <label for="role-mode">계정 선택 방식</label><select id="role-mode"><option value="pool">승인 pool</option><option value="fixed">고정 account · rotation 없음</option></select>
        <label for="role-accounts">Account ID와 exact catalog revision (한 줄에 account=revision)</label><textarea id="role-accounts" rows="4" required spellcheck="false" aria-describedby="role-account-help"></textarea>
        <button type="button" data-role-catalog>계정의 최신 모델 목록 불러오기</button><p data-role-catalog-status role="status"></p><datalist id="role-model-options"></datalist>
        <p id="role-account-help">고정 방식은 한 account만 입력하세요. Pool은 Project 승인 subset만 사용하며 전역 전체 계정을 허용하지 않습니다. 저장된 Studio 관측만 검증하고 미관측·stale catalog를 지원으로 간주하지 않습니다. Secret이나 credential을 입력하지 마세요.</p>
        <label for="role-policy">Studio route policy ID</label><input id="role-policy" required autocomplete="off">
        <label for="role-policy-revision">Route policy revision</label><input id="role-policy-revision" required autocomplete="off">
        <button type="button" data-role-check>Studio catalog 검증</button><button type="submit" data-role-save>Crew 역할 모델 저장</button>
      </fieldset>
    </form>
    <p data-role-draft role="status">초안 조회 전</p><button type="button" data-role-reset disabled>초안을 버리고 최신 Crew revision으로 다시 작성</button>
    <p data-role-validation role="status">검증 전 · 실행 허가 없음</p>
    <details><summary>Studio catalog validation · 적용 대상 초안 원본</summary><pre data-role-validation-json></pre></details>
    <p data-role-command role="status" aria-live="polite">역할 command 없음</p><button type="button" data-role-retry hidden>동일 원본 Crew command 재확인</button>
    <details><summary>마지막 Crew command / 적용 revision receipt</summary><p>재접속 전 미확인 command 원본을 보존하세요. 인증 갱신은 현재 화면의 원본을 유지합니다.</p><pre data-role-command-json></pre></details>
    <form data-role-query class="task-form"><label for="role-history-revision">과거 Crew exact revision</label><input id="role-history-revision" type="number" min="1" max="9007199254740991" step="1" required><button type="submit" data-role-query-button disabled>과거 설정 조회</button></form>
    <details><summary>과거 Crew 설정 · 현재 Run과 별개</summary><pre data-role-history></pre></details>
    <p data-role-error role="status"></p>`;
  arrangeSettingsForm(root);
  const find = selector => root.querySelector(selector);
  find('#role-Model').setAttribute('list', 'role-model-options');
  const updateCards = mountRoleCards(root, id => {
    if (!model?.canMutate) return;
    find('#role-choice').value = id;
    find('#role-choice').dispatchEvent(new Event('change'));
    editor.open = true;
    find('#role-Provider').focus();
  });
  const editor = document.createElement('details'); editor.className = 'settings-disclosure';
  const editorTitle = document.createElement('summary'); editorTitle.textContent = '역할 모델 편집'; editor.append(editorTitle);
  find('[data-role-form]').before(editor); editor.append(find('[data-role-form]'));
  let model, draftRevision = null, dirty = false, acceptedCommand;
  const json = (selector, value) => { find(selector).textContent = value ? JSON.stringify(value, null, 2) : '조회 전'; };
  function reset() {
    if (!model?.current) return;
    const draft = roleDraft(model.current, find('#role-choice').value);
    for (const key of ['Provider', 'Model', 'Protocol', 'Effort', 'Tier']) find(`#role-${key}`).value = draft[key] ?? '';
    find('#role-RequiredCapabilities').value = (draft.RequiredCapabilities ?? []).join(', ');
    find('#role-reserve').value = draft.LocalReserveTokens || '';
    find('#role-mode').value = draft.FixedAccount ? 'fixed' : 'pool';
    find('#role-accounts').value = (draft.FixedAccount ? [draft.FixedAccount] : draft.ApprovedPool ?? []).map(id => `${id}=${draft.CatalogRevisions?.[id] ?? ''}`).join('\n');
    find('#role-policy').value = draft.Policy.ID;
    find('#role-policy-revision').value = draft.Policy.Revision;
    draftRevision = model.current.Revision; dirty = false; model.validation = null;
  }
  function readDraft() {
    const route = { Role: find('#role-choice').value };
    for (const key of ['Provider', 'Model', 'Protocol', 'Effort', 'Tier']) {
      const value = find(`#role-${key}`).value.trim();
      if (value) route[key] = value;
    }
    route.RequiredCapabilities = find('#role-RequiredCapabilities').value.split(',').map(s => s.trim()).filter(Boolean);
    route.LocalReserveTokens = Number(find('#role-reserve').value);
    if (!Number.isSafeInteger(route.LocalReserveTokens) || route.LocalReserveTokens < 1) throw new Error('local reserve는 1 이상 안전한 정수여야 합니다.');
    const entries = find('#role-accounts').value.trim().split('\n').map(line => line.trim().split('=').map(s => s.trim()));
    if (entries.some(pair => pair.length !== 2 || pair.some(s => !s || /\s/.test(s))) || new Set(entries.map(([id]) => id)).size !== entries.length) throw new Error('서로 다른 account=exact catalog revision을 한 줄씩 입력하세요.');
    route.CatalogRevisions = Object.fromEntries(entries);
    if (find('#role-mode').value === 'fixed') {
      if (entries.length !== 1) throw new Error('고정 account는 하나만 선택하세요.');
      route.FixedAccount = entries[0][0];
    } else route.ApprovedPool = entries.map(([id]) => id);
    route.Policy = { ID: find('#role-policy').value.trim(), Revision: find('#role-policy-revision').value.trim() };
    return route;
  }
  function render() {
    if (!model) return;
    const cmd = model.command, current = model.current;
    updateCards(current, model.canMutate);
    if (cmd.state === 'accepted' && acceptedCommand !== cmd.payload.Command) { acceptedCommand = cmd.payload.Command; dirty = false; }
    if (current && !model.busy && cmd.state !== 'pending' && (!dirty || draftRevision === null)) reset();
    const conflict = current && draftRevision !== current.Revision;
    const registered = current?.Registry.Roles.some(r => r.ID === find('#role-choice').value);
    find('[data-role-fields]').disabled = !model.canMutate;
    find('[data-role-save]').disabled = !model.canMutate || conflict || !registered;
    find('[data-role-check]').disabled = !model.canMutate || conflict || !registered;
    find('[data-role-refresh]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-role-reset]').disabled = !model.canMutate;
    find('[data-role-query-button]').disabled = model.busy || model.refreshing || model.looking;
    find('[data-role-current]').textContent = `${model.freshness === 'current' ? 'Owner 조회 snapshot' : '조회 전 / 이전 snapshot · 저장 잠김'} · Crew revision ${current?.Revision ?? '미조회'} · ${model.context?.Mutations ? 'mutation 허용' : '읽기 전용 / 권한 미확인'}`;
    find('[data-role-draft]').textContent = `${conflict ? '초안 충돌 · ' : ''}초안 revision ${draftRevision ?? '미조회'} / 현재 ${current?.Revision ?? '미조회'}${dirty ? ' · 수정 중' : ''}`;
    find('[data-role-requirements]').textContent = registered ? '기존 Role / Profile capability 요구사항은 추가 요구사항과 함께 Studio가 검증하며 이 폼에서 줄이지 않습니다.' : '이 역할은 Crew에 등록되어 있지 않습니다. Registry를 임의 생성하지 않습니다.';
    const v = model.validation;
    find('[data-role-validation]').textContent = v ? v.Valid ? '✓ Studio catalog 검증 통과 · 조회 시점 evidence이며 dispatch 시 재검증합니다.' : `! Studio 검증 오류 · ${v.Issues.map(i => `${i.Account ?? ''}: ${i.Code}`).join(' / ')}` : '검증 전 · 모델 지원 / 실행 허가를 추정하지 않습니다.';
    json('[data-role-validation-json]', v);
    find('[data-role-command]').textContent = `${{ idle: '역할 command 없음', pending: '… pending · 결과 미확인', accepted: '✓ accepted · Crew receipt 확인', rejected: '! rejected · owner 거부' }[cmd.state]}${cmd.payload ? ` · ${cmd.payload.Command}` : ''}${cmd.receipt ? ` · 적용 revision ${cmd.receipt.Revision}` : ''}${cmd.reason ? ` · ${cmd.reason}` : ''}`;
    json('[data-role-command-json]', cmd.payload && cmd);
    find('[data-role-retry]').hidden = !cmd.retryable;
    find('[data-role-retry]').disabled = model.busy || model.refreshing || model.looking;
    json('[data-role-history]', model.history);
    find('[data-role-error]').textContent = model.error;
  }
  async function action(fn) { try { await fn(); } catch (error) { model.error = error.message; render(); } }
  find('[data-role-refresh]').addEventListener('click', () => model?.refresh());
  find('[data-role-retry]').addEventListener('click', () => model?.retry());
  find('[data-role-reset]').addEventListener('click', () => { if (model?.canMutate) { reset(); render(); } });
  find('#role-choice').addEventListener('change', () => { reset(); render(); });
  find('[data-role-form]').addEventListener('input', () => { dirty = true; if (model) model.validation = null; render(); });
  find('[data-role-check]').addEventListener('click', () => { dirty = true; void action(() => model.check(readDraft(), draftRevision)); });
  find('[data-role-catalog]').addEventListener('click', () => {
    dirty = true;
    void action(async () => {
      const ids = find('#role-accounts').value.split(/\r?\n/).map(line => line.trim().split('=')[0]).filter(Boolean);
      find('[data-role-catalog-status]').textContent = '계정의 최신 모델 목록 조회 중';
      let observed;
      try { observed = await model.observeAccounts(ids); }
      catch (error) { find('[data-role-catalog-status]').textContent = '조회 실패 · 기존 카탈로그 초안을 유지했습니다.'; throw error; }
      find('#role-accounts').value = observed.map(value => `${value.Account}=${value.Revision}`).join('\n');
      const models = observed[0].Models.filter(value => observed.every(account => account.Models.some(other => other.ID === value.ID)));
      find('#role-model-options').replaceChildren(...models.map(value => new Option(value.ID, value.ID)));
      model.validation = null;
      find('[data-role-catalog-status]').textContent = `공통 지원 모델 ${models.length}개 · 최신 카탈로그를 초안에 반영했습니다. 저장 전 검증하세요.`;
      render();
    });
  });
  find('[data-role-form]').addEventListener('submit', event => { event.preventDefault(); dirty = true; void action(() => model.save(readDraft(), draftRevision)); });
  find('[data-role-query]').addEventListener('submit', event => { event.preventDefault(); void action(() => model.lookup(find('#role-history-revision').value)); });
  return { refresh: () => model?.refresh(), connect(project, api) { if (!model) model = new RoleSettingsController(project, api, render); else void model.refresh(); render(); } };
}
