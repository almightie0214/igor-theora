import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { applyDetailLanguage, createDetailDataFixture } from '../detail/detail-test-fixture';
import { fixture, event, run } from './test-fixture';

const originalLanguage = { langCode, languages, t };
beforeEach(() => applyDetailLanguage());
afterEach(() => applyLanguage(originalLanguage));
const button = (name: RegExp | string) => screen.getByRole('button', { name });
const region = () => screen.getByRole('region', { name: '로그' });

it('pairs SSE results, chooses one body, caches reopens and renders diffs, Markdown and usage safely', async () => {
  const f = fixture([run(10, [
    event(1, 'model_request', { at: '2026-01-01T00:00:00Z', effort: 'high' }),
    event(2, 'model_response', { model: 'm', calls: 1, usage: '10 tokens', usage_title: 'exact usage' }),
    event(3, 'tool_call', { label: 'edit_file', call: 'edit', path: '<script>bad</script>', added: 1, removed: 1, more: true }),
    event(5, 'tool_call', { label: 'read_file', call: 'read', text: 'file.ts', more: true }),
    event(6, 'tool_result', { call: 'read', tone: 'ok', result: 'read ok' }),
    event(7, 'model_response', { calls: 0, model: 'm', message: 'answer', usage: '20 tokens', usage_title: 'answer usage' }),
    event(8, 'note', { label: 'operator_action', text: 'changed Goal', more: true }),
  ], { model: 'provider/m', gates: [run(11, [], { model: 'server/only' })] })]);
  f.bodies.set(3, { diff: { path: '<path>', old: 'old<script>\n', new: 'new\n' } });
  f.bodies.set(4, { text: 'error output' });
  f.bodies.set(6, { text: '한😀字… 20자 더 (원문 보기)' });
  f.bodies.set(7, { text: '**answer body**', format: 'markdown' });
  const diffLines = '## Goal spec\n\n- hello old world\n+ hello new world\n';
  f.bodies.set(8, { text: diffLines, diff_lines: true });
  const { user } = f.mount();
  await screen.findByText(/provider\/m/);
  expect(region().textContent).toContain('high'); expect(region().textContent).toContain('server/only');
  const edit = button(/수정.*<script>bad/);
  edit.focus(); await user.keyboard('{Enter}');
  await screen.findByText(/- old<script>/);
  expect(screen.getByText('exact usage')).toBeTruthy(); expect(region().querySelector('script')).toBeNull();
  expect(f.reads.some(path => path.includes('event=2'))).toBe(false);
  f.push([run(10, [event(4, 'tool_result', { call: 'edit', tone: 'error', result: 'exit 1' })])]);
  await screen.findByText('error output'); expect(screen.queryByText(/- old<script>/)).toBeNull();
  expect(screen.getAllByText('exact usage')).toHaveLength(1);
  edit.focus(); await user.keyboard(' '); expect(edit.getAttribute('aria-expanded')).toBe('false');
  const reads = f.reads.length;
  await user.click(within(edit).getByText('10 tokens · 2초'));
  expect(f.reads).toHaveLength(reads); expect(screen.getByText('error output')).toBeTruthy();
  await user.click(button(/읽기.*file.ts/)); await screen.findByText('한😀字');
  expect(screen.getByText('원문이 3자에서 잘렸습니다')).toBeTruthy();
  const answer = button(/모델.*answer/); await user.click(answer);
  const text = await screen.findByText('answer body', { selector: 'strong' });
  expect(screen.getByText('answer usage').closest('[data-user]')).toBeNull();
  await user.click(text); expect(answer.getAttribute('aria-expanded')).toBe('true');
  await user.click(button(/동작.*changed Goal/));
  const oldWord = await screen.findByText('old', { selector: 'mark' });
  expect(screen.getByText('new', { selector: 'mark' })).toBeTruthy();
  expect(oldWord.closest('pre')?.textContent).toBe(diffLines);
});
it('keeps successful write bodies, switches read output to results, and retries failed or cancelled bodies', async () => {
  const f = fixture([run(10, [
    event(1, 'tool_call', { label: 'write_file', call: 'w', text: 'write.ts', more: true }),
    event(2, 'tool_call', { label: 'read_output', call: 'r', text: 'gate-1-2', more: true }),
    event(3, 'model_response', { calls: 0, message: 'said' }),
  ])]);
  f.bodies.set(3, { format: 'markdown', text: '**current**' });
  const { user, navigate } = f.mount();
  await screen.findByText('write.ts');
  await user.click(button(/쓰기.*write.ts/)); await screen.findByText('body 1');
  f.bodyFailure(2); await user.click(button(/출력.*gate-1-2/)); await screen.findByText(/body unavailable/);
  f.bodyFailure(0); await user.click(button('다시 시도')); await screen.findByText('body 2');
  f.push([run(10, [event(4, 'tool_result', { call: 'w', result: 'written', tone: 'ok' }), event(5, 'tool_result', { call: 'r', result: 'output', tone: 'ok' })])]);
  await screen.findByText('body 5'); expect(screen.getByText('body 1')).toBeTruthy();
  expect(f.reads.some(path => path.includes('event=4'))).toBe(false);
  const held = f.hold(3); await user.click(button(/모델.*said/));
  await screen.findByText('불러오는 중…');
  await navigate('/task/G-1/T-1?source=A&q=next');
  await screen.findByText('current', { selector: 'strong' });
  await act(async () => held.resolve(Response.json({ text: 'stale' })));
  expect(screen.queryByText('stale')).toBeNull();
});
it('focuses a nested run address, round-trips raw text and copies the selected panel', async () => {
  const f = fixture([run(10, [], { open: false, gates: [run(11, [event(1, 'note', { label: 'note', text: 'gate row', more: true })], { open: false })] })]);
  const old = HTMLElement.prototype.scrollIntoView, calls: ScrollIntoViewOptions[] = [];
  HTMLElement.prototype.scrollIntoView = function (options) { if (typeof options === 'object') calls.push(options); };
  try {
    const { user } = f.mount('/task/G-1/T-1?source=A&tab=task&run=11&raw=1');
    await screen.findByText('body 1'); expect(calls).toContainEqual({ block: 'center' });
    expect(screen.getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');
    expect(button('원본 보기').getAttribute('aria-pressed')).toBe('false');
    await user.click(button('원본 보기')); await screen.findByText(/raw line 1/);
    await user.click(button('복사')); expect(f.copied.at(-1)).toContain('raw line 2');
    expect(region().textContent).not.toContain('gate row');
    await user.click(button('원본 보기')); await screen.findByText('gate row');
    await user.click(button(/기록.*gate row/)); await screen.findByText('body 1');
  } finally { HTMLElement.prototype.scrollIntoView = old; }
});
it('consumes run entry once, then follows the user bottom and preserves reading position through visibility changes', async () => {
  const f = fixture([run(10, [event(1, 'tool_call', { label: 'run', text: 'entry command', more: true })])]);
  const original = HTMLElement.prototype.scrollIntoView;
  let box: HTMLElement | undefined, entryScrolls = 0, height = 1000;
  HTMLElement.prototype.scrollIntoView = function () { entryScrolls++; if (box) box.scrollTop = 200; };
  try {
    const { user } = f.mount('/task/G-1/T-1?source=A&run=10');
    box = region();
    Object.defineProperty(box, 'scrollHeight', { configurable: true, get: () => height });
    Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 });
    await screen.findByText('body 1');
    expect(entryScrolls).toBe(1); expect(box.scrollTop).toBe(200);
    fireEvent.scroll(box);
    height = 1100; f.push([run(10, [event(2, 'note', { text: 'new while reading' })])]);
    expect(box.scrollTop).toBe(200);
    await user.click(button('새 로그 1개')); expect(box.scrollTop).toBe(height);
    height = 1200; f.push([run(10, [event(3, 'note', { text: 'follow after entry' })])]);
    expect(box.scrollTop).toBe(height);
    box.scrollTop = 123; fireEvent.scroll(box);
    await act(async () => { f.store.setVisible(false); });
    const beforeResume = f.reads.length;
    await act(async () => { f.store.setVisible(true); f.reconnect(); });
    expect(f.reads.slice(beforeResume)).toContain('/api/log/G-1/T-1?after=3&project=A');
    expect(entryScrolls).toBe(1); expect(box.scrollTop).toBe(123);
    height = 1300; f.push([run(10, [event(4, 'note', { text: 'still reading after resume' })])]);
    expect(box.scrollTop).toBe(123);
    box.scrollTop = height - 200; fireEvent.scroll(box);
    height = 1400; f.push([run(10, [event(5, 'note', { text: 'follow manual bottom' })])]);
    expect(box.scrollTop).toBe(height); expect(entryScrolls).toBe(1);
  } finally { HTMLElement.prototype.scrollIntoView = original; }
});
it('keeps pending input bodies and reading position across tables, rows, delivered inputs and tab return', async () => {
  const f = fixture([run(10, [event(1, 'tool_call', { label: 'read_file', text: 'keep.ts', more: true })])]);
  const { user } = f.mount(); await screen.findByText('keep.ts');
  const kept = button(/읽기.*keep.ts/); await user.click(kept); await screen.findByText('body 1'); kept.focus();
  const box = region(); Object.defineProperty(box, 'scrollHeight', { configurable: true, value: 2000 });
  Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 });
  box.scrollTop = 123; fireEvent.scroll(box);
  const pending = { id: 59, kind: 'human_answer', question: 23, at: '2026-01-01T00:10:00Z', body: 'answer <script>safe</script>\nsecond line' };
  f.task({ pending_inputs: [pending] }); const before = f.reads.filter(path => path.startsWith('/api/log/')).length; f.tables();
  const input = await screen.findByRole('button', { name: /입력 59 · 사람 답 · 질문 #23/ });
  expect(document.activeElement).toBe(kept); expect(box.scrollTop).toBe(123); expect(button('새 로그 1개')).toBeTruthy();
  expect(f.reads.filter(path => path.startsWith('/api/log/'))).toHaveLength(before);
  await user.click(input); expect(screen.getByText(/answer <script>safe/)).toBeTruthy();
  act(() => f.store.rows({ source: 'A', tasks: [{ id: 'T-1', goal: 'G-1', human_questions: [], pending_inputs: [{ ...pending, body: undefined }] }] }));
  expect(screen.getByText(/answer <script>safe/)).toBeTruthy();
  f.push([run(20, [event(2, 'model_request', { label: '입력', text: '입력 59 전달', inputs: [{ id: 59, kind: 'human_answer' }] })])]);
  expect(box.lastElementChild?.getAttribute('aria-label')).toBe('전달 대기');
  input.focus(); f.task({ pending_inputs: [] }); f.tables();
  await waitFor(() => expect(screen.queryByRole('region', { name: '전달 대기' })).toBeNull());
  expect(document.activeElement).toBe(box);
  await user.click(button(/입력 59 전달/)); await screen.findByText('body 2');
  await user.click(button('새 로그 2개')); expect(box.scrollTop).toBe(2000);
  for (const [index, tab] of ['Goal', '결정'].entries()) {
    await user.click(screen.getByRole('tab', { name: tab }));
    f.task({ pending_inputs: [{ ...pending, id: 91 + index, body: `on ${tab}` }] }); f.tables();
    await user.click(screen.getByRole('tab', { name: '로그' }));
    const next = await screen.findByRole('button', { name: new RegExp(`입력 ${91 + index}`) }); await user.click(next);
    expect(screen.getByText(`on ${tab}`)).toBeTruthy();
    f.task({ pending_inputs: [] }); f.tables();
    await waitFor(() => expect(screen.queryByRole('region', { name: '전달 대기' })).toBeNull());
  }
});
it('follows same-count commentary and paired results only at the bottom, isolates hidden and foreign SSE, and refills the gap cursor', async () => {
  const f = fixture([run(10, [event(1, 'tool_call', { label: 'run', call: 'c', text: 'go test', more: true })])]);
  const { user, active } = f.mount(); await screen.findByText('go test');
  const box = region(); let height = 500;
  Object.defineProperty(box, 'scrollHeight', { configurable: true, get: () => height });
  Object.defineProperty(box, 'clientHeight', { configurable: true, value: 200 });
  box.scrollTop = 300; fireEvent.scroll(box);
  height = 600; f.push([run(10, [event(2, 'note', { design_stream: 'commentary', op: 'begin', text: 'first' })])]);
  expect(box.scrollTop).toBe(600);
  height = 700; f.push([run(10, [event(3, 'note', { design_stream: 'commentary', op: 'append', text: '\nsecond' })])]);
  expect(box.scrollTop).toBe(700);
  height = 800; f.push([run(10, [event(4, 'tool_result', { call: 'c', result: 'exit 0' })])]);
  expect(box.scrollTop).toBe(800);
  box.scrollTop = 100; fireEvent.scroll(box);
  height = 900; f.push([run(10, [event(5, 'note', { design_stream: 'commentary', op: 'append', text: '\nthird' })])]);
  expect(box.scrollTop).toBe(100); expect(screen.queryByRole('button', { name: /새 로그/ })).toBeNull();
  height = 1000; f.push([run(10, [event(6, 'note', { text: 'fresh' })])]);
  expect(box.scrollTop).toBe(100); await user.click(button('새 로그 1개')); expect(box.scrollTop).toBe(1000);
  f.push([run(99, [event(90, 'note', { text: 'foreign' })])], 'B');
  f.push([run(99, [event(90, 'note', { text: 'other task' })])], 'A', 'other');
  expect(region().textContent).not.toContain('foreign'); expect(region().textContent).not.toContain('other task');
  active(false); const before = f.reads.length;
  f.push([run(10, [event(7, 'note', { text: 'hidden' })])]); expect(region().textContent).not.toContain('hidden');
  expect(f.reads).toHaveLength(before); active(true);
  await waitFor(() => expect(f.reads.some(path => path.includes('after=6'))).toBe(true));
  const held = f.hold(4); f.bodies.set(4, { text: 'visible body' });
  await user.click(button(/명령.*go test/)); await screen.findByText('불러오는 중…');
  act(() => f.store.setVisible(false)); const hiddenReads = f.reads.length;
  f.push([run(10, [event(8, 'note', { text: 'document hidden' })])]);
  await act(async () => held.resolve(Response.json({ text: 'cancelled body' })));
  expect(f.reads).toHaveLength(hiddenReads); expect(region().textContent).not.toContain('cancelled body');
  expect(region().textContent).not.toContain('document hidden');
  act(() => f.store.setVisible(true)); f.reconnect(); await screen.findByText('visible body');
});
it('shows error versus empty and retries failed log reads', async () => {
  const f = fixture(); f.fail(true); const { user } = f.mount();
  await screen.findByText(/log unavailable/); expect(screen.queryByText('아직 로그가 없습니다.')).toBeNull();
  f.fail(false); await user.click(button('다시 시도')); await screen.findByText('아직 로그가 없습니다.');
});
it('loads continuation ancestors oldest first once, keeps loaded runs visible while an ancestor loads or fails, and retries in place', async () => {
  const f = fixture([
    run(1, [event(99, 'note', { label: 'continued_from', text: '2' }), event(100, 'tool_call', { label: 'read_file', text: 'first.ts' })], { open: false }),
    run(2, [event(200, 'note', { label: 'continued_from', text: '1' }), event(201, 'tool_call', { label: 'search', text: 'middle.ts' })], { open: false }),
    run(10, [event(1, 'note', { label: 'continued_from', text: '2' }), event(2, 'tool_call', { label: 'run', call: 'c', text: 'current.ts', more: true })]),
  ]);
  const pendingFirst = f.holdRun(1);
  const { user } = f.mount();
  await screen.findByText('middle.ts');
  expect(screen.getByText('current.ts')).toBeTruthy();
  expect(within(region()).getByRole('status').textContent).toBe('불러오는 중…');
  expect(region().textContent).toMatch(/불러오는 중….*middle\.ts.*current\.ts/s);
  await act(async () => pendingFirst.resolve(Response.json({ error: 'log unavailable' }, { status: 500 })));
  await within(region()).findByText(/log unavailable/);
  expect(screen.getByText('middle.ts')).toBeTruthy();
  expect(screen.getByText('current.ts')).toBeTruthy();
  expect(region().textContent).toMatch(/log unavailable.*다시 시도.*middle\.ts.*current\.ts/s);
  f.push([run(10, [event(3, 'tool_result', { call: 'c', result: 'completed' }), event(4, 'note', { text: 'pushed' })])]);
  expect(screen.getByText('pushed')).toBeTruthy();
  f.missing(0);
  await user.click(within(region()).getByRole('button', { name: '다시 시도' }));
  await screen.findByText('first.ts');
  expect(within(region()).queryByText(/log unavailable/)).toBeNull();
  expect(region().textContent).toMatch(/first\.ts.*middle\.ts.*current\.ts.*completed.*pushed/s);
  const reads = f.reads.length; f.push([run(10, [event(4, 'note', { text: 'pushed' })])]);
  expect(f.reads).toHaveLength(reads); expect(screen.getAllByText('pushed')).toHaveLength(1);
  f.reconnect(); await waitFor(() => expect(f.reads.length).toBeGreaterThan(reads));
  expect(f.reads.slice(reads).filter(path => path.startsWith('/api/log/'))).toEqual(['/api/log/G-1/T-1?after=4&project=A']);
  expect(f.reads.filter(path => path.includes('?run=2&'))).toHaveLength(1);
});
it('retries each failed continued ancestor independently without hiding other runs', async () => {
  const f = fixture([
    run(1, [event(1, 'tool_call', { label: 'read_file', text: 'a1-prev.ts' })], { header: 'run 1 G-1/T-1/a1/implement-r1 [failed]', open: false }),
    run(2, [event(2, 'tool_call', { label: 'read_file', text: 'a2-prev.ts' })], { header: 'run 2 G-1/T-1/a2/implement-r1 [failed]', open: false }),
    run(10, [event(10, 'note', { label: 'continued_from', text: '1' }), event(11, 'tool_call', { label: 'search', text: 'a1-cur.ts' })], {
      header: 'run 10 G-1/T-1/a1/implement-r1 [succeeded]', open: false,
    }),
    run(20, [event(20, 'note', { label: 'continued_from', text: '2' }), event(21, 'tool_call', { label: 'search', text: 'a2-cur.ts' })], {
      header: 'run 20 G-1/T-1/a2/implement-r1 [running]',
    }),
  ]);
  f.missing(1, 2);
  const { user } = f.mount();
  await screen.findByText('a2-cur.ts');
  const retries = await within(region()).findAllByRole('button', { name: '다시 시도' });
  expect(retries).toHaveLength(2);
  expect(screen.getByText('a1-cur.ts')).toBeTruthy();
  expect(region().textContent).toMatch(/log unavailable.*a1-cur\.ts.*log unavailable.*a2-cur\.ts/s);
  const before = f.reads.length;
  f.missing(2);
  await user.click(retries[0]);
  await screen.findByText('a1-prev.ts');
  expect(f.reads.slice(before).filter(path => path.includes('?run='))).toEqual(['/api/log/G-1/T-1?run=1&project=A']);
  expect(within(region()).getAllByRole('button', { name: '다시 시도' })).toHaveLength(1);
  expect(region().textContent).toMatch(/a1-prev\.ts.*a1-cur\.ts.*log unavailable.*a2-cur\.ts/s);
});
it('inserts attempt boundaries only where the attempt changes without altering run headings', async () => {
  const f = fixture([
    run(10, [event(1, 'tool_call', { label: 'read_file', text: 'a1-impl.ts' })], {
      header: 'run 10 G-1/T-1/a1/implement-r1 [succeeded]', model: 'codex/m1', open: false,
    }),
    run(11, [event(2, 'tool_call', { label: 'search', text: 'a1-rev.ts' })], {
      header: 'run 11 G-1/T-1/a1/review-r1 [failed]', model: 'codex/m1', open: false,
    }),
    run(20, [event(3, 'model_request', { effort: 'high' }), event(4, 'tool_call', { label: 'edit_file', text: 'a2-impl.ts' })], {
      header: 'run 20 G-1/T-1/a2/implement-r1 [succeeded]', model: 'claude/m2', open: false,
    }),
    run(21, [event(5, 'tool_call', { label: 'run', text: 'a2-rev.ts' })], {
      header: 'run 21 G-1/T-1/a2/review-r2 [running]', model: 'claude/m2',
    }),
    run(30, [event(6, 'note', { text: 'a3-gate' })], {
      header: '병합 tree gate · run 30 [running]',
    }),
  ]);
  f.task({ runs: [
    { id: 30, attempt: 3, round: 1, stage: 'gate', status: 'running', failure: '', uncached: 0, output: 0 },
  ] });
  f.mount();
  await screen.findByText('a3-gate');
  const boundaries = within(region()).getAllByRole('separator');
  expect(boundaries.map(node => node.textContent)).toEqual(['시도 2', '시도 3']);
  expect(within(region()).queryByRole('separator', { name: '시도 1' })).toBeNull();
  expect(region().textContent).toMatch(/a1-impl\.ts.*a1-rev\.ts.*시도 2.*a2-impl\.ts.*a2-rev\.ts.*시도 3.*a3-gate/s);
  const a2Run = region().querySelector('section[data-run="20"]');
  expect(a2Run?.firstElementChild?.textContent).toBe('구현자 · claude/m2 · high1회차');
  expect(a2Run?.firstElementChild?.textContent).not.toContain('시도');
  const a2Review = region().querySelector('section[data-run="21"]');
  expect(a2Review?.firstElementChild?.textContent).toBe('검토자 · claude/m22회차');
});
it('only paints affected rows, not ended top-level or nested runs, after live append and row expansion', async () => {
  const counts = new Map<string, number>();
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => {
    counts.set(id, (counts.get(id) ?? 0) + 1);
    return id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));
  } });
  const f = fixture([
    run(10, [event(1, 'tool_call', { label: 'delete_file', text: 'ended.ts' })], { open: false }),
    run(20, [event(2, 'tool_call', { label: 'read_file', text: 'unchanged.ts', more: true })], {
      gates: [run(21, [event(3, 'tool_call', { label: 'list_dir', text: 'ended-gate' })], { open: false }), run(22)],
    }),
  ]);
  const { user } = f.mount(); await screen.findByText('ended-gate');
  expect(counts.get('삭제')).toBeGreaterThan(0); expect(counts.get('읽기')).toBeGreaterThan(0); expect(counts.get('목록')).toBeGreaterThan(0);
  const kept = button(/읽기.*unchanged.ts/); kept.focus(); counts.clear();
  f.push([run(20, [], { gates: [run(22, [event(4, 'tool_call', { label: 'search', text: 'fresh.ts', more: true })])] })]);
  const fresh = button(/검색.*fresh.ts/);
  expect(document.activeElement).toBe(kept); expect(counts.get('검색')).toBeGreaterThan(0);
  for (const id of ['삭제', '읽기', '목록']) expect(counts.get(id) ?? 0).toBe(0);
  counts.clear(); await user.click(fresh); await screen.findByText('body 4');
  for (const id of ['삭제', '읽기', '목록']) expect(counts.get(id) ?? 0).toBe(0);
});
it('records default log fixture reads and preserves explicitly injected log errors', async () => {
  const data = createDetailDataFixture({ responses: {
    '/api/log/G-1/T-1?event=3&project=A': { kind: 'error', status: 400, body: { error: 'invalid event' } },
  } });
  expect(await data.store.api.get('/api/log/G-1/T-1', { project: 'A' })).toEqual([]);
  expect(await data.store.api.getText('/log/G-1/T-1', { project: 'A' })).toBe('');
  await expect(data.store.api.get('/api/log/G-1/T-1?event=3', { project: 'A' })).rejects.toThrow('invalid event');
  expect(data.calls.map(call => call.path)).toEqual([
    '/api/log/G-1/T-1?project=A', '/log/G-1/T-1?project=A', '/api/log/G-1/T-1?event=3&project=A',
  ]);
});
it('does not abort an in-flight raw log read on SSE bursts and runs one follow-up round', async () => {
  const f = fixture([run(10, [event(1, 'note', { text: 'initial' })])]);
  const first = f.holdRaw(), second = f.holdRaw();
  const { user } = f.mount();
  await screen.findByText('initial');
  await user.click(button('원본 보기'));
  await waitFor(() => expect(f.rawSignals).toHaveLength(1));
  act(() => {
    f.store.tables({ project: 'A', tables: ['events'] });
    f.store.tables({ project: 'A', tables: ['runs'] });
  });
  expect(f.rawSignals).toHaveLength(1);
  expect(f.rawSignals[0]?.aborted).toBe(false);
  await act(async () => first.resolve(new Response('raw first')));
  expect(await screen.findByText('raw first')).toBeTruthy();
  expect(f.rawSignals).toHaveLength(2);
  await act(async () => second.resolve(new Response('raw second')));
  expect(await screen.findByText('raw second')).toBeTruthy();
  expect(f.rawSignals).toHaveLength(2);
});
it('does not re-read a settled raw log on same-Task tab round-trips without SSE signals', async () => {
  const f = fixture([run(10, [event(1, 'note', { text: 'initial' })])]);
  const first = f.holdRaw(), afterSignal = f.holdRaw();
  const { user } = f.mount('/task/G-1/T-1?source=A');
  await screen.findByText('initial');
  await user.click(button('원본 보기'));
  await waitFor(() => expect(f.rawSignals).toHaveLength(1));
  await act(async () => first.resolve(new Response('raw settled')));
  expect(await screen.findByText('raw settled')).toBeTruthy();

  // Tab switch within the same Task hides raw log; returning without SSE must not re-read.
  await user.click(screen.getByRole('tab', { name: '개요' }));
  await user.click(screen.getByRole('tab', { name: '로그' }));
  expect(await screen.findByText('raw settled')).toBeTruthy();
  expect(f.rawSignals).toHaveLength(1);

  // Real events/runs SSE signals still trigger a follow-up read.
  act(() => { f.store.tables({ project: 'A', tables: ['events'] }); });
  await waitFor(() => expect(f.rawSignals).toHaveLength(2));
  await act(async () => afterSignal.resolve(new Response('raw updated')));
  expect(await screen.findByText('raw updated')).toBeTruthy();
});
it('reads raw log from the foreign source project rather than the list filter project', async () => {
  const f = fixture([run(10, [event(1, 'note', { text: 'foreign initial' })])]);
  f.store.base({ sources: [
    { project: 'A', current: true, after: 1, snapshot: { project: { id: 'A' }, tasks: [], goals: [], execution: { available: true, generation: 1 } } },
    { project: 'B', current: false, after: 1, snapshot: { project: { id: 'B' }, tasks: [{ id: 'T-1', goal: 'G-1', project: 'B', title: 'Foreign task', status: 'running' }], goals: [{ id: 'G-1', title: 'Foreign goal' }], execution: { available: true, generation: 1 } } },
  ] });
  const { user } = f.mount('/task/G-1/T-1?project=A&source=B');
  await screen.findByText('foreign initial');
  await user.click(button('원본 보기'));
  await screen.findByText(/raw line 1/);
  expect(f.reads.filter(path => path.startsWith('/log/'))).toEqual(['/log/G-1/T-1?project=B']);
});
it('separates pending chat human original from designer interpretation, handles missing source and tell answers, and preserves expansion and focus', async () => {
  const f = fixture([run(10, [event(1, 'note', { text: 'waiting' })])]);
  const chatInput = {
    id: 71, kind: 'human_answer', question: 64, at: '2026-01-01T00:10:00Z',
    source_turn: 42, body: '설계자 해석 본문',
    source: {
      chat: 7, question: 64, input: 71, from: 40, to: 42,
      entries: [
        { turn: 40, role: 'question' as const, text: '질문 원문' },
        { turn: 42, role: 'human' as const, text: '정확도 위주로 가', attachments: ['spec.txt'] },
        { turn: 42, role: 'designer' as const, text: '정확도 우선으로 접수했습니다.' },
      ],
    },
  };
  const goneInput = { id: 72, kind: 'human_answer', question: 65, at: '2026-01-01T00:11:00Z', source_turn: 43, body: '사라진 대화 해석' };
  const tellInput = { id: 73, kind: 'human_answer', question: 66, at: '2026-01-01T00:12:00Z', body: '직접 tell 답' };
  f.task({ pending_inputs: [chatInput, goneInput, tellInput] });
  const { user } = f.mount();
  await screen.findByText('waiting');

  const pendingRegion = await screen.findByRole('region', { name: '전달 대기' });
  const chatBtn = within(pendingRegion).getByRole('button', { name: /입력 71 · 사람 답 · 질문 #64/ });
  const goneBtn = within(pendingRegion).getByRole('button', { name: /입력 72 · 사람 답 · 질문 #65/ });
  const tellBtn = within(pendingRegion).getByRole('button', { name: /입력 73 · 사람 답 · 질문 #66/ });

  chatBtn.focus();
  await user.keyboard('{Enter}');
  expect(chatBtn.getAttribute('aria-expanded')).toBe('true');
  expect(document.activeElement).toBe(chatBtn);

  // ①② Original block (human data-user + attachment, question & designer labels) is separate from interpretation.
  const orig = within(pendingRegion).getByRole('region', { name: '사람 원문' });
  const interp = within(pendingRegion).getByRole('region', { name: '설계자 해석 · 사람 결정 아님' });
  expect(within(orig).getByText('정확도 위주로 가').closest('[data-user]')).not.toBeNull();
  expect(within(orig).getByText('spec.txt').closest('[data-user]')).not.toBeNull();
  expect(within(orig).getByText('Task 질문')).toBeTruthy();
  expect(within(orig).getByText('설계자')).toBeTruthy();
  expect(within(orig).getByText('정확도 우선으로 접수했습니다.').closest('[data-user]')).toBeNull();
  expect(within(interp).getByText('설계자 해석 본문').closest('[data-user]')).toBeNull();

  // ④ Expansion, source rendering and focus survive SSE metadata-only rows.
  act(() => f.store.rows({ source: 'A', tasks: [{
    id: 'T-1', goal: 'G-1', human_questions: [],
    pending_inputs: [chatInput, goneInput, tellInput].map(({ id, kind, question, at }) => ({ id, kind, question, at })),
  }] }));
  expect(chatBtn.getAttribute('aria-expanded')).toBe('true');
  expect(document.activeElement).toBe(chatBtn);
  expect(within(orig).getByText('정확도 위주로 가')).toBeTruthy();

  // ③ Missing source turn shows '원문 대화 없음' + interpretation; tell answer shows '사람 답'.
  await user.click(goneBtn);
  const originals = within(pendingRegion).getAllByRole('region', { name: '사람 원문' });
  const interps = within(pendingRegion).getAllByRole('region', { name: '설계자 해석 · 사람 결정 아님' });
  expect(within(originals[1]).getByText('원문 대화 없음')).toBeTruthy();
  expect(within(interps[1]).getByText('사라진 대화 해석')).toBeTruthy();

  await user.click(tellBtn);
  const direct = within(pendingRegion).getByRole('region', { name: '사람 답' });
  expect(within(direct).getByText('직접 tell 답').closest('[data-user]')).not.toBeNull();

  // Focus falls back to the log scroll container when the focused pending input is delivered.
  tellBtn.focus();
  f.task({ pending_inputs: [] });
  f.tables();
  await waitFor(() => expect(screen.queryByRole('region', { name: '전달 대기' })).toBeNull());
  expect(document.activeElement).toBe(region());
});
