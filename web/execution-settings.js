export const budgetLabels = { MaxSteps: '행동 횟수', InputTokens: '입력 토큰', OutputTokens: '출력 토큰', ReasoningTokens: '추론 토큰', CostMicros: '비용 (USD)', WallMilliseconds: '누적 실행 시간' };
const scales = { seconds: 1000n, minutes: 60000n, hours: 3600000n, USD: 1000000n };

// Decimal arithmetic avoids rounding a user's cap up or down at the wire.
export function serverUnits(value, unit) {
  const scale = scales[unit], match = /^(\d+)(?:\.(\d+))?$/.exec(String(value).trim());
  if (!scale || !match) throw Error('제한 값을 0 이상의 숫자로 입력하세요.');
  const fraction = match[2] || '', divisor = 10n ** BigInt(fraction.length);
  const scaled = BigInt(match[1] + fraction) * scale;
  if (scaled % divisor || scaled / divisor > BigInt(Number.MAX_SAFE_INTEGER)) throw Error('값이 너무 크거나 단위보다 정밀합니다. 시간을 밀리초, 비용을 백만분의 1달러까지 표현할 수 있습니다.');
  return Number(scaled / divisor);
}

export function allowedConcurrency(context) {
  return Math.min(context.CrewCeiling.Concurrency, context.ProjectCeiling.Concurrency);
}

export function validateLimits(limits, context) {
  if (!Number.isSafeInteger(limits.Concurrency) || limits.Concurrency < 1 || limits.Concurrency > allowedConcurrency(context)) throw Error(`동시 작업 수는 1~${allowedConcurrency(context)}개로 설정하세요.`);
  for (const [key, value] of Object.entries(limits.Budget)) {
    if (value !== null && (!Number.isSafeInteger(value) || value < 0)) throw Error(`${budgetLabels[key]} 값을 확인하세요.`);
    for (const ceiling of [context.CrewCeiling, context.ProjectCeiling]) {
      const cap = ceiling.Budget?.[key];
      if (cap != null && (value == null || value > cap)) throw Error(`${budgetLabels[key]} 제한이 허용 범위를 넘습니다. ${key === 'WallMilliseconds' ? '기본값을 선택하거나 더 낮은 제한을 입력하세요.' : '프로젝트 관리자에게 해당 제한의 변경을 요청하세요.'}`);
    }
  }
  return limits;
}

export function policyDraft(values, context, current) {
  const limits = structuredClone(current ?? context.Defaults);
  limits.Concurrency = values.Concurrency === 'default' ? context.Defaults.Concurrency : Number(values.Concurrency);
  if (values.TimeMode === 'default') limits.Budget.WallMilliseconds = context.Defaults.Budget.WallMilliseconds;
  else if (values.TimeMode === 'custom') limits.Budget.WallMilliseconds = serverUnits(values.TimeValue, values.TimeUnit);
  else throw Error('시간 제한 방식을 선택하세요.');
  return validateLimits(limits, context);
}

export function timeLabel(value) {
  if (value == null) return '시간 제한 없음';
  if (value === 0) return '실행 금지 (0초)';
  if (value % 3600000 === 0) return `${value / 3600000}시간`;
  if (value % 60000 === 0) return `${value / 60000}분`;
  return `${value / 1000}초`;
}

// Reset only controls present in the ordinary editor. Unrepresented explicit
// caps, including zero, are never removed by restoring concurrency/time.
export function defaultLimits(context, current) {
  const limits = structuredClone(current ?? context.Defaults);
  limits.Concurrency = context.Defaults.Concurrency;
  limits.Budget.WallMilliseconds = context.Defaults.Budget.WallMilliseconds;
  return limits;
}

export function unsupportedLimits(limits) {
  return ['InputTokens', 'OutputTokens', 'ReasoningTokens', 'CostMicros'].filter(key => limits?.Budget?.[key] != null);
}

export function unsupportedSources(current, context) {
  return [['저장된 설정', current], ['에이전트 권한 상한', context?.CrewCeiling], ['프로젝트 권한 상한', context?.ProjectCeiling]]
    .flatMap(([source, limits]) => unsupportedLimits(limits).map(key => `${budgetLabels[key]} · ${source}`));
}

export function limitsSummary(limits) {
  if (!limits) return '실행 설정 조회 필요';
  return `동시 작업 ${limits.Concurrency}개 · 작업 단계별 ${timeLabel(limits.Budget.WallMilliseconds)} · ${limits.Budget.MaxSteps == null ? '횟수 제한 없음' : `최대 ${limits.Budget.MaxSteps}회 (지정된 제한)`}`;
}
