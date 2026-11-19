export type FolderItem = {
  readonly name: string;
  readonly path: string;
};

export type FolderListing = {
  readonly path: string;
  readonly parent: string;
  readonly folders: readonly FolderItem[];
};

export type FolderNode = {
  readonly name: string;
  readonly path: string;
  readonly children: readonly string[] | null;
  readonly open: boolean;
  readonly loading: boolean;
  readonly stale: boolean;
};

export type FolderTreeState = {
  readonly nodes: ReadonlyMap<string, FolderNode>;
  readonly roots: readonly string[];
  readonly selected: string;
};

export type FolderRow = FolderNode & {
  readonly level: number;
  readonly expandable: boolean;
};

export function folderParent(path: string): string {
  const clean = path.replace(/[/\\]+$/, '');
  const at = Math.max(clean.lastIndexOf('/'), clean.lastIndexOf('\\'));
  if (at < 0) return '';
  const parent = clean.slice(0, at);
  return /^[a-z]:$/i.test(parent) ? `${parent}\\` : parent || '/';
}

export function folderMatch(items: readonly FolderItem[], name: string): FolderItem | null {
  const exact = items.find(item => item.name === name);
  if (exact) return exact;
  const lower = name.toLowerCase();
  const matches = items.filter(item => item.name.toLowerCase() === lower);
  return matches.length === 1 ? matches[0] : null;
}

export function emptyTree(): FolderTreeState {
  return { nodes: new Map(), roots: [], selected: '' };
}

export function isExpandable(node: FolderNode): boolean {
  return node.children === null || node.children.length > 0;
}

export function folderBelow(nodes: ReadonlyMap<string, FolderNode>, node: FolderNode | undefined, path: string): boolean {
  if (!node || !path) return false;
  return (node.children ?? []).some(child => child === path || folderBelow(nodes, nodes.get(child), path));
}

export function folderRows(state: FolderTreeState): FolderRow[] {
  const rows: FolderRow[] = [];
  const visit = (paths: readonly string[], level: number) => {
    for (const path of paths) {
      const node = state.nodes.get(path);
      if (!node) continue;
      rows.push({ ...node, level, expandable: isExpandable(node) });
      if (node.open && node.children?.length) visit(node.children, level + 1);
    }
  };
  visit(state.roots, 1);
  return rows;
}

export function expandedKeys(state: FolderTreeState): Set<string> {
  const keys = new Set<string>();
  for (const node of state.nodes.values()) {
    if (node.open && isExpandable(node)) keys.add(node.path);
  }
  return keys;
}

export function folderParentKey(state: FolderTreeState, path: string): string | null {
  const rows = folderRows(state);
  const index = rows.findIndex(row => row.path === path);
  if (index <= 0) return null;
  const targetLevel = rows[index].level;
  for (let i = index - 1; i >= 0; i--) {
    if (rows[i].level < targetLevel) return rows[i].path;
  }
  return null;
}

export function firstChildKey(state: FolderTreeState, path: string): string | null {
  const node = state.nodes.get(path);
  if (!node?.open || !node.children?.length) return null;
  return node.children[0];
}

export function selectFolder(state: FolderTreeState, path: string): FolderTreeState {
  return state.selected === path ? state : { ...state, selected: path };
}

export function openFolder(state: FolderTreeState, path: string): FolderTreeState {
  const node = state.nodes.get(path);
  if (!node || node.open) return state;
  const nodes = new Map(state.nodes);
  nodes.set(path, { ...node, open: true });
  return { ...state, nodes };
}

export function closeFolder(state: FolderTreeState, path: string): FolderTreeState {
  const node = state.nodes.get(path);
  if (!node) return state;
  const nodes = new Map(state.nodes);
  nodes.set(path, { ...node, open: false });
  const selected = folderBelow(nodes, node, state.selected) ? node.path : state.selected;
  return { ...state, nodes, selected };
}

export function setFolderLoading(state: FolderTreeState, path: string, loading: boolean): FolderTreeState {
  const node = state.nodes.get(path);
  if (!node || node.loading === loading) return state;
  const nodes = new Map(state.nodes);
  nodes.set(path, { ...node, loading });
  return { ...state, nodes };
}

export function markFolderStale(state: FolderTreeState, path: string): FolderTreeState {
  const node = state.nodes.get(path);
  if (!node || node.stale) return state;
  const nodes = new Map(state.nodes);
  nodes.set(path, { ...node, stale: true });
  return { ...state, nodes };
}

function ensureNode(nodes: Map<string, FolderNode>, item: FolderItem): FolderNode {
  const existing = nodes.get(item.path);
  if (existing) return existing;
  const created: FolderNode = {
    name: item.name,
    path: item.path,
    children: null,
    open: false,
    loading: false,
    stale: false,
  };
  nodes.set(item.path, created);
  return created;
}

export function setFolderChildren(state: FolderTreeState, path: string, items: readonly FolderItem[]): FolderTreeState {
  const node = state.nodes.get(path);
  if (!node) return state;
  const hadSelection = folderBelow(state.nodes, node, state.selected);
  const nodes = new Map(state.nodes);
  const children = items.map(item => ensureNode(nodes, item).path);
  const updated: FolderNode = {
    ...node,
    children,
    open: items.length > 0 ? node.open : false,
    loading: false,
    stale: false,
  };
  nodes.set(path, updated);
  const selected = hadSelection && !folderBelow(nodes, updated, state.selected) ? node.path : state.selected;
  return { ...state, nodes, selected };
}

function resolveChainStep(
  data: FolderListing,
  above: FolderListing | null,
  key: string,
  drives: readonly FolderItem[],
) {
  const name = above
    ? (data.path.startsWith(above.path) ? data.path.slice(above.path.length).replace(/^[/\\]/, '') : null)
    : data.path;
  const match = name === null ? null : folderMatch(above ? above.folders : drives, name);
  const path = match ? (above ? key + match.path.slice(above.path.length) : match.path) : data.path;
  const mapped = data.folders.map(item => ({ ...item, path: path + item.path.slice(data.path.length) }));
  return { path, name: match?.name || data.path, matched: !!match, mapped };
}

export function folderChain(chain: readonly FolderListing[], drives: readonly FolderItem[]): FolderTreeState {
  const nodes = new Map<string, FolderNode>();
  const roots = drives.map(item => ensureNode(nodes, item).path);
  let state: FolderTreeState = { nodes, roots, selected: '' };
  let above: FolderListing | null = null;
  let key = '';
  for (const data of [...chain].reverse()) {
    const step = resolveChainStep(data, above, key, drives);
    const mutableNodes = new Map(state.nodes);
    const node = ensureNode(mutableNodes, { name: step.name, path: step.path });
    const nextRoots = !step.matched && !state.roots.includes(step.path) ? [...state.roots, step.path] : state.roots;
    state = setFolderChildren({ nodes: mutableNodes, roots: nextRoots, selected: state.selected }, node.path, step.mapped);
    if (step.mapped.length > 0) state = openFolder(state, node.path);
    above = data;
    key = step.path;
  }
  return { ...state, selected: key };
}
