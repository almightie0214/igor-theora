import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { useDataSelector } from '../../data';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import type { SettingsSection } from '../settings/contract';
import { message } from '../settings/SettingsController';
import { Models } from './Models';
import { RolesTable } from './RolesTable';
import { RoleAccounts } from './RoleAccounts';
import type { Catalog, Provider, RoleSettings } from './model';
import { savedCatalog } from './model';
import './roles-models.css';

const CatalogContext = createContext<{ live: Catalog; providers: readonly Provider[]; busy: boolean; newKeys: ReadonlySet<string>; refresh: () => void } | null>(null);
export function useModels() { return useContext(CatalogContext)!; }
export function useRoleSettings() { return (useSettings().snapshot.data ?? {}) as RoleSettings; }
const keys = (catalog: Catalog) => Object.entries(catalog).flatMap(([provider, items]) => Array.isArray(items) ? items.map(item => `${provider}:${item.id}`) : []);
function RolesModels() {
  const { controller } = useSettings(), settings = useRoleSettings();
  const providers = useDataSelector(state => (state.sources[state.currentProject]?.providers ?? []) as readonly Provider[]);
  const [catalog, setLive] = useState<Catalog | null>(null), [busy, setBusy] = useState(false), [error, setError] = useState('');
  const live = catalog ?? savedCatalog(settings.models ?? {}, error);
  const [newKeys, setNewKeys] = useState<ReadonlySet<string>>(new Set());
  const requested = useRef(false), active = useRef(false);
  const load = async (force: boolean) => {
    if (active.current) return;
    active.current = true; requested.current = true; setBusy(true); setError('');
    try {
      const result = await controller.api.get<Catalog>('/api/settings/models');
      const previous = new Set(keys(live));
      setNewKeys(new Set(force ? keys(result).filter(key => !previous.has(key)) : [])); setLive(result);
    } catch (failure) { setError(message(failure)); }
    finally { active.current = false; setBusy(false); }
  };
  useEffect(() => { if (!requested.current) void load(false); });
  return <CatalogContext value={{ live, providers, busy, newKeys, refresh: () => { void load(true); } }}>
    <div className="roles-models">{error && <Callout kind="error">{t('조회 실패')}: {error}<SmallLabelButton onPress={() => { void load(true); }}>{t('다시 시도')}</SmallLabelButton></Callout>}
      <Models /><RoleAccounts><RolesTable /></RoleAccounts>
    </div>
  </CatalogContext>;
}
export default { id: 'roles-models', tab: 'roles', order: 10, Component: RolesModels } satisfies SettingsSection;
