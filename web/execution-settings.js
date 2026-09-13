export const budgetLabels = { InputTokens: '입력 토큰', OutputTokens: '출력 토큰', ReasoningTokens: '추론 토큰', CostMicros: '비용 (USD)' };
export function allowedConcurrency(context) {
  return Math.min(context.CrewCeiling.Concurrency, context.ProjectCeiling.Concurrency);
}

export function validateLimits(limits, context) {
  if (!Number.isSafeInteger(limits.Concurrency) || limits.Concurrency < 1 || limits.Concurrency > allowedConcurrency(context)) throw Error(`동시 작업 수는 1~${allowedConcurrency(context)}개로 설정하세요.`);
  for (const [key, value] of Object.entries(limits.Budget)) {
    if (value !== null && (!Number.isSafeInteger(value) || value < 0)) throw Error(`${budgetLabels[key]} 값을 확인하세요.`);
    for (const ceiling of [context.CrewCeiling, context.ProjectCeiling]) {
      const cap = ceiling.Budget?.[key];
      if (cap != null && (value == null || value > cap)) throw Error(`${budgetLabels[key]} 제한이 허용 범위를 넘습니다. 프로젝트 관리자에게 해당 제한의 변경을 요청하세요.`);
    }
  }
  return limits;
}

export function policyDraft(values, context, current) {
  const limits = structuredClone(current ?? context.Defaults);
  limits.Concurrency = values.Concurrency === 'default' ? context.Defaults.Concurrency : Number(values.Concurrency);
  return validateLimits(limits, context);
}

export function defaultLimits(context, current) {
  const limits = structuredClone(current ?? context.Defaults);
  limits.Concurrency = context.Defaults.Concurrency;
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
  return `동시 작업 ${limits.Concurrency}개 · 토큰 감독 및 자동 배분`;
}
