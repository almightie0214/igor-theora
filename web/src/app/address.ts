const boardViews = ['status', 'goals', 'graph'] as const;
export type BoardView = typeof boardViews[number];
const workspaceGroups = ['attention', 'active', 'designing', 'recent', 'unresolved'] as const;
export type WorkspaceGroup = typeof workspaceGroups[number];
export type ListScreen = 'tasks' | 'done' | 'decisions';
const taskPath = /^\/task\/(G-[1-9]\d*)\/(T-[1-9]\d*)$/;
const designPrefix = '/design/';
const maxInt64 = '9223372036854775807';
const reportPath = /^\/compare\/report\/(G-[1-9]\d*)$/;
const settingsPath = /^\/settings\/(accounts|roles|execution|mcp|chat|notify|theme|gestures)$/;
const settingsAnyPath = /^\/settings\/[^/]+$/;

export function boardView(value: string | null): BoardView | undefined {
  return boardViews.find(view => view === value);
}

export function workspaceGroup(value: string | null): WorkspaceGroup | undefined {
  return workspaceGroups.find(group => group === value);
}

function positiveInt64(digits: string): string {
  if (!/^[1-9]\d*$/.test(digits) || digits.length > maxInt64.length) return '';
  if (digits.length === maxInt64.length && digits > maxInt64) return '';
  return digits;
}

function decodedPath(path: string): string | undefined {
  try { return decodeURIComponent(path); }
  catch { return undefined; }
}

function readPath(rawPath: string) {
  const path = decodedPath(rawPath);
  if (path?.startsWith(designPrefix)) {
    // Go's URL.Path and ParseInt accept a leading + and zeros; preserve ID precision.
    const chatId = positiveInt64(path.slice(designPrefix.length).replace(/^\+?0*/, ''));
    return { path: chatId ? designPrefix + chatId : undefined, chatId };
  }
  return { path: path === '/usage-view' ? '/usage' : path, chatId: '' };
}

function listScreen(path: string, hasTask: boolean, from: string | null, hasView: boolean): ListScreen | undefined {
  if (hasTask) return from === 'tasks' || from === 'done' || from === 'decisions' ? from : undefined;
  if (path === '/done') return 'done';
  if (path === '/decisions') return 'decisions';
  if (path === '/tasks' || path === '/' && hasView) return 'tasks';
}

function legacyScreen(path: string, chatId: string, list?: ListScreen) {
  if (list) return list;
  if (path === '/projects' || path === '/usage') return path.slice(1);
  if (path === '/design' || chatId) return 'design';
  if (path === '/compare' || reportPath.test(path)) return 'compare';
  if (path === '/settings' || settingsAnyPath.test(path)) return 'settings';
}

type AddressContext = { selectedProject?: string; currentProject?: string; boardView?: BoardView };

function projectSelection(path: string | undefined, list: ListScreen | undefined, query: URLSearchParams, context: AddressContext) {
  const { selectedProject = '', currentProject = '' } = context;
  // A usage report filter is not the console's selected project.
  if (path === '/usage') return selectedProject;
  const project = query.get('project');
  if (list !== 'decisions') return project ?? '';
  if (project !== null) return project || currentProject;
  const detailSource = path === '/decisions' ? '' : query.get('source');
  return detailSource || selectedProject || currentProject;
}

function doneView(value: string | null) {
  return value === 'tasks' || value === 'done' ? 'tasks' : 'goals';
}

export function normalizeListQuery(query: URLSearchParams, list?: ListScreen, previousBoardView?: BoardView) {
  if (list === 'done') {
    query.set('view', doneView(query.get('view')));
    for (const key of ['sort', 'dir', 'goal']) query.delete(key);
  } else if (list === 'tasks' && previousBoardView && !boardView(query.get('view'))) {
    query.set('view', previousBoardView);
  }
}

function listQuery(query: URLSearchParams, list: ListScreen | undefined, context: AddressContext) {
  const page = Number(query.get('page'));
  const view = query.get('view');
  return {
    source: query.get('source') ?? '',
    search: query.get('q') ?? '',
    page: Number.isFinite(page) ? Math.max(1, page) : 1,
    boardView: list === 'tasks' ? boardView(view) ?? context.boardView ?? 'status' : undefined,
    doneView: doneView(view),
  };
}

export function readAddress(url: URL, context: AddressContext = {}) {
  const { pathname, searchParams: query } = url;
  const { path, chatId } = readPath(pathname);
  const matchPath = path ?? '';
  const [, goal = '', taskId = ''] = taskPath.exec(matchPath) ?? [];
  const list = listScreen(matchPath, Boolean(taskId), query.get('from'), query.has('view'));
  const group = matchPath === '/' && !list && !query.has('notice')
    ? workspaceGroup(query.get('group'))
    : undefined;
  const run = query.get('run') ?? '';
  return {
    url, path, query, goal, taskId, list, group, chatId,
    project: projectSelection(path, list, query, context),
    legacyScreen: legacyScreen(matchPath, chatId, list),
    reportId: reportPath.exec(matchPath)?.[1] ?? '',
    settingsTab: matchPath === '/settings' ? 'accounts' : settingsPath.exec(matchPath)?.[1],
    ...listQuery(query, list, context),
    run: taskId ? positiveInt64(run) : '',
  };
}

export type Address = ReturnType<typeof readAddress>;

export function taskHref(task: string, source: string, from: ListScreen, query?: URLSearchParams) {
  const params = new URLSearchParams(query);
  params.set('source', source);
  params.set('from', from);
  normalizeListQuery(params, from);
  return `/task/${task}?${params}`;
}
