import { RotationSettingsController, rotationModes } from './rotation-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { icon } from './lucide.js';

export function mountRotationSettings(shell) {
  const root = document.createElement('section');
  root.className = 'settings-editor-body';
  shell.slot('rotation-settings').append(root);
  root.innerHTML = `
    <h3>전역 Rotation 정책 · Studio</h3>
    <p>현재 활성 provider: OpenAI / Codex. 다른 provider/model fallback은 별도 승인 정책이며 account rotation이 아닙니다.</p>
    <button type="button" data-rotation-refresh disabled>정책 / resource 새로고침</button><p data-rotation-freshness role="status"></p>
    <form data-rotation-form class="task-form"><fieldset data-rotation-fields disabled><legend>OpenAI 선택 정책</legend>
      <div class="policy-choice-grid">${[['continuity','git-branch','연속성 우선','사용 가능한 직전 계정을 우선합니다.'],['sequential','rotate-cw','순차 분산','새 Run을 승인된 계정에 순서대로 배정합니다.'],['headroom','activity','여유 우선','예약 점유율이 낮은 계정을 우선합니다.']].map(([mode,glyph,label,description]) => `<button type="button" class="policy-choice" data-rotation-mode="${mode}" aria-pressed="${mode === 'continuity'}">${icon(glyph)}<strong>${label}</strong><span>${description}</span></button>`).join('')}</div>
      <label class="sr-only" for="rotation-mode">새 admission이 참조할 정책</label><select id="rotation-mode" class="sr-only" tabindex="-1" aria-hidden="true"><option value="continuity">연속성 우선</option><option value="sequential">순차 분산</option><option value="headroom">여유 우선</option></select>
      <p>현재 Codex production의 rotation은 Run 사이의 최초 account 선택에 적용됩니다. 연속성 우선: 허용·가용한 직전 계정 유지. 순차 분산: Run 사이의 최초 account 선택을 순차 분산. 여유 우선: Flow의 현재 예약 점유율 기준이며 미보고 원격 quota를 추정하지 않습니다.</p>
      <p>Codex는 pool을 승인한 Run도 후속 invocation에서는 첫 account를 유지합니다. 이 선택 이유는 run_continuity이며 회전 횟수에서 제외됩니다. 다른 account/principal·catalog로 바꾸려면 새로 승인된 Run이 필요합니다.</p>
      <button type="submit">정책 저장</button>
    </fieldset></form>
    <p data-rotation-draft role="status"></p><button type="button" data-rotation-reset disabled>초안을 버리고 최신 revision으로 작성</button>
    <p>Revision 0은 미설정 기본값이며 실행 승인 정책이 아닙니다. 저장 후 Crew 역할의 policy revision을 새 revision으로 명시해야 새 NodeRun이 이를 고정합니다. 기존 Run은 admission의 허용 pool/고정 account·policy revision을 유지하고, 현재 invocation binding은 바뀌지 않습니다.</p>
    <p>고정 account는 rotation 대상이 아닙니다. 해당 account가 불가하면 대기/park하며 암묵적 fallback하지 않습니다. 기존 Run의 다음 호출도 현재 account 활성·권한·Flow capacity를 다시 검사합니다.</p>
    <p data-rotation-command role="status" aria-live="polite">Rotation command 없음</p><button type="button" data-rotation-retry hidden>동일 원본 command 재확인</button>
    <details><summary>원본 command / 적용 owner receipt</summary><p>재접속 시 현재 정책을 다시 조회합니다. 미확인 command는 인증 갱신 동안 유지되며 새 command로 바꾸지 않습니다. 페이지 종료 전 아래 원본 identity를 보존하세요.</p><pre data-rotation-receipt></pre></details>
    <h4>실제 resource 상태 · Flow / Studio</h4>
    <p>Flow 전역 reservation과 현재 Project 점유를 분리합니다. Shared group은 여러 account/Project가 공유합니다. 운영 capacity는 원격 quota가 아니며 차원별 예약 수를 합산하지 않습니다.</p>
    <p>원격 quota/RPM/TPM/지출 한도: 미보고 · 현재 owner query에 관측값이 없습니다. Cooldown 범위·reset/Retry-After: 미보고 · 저장된 cooldown 관측이 없습니다. 429나 시각 경과만으로 해제됐다고 판단하지 않습니다.</p>
    <p data-resource-status role="status"></p><ul data-resource-list></ul>
    <h4>선택 / 전환 이유와 invocation 이력</h4><p>전역 이력을 오래된 순서로 조회합니다. 각 항목의 실제 policy·admission 제약·reservation identity를 대조하세요. Usage는 provider 보고값이며 Flow 정산·잔여 예산을 뜻하지 않습니다.</p>
    <div data-selection-list></div><button type="button" data-resource-more disabled>선택 이력 다음 50개</button>
    <p>Unknown effect/quarantine은 trusted reconciliation 전까지 보존됩니다. 강제 slot 해제·성공 처리·재호출 버튼은 제공하지 않습니다.</p>`;
  arrangeSettingsForm(root);
  const find = s => root.querySelector(s);
  for (const choice of root.querySelectorAll('[data-rotation-mode]')) choice.addEventListener('click', () => {
    find('#rotation-mode').value = choice.dataset.rotationMode;
    find('#rotation-mode').dispatchEvent(new Event('input', { bubbles: true }));
  });
  let model, dirty = false, base = null, accepted;
  function reset() { base = model?.policy?.Revision ?? null; find('#rotation-mode').value = model?.policy?.Mode ?? 'continuity'; dirty = false; }
  function render() {
    if (!model) return;
    const cmd = model.command;
    if (cmd.state === 'accepted' && accepted !== cmd.payload.Command) { accepted = cmd.payload.Command; dirty = false; }
    if (!dirty) reset();
    for (const choice of root.querySelectorAll('[data-rotation-mode]')) choice.setAttribute('aria-pressed', String(choice.dataset.rotationMode === find('#rotation-mode').value));
    const conflict = base !== model.policy?.Revision;
    find('[data-rotation-fields]').disabled = !model.canMutate || conflict;
    find('[data-rotation-refresh]').disabled = model.busy || model.resourceBusy;
    find('[data-rotation-reset]').disabled = !model.canMutate;
    find('[data-rotation-freshness]').textContent = `${model.freshness === 'current' ? 'Owner 조회 snapshot' : '미조회 / 이전 snapshot · mutation 잠김'} · ${model.error}`;
    find('[data-rotation-draft]').textContent = `Expected policy revision ${base ?? '미조회'} / 현재 ${model.policy?.Revision ?? '미조회'} · ${conflict ? '초안 revision 충돌' : rotationModes[model.policy?.Mode] ?? '정책 조회 필요'}`;
    find('[data-rotation-command]').textContent = `${cmd.state}${cmd.receipt ? ` · 적용 revision ${cmd.receipt.Revision}` : ''} · ${cmd.reason ?? ''}`;
    find('[data-rotation-receipt]').textContent = cmd.payload ? JSON.stringify(cmd, null, 2) : '';
    find('[data-rotation-retry]').hidden = !cmd.retryable;
    find('[data-rotation-retry]').disabled = model.busy;
    find('[data-resource-status]').textContent = model.resourceError || (model.resourceBusy ? 'Resource 조회 중 · 이전 snapshot' : model.resources ? `Owner별 snapshot · ${model.resources.ObservedAt ?? ''} · cross-owner atomic snapshot 아님` : 'Resource 미조회');
    const list = find('[data-resource-list]'); list.replaceChildren();
    for (const r of model.resources?.Flow.Data ?? []) {
      const item = document.createElement('li');
      item.textContent = `${r.Kind} · ${r.Key} · 운영 capacity ${r.Capacity} / 전체 예약 ${r.Held} / 현재 Project ${r.ProjectHeld} / 다른 Project ${r.Held - r.ProjectHeld} / quarantine ${r.Quarantined}`;
      list.append(item);
    }
    if (!list.childNodes.length) list.textContent = model.resources ? '등록된 Flow resource 없음 · 무제한을 뜻하지 않습니다.' : '조회 기록 없음';
    const selections = find('[data-selection-list]'); selections.replaceChildren();
    for (const item of model.resources?.Studio.Data.Entries ?? []) {
      const detail = document.createElement('details'), summary = document.createElement('summary'), evidence = document.createElement('pre'), usage = document.createElement('p');
      summary.textContent = `${item.Project === model.project ? '현재 Project' : '다른 Project'} ${item.Project} · ${item.Invocation} · ${item.Route.Account} · 선택/전환 ${item.Reason} · ${item.ReservationReason || item.Effect}`;
      usage.textContent = item.Usage ? 'Usage: 아래 metric별 reported/source evidence를 확인하세요. Unknown 값은 0이나 잔여량이 아닙니다.' : 'Usage: 미보고 · 측정된 사용량 evidence 없음';
      evidence.textContent = JSON.stringify(item, null, 2); detail.append(summary, usage, evidence); selections.append(detail);
    }
    if (!selections.childNodes.length) selections.textContent = '선택 이력 없음 / 미조회';
    find('[data-resource-more]').disabled = model.resourceBusy || !model.resources?.Studio.Data.More;
  }
  find('[data-rotation-refresh]').onclick = () => model?.refresh();
  const editPolicy = () => { dirty = true; render(); };
  find('#rotation-mode').onchange = editPolicy;
  find('#rotation-mode').oninput = editPolicy;
  find('[data-rotation-reset]').onclick = () => { reset(); render(); };
  find('[data-rotation-form]').onsubmit = async event => { event.preventDefault(); try { await model?.save(find('#rotation-mode').value, base); } catch (error) { model.error = error.message; render(); } };
  find('[data-rotation-retry]').onclick = () => model?.retry();
  find('[data-resource-more]').onclick = () => model?.loadResources(true);
  return { refresh: () => model?.refresh(), connect(project, api) { if (!model) model = new RotationSettingsController(project, api, render); else void model.refresh(); render(); } };
}
