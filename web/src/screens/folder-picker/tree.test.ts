import { describe, expect, it } from 'vitest';
import {
  closeFolder, emptyTree, expandedKeys, firstChildKey, folderChain,
  folderMatch, folderParent, folderParentKey, folderRows, openFolder,
  selectFolder, setFolderChildren,
} from './tree';
import type { FolderItem, FolderListing } from './tree';

const list = (path: string, parent: string, names: string[] = []): FolderListing => ({
  path,
  parent,
  folders: names.map(name => ({ name, path: `${path === '/' ? '' : path}/${name}` })),
});

describe('folderParent', () => {
  it.each([
    ['/isolated/missing', '/isolated'],
    ['/isolated/', '/'],
    ['/', ''],
    ['i:\\work\\sub', 'i:\\work'],
    ['i:\\work', 'i:\\'],
    ['i:\\', ''],
    ['relative', ''],
    ['', ''],
  ])('computes parent of %s as %s', (input, expected) => {
    expect(folderParent(input)).toBe(expected);
  });
});

describe('folderMatch', () => {
  const items: FolderItem[] = [
    { name: 'Work', path: 'i:\\data\\Work' },
    { name: 'work', path: 'i:\\data\\work' },
    { name: 'Docs', path: 'i:\\data\\Docs' },
  ];

  it.each([
    ['Work', 'i:\\data\\Work'],
    ['work', 'i:\\data\\work'],
    ['docs', 'i:\\data\\Docs'],
    ['WORK', null],
    ['missing', null],
  ])('matches %s -> %s', (name, expectedPath) => {
    expect(folderMatch(items, name)?.path ?? null).toBe(expectedPath);
  });
});

describe('folderChain and folderRows', () => {
  it('builds a POSIX ancestor chain with expected levels and selection', () => {
    const chain = [list('/isolated', '/', ['A', 'B']), list('/', '', ['isolated'])];
    const state = folderChain(chain, [{ name: '/', path: '/' }]);
    expect(state.selected).toBe('/isolated');
    expect(folderRows(state).map(row => [row.name, row.level, row.expandable])).toEqual([
      ['/', 1, true],
      ['isolated', 2, true],
      ['A', 3, true],
      ['B', 3, true],
    ]);
    expect([...expandedKeys(state)]).toEqual(['/', '/isolated']);
    expect(folderParentKey(state, '/isolated/A')).toBe('/isolated');
    expect(firstChildKey(state, '/isolated')).toBe('/isolated/A');
  });

  it('canonicalizes Windows drive and casing using listed entries', () => {
    const chain: FolderListing[] = [
      { path: 'i:\\work\\sub', parent: 'i:\\work', folders: [{ name: 'x', path: 'i:\\work\\sub\\x' }] },
      { path: 'i:\\work', parent: 'i:\\', folders: [{ name: 'Sub', path: 'i:\\work\\Sub' }] },
      { path: 'i:\\', parent: '', folders: [{ name: 'Work', path: 'i:\\Work' }] },
    ];
    const state = folderChain(chain, [{ name: 'I:\\', path: 'I:\\' }]);
    expect(state.selected).toBe('I:\\Work\\Sub');
    expect(folderRows(state).map(row => [row.name, row.path, row.level])).toEqual([
      ['I:\\', 'I:\\', 1],
      ['Work', 'I:\\Work', 2],
      ['Sub', 'I:\\Work\\Sub', 3],
      ['x', 'I:\\Work\\Sub\\x', 4],
    ]);
  });

  it('adds ambiguous or orphan paths as top-level roots', () => {
    const ambiguous: FolderListing[] = [
      { path: 'i:\\data\\WORK', parent: 'i:\\data', folders: [] },
      { path: 'i:\\data', parent: 'i:\\', folders: [{ name: 'Work', path: 'i:\\data\\Work' }, { name: 'work', path: 'i:\\data\\work' }] },
      { path: 'i:\\', parent: '', folders: [{ name: 'data', path: 'i:\\data' }] },
    ];
    const state = folderChain(ambiguous, [{ name: 'I:\\', path: 'I:\\' }]);
    expect(state.selected).toBe('i:\\data\\WORK');
    expect(folderRows(state).map(row => [row.path, row.level])).toEqual([
      ['I:\\', 1],
      ['I:\\data', 2],
      ['I:\\data\\Work', 3],
      ['I:\\data\\work', 3],
      ['i:\\data\\WORK', 1],
    ]);
  });

  it('leaves selection empty when opened from drives only', () => {
    const state = folderChain([], [{ name: '/', path: '/' }]);
    expect(state.selected).toBe('');
    expect(folderRows(state).map(row => [row.name, row.level])).toEqual([['/', 1]]);
  });
});

describe('tree transitions', () => {
  it('moves selection to collapsed ancestor or refreshed parent when selected descendant disappears', () => {
    const chain = [
      list('/isolated/A', '/isolated', ['child']),
      list('/isolated', '/', ['A', 'B']),
      list('/', '', ['isolated']),
    ];
    let state = selectFolder(folderChain(chain, [{ name: '/', path: '/' }]), '/isolated/A/child');
    state = closeFolder(state, '/isolated');
    expect(state.selected).toBe('/isolated');

    state = selectFolder(openFolder(state, '/isolated'), '/isolated/A');
    state = setFolderChildren(state, '/isolated', [{ name: 'B', path: '/isolated/B' }]);
    expect(state.selected).toBe('/isolated');
  });

  it('preserves collapsed open state when children resolve after user closed during loading', () => {
    let state = folderChain([list('/isolated', '/', ['B']), list('/', '', ['isolated'])], [{ name: '/', path: '/' }]);
    state = openFolder(state, '/isolated/B');
    state = closeFolder(state, '/isolated/B');
    state = setFolderChildren(state, '/isolated/B', [{ name: 'other', path: '/isolated/B/other' }]);
    expect(state.nodes.get('/isolated/B')?.open).toBe(false);
    expect(state.nodes.get('/isolated/B')?.children).toEqual(['/isolated/B/other']);
  });

  it('marks empty loaded folders non-expandable', () => {
    let state = folderChain([list('/isolated', '/', ['B']), list('/', '', ['isolated'])], [{ name: '/', path: '/' }]);
    state = setFolderChildren(openFolder(state, '/isolated/B'), '/isolated/B', []);
    const node = state.nodes.get('/isolated/B');
    expect(node?.open).toBe(false);
    expect(expandedKeys(state).has('/isolated/B')).toBe(false);
    expect(folderRows(state).find(row => row.path === '/isolated/B')?.expandable).toBe(false);
    expect(emptyTree().roots).toEqual([]);
  });
});
