import { useContext, useMemo } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode, Ref } from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import { Button } from '@astryxdesign/core/Button';
import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Kbd } from '@astryxdesign/core/Kbd';
import { MobileNav } from '@astryxdesign/core/MobileNav';
import { SideNav, SideNavItem, SideNavSection } from '@astryxdesign/core/SideNav';
import { Text } from '@astryxdesign/core/Text';
import type { Address } from '../app/address';
import { t } from '../app/language';
import { CurrentProjectContext, isCurrentTabClick, useNavigate } from '../app/navigation';
import { ConsoleDataContext, useDataSelector } from '../data';
import { useHeaderInboxCount, useHeaderProjects, useHeaderRunningCount, useHeaderUnread } from '../header/HeaderServices';
import type { Project } from '../header/HeaderServices';
import { Icon, SmallLabelButton } from '../parts/controls';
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

function BrandLinkView({ unread, choices, onNavigate }: {
  unread: number; choices: number; onNavigate?: () => void;
}) {
  const follow = useFollowLink(onNavigate);
  return (
    <a className="shell-brand" href="/" aria-label={brandAriaLabel(unread, choices)}
      data-layout-focus="brand" onClick={follow('/')}>
      <img src="/icon-32.png" alt="" width={24} height={24} />
      <span>Theora</span>
      {unread > 0 && <Badge variant="info" label={String(unread)} />}
      {choices > 0 && <span className="shell-brand-choice" data-brand-choice aria-hidden="true" />}
    </a>
  );
}

function ConnectedBrandLink({ onNavigate }: { onNavigate?: () => void }) {
  const counts = useHeaderUnread();
  return <BrandLinkView unread={counts.unread} choices={counts.choices} onNavigate={onNavigate} />;
}

function SidebarBrand({ onNavigate }: { onNavigate?: () => void }) {
  const hasStore = Boolean(useContext(ConsoleDataContext));
  return hasStore
    ? <ConnectedBrandLink onNavigate={onNavigate} />
    : <BrandLinkView unread={0} choices={0} onNavigate={onNavigate} />;
}

function ConnectedSidebarProject({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  const navigate = useNavigate();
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
  const currentLabel = current?.name || t('전체 프로젝트');
  const changeProject = (value: string) => {
    const url = new URL(address.url);
    url.searchParams.set('project', value);
    url.searchParams.delete('page');
    if (address.list === 'decisions') url.searchParams.delete('q');
    onNavigate?.();
    navigate(url.pathname + url.search);
  };
  return (
    <div className="shell-sidebar-project">
      <DropdownMenu
        hasChevron
        placement="below"
        alignment="start"
        button={{
          label: currentLabel,
          'aria-label': `${t('프로젝트')} (${currentLabel})`,
          variant: 'ghost',
          size: 'sm',
          width: '100%',
          'data-layout-focus': 'sidebar-project',
        }}
        items={items.map(item => ({
          id: item.id || '__all__',
          label: item.name,
          description: item.error || undefined,
          endContent: item.id === address.project ? <Icon name="check" /> : undefined,
          onClick: () => changeProject(item.id),
        }))}
      />
    </div>
  );
}

function SidebarProject({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  if (!useContext(ConsoleDataContext)) return null;
  return <ConnectedSidebarProject address={address} onNavigate={onNavigate} />;
}

function SidebarActions({ address, compact, onNavigate, onOpenGoalImport, onOpenFind }: {
  address: Address; compact: boolean; onNavigate?: () => void; onOpenGoalImport?: () => void; onOpenFind?: () => void;
}) {
  const hasStore = Boolean(useContext(ConsoleDataContext));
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
          variant="primary"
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
      <div className="shell-sidebar-actions">
        <Button
          variant="primary"
          size="sm"
          width="100%"
          icon={<Icon name="plus" />}
          label={t('새 Goal 대화')}
          data-layout-focus="new-goal-chat"
          onClick={openNewChat}
        />
        {hasStore && onOpenGoalImport && (
          <SmallLabelButton data-layout-focus="goal-import" onPress={onOpenGoalImport}>{t('Goal 추가')}</SmallLabelButton>
        )}
      </div>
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
      size="sm"
      isSelected={active}
      icon={compact ? <RailIcon icon="bell" count={count} /> : <Icon name="bell" />}
      endContent={!compact && count > 0 ? <Badge variant="info" label={String(count)} /> : undefined}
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
      size="sm"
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
  const ariaLabel = running > 0 ? `Task · ${t('실행 중 {0}', running)}` : 'Task';
  return (
    <SideNavItem
      href="/tasks"
      label="Task"
      aria-label={ariaLabel}
      size="sm"
      isSelected={active}
      icon={compact ? <RailIcon icon="board" dot={running > 0} /> : <Icon name="board" />}
      endContent={!compact && running > 0
        ? <Text type="supporting" size="sm" hasTabularNumbers>{t('실행 중 {0}', running)}</Text>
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
          size="sm"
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
      {compact && <AttentionNavItem active={isWorkspaceDestination(address) && !projectActiveSelected} onNavigate={onNavigate} />}
      <TaskNavItem address={address} active={isTaskDestination(address)} compact={compact} onNavigate={onNavigate} />
      {compact && <CollapsedProjectItems address={address} onNavigate={onNavigate} />}
    </SideNavSection>
  );
}

export function SideNavigation({ address, compact, onCollapsedChange, onOpenGoalImport, onOpenFind }: {
  address: Address; compact: boolean; onCollapsedChange: (collapsed: boolean) => void;
  onOpenGoalImport?: () => void; onOpenFind?: () => void;
}) {
  const collapsible = useMemo(
    () => ({ isCollapsed: compact, onCollapsedChange, hasButton: false }),
    [compact, onCollapsedChange],
  );
  const collapseToggle = (
    <IconButton
      icon={<Icon name="panel" />}
      label={compact ? t('사이드바 펼치기') : t('사이드바 접기')}
      variant="ghost"
      size="sm"
      aria-expanded={!compact}
      data-layout-focus="sidebar-toggle"
      onClick={() => onCollapsedChange(!compact)}
    />
  );
  const header: ReactNode = (
    <div className="shell-sidebar-head" data-compact={compact}>
      <div className="shell-sidebar-brand-row">
        {collapseToggle}
        {!compact && <SidebarBrand />}
      </div>
      {!compact && <SidebarProject address={address} />}
    </div>
  );
  return (
    <SideNav
      aria-label={t('탐색')}
      header={header}
      topContent={<SidebarActions address={address} compact={compact} onOpenGoalImport={onOpenGoalImport} onOpenFind={onOpenFind} />}
      footer={<SideMenu address={address} compact={compact} />}
      collapsible={collapsible}
      resizable={SIDEBAR_RESIZABLE}
    >
      <NavigationItems address={address} compact={compact} />
      {!compact && <SidebarGoalList address={address} />}
    </SideNav>
  );
}

export function MobileNavigation({ address, isOpen, onOpenChange, onNavigate, onOpenGoalImport, onOpenFind, onBeforeModal, dialogRef }: {
  address: Address; isOpen: boolean; onOpenChange: (open: boolean) => void;
  onNavigate?: () => void; onOpenGoalImport?: () => void; onOpenFind?: () => void; onBeforeModal?: () => void; dialogRef?: Ref<HTMLDialogElement>;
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
      header={<SidebarBrand onNavigate={navigateOut} />}
    >
      <div className="shell-drawer-body">
        <SidebarProject address={address} onNavigate={navigateOut} />
        <SidebarActions address={address} compact={false} onNavigate={navigateOut} onOpenGoalImport={onOpenGoalImport} onOpenFind={onOpenFind} />
        <NavigationItems address={address} compact={false} onNavigate={navigateOut} />
        {isOpen && <SidebarGoalList address={address} onNavigate={navigateOut} />}
        <div className="shell-drawer-footer">
          <SideMenu address={address} compact={false} onNavigate={navigateOut} onClose={close} onBeforeModal={onBeforeModal} />
        </div>
      </div>
    </MobileNav>
  );
}

export function navigationFocusTarget(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  if (saved.href) {
    const link = [...root.querySelectorAll<HTMLElement>('a[href][data-layout-focus]')]
      .find(node => node.getAttribute('href') === saved.href && focusReady(node));
    if (link) return link;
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
