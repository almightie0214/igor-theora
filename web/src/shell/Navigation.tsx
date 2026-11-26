import { useRef } from 'react';
import { Link, Menu as AriaMenu, MenuItem, MenuTrigger, Text, Tooltip, TooltipTrigger } from 'react-aria-components';
import { useUsagePanel } from '../screens/usage/UsagePanel';
import { useWorkspaceAttentionCount } from '../screens/workspace/summary';
import type { Address } from '../app/address';
import { t } from '../app/language';
import { useNavigate } from '../app/navigation';
import { CountBadge, Icon, IconButton } from '../parts/controls';
import type { IconName } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces/Menu';
import { layoutTarget } from './LayoutFocus';
import type { LayoutFocusSnapshot } from './LayoutFocus';
import { focusReady } from './ScreenRegion';

type Destination = { href: string; label: string; icon: IconName; active: boolean; attention?: boolean };
export function destinations(address: Address): Destination[] {
  const workspace = address.path === '/' && !address.query.has('view')
    || address.path?.startsWith('/goal/')
    || Boolean(address.taskId && !address.list)
    || address.legacyScreen === 'design';
  return [
    { href: '/', label: 'Goal', icon: 'layers', active: Boolean(workspace), attention: true },
    { href: '/tasks', label: t('Task 보드'), icon: 'board', active: !workspace && address.list === 'tasks' },
    { href: '/usage', label: t('사용량'), icon: 'chart', active: address.legacyScreen === 'usage' },
    { href: '/projects', label: t('프로젝트'), icon: 'folder', active: address.legacyScreen === 'projects' },
    { href: '/done', label: t('작업 이력'), icon: 'checkcheck', active: address.list === 'done' },
    { href: '/compare', label: t('비교'), icon: 'compare', active: address.legacyScreen === 'compare' },
    { href: '/settings', label: t('설정'), icon: 'settings', active: address.legacyScreen === 'settings' },
    { href: '/decisions', label: t('결정'), icon: 'list', active: address.list === 'decisions' },
    { href: '/inbox', label: t('받은편지함'), icon: 'bell', active: address.path === '/inbox' },
  ];
}

function NavigationLinkView({ item, compact, count }: { item: Destination; compact: boolean; count: number }) {
  return <TooltipTrigger delay={300} closeDelay={0}>
    <Link href={item.href} className="shell-nav-link" aria-label={`${item.label}${count ? ` ${count}` : ''}`} aria-current={item.active ? 'page' : undefined} data-layout-focus="navigation">
      <span className="shell-nav-icon"><Icon name={item.icon} /><CountBadge count={count} /></span>
      {!compact && <span>{item.label}</span>}
    </Link>
    <Tooltip className="control-tooltip" placement="right" offset={6}>{item.label}</Tooltip>
  </TooltipTrigger>;
}

function AttentionNavigationLink({ item, compact }: { item: Destination; compact: boolean }) {
  const count = useWorkspaceAttentionCount();
  return <NavigationLinkView item={item} compact={compact} count={count} />;
}

function NavigationLink({ item, compact }: { item: Destination; compact: boolean }) {
  return item.attention ? <AttentionNavigationLink item={item} compact={compact} />
    : <NavigationLinkView item={item} compact={compact} count={0} />;
}

function AttentionMenuBadge() {
  const count = useWorkspaceAttentionCount();
  return count ? <> <CountBadge count={count} /></> : null;
}

export function Navigation({ address, compact = false, phone = false }: {
  address: Address; compact?: boolean; phone?: boolean;
}) {
  const items = destinations(address);
  const navigate = useNavigate();
  return <nav aria-label={t('탐색')} className={phone ? 'shell-bottom-nav' : 'shell-nav'}>
    {(phone ? items.slice(0, 3) : items).map(item => <NavigationLink key={item.href} item={item} compact={compact} />)}
    {phone && <NavigationMenu items={items.slice(3)} label={t('탐색 더 보기')} triggerLabel={t('더 보기')}
      navigate={navigate} />}
  </nav>;
}

/** Editing moves the same destinations to a header menu, not out of reach. */
export function FoldedNavigation({ address }: { address: Address }) {
  const navigate = useNavigate();
  return <NavigationMenu items={destinations(address)} label={t('탐색')}
    triggerLabel={t('탐색 더 보기')} folded navigate={navigate} />;
}
function NavigationMenu({ items, label, triggerLabel, folded = false, navigate }: {
  items: Destination[]; label: string; triggerLabel: string; folded?: boolean; navigate: (to: string) => void;
}) {
  const usage = useUsagePanel(), trigger = useRef<HTMLButtonElement>(null);
  return <span data-shell-folded-nav={folded || undefined}><MenuTrigger>
    <IconButton ref={trigger} icon="more" label={triggerLabel} data-layout-focus="navigation-more" />
    <SurfacePopover data-shell-folded-nav={folded || undefined}>
      <AriaMenu aria-label={label} aria-labelledby="" className="surface-menu"
        items={[...items, { href: 'usage-panel', label: t('사용현황'), icon: 'chart', active: false } as Destination]} onAction={key => {
          if (key === 'usage-panel') { if (trigger.current) usage?.(trigger.current, true); }
          else navigate(String(key));
        }}>
        {item => <MenuItem id={item.href} textValue={item.label} className="surface-item" data-layout-href={item.href}>
          <Text slot="label">{item.label}{item.attention && <AttentionMenuBadge />}</Text>
        </MenuItem>}
      </AriaMenu>
    </SurfacePopover>
  </MenuTrigger></span>;
}

export function navigationFocusTarget(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  if (saved.href) {
    const link = [...root.querySelectorAll<HTMLElement>('.shell-nav-link[href]')]
      .find(node => node.getAttribute('href') === saved.href && focusReady(node));
    if (link) return link;
  }
  if (saved.key && saved.key !== 'navigation') {
    const same = layoutTarget(root, saved.key);
    if (same) return same;
  }
  return layoutTarget(root, 'navigation-more')
    ?? root.querySelector<HTMLElement>('.shell-nav-link[aria-current=page]')
    ?? layoutTarget(root, 'navigation') ?? layoutTarget(root, 'brand');
}
