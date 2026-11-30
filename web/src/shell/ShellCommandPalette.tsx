import { useCallback, useContext, useEffect, useMemo, useRef } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import {
  CommandPalette,
  CommandPaletteFooter,
  CommandPaletteInput,
  useCommandPaletteContext,
} from '@astryxdesign/core/CommandPalette';
import { Kbd } from '@astryxdesign/core/Kbd';
import { Text } from '@astryxdesign/core/Text';
import { createStaticSource } from '@astryxdesign/core/Typeahead';
import type { SearchableItem } from '@astryxdesign/core/Typeahead';
import type { Address } from '../app/address';
import { t } from '../app/language';
import { CurrentProjectContext, useNavigate } from '../app/navigation';
import { ConsoleDataContext } from '../data';
import { GROUP_LIMIT, itemGoalNumber, itemTitle, listGroups } from '../screens/workspace/GoalList';
import { defaultGoal, href as workspaceHref, rememberTarget, routedTarget } from '../screens/workspace/navigation';
import { projectDisplayName } from '../screens/workspace/projectExpand';
import { useOptionalWorkspaceSummaryStore, useWorkspaceLoadedSummary } from '../screens/workspace/summary';
import type { ActiveWorkspaceSelection } from '../screens/workspace/summary';
import { targetKey } from '../screens/workspace/types';
import type { WorkspaceItem, WorkspaceModel } from '../screens/workspace/types';

type PaletteAction =
  | { kind: 'next-attention' }
  | { kind: 'new-chat' }
  | { kind: 'goal-import' }
  | { kind: 'screen'; path: string }
  | { kind: 'workspace'; item: WorkspaceItem };

type PaletteMeta = {
  readonly rightText: string;
  readonly number?: string;
  readonly title: string;
  readonly keywords?: readonly string[];
  readonly action: PaletteAction;
};

type PaletteItem = SearchableItem<PaletteMeta>;

const NON_TEXT_INPUT_TYPES = new Set([
  'button', 'submit', 'reset', 'checkbox', 'radio', 'file', 'image',
]);

const EDITABLE_SELECTOR = '[contenteditable=""], [contenteditable="true"], [role="textbox"], [role="combobox"], [role="searchbox"]';

const emptyItems: readonly PaletteItem[] = [];

export function isEditableKeyTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  if (target.tagName === 'TEXTAREA' || target.tagName === 'SELECT') return true;
  if (target.tagName === 'INPUT') {
    const type = (target as HTMLInputElement).type.toLowerCase();
    return !NON_TEXT_INPUT_TYPES.has(type);
  }
  return Boolean(target.closest(EDITABLE_SELECTOR));
}

export function useGlobalFindShortcut(isOpen: boolean, onOpen: () => void) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (isOpen || event.defaultPrevented || event.isComposing) return;
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return;
      if (event.key.toLowerCase() !== 'k') return;
      if (isEditableKeyTarget(event.target) || isEditableKeyTarget(document.activeElement)) return;
      event.preventDefault();
      onOpen();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [isOpen, onOpen]);
}

function buildActionItems(hasAttention: boolean, hasGoalImport: boolean): PaletteItem[] {
  const actionTag = t('동작');
  return [
    ...(hasAttention ? [{
      id: 'action:next-attention',
      label: t('다음 답이 필요한 것으로 이동'),
      auxiliaryData: {
        rightText: actionTag,
        title: t('다음 답이 필요한 것으로 이동'),
        action: { kind: 'next-attention' as const },
      },
    }] : []),
    {
      id: 'action:new-chat',
      label: t('새 Goal 대화 시작'),
      auxiliaryData: {
        rightText: actionTag,
        title: t('새 Goal 대화 시작'),
        action: { kind: 'new-chat' as const },
      },
    },
    ...(hasGoalImport ? [{
      id: 'action:goal-import',
      label: t('Goal 추가'),
      auxiliaryData: {
        rightText: actionTag,
        title: t('Goal 추가'),
        action: { kind: 'goal-import' as const },
      },
    }] : []),
  ];
}

function buildScreenItems(): PaletteItem[] {
  const screenTag = t('화면');
  const screens = [
    { id: 'screen:inbox', path: '/inbox', title: t('받은편지함') },
    { id: 'screen:tasks', path: '/tasks', title: 'Task' },
    { id: 'screen:usage', path: '/usage', title: t('사용량') },
    { id: 'screen:projects', path: '/projects', title: t('프로젝트') },
    { id: 'screen:compare', path: '/compare', title: t('비교') },
    { id: 'screen:settings', path: '/settings', title: t('설정') },
  ];
  return screens.map(screen => ({
    id: screen.id,
    label: screen.title,
    auxiliaryData: {
      rightText: screenTag,
      title: screen.title,
      action: { kind: 'screen' as const, path: screen.path },
    },
  }));
}

function workspaceItemToPaletteItem(item: WorkspaceItem, groupLabel: string, model: WorkspaceModel): PaletteItem {
  const number = itemGoalNumber(item, model.projects)
    || (item.target.kind === 'goal' ? item.target.goal : '');
  const title = itemTitle(item);
  const label = [number, title].filter(Boolean).join(' ');
  const project = projectDisplayName(item.target.project, model.projects);
  const keywords = item.target.kind === 'goal' && item.target.goal && item.target.goal !== number
    ? [item.target.goal]
    : undefined;
  return {
    id: `workspace:${item.key}`,
    label,
    auxiliaryData: {
      rightText: `${project} · ${groupLabel}`,
      number: number || undefined,
      title,
      keywords,
      action: { kind: 'workspace', item },
    },
  };
}

function buildWorkspaceItems(model: WorkspaceModel | null): PaletteItem[] {
  if (!model) return [];
  const groups: readonly { label: string; items: readonly WorkspaceItem[] }[] = [
    { label: t('답이 필요함'), items: model.attention },
    { label: t('진행 중'), items: model.active },
    { label: t('설계 중'), items: model.designing },
    { label: t('최근 끝남'), items: [...model.recent, ...model.unknownRecent, ...model.endedUnread] },
    { label: t('미확인'), items: model.unresolved },
  ];
  const result: PaletteItem[] = [];
  for (const group of groups) {
    for (const item of group.items) {
      if (item.target.kind !== 'goal' && item.target.kind !== 'chat') continue;
      result.push(workspaceItemToPaletteItem(item, group.label, model));
    }
  }
  return result;
}

function buildPaletteItems(model: WorkspaceModel | null, hasGoalImport: boolean): readonly PaletteItem[] {
  return [
    ...buildActionItems(Boolean(model && model.attention.length > 0), hasGoalImport),
    ...buildScreenItems(),
    ...buildWorkspaceItems(model),
  ];
}

function scopedDefaultItems(model: WorkspaceModel, project: string): WorkspaceItem[] {
  return listGroups(model).flatMap(group => (
    project ? group.items.filter(item => item.target.project === project) : group.items
  ).slice(0, GROUP_LIMIT));
}

function unregisteredRootFallbackKey(model: WorkspaceModel, address: Address): string {
  if (address.path !== '/' || address.list || address.group || address.query.has('notice')) return '';
  if (typeof window !== 'undefined' && window.matchMedia('(width < 760px)').matches) return '';
  if (window.history.state?.theoraWorkspaceList === true) return '';
  const fallback = defaultGoal(address.project, model.items, scopedDefaultItems(model, address.project));
  return fallback ? targetKey(fallback) : '';
}

function currentAttentionKey(
  model: WorkspaceModel,
  address: Address,
  currentProject: string,
  activeSelection: ActiveWorkspaceSelection | null,
): string {
  if (activeSelection && activeSelection.url === address.url.href) {
    return activeSelection.target ? targetKey(activeSelection.target) : '';
  }
  if (!address.list || Boolean(address.taskId)) {
    const explicit = routedTarget(address, model.items, currentProject, model.chats.data?.chats);
    if (explicit) return explicit.kind === 'new' ? '' : targetKey(explicit);
  }
  return activeSelection === null ? unregisteredRootFallbackKey(model, address) : '';
}

function nextAttentionTarget(
  model: WorkspaceModel,
  address: Address,
  currentProject: string,
  activeSelection: ActiveWorkspaceSelection | null,
): WorkspaceItem | undefined {
  const attention = model.attention;
  if (!attention.length) return undefined;
  const currentKey = currentAttentionKey(model, address, currentProject, activeSelection);
  const currentIndex = currentKey ? attention.findIndex(item => item.key === currentKey) : -1;
  return attention[(currentIndex + 1) % attention.length];
}

function PaletteInput() {
  const ctx = useCommandPaletteContext();
  const isOpen = ctx?.isOpen ?? false;
  const count = ctx?.selectableItems.length ?? 0;
  const highlighted = ctx?.highlightedIndex ?? -1;
  const setHighlightedIndex = ctx?.setHighlightedIndex;
  useEffect(() => {
    if (isOpen && count > 0 && highlighted < 0) {
      setHighlightedIndex?.(0);
    }
  }, [isOpen, count, highlighted, setHighlightedIndex]);
  const handleKeyDown = useCallback((event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key !== 'Enter' || event.nativeEvent.isComposing || event.keyCode === 229) return;
    if (!ctx || ctx.highlightedIndex >= 0 || ctx.selectableItems.length === 0) return;
    event.preventDefault();
    ctx.selectItem(ctx.selectableItems[0].value);
    ctx.onClose();
  }, [ctx]);
  return (
    <CommandPaletteInput
      label={t('찾기')}
      placeholder={t('Goal 번호 · 제목, 화면, 동작 찾기')}
      hasAutoFocus={isOpen}
      onKeyDown={handleKeyDown}
    />
  );
}

function PaletteFooter() {
  return (
    <CommandPaletteFooter>
      <span className="shell-find-footer-hint">
        <Kbd keys="up" /><Kbd keys="down" />
        <Text type="supporting" size="sm">{t('이동')}</Text>
      </span>
      <span className="shell-find-footer-hint">
        <Kbd keys="enter" />
        <Text type="supporting" size="sm">{t('열기')}</Text>
      </span>
      <span className="shell-find-footer-hint">
        <Kbd keys="escape" />
        <Text type="supporting" size="sm">{t('닫기')}</Text>
      </span>
    </CommandPaletteFooter>
  );
}

function renderPaletteItem(item: PaletteItem) {
  const meta = item.auxiliaryData;
  return (
    <div className="shell-find-row">
      <span className="shell-find-main">
        {meta?.number && <span className="shell-find-id">{meta.number}</span>}
        <span className="shell-find-title" data-user={meta?.action.kind === 'workspace' || undefined}>
          {meta?.title ?? item.label}
        </span>
      </span>
      {meta?.rightText && (
        <span className="shell-find-meta">
          <Text type="supporting" size="sm">{meta.rightText}</Text>
        </span>
      )}
    </div>
  );
}

export function ShellCommandPalette({ address, isOpen, onOpenChange, onClosed, onOpenGoalImport }: {
  address: Address;
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  onClosed?: () => void;
  onOpenGoalImport?: () => void;
}) {
  const navigate = useNavigate();
  const currentProject = useContext(CurrentProjectContext);
  const hasGoalImport = Boolean(useContext(ConsoleDataContext) && onOpenGoalImport);
  const summaryStore = useOptionalWorkspaceSummaryStore();
  const model = useWorkspaceLoadedSummary(isOpen);
  const items = useMemo(() => (isOpen ? buildPaletteItems(model, hasGoalImport) : emptyItems), [isOpen, model, hasGoalImport]);
  const searchSource = useMemo(() => createStaticSource([...items], {
    keywords: item => (item.auxiliaryData?.keywords ? [...item.auxiliaryData.keywords] : []),
  }), [items]);
  const wasOpenRef = useRef(false);
  const pendingActionRef = useRef<(() => void) | null>(null);

  useEffect(() => {
    const wasOpen = wasOpenRef.current;
    wasOpenRef.current = isOpen;
    if (!wasOpen || isOpen) return;
    const action = pendingActionRef.current;
    pendingActionRef.current = null;
    if (action) action();
    else onClosed?.();
  }, [isOpen, onClosed]);

  const executeAction = useCallback((action: PaletteAction) => {
    if (action.kind === 'screen') {
      navigate(action.path);
      return;
    }
    if (action.kind === 'new-chat') {
      const targetProject = address.project || currentProject;
      navigate(workspaceHref({ kind: 'new', project: targetProject }, address.project));
      return;
    }
    if (action.kind === 'goal-import') {
      onOpenGoalImport?.();
      return;
    }
    if (action.kind === 'workspace') {
      rememberTarget(action.item.target);
      navigate(workspaceHref(action.item.target, address.project));
      return;
    }
    if (!model) return;
    const activeSelection = summaryStore?.getActiveSelection(address.url.href) ?? null;
    const next = nextAttentionTarget(model, address, currentProject, activeSelection);
    if (!next) return;
    rememberTarget(next.target);
    navigate(workspaceHref(next.target, address.project));
  }, [address, currentProject, model, navigate, onOpenGoalImport, summaryStore]);

  const handleSelect = useCallback((selectedId: string) => {
    const found = items.find(item => item.id === selectedId);
    const action = found?.auxiliaryData?.action;
    if (!action) return;
    pendingActionRef.current = () => executeAction(action);
  }, [items, executeAction]);

  return (
    <CommandPalette
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      searchSource={searchSource}
      label={t('찾기')}
      value=""
      onValueChange={handleSelect}
      input={<PaletteInput />}
      renderItem={renderPaletteItem}
      emptySearchText={t('일치하는 항목이 없습니다.')}
      footer={<PaletteFooter />}
    />
  );
}
