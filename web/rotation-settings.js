import { recoveryStore, commandStatus } from './recovery-store.js';
import { RotationSettingsController, rotationModes } from './rotation-settings-model.js';
import { arrangeSettingsForm } from './settings-view.js';
import { icon } from './lucide.js';

export function mountRotationSettings(shell) {
  const root = document.createElement('section');
  root.className = 'settings-editor-body';
  shell.slot('rotation-settings').append(root);
  root.innerHTML = `
    <h3>계정 자동 선택</h3>
    <button type="button" data-rotation-refresh disabled>새로고침</button><p data-rotation-freshness role="status"></p>
    <form data-rotation-form class="task-form"><fieldset data-rotation-fields disabled><legend>OpenAI 선택 정책</legend>
      <div class="policy-choice-grid">${[['continuity','git-branch','연속성 우선','사용 가능한 직전 계정을 우선합니다.'],['sequential','rotate-cw','순차 분산','새 실행을 승인된 계정에 순서대로 배정합니다.'],['headroom','activity','여유 우선','예약 점유율이 낮은 계정을 우선합니다.']].map(([mode,glyph,label,description]) => `<button type="button" class="policy-choice" data-rotation-mode="${mode}" aria-pressed="${mode === 'continuity'}">${icon(glyph)}<strong>${label}</strong><span>${description}</span></button>`).join('')}</div>
      <label class="sr-only" for="rotation-mode">계정 선택 방식</label><select id="rotation-mode" class="sr-only" tabindex="-1" aria-hidden="true"><option value="continuity">연속성 우선</option><option value="sequential">순차 분산</option><option value="headroom">여유 우선</option></select>
      <button type="submit">정책 저장</button>
    </fieldset></form>
    <p data-rotation-draft role="status"></p><button type="button" data-rotation-reapply hidden>내 선택을 최신 설정에 다시 적용</button><button type="button" data-rotation-reset disabled>변경 취소</button>
    <p data-rotation-application>저장만으로 역할의 계정 선택 방식이 바뀌지는 않습니다. 프로젝트 관리자가 자동 계정 선택을 사용하는 역할에 이 설정을 적용해야 새 작업 단계에서 사용됩니다.</p>
    <button type="button" data-rotation-roles>역할별 계정 설정 확인</button>
    <p>고정 계정을 선택한 역할에는 자동 선택을 적용하지 않습니다.</p>
    <p data-rotation-command role="status" aria-live="polite"></p><button type="button" data-rotation-retry hidden>저장 결과 다시 확인</button>
    <details><summary>기술 진단</summary><pre data-rotation-receipt></pre></details>
    <h4>작업 사용 현황</h4>
    <p>표시된 사용 현황은 Theora 내 작업 기준입니다. 구독 사용량은 AI 계정에서 확인하세요.</p>
    <p data-resource-status role="status"></p><ul data-resource-list></ul>
    <h4>계정 선택 기록</h4>
    <div data-selection-list></div><button type="button" data-resource-more disabled>선택 이력 다음 50개</button>
`;
  arrangeSettingsForm(root);
  const find = s => root.querySelector(s);
  find('[data-rotation-roles]').onclick = () => shell.navigate('agents');
  for (const choice of root.querySelectorAll('[data-rotation-mode]')) choice.addEventListener('click', () => {
    find('#rotation-mode').value = choice.dataset.rotationMode;
    find('#rotation-mode').dispatchEvent(new Event('input', { bubbles: true }));
  });
  let model, dirty = false, base = null, accepted, recovery;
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
    find('[data-rotation-reapply]').hidden = !conflict;
    find('[data-rotation-reapply]').disabled = !model.canMutate;
    try { recovery?.write({ dirty, base, mode:find('#rotation-mode').value }); } catch { model.recoveryError = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
    find('[data-rotation-reset]').disabled = !model.canMutate;
    find('[data-rotation-freshness]').textContent = model.error || (model.freshness !== 'current' ? '설정을 불러오지 못했습니다. 새로고침하세요.' : !model.context?.Mutations ? '읽기 전용 · 편집 권한이 필요합니다.' : '');
    find('[data-rotation-draft]').textContent = conflict ? `충돌 · 최신: ${rotationModes[model.policy?.Mode] || '조회 필요'} / 내 변경: ${rotationModes[find('#rotation-mode').value]}` : dirty ? '수정 중 · 저장하지 않은 변경이 있습니다.' : rotationModes[model.policy?.Mode] || '';
    find('[data-rotation-command]').textContent = commandStatus(model);
    find('[data-rotation-receipt]').textContent = cmd.payload ? JSON.stringify(cmd, null, 2) : '';
    find('[data-rotation-retry]').hidden = !cmd.retryable;
    find('[data-rotation-retry]').disabled = model.busy;
    find('[data-resource-status]').textContent = model.resourceError || (model.resourceBusy ? '사용 현황을 불러오는 중입니다.' : '');
    const list = find('[data-resource-list]'); list.replaceChildren();
    for (const r of model.resources?.Flow.Data ?? []) {
      const item = document.createElement('li');
      item.textContent = `${({account:'계정',provider:'서비스',workspace:'작업 공간',shared_group:'공유 자원'})[r.Kind] || '실행 자원'} · 동시 한도 ${r.Capacity} / 사용 중 ${r.Held} / 현재 프로젝트 ${r.ProjectHeld}${r.Quarantined ? ` / 결과 확인 필요 ${r.Quarantined}` : ''}`;
      list.append(item);
    }
    if (!list.childNodes.length) list.textContent = model.resources ? '등록된 Flow resource 없음 · 무제한을 뜻하지 않습니다.' : '조회 기록 없음';
    const selections = find('[data-selection-list]'); selections.replaceChildren();
    for (const item of model.resources?.Studio.Data.Entries ?? []) {
      const detail = document.createElement('details'), summary = document.createElement('summary'), evidence = document.createElement('pre'), usage = document.createElement('p');
      summary.textContent = `${item.Project === model.project ? '현재 프로젝트' : '다른 프로젝트'} · ${({run_continuity:'이전 계정 유지',continuity:'연속성 우선',sequential:'순차 분산',headroom:'여유 우선'})[item.Reason] || '계정 선택 기록'}`;
      usage.textContent = item.Usage ? '보고된 사용량은 기술 진단에서 확인할 수 있습니다.' : '사용량을 확인할 수 없습니다.';
      evidence.textContent = JSON.stringify(item, null, 2); const diagnostic = document.createElement('details'), heading = document.createElement('summary'); heading.textContent = '기술 진단'; diagnostic.append(heading, evidence); detail.append(summary, usage, diagnostic); selections.append(detail);
    }
    if (!selections.childNodes.length) selections.textContent = '선택 이력 없음 / 미조회';
    find('[data-resource-more]').disabled = model.resourceBusy || !model.resources?.Studio.Data.More;
  }
  find('[data-rotation-refresh]').onclick = () => model?.refresh();
  const editPolicy = () => { dirty = true; render(); };
  find('#rotation-mode').onchange = editPolicy;
  find('#rotation-mode').oninput = editPolicy;
  find('[data-rotation-reapply]').onclick = () => { if (model.canMutate) { base = model.policy.Revision; dirty = true; render(); } };
  find('[data-rotation-reset]').onclick = () => { reset(); render(); };
  find('[data-rotation-form]').onsubmit = async event => { event.preventDefault(); try { await model?.save(find('#rotation-mode').value, base); } catch (error) { model.error = error.message; render(); } };
  find('[data-rotation-retry]').onclick = () => model?.retry();
  find('[data-resource-more]').onclick = () => model?.loadResources(true);
  return { refresh: () => model?.refresh(), connect(project, api) { if (!model) { model = new RotationSettingsController(project, api, render); recovery = recoveryStore('rotation-draft',project); try { const saved = recovery.read(); if (saved?.dirty) { dirty = true; base = saved.base; find('#rotation-mode').value = saved.mode; } } catch { model.recoveryError = '저장한 초안을 읽지 못했습니다.'; } } else { model.api = api; void model.refresh(); } render(); } };
}
