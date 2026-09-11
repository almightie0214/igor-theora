import { messageState } from './lane-messages-model.js';

// The page session owns the controller. Detaching a detail view must not discard
// an uncertain command or invalidate its in-flight response.
export function createLaneMessages(model) {
  let host;
  model.changed = render;
  function render() {
    if (!host?.isConnected) return;
    const focus = host.contains(document.activeElement) ? document.activeElement.dataset.messageControl : null;
    host.replaceChildren();
    const text = (tag, value) => { const e = document.createElement(tag); e.textContent = value; return e; };
    host.append(text('h4', '에이전트에게 메모'), text('p', '메모는 에이전트의 다음 응답 준비 시 전달됩니다. 목표·입력·권한 변경은 별도로 승인해야 합니다.'));
    const form = document.createElement('form'); form.className = 'task-form';
    const kindLabel = text('label', '메시지 종류');
    const kind = document.createElement('select'); kind.dataset.messageControl = 'kind';
    for (const [value, label] of [['note', '참고 메모'], ['goal_change', '목표 변경 · 별도 승인 필요'], ['input_change', '입력 변경 · 별도 승인 필요'], ['authority_change', '권한 변경 · 별도 승인 필요']]) kind.append(new Option(label, value));
    kind.value = model.kind; kind.disabled = model.status === 'pending'; kind.addEventListener('change', () => { model.kind = kind.value; model.persist(); }); kindLabel.append(kind);
    const label = text('label', '메시지 내용'); const body = document.createElement('textarea'); body.rows = 4; body.required = true; body.value = model.body; body.dataset.messageControl = 'body'; body.disabled = model.status === 'pending';
    body.addEventListener('input', () => { model.body = body.value; model.persist(); }); label.append(body);
    const submit = text('button', model.status === 'pending' ? '접수 결과 다시 확인' : '메모 보내기'); submit.type = 'submit'; submit.dataset.messageControl = 'submit'; submit.disabled = model.busy;
    form.append(kindLabel, label, submit); form.addEventListener('submit', event => { event.preventDefault(); void model.submit(); }); host.append(form);
    if (model.command) {
      const original = document.createElement('details'); original.append(text('summary', '기술 진단'), text('pre', JSON.stringify(model.command, null, 2))); host.append(original);
    }
    const status = text('p', model.busy ? '전송 중 · 접수 결과를 기다리고 있습니다.' : model.error || (model.status === 'pending' ? '접수 결과를 확인하지 못했습니다. 접수 결과 다시 확인을 누르세요.' : model.status === 'rejected' ? '전송 실패 · 요청 거부 · 입력을 수정하고 명시적으로 새 제출할 수 있습니다.' : model.receipt ? messageState(model.receipt) : '입력 중 · 아직 전송하지 않았습니다.')); status.setAttribute('role', 'status'); host.append(status);
    for (const [label, more] of [['메시지 새로고침 / 재접속 대조', false], ...(model.more ? [['다음 메시지 page', true]] : [])]) {
      const button = text('button', label); button.type = 'button'; button.disabled = model.loading; button.addEventListener('click', () => void model.refresh(more)); host.append(button);
    }
    for (const receipt of model.entries) {
      const entry = document.createElement('details'); entry.append(text('summary', `메모 ${receipt.Sequence} · ${messageState(receipt)}`), text('p', receipt.Body)); host.append(entry);
    }
    if (focus) host.querySelector(`[data-message-control="${focus}"]`)?.focus();
  }
  return { mount(panel) { host = document.createElement('section'); panel.append(host); render(); }, dispose() { if (model.changed === render) model.changed = () => {}; host = null; } };
}
