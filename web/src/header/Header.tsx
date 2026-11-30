import { useEffect, useRef, useState } from 'react';
import { t } from '../app/language';
import { useAddress, useNavigate } from '../app/navigation';
import type { Address } from '../app/address';
import { TextInput } from '../parts/controls';
import { LayoutFocus, layoutTarget } from '../shell/LayoutFocus';
import type { LayoutFocusSnapshot } from '../shell/LayoutFocus';
import { useHeaderWidth } from './fit';
import { HeaderCounts } from './HeaderCounts';
import { HeaderBarSlot, HeaderToolSlot, useHeaderBarClaimed } from './HeaderTools';
import { HeaderSearch } from './HeaderFilters';
import { PortalSlot, PreservedFocus } from './slots';

function title(address: Address) {
  if (address.path === '/' && !address.query.has('view') || address.path?.startsWith('/goal/') || address.taskId && !address.list) return 'Goal';
  if (address.path === '/inbox') return t('받은편지함');
  const titles: Record<string, string> = {
    tasks: t('Task 보드'), done: t('작업 이력'), decisions: t('결정'), design: t('대화'),
    compare: t('비교'), usage: t('사용량'), settings: t('설정'), projects: t('프로젝트'),
  };
  return titles[address.legacyScreen ?? ''] ?? t('로컬 콘솔');
}

export function Header() {
  const address = useAddress(), navigate = useNavigate();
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
  const customBar = useHeaderBarClaimed();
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
    <LayoutFocus mode={mode} resolve={headerFocus}>
      <PreservedFocus mode={mode} slots={[searchSlot]} onRestore={fn => { pendingRestore.current = fn; }}>
        {address.list && (
          <PortalSlot slot={searchSlot}>
            <div className="header-search" data-reload-clean data-layout-focus="header-search-field">
              <TextInput
                type="search"
                label={t('검색')}
                placeholder={address.list === 'decisions' ? t('결정·응답 검색') : t('번호 · 제목 · spec 검색')}
                value={address.search}
                inputRef={searchRef}
                onChange={changeSearch}
              />
            </div>
          </PortalSlot>
        )}
        <div className="header-bar" ref={root} data-reload-clean>
          <HeaderBarSlot />
          {!customBar && <span className="header-title" role="heading" aria-level={1}>{title(address)}</span>}
          <HeaderToolSlot name="create" />
          <HeaderToolSlot name="tools" />
          {!customBar && address.list && (
            <div className="header-list-controls">
              <HeaderCounts />
              <HeaderSearch
                slot={searchSlot}
                inputRef={searchRef}
                folded={foldedSearch}
                isOpen={searchOpen}
                onOpenChange={setSearchOpen}
              />
            </div>
          )}
        </div>
      </PreservedFocus>
    </LayoutFocus>
  );
}

function headerFocus(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  const search = root.querySelector<HTMLInputElement>('.header-search input');
  if (saved.key.startsWith('header-search')) return search ?? layoutTarget(root, 'header-search');
  const same = layoutTarget(root, saved.key);
  return same?.querySelector<HTMLElement>('button,input') ?? same;
}
