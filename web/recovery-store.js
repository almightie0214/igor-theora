// Tab-local recovery is presentation data, never owner evidence or authority.
// Callers explicitly select draft fields; API responses, credentials and errors
// must not be passed here. A pending write must be durable before transport.
export function recoveryStore(area, project, storage) {
  const key = `theora.recovery:${JSON.stringify([area, project])}`;
  const backend = () => storage ?? globalThis.sessionStorage;
  return {
    read() {
      const raw = backend()?.getItem(key);
      if (!raw) return null;
      const value = JSON.parse(raw);
      if (!value || typeof value !== 'object') throw Error('invalid recovery');
      return value;
    },
    write(value) {
      const target = backend();
      // Headless model consumers do not have browser persistence.
      if (!target && typeof window === 'undefined') return;
      if (!target) throw Error('storage unavailable');
      target.setItem(key, JSON.stringify(value));
    },
  };
}

export const storageMessage = '복구 정보를 보관하지 못했습니다. 브라우저 저장 공간을 확인한 뒤 결과 다시 확인을 누르세요.';

// Shared write-ahead journal for exact, non-secret owner commands. Receipt
// validation and retry decisions stay in each controller, not in storage.
export function recoverCommand(model, area) {
  const store = recoveryStore(`${area}-command`, model.project);
  try {
    const saved = store.read();
    if (saved?.command?.payload?.Project === model.project) {
      model.command = { ...saved.command, state: 'pending', unresolved: true, retryable: true };
    }
  } catch { model.recoveryError = storageMessage; }
  const persist = () => store.write({ command: model.command.state === 'pending'
    ? { payload: model.command.payload, ...(model.command.route ? { route: model.command.route } : {}) } : null });
  const send = model.send.bind(model);
  model.send = async () => {
    try { persist(); model.recoveryError = ''; }
    catch { model.recoveryError = storageMessage; model.command.retryable = true; model.changed(); return; }
    await send();
    try { persist(); } catch { model.recoveryError = storageMessage; model.changed(); }
  };
}

export function commandStatus(model, accepted = '저장됨') {
  if (model.recoveryError) return model.recoveryError;
  if (model.busy && model.command.state === 'pending') return '저장 중';
  const command = model.command;
  if (command.state === 'pending' || command.state === 'rejected') {
    const prefix = command.state === 'pending' ? '결과 확인 필요 · ' : '저장하지 못했습니다. ';
    if (command.errorStatus === 401 || command.reason?.includes('HTTP 401')) return prefix + '인증이 만료되었습니다. 프로젝트 연결에서 인증을 갱신한 뒤 결과를 다시 확인하세요.';
    if (command.errorStatus === 403 || /authority_required|authority_denied|HTTP 403/.test(command.reason || '')) return prefix + '편집 권한이 없습니다. 프로젝트 관리자에게 권한을 요청한 뒤 다시 확인하세요.';
    if (command.reason?.includes('role_catalog_changed')) return prefix + '모델 지원 정보가 바뀌었습니다. 계정 목록을 새로고침하고 지원되는 옵션을 다시 선택하세요.';
  }
  return { idle: '', pending: '결과 확인 필요 · 연결 후 결과 다시 확인을 누르세요.', accepted, rejected: '저장하지 못했습니다. 최신 설정과 내 변경을 확인하세요.' }[model.command.state];
}
