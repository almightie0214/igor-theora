import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Dialog, DialogTrigger } from 'react-aria-components';
import { t } from '../app/language';
import { useAddress, useNavigate } from '../app/navigation';
import type { Address } from '../app/address';
import { CountBadge, IconButton, TextInput } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces';
import { useMedia } from '../shell/environment';
import { LayoutFocus, layoutTarget } from '../shell/LayoutFocus';
import type { LayoutFocusSnapshot } from '../shell/LayoutFocus';
import { useHeaderWidth } from './fit';
import { EngineMenu } from './EngineMenu';
import { useHeaderInboxCount, useHeaderProjects, useHeaderUnread } from './HeaderServices';
import { LanguageMenu } from './LanguageMenu';
import { ThemeMenu } from '../screens/theme/ThemeList';
import { HeaderCounts } from './HeaderCounts';
import { HeaderToolSlot } from './HeaderTools';
import { HeaderSearch, ProjectFilter } from './HeaderFilters';
import { PortalSlot, PreservedFocus, SlotHost } from './slots';

function title(address: Address) {
  if (address.path === '/' && !address.query.has('view') || address.path?.startsWith('/goal/') || address.taskId && !address.list) return 'Goal';
  const titles: Record<string, string> = { tasks: t('Task 보드'), done: t('작업 이력'), decisions: t('결정'), design: t('대화'),
    compare: t('비교'), usage: t('사용량'), settings: t('설정'), projects: t('프로젝트') };
  return titles[address.legacyScreen ?? ''] ?? t('로컬 콘솔');
}
export function Header() {
  const address = useAddress(), navigate = useNavigate();
  const root = useRef<HTMLDivElement>(null), searchRef = useRef<HTMLInputElement>(null);
  const [moreOpen, setMoreOpen] = useState(false), [moreMounted, setMoreMounted] = useState(false);
  const [projectOpen, setProjectOpen] = useState(false), [langOpen, setLangOpen] = useState(false), [themeOpen, setThemeOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [slots] = useState(() => ({ project: document.createElement('div'), search: document.createElement('div'), lang: document.createElement('div'), theme: document.createElement('div') }));
  const prevWidth = useRef(window.innerWidth);
  const width = useHeaderWidth(root, next => {
    const was = prevWidth.current; prevWidth.current = next;
    if (next >= 1100 && was < 1100) { setMoreMounted(false); setMoreOpen(false); }
    if (next >= 900 && was < 900) setSearchOpen(false);
    if (next < 900 && was >= 900 && slots.search.contains(document.activeElement)) setSearchOpen(true);
  });
  const narrow = width < 1100, foldedSearch = width < 900, phone = useMedia('(width < 760px)');
  // The host and its parent surface must share this viewport boundary, not content width.
  const [previousPhone, setPreviousPhone] = useState(phone);
  if (previousPhone !== phone) {
    setPreviousPhone(phone);
    if (!phone && ![langOpen, themeOpen].some(Boolean)) { setMoreMounted(false); setMoreOpen(false); }
  }
  const { error } = useHeaderProjects();
  const filter = projectSelectionVisible(address);
  const mode = `${narrow}:${foldedSearch}:${phone}`, childOpen = [langOpen, themeOpen, phone && projectOpen].some(Boolean);
  const changeQuery = (name: string, value: string) => {
    const url = new URL(address.url); url.searchParams.set(name, value); url.searchParams.delete('page');
    if (name === 'project' && address.list === 'decisions') url.searchParams.delete('q');
    navigate(url.pathname + url.search);
  };
  const remountChildSlot = useRef<HTMLElement | null>(null);
  const toggleMore = (open: boolean) => { remountChildSlot.current = null; setMoreOpen(open); setMoreMounted(open); };
  const changeChild = (slot: HTMLElement, setOpen: (open: boolean) => void, open: boolean) => {
    const folded = ([slots.lang, slots.theme] as HTMLElement[]).includes(slot) ? narrow : phone;
    if (!open && folded) {
      if (!moreMounted) remountChildSlot.current = slot;
      setMoreOpen(true);
    } else if (!open && !narrow) setMoreOpen(false);
    setOpen(open);
  };
  useEffect(() => {
    if (narrow && moreOpen && !childOpen && !moreMounted) {
      queueMicrotask(() => { root.current?.querySelector<HTMLElement>('[data-layout-focus="header-more"]')?.focus({ preventScroll: true }); setMoreMounted(true); });
      return;
    }
    if (!moreMounted || !remountChildSlot.current) return;
    const childSlot = remountChildSlot.current; remountChildSlot.current = null;
    childSlot.querySelector<HTMLElement>('button')?.focus({ preventScroll: true });
  }, [narrow, moreOpen, childOpen, moreMounted]);
  const pendingRestore = useRef<(() => void) | null>(null);
  useEffect(() => { const restore = pendingRestore.current; pendingRestore.current = null; restore?.(); });
  return <LayoutFocus mode={mode} resolve={headerFocus}><PreservedFocus mode={mode} slots={Object.values(slots)} onRestore={fn => { pendingRestore.current = fn; }}>
    {filter && <PortalSlot slot={slots.project}><ProjectFilter address={address} isOpen={projectOpen} onOpenChange={open => changeChild(slots.project, setProjectOpen, open)} onChange={value => changeQuery('project', value)} /></PortalSlot>}
    {address.list && <PortalSlot slot={slots.search}><div className="header-search" data-reload-clean data-layout-focus="header-search-field"><TextInput type="search" label={t('검색')}
      placeholder={address.list === 'decisions' ? t('결정·응답 검색') : t('id · 제목 · spec 검색')} value={address.search} inputRef={searchRef} onChange={value => changeQuery('q', value)} /></div></PortalSlot>}
    <PortalSlot slot={slots.lang}><LanguageMenu isOpen={langOpen} onOpenChange={open => changeChild(slots.lang, setLangOpen, open)} /></PortalSlot>
    <PortalSlot slot={slots.theme}><ThemeMenu isOpen={themeOpen} onOpenChange={open => changeChild(slots.theme, setThemeOpen, open)} /></PortalSlot>
    <div className="console-header" ref={root} data-reload-clean>
      <HeaderBrand />
      <span className="header-title" role="heading" aria-level={1}>{title(address)}</span><HeaderToolSlot name="create" />
      {!phone && filter && <SlotHost node={slots.project} className="header-project-host" />}<HeaderToolSlot name="tools" />
      {address.list && <HeaderSearch slot={slots.search} inputRef={searchRef} folded={foldedSearch} isOpen={searchOpen} onOpenChange={setSearchOpen} />}
      <div className="header-right"><ToolsGroup narrow={narrow} moreVisible={moreOpen && moreMounted} onMoreOpenChange={toggleMore} childOpen={childOpen} langSlot={slots.lang} themeSlot={slots.theme}
        projectHost={<PhoneProject visible={phone && filter} slot={slots.project} />} /><EngineMenu />
        <HeaderInboxBell onOpen={() => navigate('/inbox')} />
      </div>{error && <span role="alert" className="header-error">{error}</span>}
    </div>
  </PreservedFocus></LayoutFocus>;
}
function projectSelectionVisible(address: Address) { return address.path === '/' || address.path?.startsWith('/goal/') || Boolean(address.taskId || address.list); }
function HeaderBrand() {
  const counts = useHeaderUnread();
  return <a className="header-brand" href="/" aria-label={unreadName(counts)}>Theora <CountBadge count={counts.unread} />{counts.choices > 0 && <span className="header-choice" aria-hidden="true" />}</a>;
}
function HeaderInboxBell({ onOpen }: { onOpen: () => void }) {
  const inbox = useHeaderInboxCount();
  return <span className="header-bell"><IconButton icon="bell" label={t('받은편지함')} onPress={onOpen} /><CountBadge count={inbox} /></span>;
}
function PhoneProject({ visible, slot }: { visible: boolean | undefined; slot: HTMLElement }) {
  return visible ? <SlotHost node={slot} className="header-project-host" /> : null;
}
function ToolsGroup({ narrow, moreVisible, onMoreOpenChange, childOpen, langSlot, themeSlot, projectHost }: {
  narrow: boolean; moreVisible: boolean; onMoreOpenChange: (open: boolean) => void;
  childOpen: boolean; langSlot: HTMLElement; themeSlot: HTMLElement; projectHost: ReactNode;
}) {
  const navigate = useNavigate();
  if (!narrow) return <><HeaderCounts />
    <IconButton icon="board" label={t('Task 보드')} onPress={() => navigate('/tasks')} />
    <IconButton icon="chart" label={t('사용량')} onPress={() => navigate('/usage')} />
    <IconButton icon="settings" label={t('설정')} onPress={() => navigate('/settings')} /><SlotHost node={langSlot} /><SlotHost node={themeSlot} /></>;
  return <DialogTrigger isOpen={moreVisible} onOpenChange={open => { if (!open && !childOpen) onMoreOpenChange(false); else if (open) onMoreOpenChange(true); }}>
    <IconButton icon="more" label={t('도구 더 보기')} data-layout-focus="header-more" />
    <SurfacePopover isNonModal={childOpen} shouldCloseOnInteractOutside={target => !childOpen && !(target instanceof Element && target.closest('.surface-popover'))}>
      <Dialog className="surface-popover-dialog" aria-label={t('도구 더 보기')}><div className="header-more"><HeaderCounts /><SlotHost node={langSlot} /><SlotHost node={themeSlot} />{projectHost}</div></Dialog>
    </SurfacePopover>
  </DialogTrigger>;
}
function headerFocus(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  const same = layoutTarget(root, saved.key), search = root.querySelector<HTMLInputElement>('.header-search input');
  if (saved.key.startsWith('header-search')) return search ?? layoutTarget(root, 'header-search');
  return same?.querySelector<HTMLElement>('button,input') ?? same ?? layoutTarget(root, 'header-more') ?? layoutTarget(root, 'header-language');
}
function unreadName({ unread, choices }: { unread: number; choices: number }) {
  return (unread ? t('대화 · 읽지 않은 답 {0}개', unread) : t('대화')) + (choices ? t(' · 답할 결정 카드 {0}개', choices) : '');
}
