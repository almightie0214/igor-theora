import { useEffect, useRef, useState } from 'react';
import type { MouseEvent as ReactMouseEvent } from 'react';
import { Tab, TabList } from '@astryxdesign/core/TabList';
import { TextInput } from '@astryxdesign/core/TextInput';
import { t } from '../app/language';
import { isCurrentTabClick, useAddress, useNavigate } from '../app/navigation';
import type { Address, ListScreen } from '../app/address';
import { Icon } from '../parts/controls';
import { LayoutFocus, layoutTarget } from '../shell/LayoutFocus';
import type { LayoutFocusSnapshot } from '../shell/LayoutFocus';
import { useHeaderWidth } from './fit';
import { HeaderCounts, useListCounts } from './HeaderCounts';
import type { ListCounts } from './HeaderCounts';
import { HeaderToolSlot } from './HeaderTools';
import { HeaderSearch } from './HeaderFilters';
import { PortalSlot, PreservedFocus } from './slots';

function listTabHref(target: ListScreen, address: Address): string {
  const params = new URLSearchParams();
  if (address.project) params.set('project', address.project);
  if (address.search) params.set('q', address.search);
  return `/${target}${params.size ? `?${params}` : ''}`;
}

function ListTabs({ address, counts }: { address: Address; counts: ListCounts | undefined }) {
  const navigate = useNavigate();
  if (!address.list) return null;
  const open = counts && counts.running + counts.blocked + counts.pending;
  const tabs: readonly { id: ListScreen; label: string; href: string }[] = [
    { id: 'tasks', label: open === undefined ? t('보드') : t('보드 {0}', open), href: listTabHref('tasks', address) },
    { id: 'done', label: t('이력'), href: listTabHref('done', address) },
    { id: 'decisions', label: t('결정'), href: listTabHref('decisions', address) },
  ];
  const follow = (to: string) => (event: ReactMouseEvent) => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    navigate(to);
  };
  return (
    <TabList aria-label="Task" size="sm" value={address.list} onChange={() => {}}>
      {tabs.map(tab => (
        <Tab key={tab.id} value={tab.id} label={tab.label} href={tab.href} onClick={follow(tab.href)} />
      ))}
    </TabList>
  );
}

/** Task 화면(보드·이력·결정)의 본문 첫 줄(탭·수·검색)과 둘째 줄(화면 도구). 셸이 머리 줄 아래에 그린다. */
export function HeaderListBar() {
  const address = useAddress(), navigate = useNavigate(), counts = useListCounts();
  const root = useRef<HTMLDivElement>(null), searchRef = useRef<HTMLInputElement>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchSlot] = useState(() => document.createElement('div'));
  const prevWidth = useRef(window.innerWidth);
  const width = useHeaderWidth(root, next => {
    const was = prevWidth.current;
    prevWidth.current = next;
    if (next >= 900 && was < 900) setSearchOpen(false);
    if (next < 900 && was >= 900 && searchSlot.contains(document.activeElement)) setSearchOpen(true);
  });
  const foldedSearch = width < 900;
  const mode = String(foldedSearch);
  const changeSearch = (value: string) => {
    const url = new URL(address.url);
    url.searchParams.set('q', value);
    url.searchParams.delete('page');
    navigate(url.pathname + url.search);
  };
  const pendingRestore = useRef<(() => void) | null>(null);
  useEffect(() => {
    const restore = pendingRestore.current;
    pendingRestore.current = null;
    restore?.();
  });
  return (
    <LayoutFocus mode={mode} resolve={listBarFocus}>
      <PreservedFocus mode={mode} slots={[searchSlot]} onRestore={fn => { pendingRestore.current = fn; }}>
        <PortalSlot slot={searchSlot}>
          <div className="header-search" data-reload-clean data-layout-focus="header-search-field">
            <TextInput
              type="search"
              label={t('검색')}
              isLabelHidden
              size="sm"
              width={200}
              startIcon={<Icon name="search" />}
              placeholder={address.list === 'decisions' ? t('결정·응답 검색') : t('번호 · 제목 · spec 검색')}
              value={address.search}
              ref={searchRef}
              onChange={changeSearch}
            />
          </div>
        </PortalSlot>
        <div className="header-list-bar" data-reload-clean>
          <div className="header-list-row" ref={root}>
            <ListTabs address={address} counts={counts} />
            <div className="header-list-end">
              <HeaderCounts counts={counts} />
              <HeaderSearch
                slot={searchSlot}
                inputRef={searchRef}
                folded={foldedSearch}
                isOpen={searchOpen}
                onOpenChange={setSearchOpen}
              />
            </div>
          </div>
          <div className="header-list-tools">
            <HeaderToolSlot name="create" />
            <HeaderToolSlot name="tools" />
          </div>
        </div>
      </PreservedFocus>
    </LayoutFocus>
  );
}

function listBarFocus(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  const search = root.querySelector<HTMLInputElement>('.header-search input');
  if (saved.key.startsWith('header-search')) return search ?? layoutTarget(root, 'header-search');
  const same = layoutTarget(root, saved.key);
  return same?.querySelector<HTMLElement>('button,input') ?? same;
}
