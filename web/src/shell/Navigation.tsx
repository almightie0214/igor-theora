import { Link, Menu as AriaMenu, MenuItem, MenuTrigger, Text, Tooltip, TooltipTrigger } from 'react-aria-components';
import type { Address } from '../app/address';
import { t } from '../app/language';
import { useNavigate } from '../app/navigation';
import { CountBadge, Icon, IconButton } from '../parts/controls';
import type { IconName } from '../parts/controls';
import { Menu, SurfacePopover } from '../parts/surfaces/Menu';

type Destination = { href: string; label: string; icon: IconName; active: boolean; count?: number };
export function destinations(address: Address, attentionCount: number): Destination[] {
  const workspace = address.path === '/' && !address.query.has('view') || address.path?.startsWith('/goal/') || address.legacyScreen === 'design';
  return [
    { href: '/', label: 'Goal', icon: 'layers', active: Boolean(workspace), count: attentionCount },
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

function NavigationLink({ item, compact }: { item: Destination; compact: boolean }) {
  return <TooltipTrigger delay={300} closeDelay={0}>
    <Link href={item.href} className="shell-nav-link" aria-label={`${item.label}${item.count ? ` ${item.count}` : ''}`} aria-current={item.active ? 'page' : undefined}>
      <span className="shell-nav-icon"><Icon name={item.icon} /><CountBadge count={item.count ?? 0} /></span>
      {!compact && <span>{item.label}</span>}
    </Link>
    <Tooltip className="control-tooltip" placement="right" offset={6}>{item.label}</Tooltip>
  </TooltipTrigger>;
}

export function Navigation({ address, compact = false, phone = false, attentionCount = 0 }: {
  address: Address; compact?: boolean; phone?: boolean; attentionCount?: number;
}) {
  const items = destinations(address, attentionCount);
  const navigate = useNavigate();
  return <nav aria-label={t('탐색')} className={phone ? 'shell-bottom-nav' : 'shell-nav'}>
    {(phone ? items.slice(0, 3) : items).map(item => <NavigationLink key={item.href} item={item} compact={compact} />)}
    {phone && <Menu label={t('탐색 더 보기')} trigger={<IconButton icon="more" label={t('더 보기')} />}
      items={items.slice(3).map(item => ({ id: item.href, label: item.label }))}
      onAction={key => navigate(String(key))} />}
  </nav>;
}

/** Editing moves the same destinations to a header menu, not out of reach. */
export function FoldedNavigation({ address, attentionCount = 0 }: { address: Address; attentionCount?: number }) {
  const navigate = useNavigate();
  return <span data-shell-folded-nav><MenuTrigger>
    <IconButton icon="more" label={t('탐색 더 보기')} />
    <SurfacePopover data-shell-folded-nav>
      <AriaMenu aria-label={t('탐색')} aria-labelledby="" className="surface-menu"
        items={destinations(address, attentionCount)} onAction={key => navigate(String(key))}>
        {item => <MenuItem id={item.href} textValue={item.label} className="surface-item">
          <Text slot="label">{item.label}{Boolean(item.count) && <> <CountBadge count={item.count ?? 0} /></>}</Text>
        </MenuItem>}
      </AriaMenu>
    </SurfacePopover>
  </MenuTrigger></span>;
}
