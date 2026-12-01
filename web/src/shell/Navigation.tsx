import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import type {
  ComponentPropsWithoutRef,
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
  ReactNode,
  Ref,
} from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import { Button } from '@astryxdesign/core/Button';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Item } from '@astryxdesign/core/Item';
import { Kbd } from '@astryxdesign/core/Kbd';
import { List } from '@astryxdesign/core/List';
import { MobileNav } from '@astryxdesign/core/MobileNav';
import {
  SideNav,
  SideNavCollapseButton,
  SideNavHeading,
  SideNavItem,
  SideNavSection,
} from '@astryxdesign/core/SideNav';
import { Text } from '@astryxdesign/core/Text';
import type { Address } from '../app/address';
import { t } from '../app/language';
import { CurrentProjectContext, isCurrentTabClick, useNavigate } from '../app/navigation';
import { ConsoleDataContext, useDataSelector } from '../data';
import { useHeaderInboxCount, useHeaderProjects, useHeaderRunningCount, useHeaderUnread } from '../header/HeaderServices';
import type { Project } from '../header/HeaderServices';
import { Icon } from '../parts/controls';
import type { IconName } from '../parts/controls';
import { ProjectPrefixText, SidebarGoalList } from '../screens/workspace/GoalList';
import { groupHref, href as workspaceHref } from '../screens/workspace/navigation';
import { projectDisplayName, projectHasRunningGoal, readableProjects } from '../screens/workspace/projectExpand';
import {
  useOptionalWorkspaceSummaryStore, useWorkspaceAttentionCount,
  useWorkspaceOrder, useWorkspaceSummarySelector,
} from '../screens/workspace/summary';
import type { WorkspaceModel } from '../screens/workspace/types';
import { orderByKeys } from '../screens/workspace/viewOrder';
import { layoutTarget } from './LayoutFocus';
import type { LayoutFocusSnapshot } from './LayoutFocus';
import { focusReady } from './ScreenRegion';
import { SideMenu } from './SideMenu';

const SIDEBAR_RESIZABLE = {
  defaultWidth: 288,
  minWidth: 232,
  maxWidth: 440,
  autoSaveId: 'theora-side',
} as const;

type BrandLinkProps = ComponentPropsWithoutRef<'a'> & { ref?: Ref<HTMLAnchorElement> };
const BrandLinkContext = createContext<{ ariaLabel: string; onNavigate?: () => void }>({
  ariaLabel: 'Theora',
});

export function isTaskDestination(address: Address): boolean {
  return address.list === 'tasks' || address.list === 'done' || address.list === 'decisions';
}

export function isWorkspaceDestination(address: Address): boolean {
  return address.path === '/' && !address.query.has('view')
    || Boolean(address.path?.startsWith('/goal/'))
    || Boolean(address.taskId && !address.list)
    || address.legacyScreen === 'design';
}

function useFollowLink(onNavigate?: () => void) {
  const navigate = useNavigate();
  return (to: string) => (event: ReactMouseEvent) => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    onNavigate?.();
    navigate(to);
  };
}

function brandAriaLabel(unread: number, choices: number) {
  return 'Theora'
    + (unread > 0 ? ` · ${t('읽지 않은 답 {0}개', unread)}` : '')
    + (choices > 0 ? t(' · 답할 결정 카드 {0}개', choices) : '');
}

function SideNavBrandLink({
  href = '/',
  onClick,
  'aria-label': incomingLabel,
  children,
  className,
  style,
  ref,
  ...rest
}: BrandLinkProps) {
  const { ariaLabel, onNavigate } = useContext(BrandLinkContext);
  const follow = useFollowLink(onNavigate);
  const [inPopover, setInPopover] = useState(false);
  const setAnchorRef = useCallback((node: HTMLAnchorElement | null) => {
    if (typeof ref === 'function') ref(node);
    else if (ref) ref.current = node;
    if (node?.closest('[popover], button')) setInPopover(true);
  }, [ref]);
  // SideNavHeading mixed mode wraps the icon (aria-label={heading}) and also
  // clones the heading text inside popoverHeadingContent's close <button>.
  // Render those secondary copies as non-interactive spans so only one brand
  // link exists in the accessibility tree, tab order, and touch checks.
  if (inPopover || (incomingLabel !== undefined && typeof children !== 'string')) {
    return <span className={className} style={style} aria-hidden="true">{children}</span>;
  }
  const handleClick = (event: ReactMouseEvent<HTMLAnchorElement>) => {
    event.stopPropagation();
    onClick?.(event);
    if (!event.defaultPrevented) follow(href)(event);
  };
  return (
    <a
      {...rest}
      ref={setAnchorRef}
      href={href}
      className={className}
      style={style}
      aria-label={ariaLabel}
      data-layout-focus="brand"
      onClick={handleClick}
    >
      {children}
    </a>
  );
}

function closeHeadingMenu(target: Element) {
  const closeButton = target.closest('[role="menu"]')?.previousElementSibling;
  if (closeButton instanceof HTMLButtonElement) closeButton.click();
}

function SidebarHeadingView({
  unread,
  choices,
  subheading,
  menu,
  onNavigate,
}: {
  unread: number;
  choices: number;
  subheading?: string;
  menu?: ReactNode;
  onNavigate?: () => void;
}) {
  const linkContext = useMemo(
    () => ({ ariaLabel: brandAriaLabel(unread, choices), onNavigate }),
    [unread, choices, onNavigate],
  );
  const endContent = unread > 0 || choices > 0 ? (
    <span className="shell-heading-end">
      {unread > 0 && <Badge className="badge-count" variant="info" label={String(unread)} />}
      {choices > 0 && <span className="shell-heading-choice" data-brand-choice aria-hidden="true" />}
    </span>
  ) : undefined;
  return (
    <BrandLinkContext value={linkContext}>
      <SideNavHeading
        as={SideNavBrandLink}
        icon={<img className="shell-heading-logo" src="/icon-32.png" alt="" width={24} height={24} />}
        heading="Theora"
        headingHref="/"
        subheading={subheading}
        headerEndContent={endContent}
        menu={menu}
      />
    </BrandLinkContext>
  );
}

function ConnectedSidebarHeading({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  const navigate = useNavigate();
  const counts = useHeaderUnread();
  const { projects } = useHeaderProjects();
  const projectName = useDataSelector(state => state.sources[address.project]?.project?.name);
  const missing = address.project && !projects.some(project => project.id === address.project)
    ? [{ id: address.project, name: String(projectName ?? address.project) }]
    : [];
  const items: Project[] = [
    ...(address.list === 'decisions' ? [] : [{ id: '', name: t('전체 프로젝트') }]),
    ...missing,
    ...projects,
  ];
  const current = items.find(item => item.id === address.project) ?? items[0];
  const currentId = current?.id ?? address.project;
  const currentLabel = current?.name || t('전체 프로젝트');
  const changeProject = (value: string, target: Element) => {
    closeHeadingMenu(target);
    const url = new URL(address.url);
    url.searchParams.set('project', value);
    url.searchParams.delete('page');
    if (address.list === 'decisions') url.searchParams.delete('q');
    onNavigate?.();
    navigate(url.pathname + url.search);
  };
  const handleItemKeyDown = (value: string) => (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    changeProject(value, event.currentTarget);
  };
  const menu = (
    <List density="compact" className="shell-project-menu">
      {items.map(item => (
        <Item
          key={item.id || '__all__'}
          as="li"
          role="menuitem"
          tabIndex={-1}
          label={<span className="shell-project-menu-label">{item.name}</span>}
          description={item.error ? <span className="shell-project-menu-description">{item.error}</span> : undefined}
          isSelected={item.id === currentId}
          onClick={event => changeProject(item.id, event.currentTarget)}
          onKeyDown={handleItemKeyDown(item.id)}
        />
      ))}
    </List>
  );
  return (
    <SidebarHeadingView
      unread={counts.unread}
      choices={counts.choices}
      subheading={currentLabel}
      menu={menu}
      onNavigate={onNavigate}
    />
  );
}

function SidebarHeading({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  return useContext(ConsoleDataContext)
    ? <ConnectedSidebarHeading address={address} onNavigate={onNavigate} />
    : <SidebarHeadingView unread={0} choices={0} onNavigate={onNavigate} />;
}

function SidebarActions({ address, compact, onNavigate, onOpenFind }: {
  address: Address; compact: boolean; onNavigate?: () => void; onOpenFind?: () => void;
}) {
  const currentProject = useContext(CurrentProjectContext);
  const navigate = useNavigate();
  const openNewChat = () => {
    const targetProject = address.project || currentProject;
    onNavigate?.();
    navigate(workspaceHref({ kind: 'new', project: targetProject }, address.project));
  };
  if (compact) {
    return (
      <div className="shell-sidebar-actions" data-compact="true">
        <IconButton
          icon={<Icon name="plus" />}
          label={t('새 Goal 대화')}
          variant="secondary"
          size="sm"
          data-layout-focus="new-goal-chat"
          onClick={openNewChat}
        />
        {onOpenFind && (
          <IconButton
            icon={<Icon name="search" />}
            label={t('찾기 (Ctrl+K)')}
            variant="ghost"
            size="sm"
            aria-keyshortcuts="Control+K"
            data-layout-focus="command-palette"
            onClick={onOpenFind}
          />
        )}
      </div>
    );
  }
  return (
    <div className="shell-sidebar-actions-stack">
      <Button
        variant="secondary"
        size="sm"
        width="100%"
        icon={<Icon name="plus" />}
        label={t('새 Goal 대화')}
        data-layout-focus="new-goal-chat"
        onClick={openNewChat}
      />
      {onOpenFind && (
        <Button
          variant="ghost"
          size="sm"
          width="100%"
          className="shell-find-trigger"
          icon={<Icon name="search" />}
          label={t('찾기')}
          aria-keyshortcuts="Control+K"
          endContent={<span className="shell-find-shortcut" aria-hidden="true"><Kbd keys="Ctrl+K" /></span>}
          data-layout-focus="command-palette"
          onClick={onOpenFind}
        />
      )}
    </div>
  );
}

function RailIcon({ icon, count = 0, dot = false, tone }: {
  icon: IconName; count?: number; dot?: boolean; tone?: 'warn';
}) {
  return (
    <span className="shell-rail-icon" data-counted={count > 0 || undefined}>
      <Icon name={icon} />
      {count > 0 && <span className="shell-rail-count" data-tone={tone} aria-hidden="true">{count}</span>}
      {dot && <span className="shell-rail-dot" aria-hidden="true" />}
    </span>
  );
}

function InboxNavItemView({ active, compact, count, onNavigate }: {
  active: boolean; compact: boolean; count: number; onNavigate?: () => void;
}) {
  const follow = useFollowLink(onNavigate);
  const label = t('받은편지함');
  const ariaLabel = count > 0 ? `${label} ${count}` : label;
  return (
    <SideNavItem
      href="/inbox"
      label={label}
      aria-label={ariaLabel}
      isSelected={active}
      icon={compact ? <RailIcon icon="bell" count={count} /> : <Icon name="bell" />}
      endContent={!compact && count > 0 ? <Badge className="badge-count" variant="info" label={String(count)} /> : undefined}
      data-layout-focus="navigation"
      onClick={follow('/inbox')}
    />
  );
}

function ConnectedInboxNavItem({ active, compact, onNavigate }: {
  active: boolean; compact: boolean; onNavigate?: () => void;
}) {
  const count = useHeaderInboxCount();
  return <InboxNavItemView active={active} compact={compact} count={count} onNavigate={onNavigate} />;
}

function InboxNavItem({ active, compact, onNavigate }: {
  active: boolean; compact: boolean; onNavigate?: () => void;
}) {
  const hasStore = Boolean(useContext(ConsoleDataContext));
  return hasStore
    ? <ConnectedInboxNavItem active={active} compact={compact} onNavigate={onNavigate} />
    : <InboxNavItemView active={active} compact={compact} count={0} onNavigate={onNavigate} />;
}

function AttentionNavItem({ active, onNavigate }: { active: boolean; onNavigate?: () => void }) {
  const count = useWorkspaceAttentionCount();
  const follow = useFollowLink(onNavigate);
  const label = t('답이 필요함');
  const ariaLabel = count > 0 ? `${label} ${count}` : label;
  return (
    <SideNavItem
      href="/"
      label={label}
      aria-label={ariaLabel}
      isSelected={active}
      icon={<RailIcon icon="alert" count={count} tone="warn" />}
      data-layout-focus="navigation"
      onClick={follow('/')}
    />
  );
}

function TaskNavItemView({ active, compact, running, onNavigate }: {
  active: boolean; compact: boolean; running: number; onNavigate?: () => void;
}) {
  const follow = useFollowLink(onNavigate);
  const ariaLabel = running > 0 ? `Task · ${t('실행 {0}', running)}` : 'Task';
  return (
    <SideNavItem
      href="/tasks"
      label="Task"
      aria-label={ariaLabel}
      isSelected={active}
      icon={compact ? <RailIcon icon="board" dot={running > 0} /> : <Icon name="board" />}
      endContent={!compact && running > 0
        ? <Text type="supporting" size="sm" hasTabularNumbers>{t('실행 {0}', running)}</Text>
        : undefined}
      data-layout-focus="navigation"
      onClick={follow('/tasks')}
    />
  );
}

function ConnectedTaskNavItem({ address, active, compact, onNavigate }: {
  address: Address; active: boolean; compact: boolean; onNavigate?: () => void;
}) {
  const running = useHeaderRunningCount(address.project);
  return <TaskNavItemView active={active} compact={compact} running={running} onNavigate={onNavigate} />;
}

function TaskNavItem({ address, active, compact, onNavigate }: {
  address: Address; active: boolean; compact: boolean; onNavigate?: () => void;
}) {
  const hasStore = Boolean(useContext(ConsoleDataContext));
  return hasStore
    ? <ConnectedTaskNavItem address={address} active={active} compact={compact} onNavigate={onNavigate} />
    : <TaskNavItemView active={active} compact={compact} running={0} onNavigate={onNavigate} />;
}

function selectCollapsedProjects(model: WorkspaceModel) {
  return {
    projects: model.projects,
    entries: readableProjects(model).map(entry => ({
      id: entry.project,
      name: projectDisplayName(entry.project, model.projects),
      activeCount: model.active.filter(item => item.target.project === entry.project).length,
      running: projectHasRunningGoal(model, entry.project),
    })),
  };
}

function ConnectedCollapsedProjectItems({ address, onNavigate }: {
  address: Address; onNavigate?: () => void;
}) {
  const follow = useFollowLink(onNavigate);
  const { projects, entries } = useWorkspaceSummarySelector(selectCollapsedProjects);
  const { order } = useWorkspaceOrder();
  const ordered = orderByKeys(entries, entry => entry.id, order.projects);
  const visible = address.project ? ordered.filter(entry => entry.id === address.project) : ordered;
  return <>
    {visible.map(entry => {
      const to = groupHref('active', entry.id);
      const label = `${entry.name} · ${t('진행 {0}', entry.activeCount)}`;
      const selected = address.path === '/' && address.group === 'active' && address.project === entry.id;
      return (
        <SideNavItem
          key={`project-chip:${entry.id}`}
          href={to}
          label={label}
          aria-label={label}
          isSelected={selected}
          icon={
            <span className="shell-rail-icon" data-chip="true">
              <span className="shell-rail-chip" data-project-chip={entry.id}>
                <ProjectPrefixText projectId={entry.id} projects={projects} />
              </span>
              {entry.running && <span className="shell-rail-dot" aria-hidden="true" />}
            </span>
          }
          data-layout-focus="navigation"
          onClick={follow(to)}
        />
      );
    })}
  </>;
}

function CollapsedProjectItems({ address, onNavigate }: {
  address: Address; onNavigate?: () => void;
}) {
  if (!useOptionalWorkspaceSummaryStore()) return null;
  return <ConnectedCollapsedProjectItems address={address} onNavigate={onNavigate} />;
}

function NavigationItems({ address, compact, onNavigate }: {
  address: Address; compact: boolean; onNavigate?: () => void;
}) {
  const projectActiveSelected = address.path === '/' && address.group === 'active' && Boolean(address.project);
  return (
    <SideNavSection title={t('모아 보기')} isHeaderHidden>
      <InboxNavItem active={address.path === '/inbox'} compact={compact} onNavigate={onNavigate} />
      <TaskNavItem address={address} active={isTaskDestination(address)} compact={compact} onNavigate={onNavigate} />
      {compact && <AttentionNavItem active={isWorkspaceDestination(address) && !projectActiveSelected} onNavigate={onNavigate} />}
      {compact && <CollapsedProjectItems address={address} onNavigate={onNavigate} />}
    </SideNavSection>
  );
}

function SidebarHeadWrap({ compact, children }: { compact?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    const inHeading = (target: EventTarget | null) =>
      target instanceof Element
      && node.contains(target)
      && Boolean(target.closest('.astryx-side-nav-heading'))
      && !target.closest('[popover]');
    // SideNavHeading uses 0ms hover-open with an overlapping popover. React
    // synthesizes onMouseEnter from root capture mouseout(relatedTarget) and
    // mouseover(target), so redirect entries into the heading to its wrapper
    // while keeping click/keyboard menu opening and leave events elsewhere intact.
    const stopMouseOver = (event: MouseEvent) => {
      if (inHeading(event.target)) event.stopPropagation();
    };
    const stopMouseOut = (event: MouseEvent) => {
      if (!inHeading(event.relatedTarget)) return;
      event.stopPropagation();
      if (event.target instanceof Element && !inHeading(event.target) && event.target !== node) {
        event.target.dispatchEvent(new MouseEvent('mouseout', {
          bubbles: true,
          cancelable: true,
          clientX: event.clientX,
          clientY: event.clientY,
          relatedTarget: node,
        }));
      }
    };
    document.addEventListener('mouseover', stopMouseOver, true);
    document.addEventListener('mouseout', stopMouseOut, true);
    return () => {
      document.removeEventListener('mouseover', stopMouseOver, true);
      document.removeEventListener('mouseout', stopMouseOut, true);
    };
  }, []);
  return (
    <div ref={ref} className="shell-sidebar-head" data-compact={compact} data-layout-focus-scope="side-heading">
      {children}
    </div>
  );
}

export function SideNavigation({ address, compact, onCollapsedChange, onOpenFind }: {
  address: Address; compact: boolean; onCollapsedChange: (collapsed: boolean) => void;
  onOpenFind?: () => void;
}) {
  const collapsible = useMemo(
    () => ({ isCollapsed: compact, onCollapsedChange, hasButton: false }),
    [compact, onCollapsedChange],
  );
  const collapseToggle = (
    <SideNavCollapseButton
      size="md"
      label={compact ? t('사이드바 펼치기') : t('사이드바 접기')}
      aria-expanded={!compact}
      data-layout-focus="sidebar-toggle"
    />
  );
  const header: ReactNode = (
    <SidebarHeadWrap compact={compact}>
      {collapseToggle}
      {!compact && <SidebarHeading address={address} />}
    </SidebarHeadWrap>
  );
  return (
    <SideNav
      aria-label={t('탐색')}
      header={header}
      topContent={<SidebarActions address={address} compact={compact} onOpenFind={onOpenFind} />}
      footer={<SideMenu address={address} compact={compact} />}
      collapsible={collapsible}
      resizable={SIDEBAR_RESIZABLE}
    >
      <NavigationItems address={address} compact={compact} />
      {!compact && <SidebarGoalList address={address} />}
    </SideNav>
  );
}

export function MobileNavigation({ address, isOpen, onOpenChange, onNavigate, onOpenFind, onBeforeModal, dialogRef }: {
  address: Address; isOpen: boolean; onOpenChange: (open: boolean) => void;
  onNavigate?: () => void; onOpenFind?: () => void; onBeforeModal?: () => void; dialogRef?: Ref<HTMLDialogElement>;
}) {
  const close = () => onOpenChange(false);
  const navigateOut = onNavigate ?? close;
  return (
    <MobileNav
      ref={dialogRef}
      side="start"
      width={288}
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      label={t('탐색')}
      header={
        <SidebarHeadWrap>
          <SidebarHeading address={address} onNavigate={navigateOut} />
        </SidebarHeadWrap>
      }
    >
      <div className="shell-drawer-body">
        <SidebarActions address={address} compact={false} onNavigate={navigateOut} onOpenFind={onOpenFind} />
        <NavigationItems address={address} compact={false} onNavigate={navigateOut} />
        {isOpen && <SidebarGoalList address={address} onNavigate={navigateOut} />}
        <div className="shell-drawer-footer">
          <SideMenu address={address} compact={false} onNavigate={navigateOut} onClose={close} onBeforeModal={onBeforeModal} />
        </div>
      </div>
    </MobileNav>
  );
}

function sideHeadingMenuButton(root: HTMLElement): HTMLElement | null {
  return [...root.querySelectorAll<HTMLElement>('[data-layout-focus-scope="side-heading"] .astryx-side-nav-heading button')]
    .find(focusReady) ?? null;
}

export function navigationFocusTarget(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  if (saved.href) {
    const link = [...root.querySelectorAll<HTMLElement>('a[href][data-layout-focus]')]
      .find(node => node.getAttribute('href') === saved.href && focusReady(node));
    if (link) return link;
  }
  if (saved.key === 'sidebar-project') {
    const menuButton = sideHeadingMenuButton(root);
    if (menuButton) return menuButton;
  }
  if (saved.key && saved.key !== 'navigation') {
    const same = layoutTarget(root, saved.key);
    if (same) return same;
  }
  return layoutTarget(root, 'mobile-nav-toggle')
    ?? [...root.querySelectorAll<HTMLElement>('a[data-layout-focus="navigation"][aria-current=page]')].find(focusReady)
    ?? layoutTarget(root, 'sidebar-toggle')
    ?? layoutTarget(root, 'navigation')
    ?? layoutTarget(root, 'brand');
}
