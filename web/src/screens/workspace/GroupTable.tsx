import { useMemo, useState } from 'react';
import type { Key } from 'react-aria-components';
import type { WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { Button, TextInput } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableRow } from '../../parts/table';
import type { ProjectPrefix } from '../board/model';
import { ChatStatus, ItemStatus, itemGoalNumber, itemMeta, itemTitle, listGroups, recentUnconfirmed } from './GoalList';
import type { WorkspaceItem, WorkspaceModel } from './types';

function projectName(id: string, projects: readonly ProjectPrefix[]) {
  const found = projects.find(project => project.id === id);
  return found?.name || id;
}

function matchesQuery(item: WorkspaceItem, projects: readonly ProjectPrefix[], needle: string) {
  if (!needle) return true;
  const number = itemGoalNumber(item, projects).toLowerCase();
  const rawId = item.target.kind === 'goal' ? item.target.goal.toLowerCase() : '';
  const title = itemTitle(item).toLowerCase();
  return number.includes(needle) || rawId.includes(needle) || title.includes(needle);
}

function buildColumns(allProjects: boolean, projects: readonly ProjectPrefix[]): readonly TableColumn<WorkspaceItem>[] {
  return [
    ...(allProjects ? [{
      id: 'project',
      label: t('프로젝트'),
      minWidth: 100,
      width: 140,
      kind: 'meta' as const,
      sortValue: (item: WorkspaceItem) => projectName(item.target.project, projects),
      render: (item: WorkspaceItem) => projectName(item.target.project, projects),
    }] : []),
    {
      id: 'id',
      label: 'ID',
      minWidth: 88,
      width: 110,
      kind: 'id',
      sortValue: item => item.seq ?? 0,
      render: item => itemGoalNumber(item, projects),
    },
    {
      id: 'title',
      label: t('제목'),
      minWidth: 180,
      kind: 'title',
      rowHeader: true,
      sortValue: item => itemTitle(item),
      render: item => (
        <span className="workspace-group-cell-title">
          {item.target.kind === 'goal' && <ItemStatus item={item} />}
          <span className="workspace-choice-title" data-user>{itemTitle(item)}</span>
          {item.target.kind === 'chat' && item.chat && <ChatStatus chat={item.chat} />}
        </span>
      ),
    },
    {
      id: 'status',
      label: t('상태'),
      minWidth: 96,
      width: 120,
      kind: 'meta',
      sortValue: item => itemMeta(item),
      render: item => itemMeta(item),
    },
  ];
}

type RecentStatus = { loading: boolean; failed: boolean; details: string[]; unconfirmed: boolean };

function recentStatus(model: WorkspaceModel): RecentStatus {
  let loading = false;
  let failed = false;
  const details: string[] = [];
  for (const { snapshot, finished } of model.coverage) {
    if (!snapshot || !finished) continue;
    for (const read of [finished.heads, finished.history]) {
      if (read.phase === 'loading' || read.phase === 'unread') loading = true;
      if (read.phase === 'error') {
        failed = true;
        if (read.error && !details.includes(read.error)) details.push(read.error);
      }
    }
  }
  return { loading, failed, details, unconfirmed: recentUnconfirmed(model) };
}

function groupEmptyState({ group, model, recent, hasItems, needle, onClear }: {
  group: WorkspaceGroup;
  model: WorkspaceModel;
  recent: RecentStatus;
  hasItems: boolean;
  needle: string;
  onClear: () => void;
}) {
  if (model.loading || (group === 'recent' && recent.loading)) {
    return <p className="workspace-loading" role="status">{t('불러오는 중')}</p>;
  }
  if (group === 'recent' && recent.unconfirmed) {
    return (
      <p role="status">
        {t('최근 활동 미확인')}
        {needle && hasItems && <> <Button onPress={onClear}>{t('필터 지우기')}</Button></>}
      </p>
    );
  }
  if (model.failed) {
    if (needle && hasItems) {
      return (
        <p role="status">
          {t('일부 자료 미확인')}{' '}
          <Button onPress={onClear}>{t('필터 지우기')}</Button>
        </p>
      );
    }
    return <p role="status">{t('불러온 Goal이 없습니다.')}</p>;
  }
  if (needle) {
    return (
      <p role="status">
        {t('일치하는 항목이 없습니다.')}{' '}
        <Button onPress={onClear}>{t('필터 지우기')}</Button>
      </p>
    );
  }
  return <p role="status">{t('Goal이 없습니다.')}</p>;
}

function groupFailure(group: WorkspaceGroup, model: WorkspaceModel, recent: RecentStatus) {
  const active = model.failed || (group === 'recent' && recent.failed);
  const extras = group === 'recent' ? recent.details.filter(detail => !model.failureDetail.includes(detail)) : [];
  const detail = [model.failureDetail, ...extras].filter(Boolean).join(' · ');
  return { active, detail };
}

export function GroupTable({ group, model, project, onSelect }: {
  group: WorkspaceGroup;
  model: WorkspaceModel;
  project: string;
  onSelect: (item: WorkspaceItem) => void;
}) {
  const [query, setQuery] = useState('');

  const currentGroup = listGroups(model).find(entry => entry.id === group)!;
  const recent = recentStatus(model);
  const needle = query.trim().toLowerCase();
  const filtered = useMemo(
    () => currentGroup.items.filter(item => matchesQuery(item, model.projects, needle)),
    [currentGroup.items, model.projects, needle],
  );
  const allProjects = !project;
  const columns = useMemo(() => buildColumns(allProjects, model.projects), [allProjects, model.projects]);

  const rows = useMemo<TableRow<WorkspaceItem>[]>(() => filtered.map(item => ({
    id: encodeURIComponent(item.key),
    value: item,
    textValue: [
      allProjects ? projectName(item.target.project, model.projects) : '',
      itemGoalNumber(item, model.projects),
      itemTitle(item),
      itemMeta(item),
    ].filter(Boolean).join(' '),
  })), [filtered, allProjects, model.projects]);

  const activate = (key: Key) => {
    const row = rows.find(entry => entry.id === key);
    if (row) onSelect(row.value);
  };

  const failure = groupFailure(group, model, recent);
  const isLoading = model.loading || (group === 'recent' && recent.loading);

  return (
    <section className="workspace-group-view" aria-label={currentGroup.label}>
      <header className="workspace-group-head">
        <h1>{currentGroup.label} <span className="workspace-meta">{currentGroup.items.length}</span></h1>
        <TextInput label={t('번호·제목 찾기')} size="small" value={query} onChange={setQuery} />
      </header>
      {failure.active && (
        <Callout kind="warning">{t('일부 자료 미확인')}{failure.detail ? ` · ${failure.detail}` : ''}</Callout>
      )}
      <div className="workspace-group-table">
        <DataTable
          widthKey={allProjects ? `workspace-group-all:${group}` : `workspace-group:${group}`}
          room="title"
          saved={allProjects ? ['project', 'id', 'status'] : ['id', 'status']}
          label={currentGroup.label}
          columns={columns}
          items={rows}
          onRowAction={activate}
          emptyState={groupEmptyState({
            group,
            model,
            recent,
            hasItems: currentGroup.items.length > 0,
            needle,
            onClear: () => setQuery(''),
          })}
        />
      </div>
      {rows.length > 0 && isLoading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
      {rows.length > 0 && group === 'recent' && recent.unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    </section>
  );
}
