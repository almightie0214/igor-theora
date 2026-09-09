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
    host.append(text('h4', 'Lane 메시지'), text('p', '다음 안전한 invocation 경계에서만 참고 메모를 수신합니다. mid-turn 변경·새 Run 실행은 하지 않습니다. 목표/input/authority 변경은 Flow의 새 admission이 필요합니다.'));
    const form = document.createElement('form'); form.className = 'task-form';
    const kindLabel = text('label', '메시지 종류');
    const kind = document.createElement('select'); kind.dataset.messageControl = 'kind';
    for (const [value, label] of [['note', '참고 메모'], ['goal_change', '목표 변경 · Flow 새 admission 필요'], ['input_change', '고정 input 변경 · Flow 새 admission 필요'], ['authority_change', '권한 변경 · Flow 새 admission 필요']]) kind.append(new Option(label, value));
    kind.value = model.kind; kind.disabled = model.status === 'pending'; kind.addEventListener('change', () => { model.kind = kind.value; }); kindLabel.append(kind);
    const label = text('label', '메시지 내용'); const body = document.createElement('textarea'); body.rows = 4; body.required = true; body.value = model.body; body.dataset.messageControl = 'body'; body.disabled = model.status === 'pending';
    body.addEventListener('input', () => { model.body = body.value; }); label.append(body);
    const submit = text('button', model.status === 'pending' ? '동일 command 재확인' : 'journal에 접수'); submit.type = 'submit'; submit.dataset.messageControl = 'submit'; submit.disabled = model.busy;
    form.append(kindLabel, label, submit); form.addEventListener('submit', event => { event.preventDefault(); void model.submit(); }); host.append(form);
    if (model.command) {
      const original = document.createElement('details'); original.append(text('summary', '재접속용 원본 command · 화면을 닫기 전에 보존하세요'), text('pre', JSON.stringify(model.command, null, 2))); host.append(original);
    }
    const status = text('p', model.error || (model.status === 'pending' ? '접수 미확정 · 대상과 command를 유지합니다.' : model.status === 'rejected' ? '요청 거부 · 입력을 수정하고 명시적으로 새 제출할 수 있습니다.' : model.receipt ? messageState(model.receipt) : '접수 전')); status.setAttribute('role', 'status'); host.append(status);
    for (const [label, more] of [['메시지 새로고침 / 재접속 대조', false], ...(model.more ? [['다음 메시지 page', true]] : [])]) {
      const button = text('button', label); button.type = 'button'; button.disabled = model.loading; button.addEventListener('click', () => void model.refresh(more)); host.append(button);
    }
    for (const receipt of model.entries) {
      const entry = document.createElement('details'); entry.append(text('summary', `${receipt.Sequence} · ${receipt.Command} · ${messageState(receipt)}`), text('p', `AgentRun ${receipt.Run}`), text('pre', receipt.Body)); host.append(entry);
    }
    if (focus) host.querySelector(`[data-message-control="${focus}"]`)?.focus();
  }
  return { mount(panel) { host = document.createElement('section'); panel.append(host); render(); }, dispose() { if (model.changed === render) model.changed = () => {}; host = null; } };
}
