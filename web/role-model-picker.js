// Display metadata and wire choices come from the same Studio observation.
export const fastOption = model => (model?.TierOptions ?? []).find(t => t.Name === 'Fast' && t.ID && model.Tiers?.includes(t.ID));
export const modelLabel = model => model?.DisplayName || model?.ID || '미배정';

// Summaries inspect every approved pool member without selecting an account or
// changing the route. Agreement is required before labeling a pooled tier Fast.
export function routeSummary(route, accounts) {
  if (!route) return { model: '미배정', speed: '미배정' };
  const ids = route.FixedAccount ? [route.FixedAccount] : route.ApprovedPool ?? [];
  const models = ids.map(id => {
    const account = accounts.find(a => a.ID === id);
    return !account?.Issue && account?.CatalogRevision ? account.Models?.find(m => m.ID === route.Model) : undefined;
  });
  if (!models.length || models.some(m => !m)) {
    return { model: route.Model || '미배정', speed: `${route.Tier ? '처리 옵션 확인 필요' : '표준'} · 계정의 모델 관측 없음/만료` };
  }
  const names = new Set(models.map(modelLabel));
  const fast = models.map(m => fastOption(m)?.ID === route.Tier);
  const speed = !route.Tier ? '표준' : fast.every(Boolean) ? 'Fast' : fast.some(Boolean) ? '계정별 Fast 지원 불일치' : '관측된 Fast 옵션과 불일치';
  return { model: names.size === 1 ? modelLabel(models[0]) : '계정별 모델 표시 이름 불일치', speed };
}
export function selectionIssues(route, accounts) {
  const account = accounts.find(a => a.ID === route.FixedAccount);
  if (!account) return ['이 프로젝트에서 사용할 계정을 선택하세요. 계정이 없다면 설정 → AI 계정에서 프로젝트에 연결하세요.'];
  if (account.Issue === 'account_access_denied') return ['계정 연결이 해제되었거나 사용할 수 없습니다. 설정 → AI 계정에서 다시 로그인하세요.'];
  if (account.Issue || !account.CatalogRevision) return ['모델 목록이 없거나 만료됐습니다. 설정 → AI 계정에서 모델·사용량을 새로고침한 뒤 이 화면을 새로고침하세요.'];
  const model = account.Models?.find(m => m.ID === route.Model);
  if (!model) return ['선택한 계정이 지원하는 모델을 다시 선택하세요.'];
  const issues = [];
  if (!model.Efforts?.includes(route.Effort)) issues.push('이전 추론 수준을 지원하지 않습니다. 지원되는 추론 수준을 선택하세요.');
  if (!(route.Tier === '' || route.Tier == null) && route.Tier !== fastOption(model)?.ID) issues.push('이전 Fast/처리 옵션을 지원하지 않습니다. 표준 또는 지원되는 Fast를 직접 선택하세요.');
  return issues;
}
export function selectedRoute(draft, accounts, policy) {
  const issues = selectionIssues(draft, accounts);
  if (issues.length) throw new Error(issues.join(' '));
  const account = accounts.find(a => a.ID === draft.FixedAccount);
  if (!account.Provider || !account.Protocol || !policy?.ID || !policy.Revision) throw new Error('서비스 연결 정보를 새로고침하세요.');
  const route = { ...structuredClone(draft), Provider: account.Provider, Protocol: account.Protocol, CatalogRevisions: { [account.ID]: account.CatalogRevision }, Policy: structuredClone(policy) };
  delete route.ApprovedPool;
  return route;
}

// Retain unsupported prior values visibly; changing a model never changes effort
// or Fast silently. Blank options require an explicit user choice.
export function fillChoices(select, choices, value, placeholder) {
  select.replaceChildren(...choices.map(([id, label]) => new Option(label, id)));
  if (!choices.some(([id]) => id === value)) {
    const missing = new Option(value ? `이전 선택 · ${value} (다시 선택 필요)` : placeholder, value ?? '');
    missing.disabled = true;
    select.prepend(missing);
  }
  select.value = value ?? '';
}
