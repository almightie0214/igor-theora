import { useCallback, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { MouseEvent } from 'react';
import type { Key } from 'react-aria-components';
import { t } from '../../../app/language';
import { isCurrentTabClick, isLeaveBlocked, useAddress } from '../../../app/navigation';
import { IconButton, SmallLabelButton, Tabs } from '../../../parts/controls';
import type { TabItem } from '../../../parts/controls';
import { Callout, Dialog, Markdown, SourceBox } from '../../../parts/surfaces';
import { DataTable } from '../../../parts/table';
import type { TableColumn, TableRow } from '../../../parts/table';
import type { ClipboardWriter } from '../../chat-files';
import { defaultClipboardWriter } from '../../chat-files/copy';
import {
  activeDrafts, formatDraftJson, resolveSelectedDraft, useOptionalToasts,
} from './model';
import {
  DraftReadingMemoryContext, useDraftReadingMemory, useDraftSelection,
} from './readingMemory';
import type { DraftScrollPlace } from './readingMemory';
import type { DraftRegistration } from './register';
import type { ContentsDraft, DraftTabId, DraftTask } from './types';

function readScrollPlace(root: HTMLElement | null, tab: DraftTabId): DraftScrollPlace {
  const body = root?.closest<HTMLElement>('.surface-dialog-body') ?? null;
  const source = tab === 'json' ? root?.querySelector<HTMLElement>('.surface-source-box') ?? null : null;
  return {
    bodyTop: body?.scrollTop ?? 0,
    sourceTop: source?.scrollTop ?? 0,
    sourceLeft: source?.scrollLeft ?? 0,
  };
}

function applyScrollPlace(root: HTMLElement | null, tab: DraftTabId, place: DraftScrollPlace) {
  const body = root?.closest<HTMLElement>('.surface-dialog-body') ?? null;
  if (body) body.scrollTop = place.bodyTop;
  if (tab === 'json') {
    const source = root?.querySelector<HTMLElement>('.surface-source-box') ?? null;
    if (source) {
      source.scrollTop = place.sourceTop;
      source.scrollLeft = place.sourceLeft;
    }
  }
}

type DraftTaskEntry = {
  readonly key: string;
  readonly label: string;
  readonly order: number;
  readonly task: DraftTask;
};

function DraftTaskTable({ tasks, draftId, project, expandedTasks, onToggleTask }: {
  tasks: readonly DraftTask[];
  draftId: string;
  project: string;
  expandedTasks: readonly string[];
  onToggleTask: (taskId: string, open: boolean) => void;
}) {
  const entries = useMemo<readonly DraftTaskEntry[]>(() => tasks.map((task, index) => {
    const label = task.id?.trim() || `#${index + 1}`;
    return { key: label, label, order: index + 1, task };
  }), [tasks]);
  const allIndexed = useMemo(() => entries.every(entry => !entry.task.id?.trim()), [entries]);
  const columns = useMemo<readonly TableColumn<DraftTaskEntry>[]>(() => [
    { id: 'id', label: 'id', minWidth: 64, width: 96, kind: 'id', rowHeader: true,
      sortValue: entry => (allIndexed ? entry.order : entry.label),
      render: entry => <span data-user="">{entry.label}</span> },
    { id: 'title', label: t('제목'), minWidth: 160, width: 220, kind: 'title',
      sortValue: entry => entry.task.title, render: entry => <span data-user="">{entry.task.title}</span> },
    { id: 'deps', label: 'deps', minWidth: 96, width: 120, kind: 'meta',
      sortValue: entry => (entry.task.deps ?? []).join(', '),
      render: entry => <span data-user="">{(entry.task.deps ?? []).join(', ')}</span> },
    { id: 'touches', label: 'touches', minWidth: 96, width: 160, kind: 'meta',
      sortValue: entry => (entry.task.touches ?? []).join(', '),
      render: entry => <span data-user="">{(entry.task.touches ?? []).join(', ')}</span> },
  ], [allIndexed]);
  const items = useMemo<readonly TableRow<DraftTaskEntry>[]>(() => entries.map(entry => ({
    id: entry.key, value: entry, textValue: `${entry.label} ${entry.task.title}`,
  })), [entries]);
  const specs = entries.filter(entry => Boolean(entry.task.spec));

  return <div className="chat-draft-tasks">
    <DataTable widthKey="design-tasks" label={t('설계 초안 Task')} columns={columns} items={items}
      room="title" saved={['id', 'deps', 'touches']} />
    {specs.map(entry => <details key={entry.key} className="chat-draft-task-spec"
      open={expandedTasks.includes(entry.key)}
      onToggle={event => onToggleTask(entry.key, event.currentTarget.open)}>
      <summary data-user="">{entry.label} · {entry.task.title}</summary>
      <div className="chat-draft-task-spec-body" data-user="">
        <Markdown text={entry.task.spec} project={project} scope={`design-draft-task-${draftId}/${entry.key}`} />
      </div>
    </details>)}
  </div>;
}

export function CopyDraftJsonButton({ body, writeText = defaultClipboardWriter, onError }: {
  body?: ContentsDraft['body'];
  writeText?: ClipboardWriter;
  onError?: (message: string) => void;
}) {
  const toasts = useOptionalToasts();
  if (!body) return null;
  const copy = async () => {
    try {
      await writeText(formatDraftJson(body));
      onError?.('');
      toasts?.show({ title: t('복사됨'), kind: 'info' });
    } catch (failure) {
      const message = `${t('본문을 복사하지 못했습니다')} · ${failure instanceof Error ? failure.message : String(failure)}`;
      onError?.(message);
      toasts?.show({ kind: 'error', title: message });
    }
  };
  return <IconButton size="small" icon="copy" label={t('초안 JSON 복사')} onPress={() => { void copy(); }} />;
}

export type DraftReaderProps = {
  drafts: readonly ContentsDraft[];
  selectedId?: string;
  onSelectDraft?: (id: string) => void;
  project: string;
  chatId?: number;
  showHeading?: boolean;
  writeText?: ClipboardWriter;
  registration?: DraftRegistration;
  onCaptureReady?: (capture: (() => void) | null) => void;
  isClosing?: () => boolean;
};

function useDraftScrollSync(
  rootRef: React.RefObject<HTMLDivElement | null>,
  project: string,
  chatId: number | undefined,
  draftId: string,
  tab: DraftTabId,
  onCaptureReady?: (capture: (() => void) | null) => void,
  isClosing?: () => boolean,
) {
  const memory = useDraftReadingMemory();
  const saveCurrent = () => {
    const root = rootRef.current;
    if (!draftId || !root?.isConnected) return;
    memory.setScrollPlace(project, chatId, draftId, tab, readScrollPlace(root, tab));
  };
  useLayoutEffect(() => {
    const root = rootRef.current;
    if (!draftId || !root) return;
    const save = () => {
      if (!root.isConnected) return;
      memory.setScrollPlace(project, chatId, draftId, tab, readScrollPlace(root, tab));
    };
    applyScrollPlace(root, tab, memory.scrollPlace(project, chatId, draftId, tab));
    const body = root.closest<HTMLElement>('.surface-dialog-body');
    const source = tab === 'json' ? root.querySelector<HTMLElement>('.surface-source-box') : null;
    body?.addEventListener('scroll', save, { passive: true });
    source?.addEventListener('scroll', save, { passive: true });
    onCaptureReady?.(save);
    return () => {
      if (!isClosing?.()) save();
      body?.removeEventListener('scroll', save);
      source?.removeEventListener('scroll', save);
      onCaptureReady?.(null);
    };
  }, [memory, rootRef, project, chatId, draftId, tab, onCaptureReady, isClosing]);
  return saveCurrent;
}

function DraftToolbar({ current, drafts, showHeading, writeText, registration, onSelectDraft, onCopyError }: {
  current: ContentsDraft;
  drafts: readonly ContentsDraft[];
  showHeading: boolean;
  writeText: ClipboardWriter;
  registration?: DraftRegistration;
  onSelectDraft: (id: string) => void;
  onCopyError: (message: string) => void;
}) {
  const registerRef = useRef<HTMLButtonElement>(null);
  const handleRegister = () => {
    registerRef.current?.closest<HTMLElement>('[role="dialog"]')?.focus({ preventScroll: true });
    registration?.submit();
  };
  return <div className="chat-draft-toolbar">
    {showHeading && <h3 className="chat-draft-revision">{t('초안 r{0}', current.revision)}</h3>}
    {drafts.length > 1 && <nav className="chat-draft-list" aria-label={t('초안 목록')}>
      {drafts.map(entry => <SmallLabelButton key={entry.id} aria-pressed={entry.id === current.id}
        onPress={() => onSelectDraft(entry.id)}>
        <span data-user="">{entry.id} · {entry.title || entry.id}</span>
      </SmallLabelButton>)}
    </nav>}
    <CopyDraftJsonButton body={current.body} writeText={writeText} onError={onCopyError} />
    {registration && current.ready && <SmallLabelButton ref={registerRef} isDisabled={registration.disabled}
      isBusy={registration.busy} onPress={handleRegister}>{t('등록')}</SmallLabelButton>}
  </div>;
}

function DraftReaderNotices({ copyError, registration, ready }: {
  copyError: string;
  registration?: DraftRegistration;
  ready: boolean;
}) {
  const error = ready ? registration?.error : '';
  const result = ready ? registration?.result : '';
  return <>
    {copyError && <Callout kind="error">{copyError}</Callout>}
    {error && <Callout kind="error">{error}</Callout>}
    {result && <p role="status">{result}</p>}
  </>;
}

export function DraftReader({ drafts, selectedId: controlledId, onSelectDraft, project, chatId,
  showHeading = true, writeText = defaultClipboardWriter, registration, onCaptureReady, isClosing }: DraftReaderProps) {
  const memory = useDraftReadingMemory();
  const rootRef = useRef<HTMLDivElement>(null);
  const visible = useMemo(() => activeDrafts(drafts), [drafts]);
  const [storedId, setStoredId] = useDraftSelection(project, chatId, visible);
  const [copyError, setCopyError] = useState('');
  const selectedId = controlledId ?? storedId;
  const current = resolveSelectedDraft(visible, selectedId);
  const currentId = current?.id ?? '';
  const view = useSyncExternalStore(
    memory.subscribe,
    () => memory.view(project, chatId, currentId),
    () => memory.view(project, chatId, currentId),
  );
  const saveCurrentScroll = useDraftScrollSync(
    rootRef, project, chatId, currentId, view.tab, onCaptureReady, isClosing,
  );

  const selectDraft = (id: string) => {
    saveCurrentScroll();
    setCopyError('');
    if (onSelectDraft) onSelectDraft(id);
    else setStoredId(id);
  };
  const selectTab = (key: Key) => {
    saveCurrentScroll();
    memory.setTab(project, chatId, currentId, String(key) as DraftTabId);
  };
  const toggleTask = (taskId: string, open: boolean) => {
    memory.setTaskExpanded(project, chatId, currentId, taskId, open);
  };

  if (!current) {
    return <p className="chat-draft-empty">{t('설계자가 초안을 저장하면 여기에 보입니다.')}</p>;
  }

  const jsonText = formatDraftJson(current.body);
  const tabItems: TabItem[] = [
    {
      id: 'design',
      label: t('설계'),
      content: <div className="chat-draft-body" data-user="">
        <Markdown text={current.body?.design} project={project} scope={`design-draft-${current.id}`} />
      </div>,
    },
    {
      id: 'tasks',
      label: 'Task',
      content: <div className="chat-draft-body">
        <DraftTaskTable tasks={current.body?.tasks ?? []} draftId={current.id} project={project}
          expandedTasks={view.expandedTasks} onToggleTask={toggleTask} />
      </div>,
    },
    {
      id: 'json',
      label: 'JSON',
      content: <div className="chat-draft-body" data-user="">
        <SourceBox text={jsonText} format="code" copy={writeText} />
      </div>,
    },
  ];

  return <div ref={rootRef} className="chat-draft-reader">
    <DraftToolbar current={current} drafts={visible} showHeading={showHeading} writeText={writeText}
      registration={registration} onSelectDraft={selectDraft} onCopyError={setCopyError} />
    <DraftReaderNotices copyError={copyError} registration={registration} ready={current.ready} />
    <Tabs label={t('초안 보기')} items={tabItems} selectedKey={view.tab} onSelectionChange={selectTab} />
  </div>;
}

function isPlainPrimaryClick(event: MouseEvent) {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}
function isInternalNavigationClick(event: MouseEvent) {
  if (isLeaveBlocked()) return false;
  const link = (event.target as Element | null)?.closest('a[href]');
  if (!(link instanceof HTMLAnchorElement) || link.hasAttribute('download') || link.hasAttribute('data-document-reload')) return false;
  if (link.target && link.target !== '_self') return false;
  if (link.hasAttribute('data-design-goal')) return isPlainPrimaryClick(event);
  if (!isCurrentTabClick(event)) return false;
  const target = URL.parse(link.href);
  return Boolean(target && target.origin === window.location.origin && !target.hash);
}

export function DraftReaderDialog({ drafts, selectedId, onSelectDraft, project, chatId, writeText, registration }: {
  drafts: readonly ContentsDraft[];
  selectedId?: string;
  onSelectDraft?: (id: string) => void;
  project: string;
  chatId?: number;
  writeText?: ClipboardWriter;
  registration?: DraftRegistration;
}) {
  const memory = useDraftReadingMemory();
  const url = useAddress().url.href;
  const [dialog, setDialog] = useState({ open: false, url });
  if (dialog.open && dialog.url !== url) setDialog({ open: false, url });
  const open = dialog.open && dialog.url === url;
  const captureRef = useRef<(() => void) | null>(null);
  const closingRef = useRef(false);
  const registerCapture = useCallback((capture: (() => void) | null) => {
    captureRef.current = capture;
  }, []);
  const isClosing = useCallback(() => closingRef.current, []);
  const handleOpenChange = (next: boolean) => {
    if (next) {
      closingRef.current = false;
      setDialog({ open: true, url });
    } else {
      closingRef.current = true;
      captureRef.current?.();
      setDialog({ open: false, url });
    }
  };
  return <DraftReadingMemoryContext value={memory}>
    <Dialog title={t('초안 전체 보기')} wide isOpen={open} onOpenChange={handleOpenChange}
      trigger={<SmallLabelButton>{t('초안 전체 보기')}</SmallLabelButton>}>
      <div onClick={event => {
        if (isInternalNavigationClick(event)) handleOpenChange(false);
      }}>
        <DraftReader drafts={drafts} selectedId={selectedId} onSelectDraft={onSelectDraft}
          project={project} chatId={chatId} writeText={writeText} registration={registration}
          onCaptureReady={registerCapture} isClosing={isClosing} />
      </div>
    </Dialog>
  </DraftReadingMemoryContext>;
}
