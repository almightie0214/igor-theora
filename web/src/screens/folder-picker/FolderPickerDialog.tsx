import { useContext, useEffect, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent, RefObject } from 'react';
import {
  Button as AriaButton, Collection, Tree, TreeItem, TreeItemContent, TreeLoadMoreItem, TreeStateContext,
} from 'react-aria-components';
import type { Key, Selection } from 'react-aria-components';
import type { TreeState } from 'react-stately';
import { t } from '../../app/language';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button, Icon, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout, ModalDialog } from '../../parts/surfaces';
import { expandedKeys, firstChildKey, folderParentKey, isExpandable } from './tree';
import type { FolderNode, FolderTreeState } from './tree';
import { useFolderTree } from './useFolderTree';
import './folder-picker.css';

export type FolderPickerDialogProps = {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  initialPath?: string;
  onPick: (path: string) => void;
};

function findRow(container: HTMLElement | null, path: string): HTMLElement | null {
  if (!container || !path) return null;
  for (const row of container.querySelectorAll<HTMLElement>('[role="row"]')) {
    if (row.dataset.path === path) return row;
  }
  return null;
}

function TreeStateBridge({ stateRef }: { stateRef: RefObject<TreeState<unknown> | null> }) {
  const state = useContext(TreeStateContext);
  useEffect(() => { stateRef.current = state; }, [state, stateRef]);
  return null;
}

function FolderTreeItem({ node, nodes, busy, onDoubleClickRow }: {
  node: FolderNode;
  nodes: ReadonlyMap<string, FolderNode>;
  busy: boolean;
  onDoubleClickRow: (path: string) => void;
}) {
  const expandable = isExpandable(node);
  const childNodes = (node.children ?? [])
    .map(childPath => nodes.get(childPath))
    .filter((child): child is FolderNode => child !== undefined);
  return <TreeItem id={node.path} textValue={node.name} hasChildItems={expandable}
    className="folder-picker-row" data-path={node.path} data-busy={node.loading || undefined}
    onDoubleClick={event => {
      if ((event.target as Element | null)?.closest('.folder-picker-chevron')) return;
      onDoubleClickRow(node.path);
    }}>
    <TreeItemContent>
      {expandable ? <AriaButton slot="chevron" className="folder-picker-chevron" isDisabled={busy}>
        <Icon name="down" />
      </AriaButton> : <span className="folder-picker-spacer" aria-hidden="true" />}
      <Icon name={node.loading ? 'spinner' : 'folder'}
        label={node.loading ? t('불러오는 중') : undefined}
        className={node.loading ? 'control-spin' : ''} />
      <span className="folder-picker-name" title={node.name}>{node.name}</span>
    </TreeItemContent>
    {node.children === null && <TreeLoadMoreItem isLoading={false} />}
    {childNodes.length > 0 && <Collection items={childNodes} dependencies={[nodes]}>
      {child => <FolderTreeItem node={child} nodes={nodes} busy={busy} onDoubleClickRow={onDoubleClickRow} />}
    </Collection>}
  </TreeItem>;
}

const treeKeys = new Set(['ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft', 'Home', 'End', 'Enter', ' ']);

type KeyOptions = {
  busy: boolean;
  tree: FolderTreeState;
  treeState: TreeState<unknown> | null;
  wrap: HTMLDivElement | null;
  selectPath: (path: string) => void;
  toggleFolder: (path: string) => Promise<void>;
};

function moveTreeFocus(target: string, options: KeyOptions) {
  options.selectPath(target);
  options.treeState?.selectionManager.setFocused(true);
  options.treeState?.selectionManager.setFocusedKey(target);
  options.treeState?.selectionManager.replaceSelection(target);
  const row = findRow(options.wrap, target);
  row?.focus({ preventScroll: true });
  row?.scrollIntoView?.({ block: 'nearest' });
}

function horizontalTreeTarget(key: string, activePath: string, tree: FolderTreeState): string | null | undefined {
  const node = tree.nodes.get(activePath);
  if (key === 'ArrowRight' && node?.open && node.children) return firstChildKey(tree, activePath);
  if (key === 'ArrowLeft' && !node?.open) return folderParentKey(tree, activePath);
  return undefined;
}

function handleTreeKeyDown(event: KeyboardEvent<HTMLDivElement>, options: KeyOptions) {
  if (!treeKeys.has(event.key)) return;
  if (options.busy || event.nativeEvent.isComposing || event.defaultPrevented) {
    event.stopPropagation();
    return;
  }
  const activeRow = (event.target as Element | null)?.closest<HTMLElement>('[role="row"]');
  const activePath = activeRow?.dataset.path || options.tree.selected;
  if (!activePath) return;
  if (event.key === 'ArrowDown' && !options.tree.selected) {
    event.preventDefault();
    event.stopPropagation();
    moveTreeFocus(activePath, options);
    return;
  }
  if (event.key === 'Enter') {
    event.preventDefault();
    event.stopPropagation();
    void options.toggleFolder(activePath);
    return;
  }
  const target = horizontalTreeTarget(event.key, activePath, options.tree);
  if (target === undefined) return;
  event.preventDefault();
  event.stopPropagation();
  if (target) moveTreeFocus(target, options);
}

function NewFolderRow({ name, busy, rowRef, inputRef, onChange, onSubmit, onCancel }: {
  name: string;
  busy: boolean;
  rowRef: RefObject<HTMLDivElement | null>;
  inputRef: RefObject<HTMLInputElement | null>;
  onChange: (value: string) => void;
  onSubmit: () => void;
  onCancel: () => void;
}) {
  return <div className="folder-picker-new" ref={rowRef}>
    <TextInput label={t('새 폴더 이름')} value={name} onChange={onChange} isDisabled={busy}
      inputRef={inputRef} onKeyDown={event => {
        if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
          event.preventDefault();
          onSubmit();
        }
      }} />
    <SmallLabelButton isBusy={busy} onPress={onSubmit}>{t('만들기')}</SmallLabelButton>
    <SmallLabelButton isDisabled={busy} onPress={onCancel}>{t('취소')}</SmallLabelButton>
  </div>;
}

function FolderTreeView({ tree, treeRef, listLoading, busy, busyRef, treeWrapRef, selectPath, toggleFolder }: {
  tree: FolderTreeState;
  treeRef: RefObject<FolderTreeState>;
  listLoading: boolean;
  busy: boolean;
  busyRef: RefObject<boolean>;
  treeWrapRef: RefObject<HTMLDivElement | null>;
  selectPath: (path: string) => void;
  toggleFolder: (path: string, forceOpen?: boolean) => Promise<void>;
}) {
  const treeStateRef = useRef<TreeState<unknown> | null>(null);
  const inTreeRef = useRef(false);
  const wasLoading = useRef(true);

  const rootNodes = useMemo(
    () => tree.roots.map(path => tree.nodes.get(path)).filter((node): node is FolderNode => node !== undefined),
    [tree.nodes, tree.roots],
  );
  const expanded = useMemo(() => expandedKeys(tree), [tree]);
  const selected = useMemo(() => new Set<Key>(tree.selected ? [tree.selected] : []), [tree.selected]);

  useEffect(() => {
    const finishedInitial = wasLoading.current && !listLoading;
    wasLoading.current = listLoading;
    if (!tree.selected) return;
    const manager = treeStateRef.current?.selectionManager;
    if (manager && manager.focusedKey !== tree.selected) manager.setFocusedKey(tree.selected);
    const row = findRow(treeWrapRef.current, tree.selected);
    if (finishedInitial) row?.scrollIntoView?.({ block: 'nearest' });
    else if (row && treeWrapRef.current?.contains(document.activeElement) && document.activeElement !== row) {
      row.focus({ preventScroll: true });
    }
  }, [listLoading, tree.selected, treeWrapRef]);

  useEffect(() => {
    if (!tree.selected || !inTreeRef.current) return;
    const row = findRow(treeWrapRef.current, tree.selected);
    if (row && !treeWrapRef.current?.contains(document.activeElement) && document.activeElement === document.body) {
      treeStateRef.current?.selectionManager.setFocused(true);
      treeStateRef.current?.selectionManager.setFocusedKey(tree.selected);
      row.focus({ preventScroll: true });
    }
  }, [tree.nodes, tree.selected, treeWrapRef]);

  const handleExpandedChange = (nextKeys: Set<Key>) => {
    if (busyRef.current) return;
    for (const key of nextKeys) {
      if (!expanded.has(String(key))) { void toggleFolder(String(key), true); return; }
    }
    for (const key of expanded) {
      if (!nextKeys.has(key)) { void toggleFolder(String(key), false); return; }
    }
  };

  const handleSelectionChange = (keys: Selection) => {
    if (busyRef.current || keys === 'all') return;
    const [first] = keys;
    if (first !== undefined) selectPath(String(first));
  };

  return <div ref={treeWrapRef} className="folder-picker-tree-wrap" aria-busy={listLoading || undefined}
    onFocusCapture={() => { inTreeRef.current = true; }}
    onBlurCapture={event => {
      if (!event.currentTarget.contains(event.relatedTarget as Node | null)) inTreeRef.current = false;
    }}
    onKeyDownCapture={event => handleTreeKeyDown(event, {
      busy, tree: treeRef.current, treeState: treeStateRef.current,
      wrap: treeWrapRef.current, selectPath, toggleFolder,
    })}>
    <Tree aria-label={t('폴더 목록')} className="folder-picker-tree" items={rootNodes}
      selectionMode="single" selectionBehavior="replace" disallowEmptySelection escapeKeyBehavior="none"
      selectedKeys={selected} onSelectionChange={handleSelectionChange}
      expandedKeys={expanded} onExpandedChange={handleExpandedChange}
      renderEmptyState={() => listLoading
        ? <p className="folder-picker-loading" role="status"><Icon name="spinner" className="control-spin" /><span>{t('불러오는 중')}</span></p>
        : <p className="folder-picker-empty">{t('폴더가 없습니다')}</p>}>
      <TreeStateBridge stateRef={treeStateRef} />
      <Collection items={rootNodes} dependencies={[tree.nodes]}>
        {node => <FolderTreeItem node={node} nodes={tree.nodes} busy={busy}
          onDoubleClickRow={path => { void toggleFolder(path); }} />}
      </Collection>
    </Tree>
  </div>;
}

function OpenFolderPicker({ onOpenChange, initialPath, onPick }: Omit<FolderPickerDialogProps, 'isOpen'>) {
  const {
    tree, treeRef, listLoading, busy, busyRef, error,
    toggleFolder, selectPath, createFolder, clearError,
  } = useFolderTree(initialPath);
  const [newOpen, setNewOpen] = useState(false);
  const [newName, setNewName] = useState('');
  const creating = useRef<Promise<void> | null>(null);
  useReloadDraft(() => newOpen && newName !== '', () => creating.current ?? Promise.resolve());

  const treeWrapRef = useRef<HTMLDivElement>(null);
  const newButtonRef = useRef<HTMLButtonElement>(null);
  const newRowRef = useRef<HTMLDivElement>(null);
  const newInputRef = useRef<HTMLInputElement>(null);
  const cancelButtonRef = useRef<HTMLButtonElement>(null);

  useEffect(() => { cancelButtonRef.current?.focus(); }, []);

  const submitNew = () => {
    const request = createFolder(newName, () => {
      const hadFocus = newRowRef.current?.contains(document.activeElement);
      setNewOpen(false);
      setNewName('');
      if (hadFocus) cancelButtonRef.current?.focus();
    }).then(created => {
      if (created && treeRef.current.selected) {
        findRow(treeWrapRef.current, treeRef.current.selected)?.scrollIntoView?.({ block: 'nearest' });
      }
    }).finally(() => { creating.current = null; });
    creating.current = request.catch(() => {});
    void request;
  };

  return <ModalDialog title={t('폴더 찾기')} isOpen onOpenChange={onOpenChange}
    footer={close => <>
      <Button ref={cancelButtonRef} autoFocus onPress={close}>{t('취소')}</Button>
      <Button variant="primary" isDisabled={busy || !tree.selected} onPress={() => {
        if (busy || !tree.selected) return;
        onPick(tree.selected);
        close();
      }}>{t('선택')}</Button>
    </>}>
    <p className="folder-picker-path" role="status">{tree.selected || t('폴더를 고르세요')}</p>
    <div className="folder-picker-tools">
      <SmallLabelButton ref={newButtonRef} isDisabled={busy || !tree.selected} onPress={() => {
        if (busy || !tree.selected) return;
        clearError();
        setNewOpen(true);
        queueMicrotask(() => newInputRef.current?.focus());
      }}>{t('새 폴더')}</SmallLabelButton>
    </div>
    {newOpen && <NewFolderRow name={newName} busy={busy} rowRef={newRowRef} inputRef={newInputRef}
      onChange={setNewName} onSubmit={submitNew} onCancel={() => {
        setNewOpen(false);
        queueMicrotask(() => newButtonRef.current?.focus());
      }} />}
    <FolderTreeView tree={tree} treeRef={treeRef} listLoading={listLoading} busy={busy} busyRef={busyRef}
      treeWrapRef={treeWrapRef} selectPath={selectPath} toggleFolder={toggleFolder} />
    {error && <Callout kind="error">{error}</Callout>}
  </ModalDialog>;
}

export function FolderPickerDialog({ isOpen, ...props }: FolderPickerDialogProps) {
  return isOpen ? <OpenFolderPicker {...props} /> : null;
}
