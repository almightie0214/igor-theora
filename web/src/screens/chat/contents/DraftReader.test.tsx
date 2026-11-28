import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { ToastProvider } from '../../../parts/surfaces';
import { DraftReader, DraftReaderDialog } from './DraftReader';
import type { ContentsDraft } from './types';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

const draftOne: ContentsDraft = {
  id: 'one',
  title: '첫 초안',
  revision: 2,
  ready: false,
  body: {
    summary: '첫 요약',
    design: '첫 설계 본문',
    tasks: [
      { id: 't-b', title: '둘째 작업', deps: ['t-a'], touches: ['web/b.ts'], spec: '둘째 명세 본문' },
      { id: 't-a', title: '첫째 작업', deps: [], touches: ['web/a.ts'], spec: '첫째 명세 본문' },
    ],
  },
};

const draftTwo: ContentsDraft = {
  id: 'two',
  title: '둘째 초안',
  revision: 3,
  ready: true,
  body: {
    summary: '둘째 요약',
    design: '둘째 설계 본문',
    tasks: [{ id: 'only', title: '단일 작업', deps: [], touches: ['web/only.ts'] }],
  },
};

it('filters active drafts, switches drafts and Design/Task/JSON tabs, sorts design-tasks table, and copies draft JSON', async () => {
  const user = userEvent.setup();
  let copied = '';
  let failCopy = false;
  const writeText = async (text: string) => {
    if (failCopy) throw new Error('clipboard blocked');
    copied = text;
  };

  const view = render(
    <ToastProvider>
      <DraftReader drafts={[draftOne, draftTwo]} project="B" writeText={writeText} />
    </ToastProvider>,
  );

  // Starts on first draft Design tab.
  expect(screen.getByText('초안 r2')).toBeTruthy();
  expect(screen.getByText('첫 설계 본문')).toBeTruthy();

  // Switch to second draft and copy its JSON.
  await user.click(screen.getByRole('button', { name: 'two · 둘째 초안' }));
  expect(screen.getByText('초안 r3')).toBeTruthy();
  expect(screen.getByText('둘째 설계 본문')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '초안 JSON 복사' }));
  expect(JSON.parse(copied)).toEqual(draftTwo.body);
  expect(screen.getByRole('region', { name: '알림' }).textContent).toContain('복사됨');

  // When draft two becomes registered and not ready, it leaves the active list and falls back to draft one.
  view.rerender(
    <ToastProvider>
      <DraftReader drafts={[draftOne, { ...draftTwo, goal_id: 'g-two', ready: false }]} project="B" writeText={writeText} />
    </ToastProvider>,
  );
  expect(screen.queryByRole('button', { name: /둘째 초안/ })).toBeNull();
  expect(screen.getByText('첫 설계 본문')).toBeTruthy();

  // Switch to Task tab: DataTable renders id/제목/deps/touches and sorts; spec disclosures expand.
  await user.click(screen.getByRole('tab', { name: 'Task' }));
  const taskTable = screen.getByRole('grid', { name: '설계 초안 Task' });
  expect(within(taskTable).getByText('t-b')).toBeTruthy();
  expect(within(taskTable).getByText('web/a.ts')).toBeTruthy();
  await user.click(within(taskTable).getByRole('button', { name: 'id' }));
  const rows = within(taskTable).getAllByRole('row').slice(1);
  expect(rows[0].textContent).toContain('t-a');
  expect(screen.getByText('첫째 명세 본문')).toBeTruthy();

  // Switch to JSON tab and check formatted source box.
  await user.click(screen.getByRole('tab', { name: 'JSON' }));
  const jsonTabPanel = screen.getByRole('tabpanel', { name: 'JSON' });
  expect(JSON.parse(jsonTabPanel.querySelector('pre')?.textContent ?? '{}')).toEqual(draftOne.body);

  // Copy failure shows inline error and toast without throwing.
  failCopy = true;
  await user.click(screen.getByRole('button', { name: '초안 JSON 복사' }));
  await waitFor(() => {
    const alerts = screen.getAllByRole('alert');
    expect(alerts.length).toBeGreaterThanOrEqual(1);
    expect(alerts.every(node => node.textContent?.includes('본문을 복사하지 못했습니다 · clipboard blocked'))).toBe(true);
  });
});

it('preserves selected draft, tab, expanded task specs, and scroll across dialog close/reopen and isolates by project/chat/draft', async () => {
  const user = userEvent.setup();
  const draftTwoWithSpec: ContentsDraft = {
    ...draftTwo,
    body: {
      ...draftTwo.body,
      tasks: [{ id: 'only', title: '단일 작업', deps: [], touches: ['web/only.ts'], spec: '단일 명세 본문' }],
    },
  };
  const ui = (project: string, chatId: number) => (
    <ToastProvider>
      <DraftReaderDialog drafts={[draftOne, draftTwoWithSpec]} project={project} chatId={chatId} />
    </ToastProvider>
  );

  const view = render(ui('B', 7));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  let dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });

  await user.click(within(dialog).getByRole('button', { name: 'two · 둘째 초안' }));
  await user.click(within(dialog).getByRole('tab', { name: 'Task' }));
  const summary = within(dialog).getByText('only · 단일 작업');
  await user.click(summary);
  expect((summary.closest('details') as HTMLDetailsElement).open).toBe(true);
  const body = dialog.querySelector('.surface-dialog-body') as HTMLElement;
  body.scrollTop = 135;

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Reopening restores the exact draft, tab, disclosure state, and scroll offset.
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'two · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');
  expect((within(dialog).getByText('only · 단일 작업').closest('details') as HTMLDetailsElement).open).toBe(true);
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(135);

  // JSON tab preserves both modal body scroll and inner SourceBox scroll across close/reopen.
  await user.click(within(dialog).getByRole('tab', { name: 'JSON' }));
  const jsonBody = dialog.querySelector('.surface-dialog-body') as HTMLElement;
  const sourceBox = dialog.querySelector('.surface-source-box') as HTMLElement;
  jsonBody.scrollTop = 44;
  sourceBox.scrollTop = 72;
  sourceBox.scrollLeft = 18;
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true');
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(44);
  expect((dialog.querySelector('.surface-source-box') as HTMLElement).scrollTop).toBe(72);
  expect((dialog.querySelector('.surface-source-box') as HTMLElement).scrollLeft).toBe(18);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Switching to a different chat or project does not inherit the first chat's reading state.
  view.rerender(ui('C', 7));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'one · 첫 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: '설계' }).getAttribute('aria-selected')).toBe('true');
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(0);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Returning to the original project and chat restores its saved reading state.
  view.rerender(ui('B', 7));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'two · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true');
  expect((dialog.querySelector('.surface-source-box') as HTMLElement).scrollTop).toBe(72);
});

it('displays 1-based #n labels, numeric sort, and disclosure state for tasks without id', async () => {
  const user = userEvent.setup();
  const tasks = Array.from({ length: 10 }, (_, idx) => ({
    title: `작업 ${idx + 1}`,
    deps: idx === 0 ? [] : [String(idx)],
    touches: [`core/file-${idx + 1}.go`],
    spec: `명세 ${idx + 1}`,
  }));
  const idlessDraft: ContentsDraft = {
    id: 'D-1',
    title: '번호 초안',
    revision: 1,
    ready: true,
    body: { summary: '요약', design: '설계 본문', tasks },
  };
  render(
    <ToastProvider>
      <DraftReaderDialog drafts={[idlessDraft]} project="B" chatId={11} />
    </ToastProvider>,
  );

  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  let dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  await user.click(within(dialog).getByRole('tab', { name: 'Task' }));
  const taskTable = within(dialog).getByRole('grid', { name: '설계 초안 Task' });
  const initialRows = within(taskTable).getAllByRole('row').slice(1);
  expect(initialRows).toHaveLength(10);
  expect(initialRows[0].textContent).toContain('#1');
  expect(initialRows[9].textContent).toContain('#10');

  // Sort by id ascending (#1, #2, ..., #10) and descending (#10, ..., #1) numerically, not lexically.
  const idHeader = within(taskTable).getByRole('button', { name: 'id' });
  await user.click(idHeader);
  const ascRows = within(taskTable).getAllByRole('row').slice(1);
  expect(ascRows[1].textContent).toContain('#2');
  expect(ascRows[9].textContent).toContain('#10');
  await user.click(idHeader);
  const descRows = within(taskTable).getAllByRole('row').slice(1);
  expect(descRows[0].textContent).toContain('#10');
  expect(descRows[9].textContent).toContain('#1');

  // Disclosure uses #1 · title and survives close/reopen.
  const specSummary = within(dialog).getByText('#1 · 작업 1');
  await user.click(specSummary);
  expect((specSummary.closest('details') as HTMLDetailsElement).open).toBe(true);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect((within(dialog).getByText('#1 · 작업 1').closest('details') as HTMLDetailsElement).open).toBe(true);
});
