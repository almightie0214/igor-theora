import type { Row, SourceSnapshot } from '../../data';
import { mergeProjectPrefixes } from '../board/model';
import { completionActivity } from './finished';
import { readConfirmed, targetKey } from './types';
import type { ChatSummary, InboxItem, SourceInfo, WorkspaceInput, WorkspaceItem, WorkspaceModel, WorkspaceTarget } from './types';

type Question = { seq?: unknown; chat?: unknown };

function questions(row: Row): readonly Question[] {
  return Array.isArray(row.human_questions) ? row.human_questions as readonly Question[] : [];
}
function goalItem(project: string, goal: Row, fresh: boolean): WorkspaceItem {
  const progress = typeof goal.done === 'number' && typeof goal.total === 'number'
    ? { done: goal.done, total: goal.total } : undefined;
  return { key: targetKey({ project, kind: 'goal', goal: goal.id }), target: { project, kind: 'goal', goal: goal.id },
    title: String(goal.title ?? ''), seq: goal.seq, goal,
    status: typeof goal.status === 'string' ? goal.status : undefined, progress, fresh, reasons: [], notices: [] };
}
/** Only a real Goal connection links a chat; a draft's proposed Goal id is not one. */
function goalConnections(source: SourceSnapshot | undefined, chats: readonly ChatSummary[]) {
  const connections = new Map<number, string>();
  for (const chat of chats) {
    if (chat.goal) connections.set(chat.id, chat.goal);
  }
  addNoticeConnections(connections, source?.inbox as readonly InboxItem[] | undefined);
  addQuestionConnections(connections, [...source?.tasks ?? [], ...source?.graph_tasks ?? []]);
  return connections;
}
function addNoticeConnections(connections: Map<number, string>, inbox: readonly InboxItem[] | undefined) {
  for (const notice of inbox ?? []) {
    if (notice.kind === 'human_question' && notice.goal && notice.chat) connections.set(notice.chat, notice.goal);
  }
}
function addQuestionConnections(connections: Map<number, string>, tasks: readonly Row[]) {
  for (const task of tasks) {
    if (!task.goal) continue;
    for (const question of questions(task)) {
      if (typeof question.chat === 'number') connections.set(question.chat, task.goal);
    }
  }
}
function chatTarget(project: string, chat: number, connections: ReadonlyMap<number, string>): WorkspaceTarget {
  const goal = connections.get(chat);
  return goal ? { project, kind: 'goal', goal } : { project, kind: 'chat', chat };
}
function fromTarget(target: WorkspaceTarget, title: string, fresh: boolean): WorkspaceItem {
  return { key: targetKey(target), target, title, fresh, reasons: [], notices: [] };
}
function mark(item: WorkspaceItem, reason: string) {
  if (!item.reasons.includes(reason)) item.reasons = [...item.reasons, reason];
}
function addChats(items: Map<string, WorkspaceItem>, chats: readonly ChatSummary[], project: string,
  fresh: boolean, connections: ReadonlyMap<number, string>) {
  for (const chat of chats) {
    const target = chatTarget(project, chat.id, connections), key = targetKey(target);
    const item = items.get(key) ?? fromTarget(target, chat.goal_title || chat.title, fresh);
    item.chat = chat;
    if (!item.goal) item.seq = chat.goal_seq;
    if (!item.title) item.title = chat.goal_title || chat.title;
    item.fresh = item.fresh && fresh;
    if ((chat.pending_choice ?? 0) > 0) mark(item, 'choice');
    if ((chat.asks ?? 0) > 0) mark(item, 'approval');
    items.set(key, item);
  }
}
function noticeTarget(project: string, notice: InboxItem, connections: ReadonlyMap<number, string>): WorkspaceTarget {
  if (notice.chat && connections.has(notice.chat)) return chatTarget(project, notice.chat, connections);
  // design_ready carries draft id (D-<k>), not a registered Goal connection.
  if (notice.goal && notice.kind !== 'design_ready') return { project, kind: 'goal', goal: notice.goal };
  if (notice.chat) return { project, kind: 'chat', chat: notice.chat };
  return { project, kind: 'notice', notice: notice.key ?? `${notice.kind}:${notice.id ?? ''}` };
}
function addNotices(items: Map<string, WorkspaceItem>, project: string, source: SourceSnapshot | undefined,
  connections: ReadonlyMap<number, string>, fresh: boolean) {
  for (const notice of (source?.inbox ?? []) as readonly InboxItem[]) {
    const target = noticeTarget(project, notice, connections), key = targetKey(target);
    const item = items.get(key) ?? fromTarget(target, String(notice.title ?? ''), fresh);
    mark(item, notice.kind);
    item.notices = [...item.notices, notice];
    item.fresh = item.fresh && fresh;
    items.set(key, item);
  }
  for (const chat of (source?.design_choices ?? []) as readonly number[]) {
    const target = chatTarget(project, chat, connections), key = targetKey(target);
    const item = items.get(key) ?? fromTarget(target, '', fresh);
    mark(item, 'choice');
    item.fresh = item.fresh && fresh;
    items.set(key, item);
  }
}
/** A question on a done or closed Task is no longer a reply obligation. */
export function answerable(task: Row) {
  return task.status !== 'done' && task.status !== 'closed' && task.closed !== true && !String(task.blocked_reason ?? '').startsWith('closed:');
}
function addTaskQuestions(items: Map<string, WorkspaceItem>, project: string, source: SourceSnapshot | undefined, fresh: boolean) {
  for (const task of [...source?.tasks ?? [], ...source?.graph_tasks ?? []]) {
    if (!task.goal || !questions(task).length || !answerable(task)) continue;
    const target: WorkspaceTarget = { project, kind: 'goal', goal: task.goal }, key = targetKey(target);
    const item = items.get(key) ?? fromTarget(target, String(task.goal_title ?? ''), fresh);
    if (item.seq === undefined && typeof task.goal_seq === 'number') item.seq = task.goal_seq;
    mark(item, 'human_question');
    item.fresh = item.fresh && fresh;
    items.set(key, item);
  }
}
function sourceItems(input: WorkspaceInput, project: string, chats: readonly ChatSummary[], chatFresh: boolean) {
  const own = chats.filter(chat => chat.project === project);
  const items = new Map<string, WorkspaceItem>(), source = input.sources[project], reads = input.finished[project];
  const live = input.visible && !!source && !input.projects.find(entry => entry.id === project)?.error;
  for (const goal of reads?.heads.data?.goals ?? []) {
    const item = goalItem(project, goal, live && readConfirmed(reads?.heads));
    Object.assign(item, completionActivity(project, goal, reads));
    item.fresh = item.fresh && readConfirmed(reads?.history);
    items.set(item.key, item);
  }
  // Live headers outrank previously read finished headers during reopen/close transitions.
  for (const goal of source?.goals ?? []) items.set(targetKey({ project, kind: 'goal', goal: goal.id }), goalItem(project, goal, live));
  const connections = goalConnections(source, own);
  addChats(items, own, project, chatFresh, connections);
  addNotices(items, project, source, connections, live);
  addTaskQuestions(items, project, source, live);
  return [...items.values()];
}
function chatCoverage(input: WorkspaceInput, project: string) {
  const source = input.chats.data?.projects?.find(entry => entry.id === project);
  return !!source && !source.error;
}
function chatFresh(input: WorkspaceInput, project: string) {
  return input.visible && readConfirmed(input.chats) && chatCoverage(input, project);
}
/** Live `goals` holds only open Goals, so a Goal target without a row in a read live snapshot has ended;
 * only projects whose live data is unread or failed leave such items unresolved. */
function snapshotRead(input: WorkspaceInput, project: string) {
  return !!input.sources[project] && !input.projects.find(entry => entry.id === project)?.error;
}
function buckets(input: WorkspaceInput, items: readonly WorkspaceItem[]) {
  const attention: WorkspaceItem[] = [], active: WorkspaceItem[] = [], designing: WorkspaceItem[] = [];
  const ended: WorkspaceItem[] = [], endedUnread: WorkspaceItem[] = [], unresolved: WorkspaceItem[] = [];
  for (const item of items) {
    if (item.reasons.length) attention.push(item);
    else if (item.target.kind === 'chat') designing.push(item);
    else if (item.status === 'done' || item.status === 'closed') ended.push(item);
    else if (item.goal && item.status !== undefined) active.push(item);
    else if (!item.goal && item.target.kind === 'goal' && snapshotRead(input, item.target.project)) endedUnread.push(item);
    else unresolved.push(item);
  }
  return { attention, active, designing, ended, endedUnread, unresolved };
}
/** Recent ended Goals keep all known activity items; list surfaces apply display caps. */
function recentItems(ended: readonly WorkspaceItem[]) {
  const known = ended.filter(item => item.activityAt !== undefined);
  known.sort((a, b) => activity(b) - activity(a) || a.key.localeCompare(b.key));
  return { recent: known, unknownRecent: ended.filter(item => item.activityAt === undefined) };
}
function activity(item: WorkspaceItem) { return Date.parse(item.activityAt ?? ''); }
function coverage(input: WorkspaceInput, projects: readonly { id: string; error?: string }[]) {
  return projects.map(({ id, error }) => {
    const source = input.sources[id];
    const snapshot = !!source && !error;
    return {
      project: id,
      snapshot,
      chats: chatCoverage(input, id),
      error: error || input.chats.data?.projects?.find(entry => entry.id === id)?.error,
      finished: input.finished[id],
      finishedGoals: snapshot ? (source.finished?.goals ?? 0) : undefined,
    };
  });
}
function historyView(input: WorkspaceInput, projects: readonly { id: string }[]) {
  return { href: input.project ? `/done?project=${encodeURIComponent(input.project)}` : '/done',
    ranges: projects.map(({ id }) => {
      const history = input.finished[id]?.history, page = history?.data;
      return { project: id, page: page?.page, total: page?.total,
        hasMore: page ? page.page * 50 < page.total : undefined, fresh: readConfirmed(history) };
    }) };
}

function snapshotFailed(input: WorkspaceInput, project: string) {
  if (input.sources[project]) return false;
  if (input.streamErrors?.[project]) return true;
  return Boolean(input.primaryStreamError && (!input.currentProject || project === input.currentProject));
}
function sourceName(input: WorkspaceInput, id: string, explicit?: string) {
  const fromRegistry = input.projects.find(project => project.id === id)?.name;
  const fromChats = input.chats.data?.projects?.find(project => project.id === id)?.name;
  const fromSnapshot = typeof input.sources[id]?.project?.name === 'string' ? input.sources[id].project.name : '';
  return explicit || fromRegistry || fromChats || fromSnapshot || id;
}
function formatSourceFailure(name: string, error: string) {
  return error ? `${name}: ${error}` : name;
}
function registryStatus(input: WorkspaceInput, projects: readonly SourceInfo[]) {
  const inScope = !input.project || !projects.some(project => project.id === input.project);
  const projectErrors = projects.filter(project => project.error)
    .map(project => formatSourceFailure(sourceName(input, project.id, project.name), project.error!));
  const failed = projectErrors.length > 0 || (inScope && Boolean(input.registryError || input.registryPartial));
  const pending = inScope && Boolean(input.registryPending) && !input.registryError && !input.registryPartial;
  const details = [inScope ? input.registryError : '', ...projectErrors].filter((value): value is string => Boolean(value));
  return { pending, failed, details };
}
function snapshotStatus(input: WorkspaceInput, readable: readonly SourceInfo[], missingPrimary: boolean, registryFailed: boolean) {
  const failedProjects = readable.filter(project => snapshotFailed(input, project.id));
  const failed = (missingPrimary && Boolean(input.primaryStreamError)) || failedProjects.length > 0;
  const pending = (missingPrimary && !input.primaryStreamError && !registryFailed)
    || readable.some(project => !input.sources[project.id] && !snapshotFailed(input, project.id));
  const details = failedProjects.map(project => sourceName(input, project.id, project.name));
  return { pending, failed, details };
}
function chatRegistryInScope(input: WorkspaceInput) {
  const list = input.chats.data;
  return !input.project || !list?.projects?.some(entry => entry.id === input.project);
}
function chatFailureDetails(input: WorkspaceInput) {
  const details: string[] = [];
  if (input.chats.error) details.push(input.chats.error);
  const list = input.chats.data;
  if (chatRegistryInScope(input) && list?.registry_error) details.push(list.registry_error);
  for (const entry of list?.projects ?? []) {
    if (entry.error && (!input.project || entry.id === input.project)) {
      details.push(formatSourceFailure(sourceName(input, entry.id, entry.name), entry.error));
    }
  }
  return details;
}
function chatsStatus(input: WorkspaceInput, readable: readonly SourceInfo[], missingPrimary: boolean, registryFailed: boolean) {
  const details = chatFailureDetails(input);
  const partial = chatRegistryInScope(input) && Boolean(input.chats.data?.partial);
  const unconfirmedAfterData = input.chats.data !== undefined && input.chats.confirmed === false;
  const failed = input.chats.phase === 'error' || details.length > 0 || partial || unconfirmedAfterData;
  const needed = readable.length > 0 || (missingPrimary && !input.primaryStreamError && !registryFailed);
  const covered = readConfirmed(input.chats) && readable.every(project => chatCoverage(input, project.id));
  return { pending: needed && !failed && !covered, failed, details };
}
function sourceStatus(input: WorkspaceInput, projects: readonly SourceInfo[]) {
  const readable = projects.filter(project => !project.error);
  const missingPrimary = !projects.length && !input.currentProject;
  const registry = registryStatus(input, projects);
  const snapshots = snapshotStatus(input, readable, missingPrimary, registry.failed);
  const chats = chatsStatus(input, readable, missingPrimary, registry.failed);
  const seen = new Set<string>();
  const details: string[] = [];
  for (const entry of [...chats.details, ...registry.details]) {
    if (!seen.has(entry)) { seen.add(entry); details.push(entry); }
  }
  for (const name of snapshots.details) {
    if (!details.some(entry => entry === name || entry.startsWith(`${name}: `))) {
      seen.add(name);
      details.push(name);
    }
  }
  return {
    loading: registry.pending || snapshots.pending || chats.pending,
    failed: registry.failed || snapshots.failed || chats.failed,
    failureDetail: details.join(' · '),
  };
}

/** One classifier for the list, the shell Goal badge and the conversation tab.
 * Identity and reply obligations never depend on a finished header or history page arriving. */
export function workspaceModel(input: WorkspaceInput): WorkspaceModel {
  const projects = input.projects.filter(project => !input.project || project.id === input.project);
  const items = projects.flatMap(project => sourceItems(input, project.id, input.chats.data?.chats ?? [], chatFresh(input, project.id)));
  const { attention, active, designing, ended, endedUnread, unresolved } = buckets(input, items);
  const known = recentItems(ended);
  const status = sourceStatus(input, projects);
  return { chats: input.chats, items, attention, active, designing, endedUnread, unresolved, ...known,
    attentionCount: attention.length,
    attentionComplete: input.visible && !status.loading && !status.failed && readConfirmed(input.chats) && !input.chats.data?.partial
      && projects.every(project => !project.error && !!input.sources[project.id] && chatCoverage(input, project.id)),
    ...status,
    projects: mergeProjectPrefixes(
      input.projects,
      input.knownProjects,
      input.chats.data?.projects,
      ...Object.values(input.finished).map(reads => reads.history.data?.projects),
    ),
    coverage: coverage(input, projects), history: historyView(input, projects) };
}
