// Display metadata and wire choices come from the same Studio observation.
export const fastOption = model => (model?.TierOptions ?? []).find(t => t.Name === 'Fast' && t.ID && model.Tiers?.includes(t.ID));
export const modelLabel = model => model?.DisplayName || model?.ID || '미배정';

// Summaries inspect every approved pool member without selecting an account or
// changing the route. Agreement is required before labeling a pooled tier Fast.
export function routeSummary(route, accounts) {
  if (!route) return { model: '미배정', speed: '미배정' };
  const ids = route.FixedAccount ? [route.FixedAccount] : route.ApprovedPool?.length ? route.ApprovedPool : accounts.filter(a => !a.Issue && a.CatalogRevision && a.Provider === route.Provider && a.Protocol === route.Protocol && a.Models?.some(m => m.ID === route.Model && m.Efforts?.includes(route.Effort) && m.Tiers?.includes(route.Tier ?? ''))).map(a => a.ID);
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
// Auto offers the union; explicit pools require a supported combination on every member.
export function routeAccounts(route, accounts) {
 const ids = route.FixedAccount ? [route.FixedAccount] : route.ApprovedPool ?? [];
 return (ids.length ? ids.map(id => accounts.find(a => a.ID === id)).filter(Boolean) : accounts)
  .filter(a => (!route.Provider || a.Provider === route.Provider) && (!route.Protocol || a.Protocol === route.Protocol));
}
// Rendering never changes saved bindings. A user edit uses the global pool.
export function globalRoleRoute(route) {
 const next = structuredClone(route);
 delete next.FixedAccount; delete next.ApprovedPool;
 next.CatalogRevisions = {};
 return next;
}
export function routeModels(route, accounts) {
 const members = routeAccounts(route, accounts).filter(a => !a.Issue && a.CatalogRevision);
 const models = new Map();
 for (const a of members) for (const m of a.Models ?? []) {
  const old = models.get(m.ID);
  if (!old) models.set(m.ID, structuredClone(m));
  else { old.Efforts = [...new Set([...old.Efforts, ...m.Efforts])]; old.Tiers = [...new Set([...old.Tiers, ...m.Tiers])]; old.TierOptions = [...(old.TierOptions ?? []), ...(m.TierOptions ?? [])]; }
 }
 return [...models.values()];
}
export function selectionIssues(route, accounts) {
 const members = routeAccounts(route, accounts);
 if (!members.length) return ['로그인 계정의 모델 관측이 없습니다. 설정 → AI 계정에서 로그인하고 모델을 새로고침하세요.'];
 const supported = a => !a.Issue && a.CatalogRevision && a.Models?.some(m => m.ID === route.Model && m.Efforts?.includes(route.Effort) && m.Tiers?.includes(route.Tier ?? ''));
 const explicit = route.FixedAccount || route.ApprovedPool?.length;
 if ((explicit ? members.every(supported) : members.some(supported)) && (!explicit || members.length === (route.FixedAccount ? 1 : route.ApprovedPool.length))) return [];
 return ['선택한 범위에서 모델·추론 수준·처리 속도의 지원이 확인되지 않았습니다. 모델 목록과 계정 상태를 확인하세요.'];
}
export function selectedRoute(draft, accounts) {
 const issues = selectionIssues(draft, accounts);
 if (issues.length) throw new Error(issues.join(' '));
 const members = routeAccounts(draft, accounts);
 const account = members.find(a => !a.Issue && a.CatalogRevision && a.Models?.some(m => m.ID === draft.Model && m.Efforts?.includes(draft.Effort) && m.Tiers?.includes(draft.Tier ?? '')));
 const route = { ...structuredClone(draft), Provider: account.Provider, Protocol: account.Protocol, CatalogRevisions: {} };
 if (route.FixedAccount) { delete route.ApprovedPool; route.CatalogRevisions[account.ID] = account.CatalogRevision; }
 else if (route.ApprovedPool?.length) { for (const a of members) route.CatalogRevisions[a.ID] = a.CatalogRevision; }
 else { delete route.FixedAccount; delete route.ApprovedPool; }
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
