import { Badge } from '@astryxdesign/core/Badge';
import type { BadgeVariant } from '@astryxdesign/core/Badge';
import { Code } from '@astryxdesign/core/Code';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import { pixel, proportional } from '@astryxdesign/core/Table';
import type { ColumnWidth, TableColumn } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { t } from '../../app/language';
import { Icon } from '../../parts/controls';
import type { WidthConfig } from '../../parts/table/widths';
import type { ProjectPrefix } from '../board/model';
import { ItemDot, chatActivity, goalItemId, itemGoalNumber, itemMeta, itemTitle } from './GoalList';
import { projectDisplayName } from './projectExpand';
import type { DragState } from './reorder';
import type { WorkspaceItem } from './types';

/** One table row; plain fields are what sorting reads and what default cells draw. */
export type GroupRow = {
  id: string; project: string; seq: number; number: string; title: string; status: string; meta: string;
  item: WorkspaceItem;
};

export type TitleCellReorder = {
  readonly enabled: boolean;
  readonly touchLayout: boolean;
  readonly drag: DragState | null;
};

/** Goal 상태 알약의 색과 이름. 머리 줄 알약(ProgressPane)과 묶음 표가 같이 쓴다. */
export const goalBadges: Record<string, { variant: BadgeVariant; label: () => string }> = {
  done: { variant: 'success', label: () => t('완료') },
  blocked: { variant: 'error', label: () => t('막힘') },
  warn: { variant: 'warning', label: () => t('경고') },
  open: { variant: 'info', label: () => t('열림') },
  paused: { variant: 'neutral', label: () => t('일시정지') },
  closed: { variant: 'neutral', label: () => t('닫힘') },
  pending: { variant: 'neutral', label: () => t('대기') },
  ready: { variant: 'neutral', label: () => t('대기') },
};

function statusText(item: WorkspaceItem) {
  if (item.target.kind === 'chat') {
    const activity = item.chat ? chatActivity(item.chat) : undefined;
    return activity?.failed ? t('오류') : activity?.answering ? t('답하는 중') : '';
  }
  if (item.target.kind !== 'goal') return '';
  if (!item.status) return t('미확인');
  if (item.status === 'running') return t('실행 중');
  return goalBadges[item.status]?.label() ?? item.status;
}

export function groupRow(item: WorkspaceItem, projects: readonly ProjectPrefix[]): GroupRow {
  return {
    id: encodeURIComponent(item.key),
    project: projectDisplayName(item.target.project, projects),
    seq: item.seq ?? 0,
    number: itemGoalNumber(item, projects),
    title: itemTitle(item),
    status: statusText(item),
    meta: itemMeta(item),
    item,
  };
}

/** Goal: running is a pulsing dot with text, other states are pills. Chat: the list dot, its state text and unread count. */
function GroupStatus({ row }: { row: GroupRow }) {
  const { item } = row;
  if (item.target.kind === 'goal' && !item.status) {
    return <span className="workspace-group-status"><span className="workspace-unknown-dot" aria-hidden />{row.status}</span>;
  }
  if (item.target.kind === 'goal' && item.status === 'running') {
    return <span className="workspace-group-status"><StatusDot variant="accent" label={row.status} isPulsing />{row.status}</span>;
  }
  if (item.target.kind === 'goal') {
    return <Badge variant={goalBadges[item.status!]?.variant ?? 'neutral'} label={row.status} />;
  }
  const unread = item.chat ? chatActivity(item.chat).unread : 0;
  return (
    <span className="workspace-group-status">
      <ItemDot item={item} />
      {row.status && <span title={item.chat?.error}>{row.status}</span>}
      {unread > 0 && <Badge className="badge-count" variant="info" label={String(unread)} role="img" aria-label={t('읽지 않은 답 {0}개', unread)} />}
    </span>
  );
}

function titleReorderAttrs(item: WorkspaceItem, reorder?: TitleCellReorder) {
  if (!reorder) return {};
  const groupId = `goals:${item.target.project}`, itemKey = goalItemId(item);
  const sameGroup = reorder.drag?.groupId === groupId;
  return {
    draggable: false as const,
    'data-reorder-box': groupId,
    'data-reorder-item': itemKey,
    'data-dragging': sameGroup && reorder.drag?.fromKey === itemKey ? true : undefined,
    'data-drop-position': sameGroup && reorder.drag?.overKey === itemKey ? (reorder.drag?.position ?? undefined) : undefined,
  };
}

function GroupTitle({ row, open, reorder }: { row: GroupRow; open: (item: WorkspaceItem) => void; reorder?: TitleCellReorder }) {
  const attrs = titleReorderAttrs(row.item, reorder);
  return (
    <span className="workspace-group-title-cell">
      {reorder?.touchLayout && (
        <button type="button" className="workspace-reorder-handle" data-reorder-handle=""
          data-reorder-handle-box={attrs['data-reorder-box']} data-reorder-handle-item={attrs['data-reorder-item']}
          aria-label={t('순서 이동')} title={t('순서 이동')} disabled={!reorder.enabled}>
          <Icon name="grip" />
        </button>
      )}
      <button type="button" className="workspace-group-open" data-user="" {...attrs} onClick={() => open(row.item)}>
        {row.title}
      </button>
    </span>
  );
}

const sizes = {
  project: pixel(130), id: pixel(88), title: proportional(3, { minWidth: 200 }), status: pixel(100), meta: pixel(110),
} satisfies Record<string, ColumnWidth>;
type ColumnKey = keyof typeof sizes;
const columnKeys = (allProjects: boolean): ColumnKey[] => [...(allProjects ? ['project' as const] : []), 'id', 'title', 'status', 'meta'];
const minWidth = (width: ColumnWidth) => width.type === 'pixel' ? width.value : width.minWidth ?? 0;

/** Keys and widths only: what the resize plugin reads to find the flexible column. */
export function sizedColumns(allProjects: boolean): TableColumn<Record<string, unknown>>[] {
  return columnKeys(allProjects).map(key => ({ key, width: sizes[key] }));
}

export function groupColumns(allProjects: boolean, open: (item: WorkspaceItem) => void,
  reorder?: TitleCellReorder): TableColumn<GroupRow>[] {
  return [
    ...(allProjects ? [{ key: 'project', header: t('프로젝트'), width: sizes.project, sortable: true }] : []),
    { key: 'id', header: t('번호'), width: sizes.id, sortable: { sortKey: 'seq' },
      renderCell: row => row.number ? <Code>{row.number}</Code>
        : row.item.target.kind === 'chat' ? <Text color="secondary">{t('대화')}</Text> : null },
    { key: 'title', header: t('제목'), width: sizes.title, sortable: true,
      renderCell: row => <GroupTitle row={row} open={open} reorder={reorder} /> },
    { key: 'status', header: t('상태'), width: sizes.status, sortable: true, renderCell: row => <GroupStatus row={row} /> },
    { key: 'meta', header: t('진행'), width: sizes.meta, sortable: true },
  ];
}

/** Saved widths keep the previous table's storage key and column ids; the flexible title and the last column are not saved. */
export function groupWidthConfig(widthKey: string, allProjects: boolean): WidthConfig {
  return {
    widthKey,
    room: 'title',
    saved: allProjects ? ['project', 'id', 'status'] : ['id', 'status'],
    columns: columnKeys(allProjects).map(key => ({ id: key, label: key, minWidth: minWidth(sizes[key]) })),
  };
}
