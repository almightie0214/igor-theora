import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { ToastProvider } from '../../../parts/surfaces';
import { DraftReader } from './DraftReader';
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
