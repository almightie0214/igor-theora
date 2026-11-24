import { createContext, useContext, useEffect } from 'react';
import { useDataSelector } from '../../data';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import type { SettingsSection } from '../settings/contract';
import { Models } from './Models';
import { RolesTable } from './RolesTable';
import { RoleAccounts } from './RoleAccounts';
import type { Catalog, Provider, RoleSettings } from './model';
import { savedCatalog } from './model';
import './roles-models.css';

const CatalogContext = createContext<{ live: Catalog; providers: readonly Provider[]; busy: boolean; newKeys: ReadonlySet<string>; refresh: () => void } | null>(null);
export function useModels() { return useContext(CatalogContext)!; }
export function useRoleSettings() { return (useSettings().snapshot.data ?? {}) as RoleSettings; }
function RolesModels() {
  const { controller, snapshot } = useSettings(), settings = useRoleSettings();
  const providers = useDataSelector(state => (state.sources[state.currentProject]?.providers ?? []) as readonly Provider[]);
  const { data, loading, error, newKeys } = snapshot.models;
  const live = data ?? savedCatalog(settings.models ?? {}, error);
  useEffect(() => { void controller.ensureModels(); }, [controller]);
  return <CatalogContext value={{ live, providers, busy: loading, newKeys, refresh: () => { void controller.refreshModels(true); } }}>
    <div className="roles-models">{error && <Callout kind="error">{t('조회 실패')}: {error}<SmallLabelButton onPress={() => { void controller.refreshModels(); }}>{t('다시 시도')}</SmallLabelButton></Callout>}
      <Models /><RoleAccounts><RolesTable /></RoleAccounts>
    </div>
  </CatalogContext>;
}
export default { id: 'roles-models', tab: 'roles', order: 10, Component: RolesModels } satisfies SettingsSection;
