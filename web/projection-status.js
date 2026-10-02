export function ownerProjectionStatus(owner, part) {
  if (!part) return '';
  const stale = part.Stale ? ' · 이전 관측은 stale입니다.' : '';
  if (part.Status === 'ok') return part.Stale ? `${owner}${stale}` : '';
  if (part.Status === 'unavailable') return `${owner} 연결이 없습니다.${stale}`;
  if (part.Status === 'not_found') return `${owner} 기록이 없습니다. 자동 재시도 대상이 아닙니다.${stale}`;
  if (part.Status === 'query_failed') return `${owner} 조회 실패.${part.Retryable ? ' 다시 조회할 수 있습니다.' : ' 자동 재시도 대상이 아닙니다.'}${stale}`;
  return `${owner} 상태를 확인할 수 없습니다.${stale}`;
}

export function wakeDescription(wake) {
  const condition = wake?.Condition || 'owner 근거 변경';
  const nanoseconds = Number(wake?.RetryAfter || 0);
  return nanoseconds > 0 ? `${condition} · 약 ${Math.ceil(nanoseconds / 1e9)}초 후 재평가` : condition;
}
