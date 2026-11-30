import { describe, expect, it } from 'vitest';
import { normalizeListQuery, readAddress, taskHref } from './address';

const read = (path: string) => readAddress(new URL(path, 'http://console.test'));

describe('legacy addresses', () => {
  it.each<[string, string | undefined]>([
    ['/', undefined], ['/?project=Alpha', undefined], ['/?view=', 'tasks'],
    ['/?view=status', 'tasks'], ['/tasks?view=goals', 'tasks'], ['/tasks?view=graph', 'tasks'],
    ['/task/G-1/T-2?from=tasks', 'tasks'], ['/task/G-1/T-2?from=done', 'done'], ['/task/G-1/T-2?from=decisions', 'decisions'],
    ['/task/G-1/T-2?from=other', undefined], ['/task/G-1/T-2?from=workspace', undefined], ['/task/G-1/T-2', undefined],
    ['/task/g/t?from=tasks', undefined],
    ['/done?view=done', 'done'], ['/decisions', 'decisions'],
    ['/projects', 'projects'], ['/usage', 'usage'], ['/usage-view?by=goal', 'usage'],
    ['/design', 'design'], ['/design/123', 'design'], ['/design/00042', 'design'], ['/design/+42', 'design'],
    ['/design/%2B%30%34%32', 'design'], ['/%64esign%2F42', 'design'],
    ['/design/9223372036854775807', 'design'], ['/design/0', undefined], ['/design/+000', undefined],
    ['/design/-1', undefined], ['/design/9223372036854775808', undefined], ['/design/10000000000000000000', undefined],
    ['/design/1e2', undefined], ['/design/1%0A', undefined], ['/design/1%2F2', undefined], ['/design/%2531', undefined],
    ['/compare', 'compare'], ['/compare/report/G-2', 'compare'], ['/compare/report/baseline-2', undefined], ['/settings', 'settings'],
    ...['accounts', 'roles', 'execution', 'mcp', 'chat', 'notify', 'theme', 'gestures'].map((tab): [string, string] => [`/settings/${tab}`, 'settings']),
    ['/settings-other', undefined], ['/task/G-1/T-2/extra', undefined], ['/task/G-1', undefined],
    ['/design/send', undefined], ['/compare/report/has_underscore', undefined], ['/absent', undefined],
  ])('%s resolves to %s', (path, screen) => {
    expect(read(path).legacyScreen).toBe(screen);
  });

  it.each(['/', '/?project=Alpha'])('does not apply a stored board view to workspace %s', path => {
    const address = readAddress(new URL(path, 'http://console.test'), { boardView: 'graph' });
    normalizeListQuery(address.query, address.list, 'graph');
    expect(address.query.has('view')).toBe(false);
    expect(address.list).toBeUndefined();
    expect(address.boardView).toBeUndefined();
  });

  it.each<[string, string | undefined]>([
    ['/task/G-1/T-2', undefined],
    ['/task/G-1/T-2?from=', undefined],
    ['/task/G-1/T-2?from=workspace', undefined],
    ['/task/G-1/T-2?from=other', undefined],
    ['/task/G-1/T-2?from=tasks', 'tasks'],
    ['/task/G-1/T-2?from=done', 'done'],
    ['/task/G-1/T-2?from=decisions', 'decisions'],
  ])('classifies Task list context for %s as %s', (path, expected) => {
    const address = readAddress(new URL(path, 'http://console.test'), { boardView: 'graph' });
    expect(address.list).toBe(expected);
    expect(address.legacyScreen).toBe(expected);
    expect(address.boardView).toBe(expected === 'tasks' ? 'graph' : undefined);
  });

  it('keeps the original URL and a lossless chat ID', () => {
    const address = read('/design/%2B009223372036854775807?source=Beta');
    expect(address).toMatchObject({ chatId: '9223372036854775807', source: 'Beta', project: '' });
    expect(address.url.pathname).toBe('/design/%2B009223372036854775807');
    expect(address.query.has('project')).toBe(false);
  });

  it.each([
    ['9223372036854775807', '9223372036854775807'], ['%34%32', '42'],
    ['0', ''], ['04', ''], ['%2B42', ''], ['9223372036854775808', ''],
  ])('reads canonical run focus IDs: %s', (query, run) => {
    expect(read(`/task/G-1/T-2?run=${query}`).run).toBe(run);
  });

  it('separates source, project selection and list query', () => {
    const board = read('/tasks?project=Alpha&q=work+item&view=graph&page=2');
    const detail = read(taskHref('G-1/T-2', 'Beta', 'tasks', board.query) + '&run=42');
    expect(detail).toMatchObject({
      goal: 'G-1', taskId: 'T-2', source: 'Beta', project: 'Alpha', search: 'work item', boardView: 'graph', page: 2, run: '42',
    });
    expect(board.query.has('source')).toBe(false);
    expect(read('/task/G-1/T-2?page=-3&view=wrong&run=04')).toMatchObject({ page: 1, boardView: undefined, run: '' });
    expect(read('/task/G-1/T-2?from=tasks&page=-3&view=wrong&run=04')).toMatchObject({ page: 1, boardView: 'status', run: '' });
  });

  it('removes board-only query from history links', () => {
    const history = read('/done?view=done&sort=id&dir=asc&goal=G-1&page=5');
    const detail = read(taskHref('G-2/T-3', 'Beta', 'done', history.query));
    expect(detail.legacyScreen).toBe('done');
    expect(detail.doneView).toBe('tasks');
    expect(detail.query.toString()).toBe('view=tasks&page=5&source=Beta&from=done');
  });

  it.each<[string, string | undefined]>([
    ['/?group=attention', 'attention'],
    ['/?group=active&project=Alpha', 'active'],
    ['/?group=designing', 'designing'],
    ['/?group=recent', 'recent'],
    ['/?group=unresolved', 'unresolved'],
    ['/?group=unknown', undefined],
    ['/?view=status&group=active', undefined],
    ['/?notice=n1&group=active', undefined],
    ['/tasks?group=active', undefined],
    ['/goal/G-1?group=active', undefined],
  ])('parses workspace group query for %s as %s', (path, expected) => {
    const address = read(path);
    expect(address.group).toBe(expected);
    if (expected) {
      expect(address.list).toBeUndefined();
      expect(address.legacyScreen).toBeUndefined();
    }
  });
});
