import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore, useDataSelector } from '../../data';
import { Requests } from '../../data/test-helpers';
import { TaskCompose } from './TaskCompose';
import type { TaskRow } from './useTaskDetail';

const language = { langCode, languages, t };
afterEach(() => applyLanguage(language));
const task: TaskRow = { project: 'B', goal: 'g', id: 't', title: 'Task', status: 'paused', human_questions: [], pending_inputs: [] };
const question = { seq: 42, run: 1, summary: 'Choose <path>\nsecond', instruction: 'Instruction', reason: 'Permission', at: '', chat: 7 };
function Host({ target }: { target: TaskRow }) {
  const current = useDataSelector(state => state.sources[target.project]?.tasks?.find(row => row.goal === target.goal && row.id === target.id));
  return <TaskCompose task={current as TaskRow ?? target} />;
}
function fixture(initial: TaskRow = task) {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.base({ sources: [{ project: initial.project, after: 1, snapshot: { tasks: [initial] } }] });
  const tree = (target: TaskRow) => <ConsoleDataProvider store={store}><Host target={target} /></ConsoleDataProvider>;
  const rendered = render(tree(initial));
  const reply = async (index = 0, status = 200) => { await act(async () => requests.calls[index].reply(status === 200 ? { message: 'ok' } : { error: 'refused' }, status)); };
  return { ...rendered, requests, store, reply, user: userEvent.setup(), change: (target: TaskRow) => rendered.rerender(tree(target)) };
}
const field = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
const edit = (value: string) => fireEvent.change(field(), { target: { value } });
it('shows full questions and posted Goal chat links without creating a conversation; sends one explicit-source answer', async () => {
  const { requests, user, reply } = fixture({ ...task, human_questions: [question, { ...question, seq: 43, chat: undefined, summary: 'Not yet posted' }] });
  expect(screen.getByText('Choose <path> second', { exact: false })).not.toBeNull();
  expect(screen.getAllByRole('link', { name: 'Goal 대화' })).toHaveLength(1);
  expect(screen.getByRole('link').getAttribute('href')).toBe('/design/7?source=B');
  expect(requests.calls).toHaveLength(0);
  edit('answer'); fireEvent.keyDown(screen.getByRole('link'), { key: 'Enter', ctrlKey: true });
  expect(requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '답변' }));
  await user.click(screen.getByRole('button', { name: '답변' }));
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].path).toBe('/task/tell?project=B');
  expect(Object.fromEntries(new URLSearchParams(String(requests.calls[0].init.body)))).toEqual({ task: 'g/t', text: 'answer' });
  await reply(); expect(field().value).toBe(''); expect(requests.calls).toHaveLength(1);
});
it.each([400, 409, 500])('keeps edits and displays a persistent field error after %s; retry uses the current draft', async status => {
  const { user, reply, requests } = fixture({ ...task, status: 'blocked', blocked_reason: 'Block reason' });
  expect(screen.getByText('막힘에 대한 지시')).not.toBeNull(); expect(screen.getByText('Block reason')).not.toBeNull();
  edit('original'); await user.click(screen.getByRole('button', { name: '지시' }));
  edit('later'); await reply(0, status);
  expect(field().value).toBe('later'); expect(field().getAttribute('aria-invalid')).toBe('true'); expect(screen.getByText('refused')).not.toBeNull();
  await user.click(screen.getByRole('button', { name: '지시' }));
  expect(new URLSearchParams(String(requests.calls[1].init.body)).get('text')).toBe('later');
  await reply(1); expect(field().value).toBe(''); expect(screen.queryByText('refused')).toBeNull(); expect(requests.calls).toHaveLength(2);
});
it.each(['unchanged', 'edited', 'same again'] as const)('clears only the submitted revision after late success: %s', async mode => {
  const { user, reply } = fixture(); edit('original'); await user.click(screen.getByRole('button', { name: '지시' }));
  if (mode !== 'unchanged') edit('new');
  if (mode === 'same again') edit('original');
  await reply(); expect(field().value).toBe(mode === 'unchanged' ? '' : mode === 'edited' ? 'new' : 'original');
});
it.each(['ctrlKey', 'metaKey'] as const)('uses %s+Enter, leaves Enter alone and protects IME and duplicate submission', async modifier => {
  const { requests, reply } = fixture();
  edit(' \n '); expect(screen.getByRole<HTMLButtonElement>('button', { name: '지시' }).disabled).toBe(true);
  fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true }); expect(requests.calls).toHaveLength(0);
  edit('instruction');
  fireEvent.keyDown(field(), { key: 'Enter' }); expect(requests.calls).toHaveLength(0);
  fireEvent.compositionStart(field()); fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true });
  fireEvent.compositionEnd(field()); fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true, isComposing: true });
  fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true, keyCode: 229 }); expect(requests.calls).toHaveLength(0);
  fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true }); fireEvent.keyDown(field(), { key: 'Enter', [modifier]: true });
  expect(requests.calls).toHaveLength(1); await reply();
});
it('preserves Task/source drafts, cursor, focus and request ownership through switches and actual SSE rows', async () => {
  const { change, store, requests, reply, user } = fixture();
  edit('B original'); await user.click(screen.getByRole('button', { name: '지시' }));
  edit('B newer'); field().focus(); field().setSelectionRange(1, 4, 'backward'); const original = field();
  act(() => store.rows({ source: 'B', tasks: [{ ...task, human_questions: [question], status: 'running' }] }));
  expect(screen.getByRole('button', { name: '답변' })).not.toBeNull();
  expect(screen.getByRole('link', { name: 'Goal 대화' })).not.toBeNull();
  expect(field()).toBe(original); expect(document.activeElement).toBe(original); expect(field().selectionStart).toBe(1); expect(field().selectionEnd).toBe(4);
  change({ ...task, project: 'A' }); expect(field().value).toBe(''); edit('A draft');
  change({ ...task, id: 'other' }); expect(field().value).toBe(''); edit('other draft');
  await reply(); expect(field().value).toBe('other draft');
  change(task); expect(field().value).toBe('B newer'); expect(field().selectionStart).toBe(1); expect(field().selectionEnd).toBe(4);
  expect(field().selectionDirection).toBe('backward'); expect(document.activeElement).toBe(field());
  change({ ...task, project: 'A' }); expect(field().value).toBe('A draft'); expect(requests.calls).toHaveLength(1);
});
it.each([{ status: 'done' }, { status: 'blocked', blocked_reason: 'closed: reason' }, { closed: true }, { status: 'closed' }] as const)(
  'keeps a draft readable but does not send for an ended Task: %j', async ended => {
    const { store, requests, user } = fixture(); edit('retain');
    act(() => store.rows({ source: 'B', tasks: [{ ...task, ...ended }] }));
    expect(field().value).toBe('retain'); expect(screen.queryByRole('button', { name: '지시' })).toBeNull();
    fireEvent.keyDown(field(), { key: 'Enter', ctrlKey: true }); expect(requests.calls).toHaveLength(0);
    await user.type(field(), ' more'); expect(field().value).toContain('more');
  });
it('renders the composer in a non-Korean language loaded after module import', () => {
  applyLanguage({ ...language, langCode: 'en', t: id => 'en:' + id });
  fixture({ ...task, human_questions: [question] });
  expect(screen.getByRole('textbox', { name: 'en:답변 · 지시' })).not.toBeNull();
  expect(screen.getByRole('button', { name: 'en:답변' })).not.toBeNull(); expect(screen.getByRole('link', { name: 'en:Goal 대화' })).not.toBeNull();
});
