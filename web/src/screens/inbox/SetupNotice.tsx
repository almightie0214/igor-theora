import { useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import type { EngineState } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { roleName } from '../../shell/names';

type Hosting = { name: string; hosting_reason?: string };
const roleOrder = ['implementer', 'reviewer', 'retro', 'checker', 'librarian'];
const readable = (engine?: EngineState) => !engine?.error && Array.isArray(engine?.setup_needed);
function useSetup() {
  const sources = useDataSelector(state => state.sources), current = useDataSelector(state => state.currentProject);
  const { projects } = useHeaderProjects();
  const [last, setLast] = useState<{ home: boolean; engine?: EngineState }>({ home: false });
  const home = sources[current]?.engine;
  const fallback = projects.filter(project => !project.error).map(project => sources[project.id]?.engine).find(readable);
  const engine = readable(home) ? home : last.home ? last.engine : fallback || last.engine;
  if (engine !== last.engine || readable(home) && !last.home) setLast({ home: last.home || !!readable(home), engine });
  const providers = sources[current]?.providers as readonly { connected?: boolean }[] | undefined;
  return { engine, missingAccounts: Array.isArray(providers) && !providers.some(provider => provider.connected) };
}
export function useSetupNotice() {
  const { engine, missingAccounts } = useSetup();
  const roles = roleOrder.filter(role => (engine?.setup_needed as string[] | undefined)?.includes(role));
  const hosting = ((engine?.projects ?? []) as readonly Hosting[]).filter(project => ['gh_missing', 'gh_login'].includes(project.hosting_reason || ''));
  return { roles, hosting, missingAccounts, needed: missingAccounts || roles.length > 0 || hosting.length > 0 };
}
export function SetupNotice({ setup }: { setup: ReturnType<typeof useSetupNotice> }) {
  const api = useApi(), { roles, hosting, missingAccounts, needed } = setup;
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), pending = useRef(false);
  const wake = async () => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try { await api.post('/engine/wake', {}); }
    catch (failure) { setError(String((failure as Error).message)); }
    finally { pending.current = false; setBusy(false); }
  };
  if (!needed) return null;
  return <section className="inbox-setup" aria-label={t('처음 설정')}><h2>{t('처음 설정')}</h2><ol>
    {missingAccounts && <li><a href="/settings/accounts">{t('프로바이더 계정 추가')}</a></li>}
    {roles.length > 0 && <li><a href="/settings/roles">{t('역할별 모델 고르기 ({0})', roles.map(roleName).join(' · '))}</a></li>}
    {hosting.length > 0 && <li>{t('GitHub 작업(issue 사본)에 gh (선택)')} · {hosting.map(project => project.name).join(' · ')}
      <p><code>winget install --id GitHub.cli -e --source winget</code> → <code>gh auth login</code></p>
      <SmallLabelButton isBusy={busy} onPress={() => { void wake(); }}>{t('다시 확인')}</SmallLabelButton></li>}
  </ol>{error && <Callout kind="error">{error}</Callout>}</section>;
}
