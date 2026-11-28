import { render, screen } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { ProjectPanel } from './ProjectPanel';
import type { ProjectView } from './model';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

it('shows Goal titles without duplicating goal.id in issue warnings or falling back to goal.id for empty summaries', () => {
  const store = new ConsoleStore(new ApiClient(async () => Response.json({ goals: [] })));
  const project: ProjectView = {
    id: 'A',
    name: 'Alpha',
    prefix: 'AL',
    path: '/work/alpha',
    branch: 'main',
    snapshot: {
      project: { id: 'A', name: 'Alpha', repo: 'https://github.com/org/repo' },
      goals: [
        {
          id: 'english-slug-one',
          seq: 1,
          title: '첫 번째 목표',
          summary: '',
          status: 'done',
          done: 2,
          total: 2,
          issue: 42,
          issue_close_failed: 42,
        },
        {
          id: 'english-slug-two',
          seq: 2,
          title: '두 번째 목표',
          summary: '실제 요약 문장',
          status: 'open',
          done: 1,
          total: 3,
        },
      ],
    },
  };

  const { container } = render(
    <ConsoleDataProvider store={store}>
      <ProjectPanel project={project} />
    </ConsoleDataProvider>,
  );

  expect(screen.getByRole('link', { name: 'AL-1 | 첫 번째 목표' })).toBeTruthy();
  expect(screen.getByText('⚠️ AL-1 | 첫 번째 목표: main 병합됨, issue #42을 닫지 못함 — 직접 닫아 주세요')).toBeTruthy();
  expect(screen.getByRole('button', { name: '실제 요약 문장' })).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'english-slug-one' })).toBeNull();
  expect(container.textContent).not.toContain('english-slug-one');
  expect(container.textContent).not.toContain('english-slug-two');
});
