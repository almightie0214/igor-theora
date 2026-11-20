import { expect, it } from 'vitest';
import { DesignStream } from './stream';
import { ChatTestStream, streamEvent } from './test-helpers';
function fixture() {
  const connections: ChatTestStream[] = [];
  let terminals = 0;
  const identity = { project: 'B', chat: 7, turn: 70, run: 700 };
  const stream = new DesignStream(identity, path => {
    const connection = new ChatTestStream(path); connections.push(connection); return connection;
  }, () => { terminals++; });
  stream.start();
  return { stream, connections, identity, terminalCount: () => terminals };
}
it('folds snapshot and incremental replies by request/attempt/item, resets and preserves truncation and raw whitespace', () => {
  const f = fixture(), source = f.connections[0], id = { chat: 7, turn: 70, run: 700 };
  source.emit('snapshot', 5, { ...id, items: [streamEvent(5, 'end', '  first\n ')] });
  source.emit('update', 9, { ...id, events: [streamEvent(6, 'append', 'more '), streamEvent(7, 'begin', 'private', 'commentary'),
    streamEvent(8, 'begin', '<script>literal</script>', 'reply', 1), streamEvent(9, 'truncated')] });
  expect(f.stream.getSnapshot().items.map(item => [item.kind, item.text, !!item.truncated])).toEqual([
    ['reply', '  first\n more ', true], ['commentary', 'private', false], ['reply', '<script>literal</script>', false],
  ]);
  source.emit('update', 10, { ...id, events: [streamEvent(10, 'reset')] });
  expect(f.stream.getSnapshot().items.map(item => item.text)).toEqual(['private', '<script>literal</script>']);
  source.emit('snapshot', 11, { ...id, items: [] }); expect(f.stream.getSnapshot().items).toEqual([]);
  f.stream.close();
});
it('rejects wrong identities, invalid/old/repeated cursors and callbacks from a closed connection; reconnect supplies the consumed cursor', () => {
  const f = fixture(), source = f.connections[0], id = { chat: 7, turn: 70, run: 700 };
  source.emit('update', 2, { ...id, events: [streamEvent(2, 'begin', 'current')] });
  const accepted = f.stream.getSnapshot();
  for (const [kind, seq, value] of [
    ['update', 2, id], ['snapshot', 1, id], ['update', -1, id], ['update', 3.5, id],
    ['update', 3, { ...id, chat: 8 }], ['update', 3, { ...id, turn: 71 }], ['update', 3, { ...id, run: 701 }],
  ] as const) source.emit(kind, seq, { ...value, events: [streamEvent(3, 'begin', 'wrong')], items: [] });
  expect(f.stream.getSnapshot()).toBe(accepted);
  f.stream.close(); source.emit('update', 20, { ...id, events: [streamEvent(20, 'append', 'late')] });
  f.stream.start(); expect(f.connections[1].path).toBe('/api/design/stream/7?turn=70&run=700&after=2&project=B');
  expect(f.stream.getSnapshot().items[0].text).toBe('current');
  f.connections[1].emit('snapshot', 2, { ...id, items: [streamEvent(2, 'end', 'current')] });
  f.connections[1].emit('update', 3, { ...id, events: [streamEvent(2, 'append', 'duplicate'), streamEvent(3, 'append', ' next')] });
  expect(f.stream.getSnapshot().items[0].text).toBe('current next'); f.stream.close();
});
it('clears provisional text and refreshes only once for its terminal, never treating terminal detail as the saved input state', () => {
  const f = fixture(), source = f.connections[0];
  source.emit('update', 1, { chat: 7, turn: 70, run: 700, events: [streamEvent(1, 'begin', 'candidate')] });
  source.emit('terminal', 2, { chat: { id: 8 }, turns: [{ id: 70 }] }); expect(f.terminalCount()).toBe(0);
  source.emit('terminal', 2, { chat: { id: 7 }, turns: [{ id: 71 }] }); expect(f.terminalCount()).toBe(0);
  source.emit('terminal', 2, { chat: { id: 7 }, turns: [{ id: 70, answer: 'not full detail' }] });
  expect(f.stream.getSnapshot()).toMatchObject({ items: [], done: true, status: '응답 종료 · 저장 상태 확인 중' });
  expect(source.closed).toBe(true); source.emit('terminal', 2, { chat: { id: 7 }, turns: [{ id: 70 }] });
  f.stream.start(); expect(f.connections).toHaveLength(1); expect(f.terminalCount()).toBe(1);
});
it('keeps the last candidate on connection error and invalid JSON, reports the failure and closes corrupt streams', () => {
  const f = fixture(), source = f.connections[0];
  source.emit('snapshot', 1, { chat: 7, turn: 70, run: 700, items: [streamEvent(1, 'end', 'keep')] });
  source.dispatchEvent(new Event('error')); expect(f.stream.getSnapshot().status).toContain('재접속 중');
  source.readyState = 2; source.dispatchEvent(new Event('error')); expect(f.stream.getSnapshot().status).toContain('실시간 연결 실패');
  source.dispatchEvent(new MessageEvent('update', { data: '{broken' }));
  expect(source.closed).toBe(true); expect(f.stream.getSnapshot().items[0].text).toBe('keep');
  expect(f.stream.getSnapshot().status).toContain('읽지 못했습니다');
  const unavailable = new DesignStream(f.identity, () => { throw Error('unavailable'); }, () => {});
  unavailable.start(); expect(unavailable.getSnapshot().status).toContain('실시간 연결 실패');
});
