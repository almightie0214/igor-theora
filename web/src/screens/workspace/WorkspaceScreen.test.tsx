import { act, render, screen, waitFor, within } from '@testing-library/react';
import { CurrentProjectContext } from '../../app/navigation';
import { WorkspaceScreen } from './WorkspaceScreen';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { head, screenFixture, task } from './screen-fixture';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/?project=A'); window.innerWidth = 1440; });
const progress = () => screen.getByRole('region', { name: 'Goal 진행' });

it.each(['?source=B', '?project=A&source=B', '?project=B&source=A'])('keeps explicit source apart from the list filter in the real workspace: %s', async query => {
  history.replaceState({}, '', `/design/8${query}`);
  const f = screenFixture(); f.mount();
  const project = query.endsWith('source=A') ? 'A' : 'B';
  await screen.findByRole('heading', { name: `${project} conversation` });
  await waitFor(() => expect(within(progress()).getByRole('heading', { name: `${project} g` })).toBeTruthy());
  expect(f.calls.filter(call => call.path.startsWith('/api/design/')).map(call => call.path)).toEqual([`/api/design/8?project=${project}`]);
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/')).map(call => call.path)).toEqual([`/api/goal/g?project=${project}`]);
  expect(location.search).toBe(query);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  if (query.includes('project=A')) expect(within(list).queryByRole('button', { name: /B g/ })).toBeNull();
  expect(f.writes.calls).toHaveLength(0);
});

it.each(['/goal/g', '/design/8'])('waits for the startup source before any detail demand on %s', async path => {
  history.replaceState({}, '', path); const f = screenFixture();
  const view = (project: string) => <CurrentProjectContext value={project}><WorkspaceScreen /></CurrentProjectContext>;
  const mounted = render(view(''), { wrapper: f.SummaryWrapper });
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/design')).toBe(true));
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/') || call.path.startsWith('/api/design/'))).toHaveLength(0);
  mounted.rerender(view('A'));
  await screen.findByRole('button', { name: 'A g t' });
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/')).map(call => call.path)).toEqual(['/api/goal/g?project=A']);
  await screen.findByRole('heading', { name: 'A conversation' });
  expect(f.calls.filter(call => call.path.startsWith('/api/design/')).map(call => call.path)).toEqual(['/api/design/8?project=A']);
});

it('defaults to the first displayed Goal, preserves selection through rows and restores the last Goal', async () => {
  const f = screenFixture();
  f.seed('A', { goals: [head(), head('h')], tasks: [task(), { ...task('v', 'h'), human_questions: [{ seq: 9, summary: 'Question', instruction: '', reason: '', run: 1, at: '' }] }] });
  f.mount(); await screen.findByRole('heading', { name: 'A h' });
  expect(f.calls.some(call => call.path.startsWith('/api/goal/g'))).toBe(false);
  const listOpener = within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('button', { name: /A h/ });
  listOpener.focus();
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task('v', 'h'), human_questions: [] }] }));
  expect(document.activeElement).toBe(listOpener);
  expect(within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('button', { name: /A h/ })).toBe(listOpener);
  expect(within(progress()).getByRole('heading', { name: 'A h' })).toBeTruthy();
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  await userEvent.setup().click(within(list).getByRole('button', { name: /A g/ }));
  await screen.findByRole('heading', { name: 'A g' });
  act(() => { history.pushState({}, '', '/?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(within(progress()).getByRole('heading', { name: 'A g' })).toBeTruthy();
});

it('keeps only one log demand, cancels the old Goal and hidden reads, and preserves rows-era draft, focus and scroll', async () => {
  const f = screenFixture(); f.mount(); const user = userEvent.setup();
  const first = await screen.findByRole('button', { name: 'A g t' });
  await user.click(first); expect(f.logs.calls).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: 'A g u' }));
  expect(f.logs.calls[0].init.signal?.aborted).toBe(true); expect(f.logs.calls).toHaveLength(2);
  expect(first.getAttribute('aria-expanded')).toBe('false');
  const recent = screen.getByRole('region', { name: '최근 로그' });
  recent.scrollTop = 70; progress().scrollTop = 110;
  await user.click(within(recent.parentElement!).getByText('지시 보내기', { selector: 'summary' }));
  const input = screen.getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(input, 'Keep this'); input.setSelectionRange(2, 5);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task('u'), title: 'Updated Task', stage: 'review' }] }));
  expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(input);
  expect(input.value).toBe('Keep this'); expect(document.activeElement).toBe(input);
  expect([input.selectionStart, input.selectionEnd]).toEqual([2, 5]);
  expect(recent.scrollTop).toBe(70); expect(progress().scrollTop).toBe(110); expect(f.logs.calls).toHaveLength(2);
  await user.click(within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('button', { name: /A h/ }));
  await screen.findByRole('button', { name: 'A h v' });
  expect(f.logs.calls[1].init.signal?.aborted).toBe(true);
  expect(screen.queryByRole('region', { name: '최근 로그' })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'A h v' }));
  expect(f.logs.calls).toHaveLength(3); expect(f.logs.calls[2].path).toContain('/api/log/h/v');
  act(() => { window.innerWidth = 900; window.dispatchEvent(new Event('resize')); });
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(f.logs.calls[2].init.signal?.aborted).toBe(true);
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(screen.getByRole('button', { name: 'A h v' }).getAttribute('aria-expanded')).toBe('true');
  expect(f.logs.calls).toHaveLength(4);
  act(() => f.store.setVisible(false)); expect(f.logs.calls[3].init.signal?.aborted).toBe(true);
});

it('replaces an answered question with receipt even when real rows remove human_questions before the linked turn refresh', async () => {
  const f = screenFixture(), question = { seq: 6, summary: 'Choose destination', instruction: 'Keep project', reason: '', run: 1, at: '' };
  f.tasks['A/g'] = [{ ...task(), human_questions: [question] }];
  f.seed('A', { goals: [head()], tasks: f.tasks['A/g'] }); f.mount();
  const card = await screen.findByRole('region', { name: '질문 #6' });
  expect(card.textContent).toContain('Choose destination');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [{ id: 59, kind: 'human_answer', question: 6, at: '' }] }] }));
  expect(screen.getByRole('region', { name: '질문 #6' })).toBe(card);
  expect(card.textContent).toContain('입력 59로 접수'); expect(card.textContent).toContain('Choose destination');
  expect(within(card).queryByRole('button')).toBeNull();
  // Task input delivery can precede the next connected-turn read.
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [] }] }));
  expect(screen.getByRole('region', { name: '질문 #6' })).toBe(card);
  expect(card.textContent).toContain('입력 59로 접수');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [question], pending_inputs: [] }] }));
  expect(within(card).queryByRole('button')).toBeNull();
  expect(card.textContent).toContain('입력 59로 접수');
  f.details.A.turns = [{ id: 3, task_question_seq: 6, task_answer_input: 59, answer: 'Choose destination' }];
  act(() => f.store.tables({ project: 'A', tables: ['task_inputs'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path.startsWith('/api/design/8'))).toHaveLength(2));
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [] }] }));
  await waitFor(() => expect(screen.getByRole('region', { name: '질문 #6' }).textContent).toContain('입력 59로 접수'));
});

it('uses the real phone list, tabs and Back with keyboard focus; widening keeps the current selection', async () => {
  window.innerWidth = 390; const f = screenFixture(); f.mount(); const user = userEvent.setup();
  await screen.findByRole('button', { name: /A g/ });
  expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  const opener = screen.getByRole('button', { name: /A g/ }); opener.focus(); await user.keyboard('{Enter}');
  const area = screen.getByRole('region', { name: '진행' }); expect(document.activeElement).toBe(area);
  const chat = screen.getByRole('tab', { name: '대화' });
  await user.click(chat); expect(screen.getByRole('tabpanel', { name: '대화' })).toBeTruthy();
  await user.keyboard('{ArrowLeft}'); expect(screen.getByRole('tab', { name: '진행' }).getAttribute('aria-selected')).toBe('true');
  await user.click(screen.getByRole('button', { name: '뒤로' })); expect(document.activeElement).toBe(opener);
  await user.click(opener);
  act(() => { window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); });
  expect(screen.queryByRole('tablist')).toBeNull();
  expect(screen.getByRole('region', { name: 'Goal 목록' })).toBeTruthy();
  expect(screen.getByRole('region', { name: 'Goal 진행' })).toBeTruthy();
  expect(screen.getByRole('region', { name: 'Goal 대화' })).toBeTruthy();
});
