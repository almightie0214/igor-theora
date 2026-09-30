// Display metadata and wire choices come from the same Studio observation.
export const fastOption = model => (model?.TierOptions ?? []).find(t => t.Name === 'Fast' && t.ID && model.Tiers?.includes(t.ID));
export const modelLabel = model => model?.DisplayName || model?.ID || '미배정';
export const modelKey = model => JSON.stringify([model.Provider, model.Protocol, model.ID]);
export const effortOrder = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];
export const modelEfforts = model => [...(model?.Efforts ?? [])].sort((a, b) => effortOrder.indexOf(a) - effortOrder.indexOf(b));

// Model choices come from all eligible global login accounts.
export function routeAccounts(route, accounts) {
 return accounts.filter(a => (!route.Provider || a.Provider === route.Provider) && (!route.Protocol || a.Protocol === route.Protocol));
}
export function routeModels(route, accounts) {
 const members = routeAccounts(route, accounts).filter(a => !a.Issue && a.CatalogRevision);
 const models = new Map();
 for (const a of members) for (const m of a.Models ?? []) {
  const choice = { ...structuredClone(m), Provider: a.Provider, Protocol: a.Protocol }, key = modelKey(choice);
  const old = models.get(key);
  if (!old) models.set(key, choice);
  else { old.Efforts = [...new Set([...old.Efforts, ...m.Efforts])]; old.Tiers = [...new Set([...old.Tiers, ...m.Tiers])]; old.TierOptions = [...(old.TierOptions ?? []), ...(m.TierOptions ?? [])]; }
 }
 return [...models.values()];
}
// A model selection is an explicit change of route. Preserve supported effort
// and speed; otherwise use the observed default effort and standard speed.
export function modelRoute(route, model, accounts) {
 const next = { ...route, Provider: model.Provider, Protocol: model.Protocol, Model: model.ID };
 if (!model.Efforts.includes(next.Effort)) next.Effort = model.Efforts.includes(model.DefaultEffort) ? model.DefaultEffort : modelEfforts(model)[0];
 if (!model.Tiers.includes(next.Tier ?? '') || selectionIssues(next, accounts).length) next.Tier = '';
 return next;
}
export function selectionIssues(route, accounts) {
 const members = routeAccounts(route, accounts);
 if (!members.length) return ['로그인 계정의 모델 관측이 없습니다. 설정 → AI 계정에서 로그인하고 모델을 새로고침하세요.'];
 const supported = a => !a.Issue && a.CatalogRevision && a.Models?.some(m => m.ID === route.Model && m.Efforts?.includes(route.Effort) && m.Tiers?.includes(route.Tier ?? ''));
 if (members.some(supported)) return [];
 return ['지원되는 모델 설정을 선택하세요.'];
}
export function catalogNotice(route, accounts) {
 const supported = routeAccounts(route, accounts).filter(a => !a.Issue && a.CatalogRevision && a.Models?.some(m => m.ID === route.Model && m.Efforts?.includes(route.Effort) && m.Tiers?.includes(route.Tier ?? '')));
 return supported.length && supported.every(a => a.CatalogStale) ? '오래된 모델 관측을 사용 중입니다. 실제 호출 전에 권한·옵션·context를 확인합니다. 최신 목록은 AI 계정에서 새로고침하세요.' : '';
}
export function selectedRoute(draft, accounts) {
 const issues = selectionIssues(draft, accounts);
 if (issues.length) throw new Error(issues.join(' '));
 const members = routeAccounts(draft, accounts);
 const account = members.find(a => !a.Issue && a.CatalogRevision && a.Models?.some(m => m.ID === draft.Model && m.Efforts?.includes(draft.Effort) && m.Tiers?.includes(draft.Tier ?? '')));
 const route = { ...structuredClone(draft), Provider: account.Provider, Protocol: account.Protocol };
 // The owner omits the optional standard tier in its JSON representation.
 if (route.Tier === '') delete route.Tier;
 return route;
}

// Retain unsupported saved models visibly until an explicit model selection.
export function fillChoices(select, choices, value, placeholder) {
  select.replaceChildren(...choices.map(([id, label]) => new Option(label, id)));
  if (!choices.some(([id]) => id === value)) {
    const missing = new Option(value ? `이전 선택 · ${value} (다시 선택 필요)` : placeholder, value ?? '');
    missing.disabled = true;
    select.prepend(missing);
  }
  select.value = value ?? '';
}
