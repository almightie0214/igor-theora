import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, useApi, useDataSelector } from '../../data';
import {
  closeFolder, emptyTree, folderChain, folderParent, markFolderStale,
  openFolder, selectFolder, setFolderChildren, setFolderLoading,
} from './tree';
import type { FolderItem, FolderListing, FolderTreeState } from './tree';

type Api = ReturnType<typeof useApi>;
type TreeCommit = (updater: (prev: FolderTreeState) => FolderTreeState) => FolderTreeState;

function errorMessage(failure: unknown): string {
  return failure instanceof Error ? failure.message : String(failure);
}

function isCancelled(failure: unknown): boolean {
  return failure instanceof ApiError && failure.kind === 'cancelled';
}

async function resolveTarget(
  api: Api,
  startPath: string,
  signal: AbortSignal,
  isCurrent: () => boolean,
): Promise<{ listing?: FolderListing; error: string }> {
  let path = startPath;
  while (isCurrent()) {
    try {
      const listing = await api.get<FolderListing>(`/api/project/folders?path=${encodeURIComponent(path)}`, { signal });
      return { listing, error: '' };
    } catch (failure) {
      if (!isCurrent() || isCancelled(failure)) return { error: '' };
      if (path) { path = folderParent(path); continue; }
      return { error: errorMessage(failure) };
    }
  }
  return { error: '' };
}

async function loadAncestors(
  api: Api,
  initial: FolderListing,
  signal: AbortSignal,
  isCurrent: () => boolean,
): Promise<{ chain: FolderListing[]; error: string } | null> {
  const chain: FolderListing[] = [initial];
  let data = initial;
  while (data.parent && isCurrent()) {
    try {
      data = await api.get<FolderListing>(`/api/project/folders?path=${encodeURIComponent(data.parent)}`, { signal });
      if (!isCurrent()) return null;
      chain.push(data);
    } catch (failure) {
      if (!isCurrent() || isCancelled(failure)) return null;
      return { chain, error: errorMessage(failure) };
    }
  }
  return { chain, error: '' };
}

async function loadDrives(
  api: Api,
  signal: AbortSignal,
  isCurrent: () => boolean,
): Promise<{ drives: readonly FolderItem[]; error: string } | null> {
  try {
    const rootData = await api.get<FolderListing>('/api/project/folders?path=', { signal });
    if (!isCurrent()) return null;
    return { drives: rootData.folders ?? [], error: '' };
  } catch (failure) {
    if (!isCurrent() || isCancelled(failure)) return null;
    return { drives: [], error: errorMessage(failure) };
  }
}

async function loadInitialTree(
  api: Api,
  startPath: string,
  signal: AbortSignal,
  isCurrent: () => boolean,
): Promise<{ tree?: FolderTreeState; error: string } | null> {
  const target = await resolveTarget(api, startPath, signal, isCurrent);
  if (!isCurrent()) return null;
  if (target.error) return { error: target.error };
  if (!target.listing?.path) {
    return { tree: folderChain([], target.listing?.folders ?? []), error: '' };
  }
  const ancestors = await loadAncestors(api, target.listing, signal, isCurrent);
  if (!ancestors || !isCurrent()) return null;
  const roots = await loadDrives(api, signal, isCurrent);
  if (!roots || !isCurrent()) return null;
  return { tree: folderChain(ancestors.chain, roots.drives), error: roots.error || ancestors.error };
}

async function fetchFolderChildren(options: {
  api: Api;
  path: string;
  closeOnFailure: boolean;
  signal: AbortSignal | undefined;
  isCurrent: () => boolean;
  commitTree: TreeCommit;
  setError: (message: string) => void;
}): Promise<boolean> {
  options.setError('');
  options.commitTree(prev => setFolderLoading(prev, options.path, true));
  try {
    const data = await options.api.get<FolderListing>(
      `/api/project/folders?path=${encodeURIComponent(options.path)}`,
      { signal: options.signal },
    );
    if (!options.isCurrent()) return false;
    options.commitTree(prev => setFolderChildren(prev, options.path, data.folders ?? []));
    return true;
  } catch (failure) {
    if (!options.isCurrent() || isCancelled(failure)) return false;
    options.commitTree(prev => {
      const stopped = setFolderLoading(prev, options.path, false);
      return options.closeOnFailure ? closeFolder(stopped, options.path) : stopped;
    });
    options.setError(errorMessage(failure));
    return false;
  }
}

export function useFolderTree(initialPath?: string) {
  const api = useApi();
  const currentProjectPath = useDataSelector(state => {
    const project = state.sources[state.currentProject]?.project;
    return typeof project?.path === 'string' ? project.path : '';
  });
  const [tree, setTree] = useState<FolderTreeState>(emptyTree);
  const [listLoading, setListLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const treeRef = useRef(tree);
  const busyRef = useRef(busy);
  const currentProjectPathRef = useRef(currentProjectPath);
  const activeRef = useRef(true);
  const genRef = useRef(new Map<string, number>());
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => { currentProjectPathRef.current = currentProjectPath; }, [currentProjectPath]);

  const commitTree = useCallback<TreeCommit>(updater => {
    const next = updater(treeRef.current);
    treeRef.current = next;
    setTree(next);
    return next;
  }, []);

  const commitBusy = useCallback((next: boolean) => {
    busyRef.current = next;
    setBusy(next);
  }, []);

  useEffect(() => {
    let mounted = true;
    const controller = new AbortController();
    abortRef.current = controller;
    activeRef.current = true;
    const isCurrent = () => mounted && activeRef.current && !controller.signal.aborted;
    const startPath = (initialPath ?? '').trim() || folderParent(currentProjectPathRef.current);
    void loadInitialTree(api, startPath, controller.signal, isCurrent).then(result => {
      if (!result || !isCurrent()) return;
      if (result.tree) commitTree(() => result.tree!);
      if (result.error) setError(result.error);
      setListLoading(false);
    });
    return () => { mounted = false; activeRef.current = false; controller.abort(); };
  }, [api, commitTree, initialPath]);

  const readFolder = useCallback((path: string, closeOnFailure = false): Promise<boolean> => {
    const signal = abortRef.current?.signal;
    const gen = (genRef.current.get(path) ?? 0) + 1;
    genRef.current.set(path, gen);
    const isCurrent = () => activeRef.current && gen === genRef.current.get(path) && !signal?.aborted;
    return fetchFolderChildren({ api, path, closeOnFailure, signal, isCurrent, commitTree, setError });
  }, [api, commitTree]);

  const toggleFolder = useCallback(async (path: string, forceOpen?: boolean) => {
    if (busyRef.current) return;
    const node = treeRef.current.nodes.get(path);
    if (!node) return;
    const nextOpen = forceOpen ?? !node.open;
    if (nextOpen === node.open) return;
    setError('');
    if (!nextOpen) { commitTree(prev => closeFolder(prev, path)); return; }
    commitTree(prev => openFolder(prev, path));
    if (!node.loading && (node.children === null || node.stale)) await readFolder(path, true);
  }, [commitTree, readFolder]);

  const selectPath = useCallback((path: string) => {
    if (busyRef.current) return;
    setError('');
    commitTree(prev => selectFolder(prev, path));
  }, [commitTree]);

  const createFolder = useCallback(async (name: string, onCreated?: () => void): Promise<boolean> => {
    const parentPath = treeRef.current.selected;
    if (busyRef.current || !parentPath) return false;
    const signal = abortRef.current?.signal;
    const isCurrent = () => activeRef.current && !signal?.aborted;
    commitBusy(true);
    setError('');
    try {
      const data = await api.post<{ path: string }>('/project/folder', { path: parentPath, name }, { signal });
      if (!isCurrent()) return false;
      onCreated?.();
      commitTree(prev => selectFolder(markFolderStale(prev, parentPath), parentPath));
      if (await readFolder(parentPath, false) && isCurrent()) {
        commitTree(prev => {
          const opened = openFolder(prev, parentPath);
          const parent = opened.nodes.get(parentPath);
          return selectFolder(opened, parent?.children?.includes(data.path) ? data.path : parentPath);
        });
      }
      return true;
    } catch (failure) {
      if (isCurrent() && !isCancelled(failure)) setError(errorMessage(failure));
      return false;
    } finally {
      if (isCurrent()) commitBusy(false);
    }
  }, [api, commitBusy, commitTree, readFolder]);

  const clearError = useCallback(() => setError(''), []);

  return { tree, treeRef, listLoading, busy, busyRef, error, toggleFolder, selectPath, createFolder, clearError };
}
