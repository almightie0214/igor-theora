export const budgetLabels = { InputTokens: '입력 토큰', OutputTokens: '출력 토큰', ReasoningTokens: '추론 토큰', CostMicros: '비용 (USD)' };

export function validateLimits(limits, context) {
  for (const [key, value] of Object.entries(limits.Budget)) {
    if (value !== null && (!Number.isSafeInteger(value) || value < 0)) throw Error(`${budgetLabels[key]} 값을 확인하세요.`);
    for (const ceiling of [context.CrewCeiling, context.ProjectCeiling]) {
      const cap = ceiling.Budget?.[key];
      if (cap != null && (value == null || value > cap)) throw Error(`${budgetLabels[key]} 제한이 허용 범위를 넘습니다. 프로젝트 관리자에게 해당 제한의 변경을 요청하세요.`);
    }
  }
  return limits;
}

export function policyDraft(context, current) {
  return validateLimits(structuredClone(current ?? context.Defaults), context);
}

export function defaultLimits(context, current) {
  return structuredClone(current ?? context.Defaults);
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
  return '토큰 감독 및 자동 배분';
}
