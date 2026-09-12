import { PermissionController } from './permission-model.js';

export function mountPermissions(root, taskName, { compact = false } = {}) {
  let model;
  const line = (parent, text) => { const p = document.createElement('p'); p.textContent = text; p.style.overflowWrap = 'anywhere'; parent.append(p); };
  function render() {
    const approvedOpen = root.querySelector('[data-approved-permissions]')?.open || false;
    root.replaceChildren();
    if (!model) return;
    const targets = compact ? model.targets.filter(t => !t.Finished || t.ApprovalID) : model.targets;
    root.hidden = compact && !targets.length && !model.pending && !model.message;
    const disabled = model.busy || !model.current || !model.mutable || !!model.pending;
    if (!compact) { const refresh = document.createElement('button'); refresh.type = 'button'; refresh.textContent = '실행 권한 새로고침'; refresh.disabled = model.busy; refresh.onclick = () => model.refresh(); root.append(refresh); }
    line(root, model.message);
    if (model.pending) {
      const retry = document.createElement('button'); retry.textContent = '승인 결과 다시 확인'; retry.disabled = model.busy; retry.onclick = () => model.reconcile(); root.append(retry);
    }
    if (!compact && !model.targets.length && model.current) line(root, '추가 실행 권한을 기다리는 작업이 없습니다. 기존 도구 권한 안의 기본 작업은 별도 프로필 승인 없이 진행합니다. 모델 선택은 실행 권한을 늘리지 않습니다.');
    let approved;
    if (compact && targets.some(t => t.ApprovalID)) {
      approved = document.createElement('details'); approved.dataset.approvedPermissions = ''; approved.open = approvedOpen;
      const summary = document.createElement('summary'); summary.textContent = '허용한 실행 권한'; approved.append(summary);
    }
    for (const target of targets) {
      const form = document.createElement('form'); form.className = 'task-form'; form.dataset.permissionRun = target.Run;
      const title = document.createElement('h4'); title.textContent = `${taskName(target.Goal,target.Task)} · ${target.Kind === 'gate' ? '구조 검증' : '코드·명령 실행'}`; form.append(title);
      line(form, `작업 경로: ${target.Workspace}`); line(form, `임시 파일 경로: ${target.Scratch}`);
      for (const command of target.Commands) line(form, command);
      line(form, target.Kind === 'gate' ? '적용 대상: 현재 준비된 검증 후보 1개. 후보가 바뀌면 다시 확인합니다.' : '적용 대상: 현재 작업 실행과 동일 권한의 이어서 실행. 이 범위 안의 명령마다 반복 승인하지 않습니다.');
      const status = model.statuses.get(target.Run);
      if (status) {
        const unavailable = status.Expired || status.PolicyStale || status.ProfileStale || status.Revocations.length > 0;
        line(form, `${unavailable ? '사용할 수 없는 승인 · 만료·회수 또는 권한 변경' : '승인됨'} · 유효 기간: ${new Date(status.Approval.Payload.ExpiresAt).toLocaleString()}`);
        if (!status.Revocations.length) { const revoke = document.createElement('button'); revoke.type = 'button'; revoke.textContent = '실행 권한 회수'; revoke.disabled = disabled; revoke.onclick = () => model.revoke(target); form.append(revoke); }
        line(form, '회수하면 새 명령 실행을 차단합니다. 이미 시작한 명령의 종료나 자원 해제를 뜻하지 않습니다.');
      } else if (target.Finished) line(form, '종료된 실행입니다. 새 실행의 권한 요청을 확인하세요.');
      else renderApproval(form, target, disabled);
      (approved && target.ApprovalID ? approved : root).append(form);
    }
    if (approved) root.append(approved);
  }
  function renderApproval(form, target, disabled) {
    const preview = model.preview?.Target.Run === target.Run && model.preview.Target.Kind === target.Kind ? model.preview : null;
    if (!preview) {
      const label = document.createElement('label'); label.textContent = '필요한 유효 기간';
      const hours = document.createElement('select'); hours.setAttribute('aria-label','필요한 유효 기간');
      for (const n of [1,4,8]) { const option = document.createElement('option'); option.value = n; option.textContent = `${n}시간`; hours.append(option); }
      hours.disabled = disabled; label.append(hours); form.append(label);
      const inspect = document.createElement('button'); inspect.type = 'button'; inspect.textContent = '경로·허용 동작 확인'; inspect.disabled = disabled; inspect.onclick = () => model.inspect(target,hours.value); form.append(inspect); return;
    }
    line(form, '이 코드는 현재 PC 사용자 권한으로 실행됩니다. 작업 폴더 밖의 파일·다른 작업 공간·데이터베이스·Git 정보·인증 정보와 네트워크에 접근할 수 있으며, 읽기 전용이나 격리된 실행이 아닙니다. 빌드·테스트와 스크립트도 코드 실행입니다. 신뢰하는 코드에만 허용하세요. 통합 권한은 별도로 검사합니다.');
    line(form, `권한 만료: ${new Date(preview.Approval.ExpiresAt).toLocaleString()} · 이 확인 화면은 ${new Date(preview.ValidUntil).toLocaleTimeString()}까지 유효합니다.`);
    const details = document.createElement('details'), summary = document.createElement('summary'); summary.textContent = '실행 환경의 제한'; details.append(summary); line(details,target.Profile.Limits); line(details,target.Profile.RiskNotice); form.append(details);
    const label = document.createElement('label'), ack = document.createElement('input'); ack.type = 'checkbox'; ack.required = true; ack.disabled = disabled; label.append(ack,document.createTextNode('경로·허용 동작·유효 기간과 접근 위험을 확인했습니다.')); form.append(label);
    const approve = document.createElement('button'); approve.type = 'submit'; approve.textContent = '이 범위의 실행 허용'; approve.disabled = disabled; form.append(approve);
    form.onsubmit = event => { event.preventDefault(); void model.approve(ack.checked); };
  }
  return { refresh: silent => model?.refresh(silent), connect(project, api) {
    if (!model || model.project !== project) model = new PermissionController(project,api,render);
    else model.reconnect(api);
    render();
  } };
}
