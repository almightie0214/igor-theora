import { PermissionController } from './permission-model.js';

export function mountPermissions(root, taskName, { compact = false, recoveryKey = 'permission' } = {}) {
  let model;
  const line = (parent, text) => { const p = document.createElement('p'); p.textContent = text; p.style.overflowWrap = 'anywhere'; parent.append(p); };
  function render() {
    const approvedOpen = root.querySelector('[data-approved-permissions]')?.open || false;
    root.replaceChildren();
    if (!model) return;
    const targets = compact ? model.targets.filter(t => !t.Finished || t.DelegationID) : model.targets;
    root.hidden = compact && !targets.length && !model.pending && !model.message;
    const disabled = model.busy || !model.current || !model.mutable || !!model.pending;
    if (!compact) { const refresh = document.createElement('button'); refresh.type = 'button'; refresh.textContent = '실행 권한 새로고침'; refresh.disabled = model.busy; refresh.onclick = () => model.refresh(); root.append(refresh); }
    line(root, model.message);
    if (model.pending) {
      const retry = document.createElement('button'); retry.textContent = '승인 결과 다시 확인'; retry.disabled = model.busy; retry.onclick = () => model.reconcile(); root.append(retry);
    }
    if (!compact && !model.targets.length && model.current) line(root, '추가 실행 권한을 기다리는 작업이 없습니다. 기존 도구 권한 안의 기본 작업은 별도 프로필 승인 없이 진행합니다. 모델 선택은 실행 권한을 늘리지 않습니다.');
    let approved;
    if (compact && targets.some(t => t.DelegationID)) {
      approved = document.createElement('details'); approved.dataset.approvedPermissions = ''; approved.open = approvedOpen;
      const summary = document.createElement('summary'); summary.textContent = '허용한 실행 권한'; approved.append(summary);
    }
    for (const target of targets) {
      const form = document.createElement('form'); form.className = 'task-form'; form.dataset.permissionRun = target.Run;
      const title = document.createElement('h4'); title.textContent = `${taskName(target.Goal,target.Task)} · ${target.Kind === 'gate' ? '구조 검증' : '코드·명령 실행'}`; form.append(title);
      line(form, `작업 경로: ${target.Workspace}`); line(form, `임시 파일 경로: ${target.Scratch}`);
      for (const command of target.Commands) line(form, command);
      line(form, '적용 대상: 이 Task의 승인된 경로·도구·유효 기간 안의 실행과 후속 검증 후보. 범위 안에서는 명령이나 후보마다 반복 승인하지 않습니다.');
      const status = model.statuses.get(target.Run);
      if (status) {
        const unavailable = status.Expired || status.PolicyStale || status.ProfileStale || status.ScopeStale || status.Superseded || status.Revocations.length > 0;
        line(form, `${unavailable ? '사용할 수 없는 승인 · 만료·회수 또는 권한 변경' : '승인됨'} · 유효 기간: ${new Date(status.Delegation.Payload.ExpiresAt).toLocaleString()}`);
        if (!status.Revocations.length) { const revoke = document.createElement('button'); revoke.type = 'button'; revoke.textContent = '실행 권한 회수'; revoke.disabled = disabled; revoke.onclick = () => model.revoke(target); form.append(revoke); }
        line(form, '회수하면 새 명령 실행을 차단합니다. 이미 시작한 명령의 종료나 자원 해제를 뜻하지 않습니다.');
        if (unavailable && target.Kind === 'task') renderApproval(form, target, disabled);
      } else if (target.Finished) line(form, '종료된 실행입니다. 새 실행의 권한 요청을 확인하세요.');
      else renderApproval(form, target, disabled);
      (approved && target.DelegationID ? approved : root).append(form);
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
    line(form, `승인할 저장소: ${preview.Approval.Scope.Repository}`);
    line(form, `구조 검증 Go 실행 파일: ${preview.Approval.Scope.GoExecutable}`);
    line(form, `승인할 작업 경로 범위: ${preview.Approval.Scope.WorktreeRoot}`);
    line(form, `승인할 임시 경로 범위: ${preview.Approval.Scope.ScratchRoot}`);
    line(form, `허용 동작: ${preview.Approval.Scope.Kinds.map(kind => kind === 'gate' ? '구조 검증' : '코드·명령 실행').join(', ')}`);
    if (preview.Approval.Scope.Repair) {
      const repair = preview.Approval.Scope.Repair;
      const actions = {reprepare:'새 통합 후보 준비',original_implementer_resume:'기존 구현자가 충돌 수정',isolated_fixer:'독립 Fixer가 충돌 수정'};
      line(form, `통합 충돌 자동 복구: ${repair.Allowed.map(action => actions[action] || action).join(', ')} · 최대 ${repair.MaxRepairs}회. 기존 작업 범위와 누적 예산 안에서 검증·독립 리뷰를 거쳐 진행합니다.`);
    }
    line(form, `권한 만료: ${new Date(preview.Approval.ExpiresAt).toLocaleString()} · 이 확인 화면은 ${new Date(preview.ValidUntil).toLocaleTimeString()}까지 유효합니다.`);
    const details = document.createElement('details'), summary = document.createElement('summary'); summary.textContent = '실행 환경의 제한'; details.append(summary); line(details,target.Profile.Limits); line(details,target.Profile.RiskNotice); form.append(details);
    const label = document.createElement('label'), ack = document.createElement('input'); ack.type = 'checkbox'; ack.required = true; ack.disabled = disabled; label.append(ack,document.createTextNode('경로·허용 동작·유효 기간과 접근 위험을 확인했습니다.')); form.append(label);
    const approve = document.createElement('button'); approve.type = 'submit'; approve.textContent = '이 범위의 실행 허용'; approve.disabled = disabled; form.append(approve);
    form.onsubmit = event => { event.preventDefault(); void model.approve(ack.checked); };
  }
  let taskRefs;
  return { refresh: silent => model?.refresh(silent), tasks(refs) { taskRefs = refs; void model?.setTasks(refs); }, connect(project, api) {
    if (!model || model.project !== project) model = new PermissionController(project,api,render,recoveryKey);
    else model.reconnect(api);
    if (taskRefs) void model.setTasks(taskRefs);
    render();
  } };
}
