import { useMemo, useState } from 'react';
import type { Key } from 'react-aria-components';
import { t } from '../../../app/language';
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
import type { ContentsDraft, DraftTabId, DraftTask } from './types';

function DraftTaskTable({ tasks, draftId, project }: {
  tasks: readonly DraftTask[];
  draftId: string;
  project: string;
}) {
  const columns = useMemo<readonly TableColumn<DraftTask>[]>(() => [
    { id: 'id', label: 'id', minWidth: 64, width: 96, kind: 'id', rowHeader: true,
      sortValue: task => task.id, render: task => <span data-user="">{task.id}</span> },
    { id: 'title', label: t('제목'), minWidth: 160, width: 220, kind: 'title',
      sortValue: task => task.title, render: task => <span data-user="">{task.title}</span> },
    { id: 'deps', label: 'deps', minWidth: 96, width: 120, kind: 'meta',
      sortValue: task => (task.deps ?? []).join(', '),
      render: task => <span data-user="">{(task.deps ?? []).join(', ')}</span> },
    { id: 'touches', label: 'touches', minWidth: 96, width: 160, kind: 'meta',
      sortValue: task => (task.touches ?? []).join(', '),
      render: task => <span data-user="">{(task.touches ?? []).join(', ')}</span> },
  ], []);
  const items = useMemo<readonly TableRow<DraftTask>[]>(() => tasks.map(task => ({
    id: task.id, value: task, textValue: `${task.id} ${task.title}`,
  })), [tasks]);
  const specs = tasks.filter(task => Boolean(task.spec));

  return <div className="chat-draft-tasks">
    <DataTable widthKey="design-tasks" label={t('설계 초안 Task')} columns={columns} items={items}
      room="title" saved={['id', 'deps', 'touches']} />
    {specs.map(task => <details key={task.id} className="chat-draft-task-spec">
      <summary data-user="">{task.id} · {task.title}</summary>
      <div className="chat-draft-task-spec-body" data-user="">
        <Markdown text={task.spec} project={project} scope={`design-draft-task-${draftId}/${task.id}`} />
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
  showHeading?: boolean;
  writeText?: ClipboardWriter;
};

export function DraftReader({ drafts, selectedId: controlledId, onSelectDraft, project,
  showHeading = true, writeText = defaultClipboardWriter }: DraftReaderProps) {
  const visible = activeDrafts(drafts);
  const [localId, setLocalId] = useState('');
  const [tab, setTab] = useState<DraftTabId>('design');
  const [copyError, setCopyError] = useState('');
  const selectedId = controlledId ?? localId;
  const selectDraft = (id: string) => {
    setCopyError('');
    if (onSelectDraft) onSelectDraft(id);
    else setLocalId(id);
  };
  const current = resolveSelectedDraft(visible, selectedId);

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
        <DraftTaskTable tasks={current.body?.tasks ?? []} draftId={current.id} project={project} />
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

  return <div className="chat-draft-reader">
    <div className="chat-draft-toolbar">
      {showHeading && <h3 className="chat-draft-revision">{t('초안 r{0}', current.revision)}</h3>}
      {visible.length > 1 && <nav className="chat-draft-list" aria-label={t('초안 목록')}>
        {visible.map(entry => <SmallLabelButton key={entry.id} aria-pressed={entry.id === current.id}
          onPress={() => selectDraft(entry.id)}>
          <span data-user="">{entry.id} · {entry.title || entry.id}</span>
        </SmallLabelButton>)}
      </nav>}
      <CopyDraftJsonButton body={current.body} writeText={writeText} onError={setCopyError} />
    </div>
    {copyError && <Callout kind="error">{copyError}</Callout>}
    <Tabs label={t('초안 보기')} items={tabItems} selectedKey={tab}
      onSelectionChange={(key: Key) => setTab(String(key) as DraftTabId)} />
  </div>;
}

export function DraftReaderDialog({ drafts, selectedId, onSelectDraft, project, writeText }: {
  drafts: readonly ContentsDraft[];
  selectedId?: string;
  onSelectDraft?: (id: string) => void;
  project: string;
  writeText?: ClipboardWriter;
}) {
  return <Dialog title={t('초안 전체 보기')} wide trigger={<SmallLabelButton>{t('초안 전체 보기')}</SmallLabelButton>}>
    <DraftReader drafts={drafts} selectedId={selectedId} onSelectDraft={onSelectDraft}
      project={project} writeText={writeText} />
  </Dialog>;
}
