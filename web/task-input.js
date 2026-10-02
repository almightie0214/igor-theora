import { taskInputState } from './task-input-model.js';

export function createTaskInputView(model, requirements) {
  const root = document.createElement('section'); root.className = 'task-input-composer'; root.setAttribute('aria-label', 'Task 입력');
  const text = (tag, value) => { const node = document.createElement(tag); node.textContent = value; return node; };
  let lastSignature, composing = false;
  function render() {
    if (composing) return;
    const signature = JSON.stringify([model.status, model.busy, model.continuation, model.resumeStatus, model.error, model.queryError, model.receipt, model.loading, model.more, model.entries, model.candidates, model.selectedTarget, model.targetCommand, model.selecting, requirements.value?.RequirementsRevision, model.scope?.capture(model.scopeTarget), model.scope?.locked]);
    if (signature === lastSignature) return;
    lastSignature = signature;
    const focus = root.contains(document.activeElement) ? document.activeElement.dataset.inputControl : '';
    const selection = [document.activeElement?.selectionStart, document.activeElement?.selectionEnd];
    root.replaceChildren();
    const form = document.createElement('form'), row = document.createElement('div'); row.className = 'task-input-row';
    const body = document.createElement('textarea'); body.rows = 1; body.required = true; body.value = model.body; body.dataset.inputControl = 'body'; body.disabled = model.status === 'pending' || model.busy || !!model.continuation;
    body.placeholder = 'Send a message'; body.setAttribute('aria-label', 'Send a message');
    body.oninput = () => { model.body = body.value; model.persist(); };
    body.addEventListener('compositionstart', () => { composing = true; });
    body.addEventListener('compositionend', () => { composing = false; model.body = body.value; model.persist(); render(); });
    row.append(body); form.append(row);
    if ((model.candidates || []).length > 1) {
      const label = text('label', '입력 대상 작업'), target = document.createElement('select');
      target.append(new Option('대상 확인 필요 · 저장 후 대기', ''));
      for (const candidate of model.candidates) target.append(new Option(candidate.Name, candidate.Target));
      target.value = model.selectedTarget || ''; target.disabled = model.busy || model.status === 'pending';
      target.onchange = () => { model.selectedTarget = target.value; model.persist(); }; label.append(target); form.append(label);
    }
    const send = text('button', model.status === 'pending' || model.continuation ? '동일 입력 / 실행 결과 재확인' : '보내기'); send.type = 'submit'; send.dataset.inputControl = 'send'; send.disabled = model.busy;
    form.onsubmit = event => { event.preventDefault(); if (!composing) void model.submit(requirements.value?.RequirementsRevision); }; row.append(send);
    const owner = model.scope?.owner(model.scopeTarget);
    if (model.scope?.freshness === 'current' && ['continue', 'start', 'fresh_start'].includes(owner?.Action) && !model.continuation && model.status !== 'pending') {
      const resume = text('button', owner.Intent?.State === 'stopped' || owner.Action !== 'continue' ? '보내고 실행 시작' : '보내고 계속'); resume.type = 'button'; resume.disabled = model.busy || model.scope.locked; resume.dataset.inputControl = 'continue';
      const shown = model.scope.capture(model.scopeTarget);
      resume.onclick = () => void model.submit(requirements.value?.RequirementsRevision, true, shown); form.append(resume);
    }
    root.append(form);
    const status = text('p', model.error || (model.busy ? '전송 확인 중' : model.resumeStatus || (model.status === 'pending' ? '전송 확인 중 · 원문을 보존하고 같은 입력 ID로 재확인합니다.' : model.receipt ? taskInputState(model.receipt, model.candidates) : '')));
    status.setAttribute('role', 'status'); status.hidden = !status.textContent; root.append(status);
    if (model.queryError) { const queryStatus = text('p', model.queryError); queryStatus.dataset.inputQueryError = ''; queryStatus.setAttribute('role', 'status'); root.append(queryStatus); }
    if (model.receipt && requirements.value && model.receipt.RequirementsRevision !== String(requirements.value.RequirementsRevision)) {
      root.append(text('small', `접수한 입력의 기준 revision ${model.receipt.RequirementsRevision} · 현재 유효 요구사항 revision ${requirements.value.RequirementsRevision}`));
    }
    for (const entry of model.entries.filter(item => item.State === 'waiting' && !item.Target && !item.SelectedTarget)) {
      if (!model.candidates?.length) continue;
      const label = text('label', `저장된 입력의 대상 확인: ${entry.Body}`), select = document.createElement('select');
      for (const candidate of model.candidates) select.append(new Option(candidate.Name, candidate.Target));
      select.disabled = !!model.targetCommand || model.selecting;
      const choose = text('button', model.targetCommand?.MessageCommand === entry.Command ? '동일 대상 선택 결과 재확인' : '이 작업으로 입력 대상 확인');
      choose.type = 'button'; choose.disabled = model.selecting || !!model.targetCommand && model.targetCommand.MessageCommand !== entry.Command;
      choose.onclick = () => void model.selectTarget(entry.Command, select.value); label.append(select, choose); root.append(label);
    }
    if (model.more) { const more = text('button', '다음 입력 기록'); more.type = 'button'; more.onclick = () => void model.refresh(true); root.append(more); }
    if (focus) { const control = root.querySelector(`[data-input-control="${focus}"]`); control?.focus(); if (typeof selection[0] === 'number') control?.setSelectionRange(...selection); }
  }
  return { element: root, render };
}
