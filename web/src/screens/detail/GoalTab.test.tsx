import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import { HeaderServices } from '../../header/HeaderServices';
import { ShellServices } from '../../shell/ShellServices';
import { GoalTab } from './GoalTab';
import type { Goal, TaskTarget } from './types';
import type { DetailOptions, GoalDetail, TaskRow } from './useTaskDetail';

const language = { langCode, languages, t };
const format = (id: string, ...args: unknown[]) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));
beforeEach(() => applyLanguage({ ...language, t: format }));
afterEach(() => applyLanguage(language));
const target = { project: 'B', id: 'g' };
const task: TaskRow = { project: 'B', goal: 'g', id: 't', seq: 1, title: 'Task title', status: 'ready', human_questions: [], pending_inputs: [], execution: { selected: false } };
const control = { available: true, generation: 1 };
const goal: GoalDetail = { ...target, title: 'Goal title', seq: 3, summary: '**Summary**', spec: '**Goal spec**', design: '', status: 'pending', issue: 7, execution: control,
  tasks: [task, { ...task, id: 'done', seq: 2, status: 'done', title: 'Done title' }] };
type Props = DetailOptions & { target?: Pick<Goal, 'project' | 'id'> };
function fixture(repo = 'https://example.invalid/repo') {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch)), opened: TaskTarget[] = [];
  store.base({ sources: [{ project: 'A', after: 1, snapshot: { project: { name: 'Alpha' } } },
    { project: 'B', after: 1, snapshot: { execution: control, project: { repo, name: 'Beta' }, tasks: [task], goals: [] } }] }); store.setVisible(true);
  const tree = ({ target: ref = target, ...options }: Props) => <ConsoleDataProvider store={store}><ShellServices>
    <GoalTab target={ref} selected={{ ...task }} onOpenTask={ref => opened.push(ref)} {...options} />
  </ShellServices></ConsoleDataProvider>;
  const rendered = render(tree({}));
  const change = (props: Props) => rendered.rerender(tree(props));
  const reply = async (index: number, data: unknown = goal, status = 200) => { await act(async () => requests.calls[index].reply(data, status)); };
  return { ...rendered, store, requests, opened, change, reply, user: userEvent.setup() };
}
const reason = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Goal 닫기 사유' });
const edit = (value: string) => fireEvent.change(reason(), { target: { value } });
const open = async (user: ReturnType<typeof userEvent.setup>, action = 'Goal 닫기') => { await user.click(screen.getByRole('button', { name: action })); return screen.getByRole('dialog'); };

it('reads once, shows definition fallback and progress, and passes checklist clicks to the parent with the original source', async () => {
  const { requests, reply, user, opened, change, store } = fixture();
  expect(screen.getByRole('status').textContent).toBe('Goal 불러오는 중…');
  expect(requests.calls[0].path).toBe('/api/goal/g?project=B'); await reply(0, { ...goal, spec: goal.spec + ' theora://design/4?project=Alpha' });
  expect(screen.getByRole('heading', { name: 'G-3 | Goal title' })).not.toBeNull();
  expect(screen.getByText('Summary')).not.toBeNull(); expect(screen.getByText('Goal spec')).not.toBeNull();
  expect(screen.getByText('전체 2 / 완료 1')).not.toBeNull();
  expect(screen.getByRole('link', { name: 'issue #7' }).getAttribute('href')).toBe('https://example.invalid/repo/issues/7');
  await user.click(screen.getByRole('button', { name: '[x] T-2 | Done title' }));
  expect(opened).toEqual([{ project: 'B', goal: 'g', id: 'done' }]);
  expect(screen.getByRole('link', { name: 'Alpha 대화 4' }).getAttribute('href')).toBe('/design/4?source=A');
  act(() => store.rows({ source: 'B', project: { repo: 'https://example.invalid/repo', name: 'Beta', prefix: 'BE' } }));
  expect(screen.getByRole('heading', { name: 'BE-3 | Goal title' })).not.toBeNull();
  change({ active: false }); change({ active: true }); expect(requests.calls).toHaveLength(1);
});
it('recovers an initial failed read on reselection, and keeps old values plus the error and last confirmed time after a failed refresh', async () => {
  const { reply, requests, change, store } = fixture(); await reply(0, { error: 'offline' }, 500);
  expect(screen.getByRole('alert').textContent).toContain('offline');
  change({ active: false }); change({ active: true }); expect(requests.calls).toHaveLength(2); await reply(1);
  edit('keep reason'); reason().focus(); reason().setSelectionRange(1, 4);
  act(() => store.tables({ project: 'B', tables: ['goals'] }));
  expect(screen.getByText('새로고침 중')).not.toBeNull(); expect(screen.getByText('Summary')).not.toBeNull();
  await reply(2, { error: 'failed refresh' }, 500);
  expect(screen.getByText('Summary')).not.toBeNull(); expect(screen.getByRole('alert').textContent).toContain('failed refresh');
  expect(screen.getByText(/마지막 확인/)).not.toBeNull(); expect(reason().value).toBe('keep reason');
  expect(reason().selectionStart).toBe(1); expect(document.activeElement).toBe(reason());
});
it.each(['close', 'revert'] as const)('confirms %s target and impact; cancel changes neither drafts nor requests; duplicate confirmation sends only one POST', async action => {
  const { reply, requests, user, store } = fixture();
  await reply(0); edit('reason draft');
  if (action === 'revert') act(() => store.rows({ source: 'B', goals: [{ ...goal, status: 'closed' }] }));
  const label = action === 'close' ? 'Goal 닫기' : 'Goal 되돌리기';
  const trigger = screen.getByRole('button', { name: label });
  let dialog = await open(user, label);
  expect(dialog.textContent).toContain('B · G-3 | Goal title');
  expect(dialog.textContent).toContain(action === 'close' ? 'Task title → 닫힘' : '이 Goal의 착륙한 변경을 되돌리는 Goal을 등록하고 시작할까요?');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(reason().value).toBe('reason draft'); expect(requests.calls).toHaveLength(1); expect(document.activeElement).toBe(trigger);
  dialog = await open(user, label);
  const confirm = within(dialog).getByRole('button', { name: label });
  fireEvent.click(confirm); fireEvent.click(confirm);
  expect(requests.calls).toHaveLength(2); expect(requests.calls[1].path).toBe(`/goal/${action}?project=B`);
  expect(Object.fromEntries(new URLSearchParams(String(requests.calls[1].init.body)))).toEqual(action === 'close' ? { goal: 'g', reason: 'reason draft' } : { goal: 'g' });
  await reply(1, { message: 'RV-9\n' });
  expect(requests.calls).toHaveLength(2); expect(reason().value).toBe(action === 'close' ? '' : 'reason draft');
  if (action === 'revert') expect(screen.getByRole('status').textContent).toContain('RV-9');
});
it.each([['close', 400], ['close', 409], ['close', 500], ['revert', 400]] as const)('shows %s write failure %s without losing the reason and lets the user retry explicitly', async (action, status) => {
  const { reply, user, requests, store } = fixture(); await reply(0); edit('keep');
  if (action === 'revert') act(() => store.rows({ source: 'B', goals: [{ ...goal, status: 'closed' }] }));
  const label = action === 'close' ? 'Goal 닫기' : 'Goal 되돌리기';
  const dialog = await open(user, label); await user.click(within(dialog).getByRole('button', { name: label }));
  await reply(1, { error: 'cannot write' }, status);
  expect(reason().value).toBe('keep'); expect(screen.getByRole('alert').textContent).toContain('cannot write');
  const retry = await open(user, label); await user.click(within(retry).getByRole('button', { name: label }));
  expect(requests.calls).toHaveLength(3); await reply(2, { message: 'accepted' }); expect(reason().value).toBe(action === 'close' ? '' : 'keep');
});
it.each(['edited', 'same again'] as const)('does not let close success clear a later reason revision: %s', async mode => {
  const { reply, user, requests } = fixture(); await reply(0); edit('old');
  const dialog = await open(user); await user.click(within(dialog).getByRole('button', { name: 'Goal 닫기' }));
  edit('new'); if (mode === 'same again') edit('old'); await reply(1, { message: 'closed' });
  expect(reason().value).toBe(mode === 'edited' ? 'new' : 'old'); expect(requests.calls).toHaveLength(2);
});
it('preserves source/Goal close drafts and ignores a late success belonging to a previous target', async () => {
  const { reply, user, change, requests } = fixture(); await reply(0); edit('B old');
  const dialog = await open(user); await user.click(within(dialog).getByRole('button', { name: 'Goal 닫기' })); edit('B new');
  change({ target: { project: 'A', id: 'g' } }); await reply(2, { ...goal, project: 'A' }); edit('A draft');
  await reply(1, { message: 'closed' }); expect(reason().value).toBe('A draft');
  change({}); await reply(3); expect(reason().value).toBe('B new'); expect(requests.calls).toHaveLength(4);
});
it('keeps an open confirmation mounted on SSE status change but refuses its now-invalid action', async () => {
  const { reply, store, user, requests } = fixture(); await reply(0); edit('keep');
  const dialog = await open(user); const focused = document.activeElement;
  act(() => store.rows({ source: 'B', goals: [{ id: 'g', title: 'Goal title', status: 'done' }] }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(focused);
  const confirm = within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Goal 닫기' }); expect(confirm.disabled).toBe(true);
  fireEvent.click(confirm); expect(requests.calls).toHaveLength(1);
  await user.click(within(dialog).getByRole('button', { name: '취소' })); expect(reason().value).toBe('keep');
});
it('executes the Goal through the shared command contract once and waits for SSE without a follow-up GET', async () => {
  const { reply, user, requests } = fixture(); await reply(0);
  const trigger = screen.getByRole('button', { name: 'G-3 | Goal title · 전체 시작' }); await user.click(trigger);
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  expect(JSON.parse(String(requests.calls[1].init.body))).toEqual({ project: 'B', scope: 'goal', action: 'start', target: 'g', expected_generation: 1 });
  await reply(1, { project: 'B', accepted: true, generation: 2, control: { available: true, generation: 2 } });
  expect(requests.calls).toHaveLength(2);
});
it.each(['http://example.invalid', 'javascript:bad', 'https://user:pass@example.invalid', 'https://'])('does not turn an unsafe issue repository into a link: %s', async repo => {
  const { reply, container } = fixture(repo); await reply(0, { ...goal, summary: '<script>bad</script> [bad](javascript:bad)', design: '**Design**' });
  expect(screen.queryByRole('link', { name: 'issue #7' })).toBeNull(); expect(screen.getByText('issue #7')).not.toBeNull();
  expect(screen.getByText('Design')).not.toBeNull(); expect(screen.queryByText('Goal spec')).toBeNull();
  expect(container.querySelector('script, a[href^="javascript:"]')).toBeNull();
});
it('shows loading, failures and controls in the language loaded after module import', async () => {
  applyLanguage({ ...language, langCode: 'en', t: (id, ...args) => 'en:' + format(id, ...args) });
  const { reply } = fixture(); expect(screen.getByRole('status').textContent).toBe('en:Goal 불러오는 중…'); await reply(0);
  expect(screen.getByRole('textbox', { name: 'en:Goal 닫기 사유' })).not.toBeNull(); expect(screen.getByText('en:전체 2 / 완료 1')).not.toBeNull();
});
it('chooses Goal detail bulk stop only when all unfinished non-closed Tasks are on and none are stopping', async () => {
  const { reply, store } = fixture();
  const t1: TaskRow = { ...task, id: 't1', seq: 1, execution: { selected: true } };
  const t2: TaskRow = { ...task, id: 't2', seq: 2, execution: { selected: false } };
  const closed: TaskRow = { ...task, id: 't3', seq: 3, closed: true, execution: { selected: false } };
  const done: TaskRow = { ...task, id: 't4', seq: 4, status: 'done', execution: { selected: false } };
  await reply(0, { ...goal, tasks: [t1, t2, closed, done] });
  expect(screen.getByRole('button', { name: 'G-3 | Goal title · 전체 시작' })).not.toBeNull();

  act(() => store.rows({ source: 'B', tasks: [{ ...t2, execution: { active: true } }] }));
  expect(screen.getByRole('button', { name: 'G-3 | Goal title · 전체 일시정지' })).not.toBeNull();

  act(() => store.rows({ source: 'B', tasks: [{ ...t2, execution: { active: true, stopping: true } }] }));
  expect(screen.getByRole('button', { name: 'G-3 | Goal title · 전체 시작' })).not.toBeNull();
});

it('uses /api/projects prefix for Goal tab heading, bulk controls, and confirmation when SSE snapshot omits prefix', async () => {
  const user = userEvent.setup();
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'B', name: 'Beta', prefix: 'WM' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'B', name: 'Beta', prefix: 'WM' }] });
    if (path === '/api/goal/g?project=B') return Response.json(goal);
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.base({ sources: [{ project: 'B', current: true, after: 1, snapshot: { execution: control, project: { name: 'Beta' }, tasks: [task], goals: [] } }] });
  store.setVisible(true);
  render(<ConsoleDataProvider store={store}><HeaderServices><ShellServices>
    <GoalTab target={target} selected={{ ...task }} onOpenTask={() => {}} />
  </ShellServices></HeaderServices></ConsoleDataProvider>);
  expect(await screen.findByRole('heading', { name: 'WM-3 | Goal title' })).not.toBeNull();
  expect(screen.getByRole('button', { name: 'WM-3 | Goal title · 전체 시작' })).not.toBeNull();
  const dialog = await open(user, 'Goal 닫기');
  expect(dialog.textContent).toContain('B · WM-3 | Goal title');
});
