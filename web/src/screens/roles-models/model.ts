import type { ModelCapability, ModelCatalog, ModelChoice, ModelItem, ModelProvider } from '../chat-models/types';
import type { SettingsData } from '../settings/types';
import { roleName } from '../../shell/names';
import { effortDisplay } from '../chat-models/model-calc';

export type Entry = Omit<ModelChoice, 'provider'> & { provider: ModelChoice['provider'] | '' };
export const entryDisplay = (catalog: ModelCatalog, entry: Entry) => effortDisplay(catalog, entry.provider ? { ...entry, provider: entry.provider } : null);
export type Item = ModelItem & { provider_tokens?: number; listed?: boolean };
export type Catalog = Readonly<Partial<Record<ModelChoice['provider'], readonly Item[]>>> & { readonly status?: ModelCatalog['status']; [provider: string]: readonly Item[] | ModelCatalog['status'] };
export type Provider = ModelProvider & { cli?: boolean };
export type Roles = Record<string, readonly Entry[]>;
export type RoleSettings = SettingsData & { roles?: Roles; roles_inherited?: Record<string, string>; models?: Catalog; models_shown?: readonly string[] };
export const roleOrder = ['implementer', 'reviewer', 'retro', 'checker', 'librarian'];
export const optional = ['retro', 'checker', 'librarian'];
export const effortOrder = ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
export const validWindow = (text: string) => /^\d*$/.test(text) && Number.isSafeInteger(Number(text));
export const keyOf = (entry: Pick<Entry, 'provider' | 'model'>) => `${entry.provider}:${entry.model}`;
export const splitKey = (key: string) => { const at = key.indexOf(':'); return { provider: key.slice(0, at) as ModelChoice['provider'], model: key.slice(at + 1) }; };
export const itemsOf = (catalog: Catalog, provider: string): readonly Item[] => Array.isArray(catalog[provider]) ? catalog[provider] as readonly Item[] : [];
export const findModel = (catalog: Catalog, key: string) => { const { provider, model } = splitKey(key); return itemsOf(catalog, provider).find(item => item.id === model); };
export const users = (roles: Roles, key: string) => roleOrder.map(name => [name, roles[name]?.filter(entry => keyOf(entry) === key).length || 0] as const)
  .filter(([, count]) => count).map(([name, count]) => `${roleName(name)} ${count}`).join(' · ');

export function savedCatalog(saved: Catalog, error: string): Catalog {
  const rows = Object.entries(saved).filter(([, items]) => Array.isArray(items));
  const items = Object.fromEntries(rows.map(([provider]) => [provider, itemsOf(saved, provider).map(item => ({ ...item, listed: false, capability_lookup_failed: true }))]));
  return { ...items, ...(error ? { status: Object.fromEntries(rows.map(([provider]) => [provider, { ok: false, error }])) } : {}) };
}
export function ability(live: Catalog, saved: Catalog, key: string) {
  const item = findModel(live, key), stored = findModel(saved, key), { provider } = splitKey(key);
  const given = !!item && !item.capability_lookup_failed && live.status?.[provider]?.ok !== false;
  return mergeAbility(given ? item : undefined, stored, given);
}
function mergeAbility(item: Item = { id: '' }, stored: Item = { id: '' }, given: boolean) {
  const providerWindow = item.provider_tokens || 0;
  const providerEfforts = item.reasoning_efforts ?? null;
  const context_tokens = providerWindow || stored.context_tokens || 0;
  const reasoning_efforts = providerEfforts ?? stored.reasoning_efforts ?? null;
  return { given, windowPart: !providerWindow, effortPart: providerEfforts === null,
    windowConfigured: providerWindow === 0 && context_tokens > 0,
    effortsConfigured: providerEfforts === null && Array.isArray(reasoning_efforts),
    context_tokens, reasoning_efforts,
    service_tiers: given ? item.service_tiers ?? null : stored.service_tiers ?? null };
}
export function modelPayload(live: Catalog, saved: Catalog, shown: readonly string[]) {
  const capabilities: Record<string, ModelCapability> = {};
  for (const key of shown) {
    const value = ability(live, saved, key);
    if (!value.given && !findModel(saved, key)) continue;
    capabilities[key] = { context_tokens: value.context_tokens, reasoning_efforts: value.reasoning_efforts, service_tiers: value.service_tiers };
  }
  return { shown: [...shown], capabilities };
}
export function applyModels(data: SettingsData, payload: Record<string, unknown>): RoleSettings {
  const models: Record<string, Item[]> = {};
  const capabilities = payload.capabilities as Record<string, ModelCapability>;
  for (const key of payload.shown as string[]) {
    const { provider, model } = splitKey(key);
    (models[provider] ??= []).push({ id: model, ...capabilities[key] });
  }
  return { ...data, models, models_shown: payload.shown as string[] };
}
export function applyRole(data: SettingsData, payload: Record<string, unknown>): RoleSettings {
  const settings = data as RoleSettings, name = payload.role as string;
  const roles = { ...settings.roles, [name]: payload.entries as Entry[] };
  const inherited = { ...settings.roles_inherited };
  delete inherited[name];
  for (const child of roleOrder) {
    let parent = inherited[child]; const seen = new Set<string>();
    while (parent && !seen.has(parent)) {
      if (parent === name) { roles[child] = roles[name]; break; }
      seen.add(parent); parent = inherited[parent];
    }
  }
  return { ...data, roles, roles_inherited: inherited };
}
export function roleOptions(providers: readonly Provider[], live: Catalog, roles: Roles, shown: readonly string[]) {
  const configured = new Set(Object.values(roles).flat().map(keyOf));
  return providers.filter(provider => provider.connected).map(provider => {
    const items = new Map(itemsOf(live, provider.id).map(item => [item.id, item]));
    for (const key of configured) {
      const target = splitKey(key);
      if (target.provider === provider.id && !items.has(target.model)) items.set(target.model, { id: target.model, listed: false });
    }
    return { provider, items: [...items.values()].sort((a, b) => a.id.localeCompare(b.id))
      .filter(item => !shown.length || shown.includes(`${provider.id}:${item.id}`) || configured.has(`${provider.id}:${item.id}`)) };
  });
}
