import { AccountSettingsController } from './account-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { mountAccountTable } from './settings-summaries.js';

export function mountAccountSettings(shell) {
  const root = shell.slot('global-settings');
  root.classList.add('settings-editor-body');
  root.innerHTML = `
    <h3>전역 Provider account · Studio</h3>
    <p>현재 지원: Codex (OpenAI) 자체 OAuth. 다른 Project도 같은 account/group을 공유합니다. Secret은 provider 인증 창에서만 입력하며 서버 보안 저장소에 보관합니다. API key/token 입력·조회·복사는 제공하지 않습니다.</p>
    <button type="button" data-account-refresh disabled>전역 account 새로고침</button><p data-account-freshness role="status">Project 연결 후 관리자 권한으로 조회하세요.</p>
    <form data-account-create class="task-form"><fieldset data-account-create-fields disabled><legend>Account 등록 · 인증 전 비활성</legend><label for="account-new-name">표시 이름 (secret 금지)</label><input id="account-new-name" required maxlength="256" autocomplete="off"><button type="submit">Account 등록</button></fieldset></form>
    <label for="account-choice">편집할 account</label><select id="account-choice" disabled><option value="">Account 선택</option></select>
    <p data-account-current role="status"></p><pre data-account-metadata></pre>
    <form data-account-edit class="task-form"><fieldset data-account-edit-fields disabled><legend>선택한 account 수정</legend>
      <label for="account-name">표시 이름</label><input id="account-name" required maxlength="256" autocomplete="off"><button type="submit" data-account-rename>이름 저장</button>
      <label for="account-concurrency">운영 호출 동시성 상한 (1–1000)</label><input id="account-concurrency" type="number" min="1" max="1000" step="1">
      <label for="account-priority">Priority (-1000000–1000000)</label><input id="account-priority" type="number" min="-1000000" max="1000000" step="1">
      <button type="button" data-account-configure>운영 한도 / priority 저장</button>
      <button type="button" data-account-observe>모델 카탈로그 / 사용량 다시 조회</button>
      <p>운영 상한은 원격 RPM/TPM·지출 한도나 Flow 예약 보장이 아닙니다. 축소해도 기존 예약·unknown effect는 사라지지 않습니다. 계정 설정 변경 후 카탈로그를 다시 조회해 새 revision으로 역할 모델을 검증하세요. 조회는 모델 작업을 실행하거나 한도를 변경하지 않습니다.</p>
      <button type="button" data-account-login>OAuth 연결 / credential 교체</button>
      <label><input id="account-confirm" type="checkbox"> 전역 영향과 진행 중 호출은 취소되지 않음을 확인했습니다.</label>
      <button type="button" data-account-disable>계정 사용 중지 · 새 호출 제외</button><button type="button" data-account-disconnect>연결 해제 · credential 폐기</button>
    </fieldset></form>
    <p>Quota group은 Studio가 검증한 workspace identity로 고정됩니다. Secret 교체는 동일 principal 재인증이며 group 이동이나 hard delete를 제공하지 않습니다. 과거 Run snapshot·invocation binding·미정산 history는 보존됩니다. 기존 호출 cancel/reconciliation은 별도 절차입니다.</p>
    <p data-account-draft role="status"></p><button type="button" data-account-reset disabled>초안을 버리고 최신 account로 다시 작성</button>
    <p data-account-command role="status" aria-live="polite">Account command 없음</p><button type="button" data-account-retry hidden>동일 원본 command 재확인</button>
    <details><summary>마지막 metadata command / owner receipt</summary><p>페이지를 닫기 전 미확인 metadata command를 보존하세요. 인증 갱신은 현재 화면의 원본을 유지합니다. OAuth URL/secret은 이 기록에 포함되지 않습니다.</p><pre data-account-receipt></pre></details>
    <p data-account-login-status role="status">OAuth 시도 없음</p><button type="button" data-account-status disabled>OAuth 상태 조회</button><button type="button" data-account-cancel disabled>OAuth 로그인 시도만 취소</button>
    <details><summary>마지막 카탈로그 / 사용량 관측</summary><p data-account-observation-status role="status">관측 없음</p><pre data-account-observation></pre></details>
    <p data-account-error role="status"></p>`;
  arrangeSettingsForm(root);
  const find = selector => root.querySelector(selector);
  const updateTable = mountAccountTable(root, id => {
    find('#account-choice').value = id;
    find('#account-choice').dispatchEvent(new Event('change'));
    editPanel.open = true; find('#account-name').focus();
  });
  const editPanel = document.createElement('details'); editPanel.className = 'settings-disclosure';
  const editTitle = document.createElement('summary'); editTitle.textContent = '선택한 계정 관리'; editPanel.append(editTitle);
  find('[data-account-edit]').before(editPanel); editPanel.append(find('[data-account-edit]'));
  let model, draftRevision = null, dirty = false, accepted;
  const selected = () => model?.accounts.find(a => a.ID === find('#account-choice').value);
  function reset() {
    const a = selected(); draftRevision = a?.Revision ?? null; dirty = false;
    find('#account-name').value = a?.Name ?? '';
    find('#account-concurrency').value = a?.Concurrency || '';
    find('#account-priority').value = a?.Priority ?? 0;
    find('#account-confirm').checked = false;
  }
  function render() {
    if (!model) return;
    const choice = find('#account-choice'), prior = choice.value;
    choice.replaceChildren(new Option('Account 선택', ''), ...model.accounts.map(a => new Option(`${a.Name} · ${a.ID}`, a.ID)));
    choice.value = prior;
    const cmd = model.command;
    if (cmd.state === 'accepted' && accepted !== cmd.payload.Command) { accepted = cmd.payload.Command; dirty = false; }
    if (!dirty) reset();
    const a = selected(), conflict = a && draftRevision !== a.Revision;
    updateTable(model.accounts, model.canMutate);
    const mutable = model.canMutate && !!a && !conflict;
    choice.disabled = model.busy || cmd.state === 'pending';
    find('[data-account-refresh]').disabled = model.busy;
    find('[data-account-create-fields]').disabled = !model.canMutate;
    find('[data-account-edit-fields]').disabled = !mutable;
    find('[data-account-reset]').disabled = !model.canMutate || !a;
    find('[data-account-configure]').disabled = !mutable || !a.Active || a.Auth !== 'ready';
    find('[data-account-observe]').disabled = !mutable || !a.Active || a.Auth !== 'ready';
    for (const action of ['disable', 'disconnect']) find(`[data-account-${action}]`).disabled = !mutable || !find('#account-confirm').checked;
    find('[data-account-login]').disabled = !mutable || ['waiting', 'verifying'].includes(model.login?.State);
    find('[data-account-freshness]').textContent = `${model.freshness === 'current' ? 'Owner 조회 snapshot' : '미조회 / 이전 snapshot · mutation 잠김'} · ${model.mutations ? '관리자 mutation 허용' : '읽기 전용 / 권한 미확인'}`;
    find('[data-account-current]').textContent = a ? `${a.Active ? 'Enabled' : 'Disabled'} · 인증 ${a.Auth} · revision ${a.Revision}` : 'Account를 선택하세요.';
    find('[data-account-metadata]').textContent = a ? JSON.stringify(a, null, 2) : '';
    find('[data-account-draft]').textContent = `${conflict ? '초안 revision 충돌 · 최신 snapshot을 검토하세요. ' : ''}초안 ${draftRevision ?? '없음'} / 현재 ${a?.Revision ?? '없음'}`;
    find('[data-account-command]').textContent = `${cmd.state}${cmd.receipt ? ` · 적용 revision ${cmd.receipt.Account.Revision}` : ''}${cmd.reason ? ` · ${cmd.reason}` : ''}`;
    find('[data-account-receipt]').textContent = cmd.payload ? JSON.stringify(cmd, null, 2) : '';
    find('[data-account-retry]').hidden = !cmd.retryable;
    find('[data-account-retry]').disabled = model.busy;
    find('[data-account-login-status]').textContent = model.login ? `OAuth ${model.login.State} · ${model.login.ID} · 활성화는 owner 상태 조회로만 확인합니다.` : 'OAuth 시도 없음';
    find('[data-account-status]').disabled = model.busy || !model.login;
    find('[data-account-cancel]').disabled = model.busy || !model.login || !model.mutations;
    find('[data-account-error]').textContent = model.error;
    const observed = model.observation?.Account === a?.ID ? model.observation : null;
    find('[data-account-observation-status]').textContent = observed ? (observed.AccountRevision === a.Revision ? 'Owner 관측 snapshot · 역할 설정에 catalog revision을 사용하세요. 실행 전 유효성은 다시 검증됩니다.' : '계정 변경 전 관측 · 다시 조회하세요.') : '선택한 account의 관측 없음';
    find('[data-account-observation]').textContent = observed ? JSON.stringify(observed, null, 2) : '';
  }
  async function action(fn) { try { await fn(); } catch (error) { model.error = error.message; render(); } }
  const draft = () => ({ Account: selected()?.ID, Revision: draftRevision });
  find('[data-account-refresh]').onclick = () => model?.refresh();
  find('#account-choice').onchange = () => { reset(); render(); };
  find('[data-account-reset]').onclick = () => { reset(); render(); };
  find('[data-account-edit]').oninput = () => { dirty = true; render(); };
  find('[data-account-create]').onsubmit = event => { event.preventDefault(); void action(() => model.submit('create', { Name: find('#account-new-name').value.trim() })); };
  find('[data-account-edit]').onsubmit = event => { event.preventDefault(); void action(() => model.submit('rename', { ...draft(), Name: find('#account-name').value.trim() })); };
  find('[data-account-configure]').onclick = () => action(() => {
    const concurrency = Number(find('#account-concurrency').value), priority = Number(find('#account-priority').value);
    if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 1000 || !Number.isInteger(priority) || Math.abs(priority) > 1000000) throw new Error('운영 상한 / priority 범위를 확인하세요.');
    return model.submit('configure', { ...draft(), Concurrency: concurrency, Priority: priority });
  });
  find('[data-account-observe]').onclick = () => action(() => model.observe(selected()?.ID));
  for (const name of ['disable', 'disconnect']) find(`[data-account-${name}]`).onclick = () => { if (find('#account-confirm').checked) void action(() => model.submit(name, draft())); };
  find('[data-account-login]').onclick = () => {
    // Open synchronously on the user gesture, then detach opener before navigation.
    const popup = window.open('about:blank', '_blank');
    if (!popup) { model.error = '인증 창이 차단되었습니다. 팝업을 허용하고 다시 시도하세요.'; render(); return; }
    popup.opener = null;
    let navigated = false;
    void action(async () => {
      try { await model.begin(selected()?.ID, draftRevision, url => { popup.location.replace(url); navigated = true; }); }
      finally { if (!navigated) popup.close(); }
    });
  };
  find('[data-account-retry]').onclick = () => model?.retry();
  find('[data-account-status]').onclick = () => model?.loginAction('status');
  find('[data-account-cancel]').onclick = () => model?.loginAction('cancel');
  return { refresh: () => model?.refresh(), connect(project, api) { if (!model) model = new AccountSettingsController(project, api, render); else void model.refresh(); render(); } };
}
