import { Activity, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ScreenProps } from '../../app/route';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { Button } from 'react-aria-components';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { externalSections, useSettings } from './contract';
import type { SettingsSection } from './contract';
import { QuotaRefresh, SettingsProvider } from './SettingsProvider';
import { settingsMenus } from './types';
import type { SettingsTab } from './types';
import { LimitsSection, CacheSection } from './ExecutionSections';
import { JudgeSection, RetrievalSection } from './RankingSections';
import { RetroSection } from './RetroSection';
import { SettingsTime } from './CacheReport';
import './settings.css';

const builtIn: readonly SettingsSection[] = [
  { id: 'limits', tab: 'execution', order: 10, Component: LimitsSection },
  { id: 'cache', tab: 'execution', order: 20, Component: CacheSection },
  { id: 'judge', tab: 'accounts', order: 20, Component: JudgeSection },
  { id: 'retrieval', tab: 'accounts', order: 30, Component: RetrievalSection },
  { id: 'retro', tab: 'notify', order: 20, Component: RetroSection },
];
function SettingsNav({ tab }: { tab: SettingsTab }) {
  const navigate = useNavigate(), trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false), [prior, setPrior] = useState(tab);
  if (prior !== tab) { setPrior(tab); setOpen(false); }
  return <nav className="settings-nav" aria-label={t('설정 메뉴')} data-open={open} onKeyDown={event => {
    if (event.key === 'Escape' && open) { event.preventDefault(); event.stopPropagation(); setOpen(false); trigger.current?.focus(); }
  }}>
    <Button ref={trigger} className="settings-nav-toggle" aria-controls="settings-links" aria-expanded={open} onPress={() => setOpen(!open)}>
      {settingsMenus.find(([id]) => id === tab)![1]()}<Icon name="down" />
    </Button>
    <div className="settings-links" id="settings-links">{settingsMenus.map(([id, label]) => <a key={id} href={`/settings/${id}`}
      aria-current={id === tab ? 'page' : undefined} onClick={event => {
        if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault(); navigate(`/settings/${id}`);
        if (open) { setOpen(false); queueMicrotask(() => trigger.current?.focus({ preventScroll: true })); }
      }}>{label()}</a>)}</div>
  </nav>;
}
function Panel({ sections, tab }: { sections: readonly SettingsSection[]; tab: SettingsTab }) {
  const { snapshot } = useSettings();
  const ref = useRef<HTMLDivElement>(null), scroll = useRef(0);
  useLayoutEffect(() => {
    const scroller = ref.current?.closest<HTMLElement>('.settings-body');
    if (!scroller) return;
    scroller.scrollTop = scroll.current;
    return () => { scroll.current = scroller.scrollTop; };
  }, []);
  useLayoutEffect(() => {
    const node = ref.current;
    if (node) node.toggleAttribute('data-repeat-heading', node.querySelector('h2')?.textContent === settingsMenus.find(([id]) => id === tab)?.[1]());
  }, [snapshot.data, sections, tab]);
  return <div ref={ref}>{sections.map(section => snapshot.data || section.needsServerSettings === false
    ? <section.Component key={`${section.id}:${section.needsServerSettings === false ? 0 : snapshot.conflict}`} /> : null)}</div>;
}
function SettingsBody({ tab, sections }: { tab: SettingsTab; sections: readonly SettingsSection[] }) {
  const { controller, snapshot } = useSettings();
  const [visited, setVisited] = useState<SettingsTab[]>([tab]);
  if (!visited.includes(tab)) setVisited([...visited, tab]);
  return <div className="settings-body" data-reload-clean=""><QuotaRefresh />
    {snapshot.loading && !snapshot.data && <p role="status">{t('불러오는 중…')}</p>}
    {snapshot.error && <Callout kind="error">{t('조회 실패')}: {snapshot.error}
      {snapshot.checkedAt && <span>{t('마지막 확인 {0}', '')} <SettingsTime at={snapshot.checkedAt} /></span>}
      <SmallLabelButton onPress={() => { void controller.refresh(); }}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {snapshot.conflict > 0 && !snapshot.loading && !snapshot.error && <Callout kind="info">{t('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다')}</Callout>}
    {visited.map(id => <Activity key={id} mode={id === tab ? 'visible' : 'hidden'}>
      <Panel tab={id} sections={sections.filter(section => section.tab === id)} />
    </Activity>)}
  </div>;
}
export function SettingsScreen({ address, sections: injected }: ScreenProps & { sections?: readonly SettingsSection[] }) {
  const tab = settingsMenus.find(([id]) => id === address.settingsTab)?.[0] ?? 'accounts';
  const sections = useMemo(() => [...builtIn, ...(injected ?? externalSections())].sort((a, b) => a.order - b.order), [injected]);
  const needsServer = sections.some(section => section.tab === tab && section.needsServerSettings !== false);
  return <SettingsProvider tab={tab} needsServer={needsServer}><div className="settings-layout">
    <SettingsNav tab={tab} /><SettingsBody tab={tab} sections={sections} />
  </div></SettingsProvider>;
}
