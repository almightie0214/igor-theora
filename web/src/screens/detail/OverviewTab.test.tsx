import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import { ShellServices } from '../../shell/ShellServices';
import { noticePath } from '../inbox/model';
import type { InboxRow } from '../inbox/model';
import { applyDetailLanguage, createDetailDataFixture, makeTaskDetail, mountTaskDetail } from './detail-test-fixture';
import { OverviewTab } from './OverviewTab';
import type { OverviewTask } from './OverviewTab';
import type { TaskTarget } from './types';

const language = { langCode, languages, t };
const format = (id: string, ...args: unknown[]) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));
afterEach(() => applyLanguage(language));
const task: OverviewTask = {
  project: 'B', goal: 'g', id: 't', title: 'Task title', status: 'ready', human_questions: [], pending_inputs: [],
  goal_title: 'Goal title', spec: '**Task spec** [unsafe](javascript:bad) <script>bad</script>',
  attempt: 2, round: 3, touches: ['file.go'], merged_commit: 'abcdef', before: ['before', 'other/t', 'missing'], after: ['after'],
  related: [
    { project: '', goal: 'g', id: 'before', seq: 8, title: 'Before', status: 'done' },
    { project: '', goal: 'other', id: 't', seq: 9, title: 'Cross Goal', status: 'pending' },
    { project: '', goal: 'g', id: 'after', seq: 10, title: 'After', status: 'pending' },
  ], execution: { selected: false }, execution_before: [{ project: '', goal: 'other', id: 't', title: 'Transitive', status: 'ready' }],
  runs: [
    { id: 1200, attempt: 12, round: 12, stage: 'goal_review', status: 'running', failure: '', uncached: 1200, output: 1200 },
    { id: 900, attempt: 9, round: 9, stage: 'implement', status: 'failed', failure: 'failure details', uncached: 900, output: 900 },
  ],
};
function fixture(value = task) {
  const requests = new Requests(), opened: TaskTarget[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  store.base({ sources: ['A', 'B'].map(project => ({ project, after: 1, snapshot: { project: { name: project === 'A' ? 'Alpha' : 'Beta' } } })) });
  const tree = (next: OverviewTask) => <ConsoleDataProvider store={store}><ShellServices><OverviewTab task={next} onOpenTask={ref => opened.push(ref)} now={0} /></ShellServices></ConsoleDataProvider>;
  const rendered = render(tree(value));
  return { ...rendered, requests, opened, update: (next: OverviewTask) => rendered.rerender(tree(next)), user: userEvent.setup() };
}
it('renders brief fallback, relationships, start scope, process and full commit, forwarding navigation only to its parent', async () => {
  applyLanguage({ ...language, t: format });
  const { opened, requests, user } = fixture({ ...task, goal_summary: 'Summary fallback' });
  const overview = screen.getByRole('grid', { name: 'Task 개요' });
  expect(overview.textContent).toContain('Summary fallback');
  expect(overview.textContent).toContain('spec 원문 참고');
  expect(overview.textContent).toContain('시도 2 · 검토 3회차');
  expect(overview.textContent).toContain('theora/g/t/a2'); expect(overview.textContent).toContain('abcdef');
  expect(overview.textContent).toContain('file.go'); expect(overview.textContent).toContain('missing');
  expect(screen.getByText('시작 범위')).not.toBeNull();
  for (const label of ['T-8 | Before', 'T-9 | Cross Goal', 'T-10 | After', 'Transitive']) await user.click(screen.getByRole('button', { name: label }));
  expect(opened).toEqual([
    { project: 'B', goal: 'g', id: 'before' }, { project: 'B', goal: 'other', id: 't' },
    { project: 'B', goal: 'g', id: 'after' }, { project: 'B', goal: 'other', id: 't' },
  ]);
  expect(requests.calls).toHaveLength(0);
});
it('uses the Goal title fallback and handles an absent run and unfinished predecessor without inventing values', () => {
  fixture({ ...task, runs: [], execution_before: [], before: [], after: [], attempt: undefined });
  const overview = screen.getByRole('grid', { name: 'Task 개요' });
  expect(overview.textContent).toContain('Goal title'); expect(overview.textContent).toContain('run 없음');
  expect(screen.getByText('미완료 선행 없음')).not.toBeNull();
  expect(screen.getByRole('grid', { name: 'run 이력' }).textContent).toContain('run 없음');
});
it('renders safe Markdown, preserves the spec expansion and its focused link through data updates', async () => {
  const hostile = '<script>bad</script> " onmouseover="bad [unsafe](javascript:bad)';
  const { container, update, user } = fixture({ ...task, brief: { why: hostile, what: '**Explicit**', how: 'theora://design/3 theora://goal/G-9' }, spec: task.spec + ' theora://design/4?project=Alpha' });
  expect(screen.getByText('Explicit')).not.toBeNull();
  expect(screen.getByRole('link', { name: '대화 {0}' }).getAttribute('href')).toBe('/design/3?source=B');
  await user.click(screen.getByRole('link', { name: 'Goal G-9' }));
  expect(location.pathname).toBe('/goal/G-9');
  expect(new URLSearchParams(location.search).get('source')).toBe('B');
  const summary = screen.getByText('완료 조건 · 변경 허용 경로 · spec 원문');
  await user.click(summary);
  const details = summary.closest('details')!;
  expect(details.open).toBe(true); expect(details.textContent).toContain('Task spec');
  expect(within(details).getByRole('link').getAttribute('href')).toBe('/design/4?source=A');
  summary.focus(); update({ ...task, round: 4, spec: 'Updated spec' });
  expect(summary.closest('details')).toBe(details); expect(details.open).toBe(true); expect(document.activeElement).toBe(summary);
  expect(details.textContent).toContain('Updated spec');
  expect(container.querySelector('script, [onmouseover], a[href^="javascript:"]')).toBeNull();
  const failure = screen.getByText('failure details', { selector: 'summary' }); await user.click(failure);
  expect(failure.closest('details')?.open).toBe(true);
  expect(failure.closest('details')?.querySelector('pre')?.textContent).toBe('failure details');
});
it('renders run headers and values in the language loaded after module import, and sorts raw numbers', async () => {
  applyLanguage({ ...language, langCode: 'en', t: (id, ...args) => 'en:' + format(id, ...args) });
  const { user } = fixture();
  const runs = screen.getByRole('grid', { name: 'en:run 이력' });
  expect(within(runs).getByRole('columnheader', { name: /en:시도/ })).not.toBeNull();
  expect(within(runs).getByText('en:구현')).not.toBeNull();
  expect(within(runs).getByText('en:실행 중')).not.toBeNull();
  await user.click(within(runs).getByRole('button', { name: 'en:비캐시 입력' }));
  expect(within(runs).getAllByRole('row').slice(1).map(row => row.textContent?.slice(0, 3))).toEqual(['900', '120']);
});

it('strips old decision query on inbox A/B and overview related links, keeps remembered tab, and performs no decision detail read', async () => {
  applyDetailLanguage('ko');
  const data = createDetailDataFixture({
    tasks: {
      'A/G-1/T-1': makeTaskDetail('A', 'G-1', 'T-1', {
        title: 'Task T',
        before: ['T-2'],
        related: [{ project: 'A', goal: 'G-1', id: 'T-2', seq: 2, title: 'Related U', status: 'done' }],
      }),
      'A/G-1/T-2': makeTaskDetail('A', 'G-1', 'T-2', { title: 'Related U' }),
      'B/G-1/T-2': makeTaskDetail('B', 'G-1', 'T-2', { title: 'Foreign U' }),
    },
  });
  const decisionReads = () => data.calls.filter(call => call.path.startsWith('/api/decision'));
  const { user, navigate } = mountTaskDetail(data, { path: '/task/G-1/T-2?source=A&from=tasks' });
  await screen.findByText('Related U');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');

  // Open another Task with an explicit decision entry, then switch to Overview and follow related link to A/G-1/T-2.
  await navigate('/task/G-1/T-1?source=A&from=decisions&decision=51');
  await screen.findByText('Task T');
  expect(screen.getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');
  const readsBefore = decisionReads().length;

  await user.click(screen.getByRole('tab', { name: '개요' }));
  await user.click(screen.getByRole('button', { name: 'T-2 | Related U' }));
  await screen.findByText('Related U');
  expect(new URLSearchParams(location.search).has('decision')).toBe(false);
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  expect(decisionReads()).toHaveLength(readsBefore);

  // Opening A and B Tasks via inbox noticePath while a decision query is active also strips decision and skips decision reads.
  const inboxNotice = (project: 'A' | 'B'): InboxRow => ({
    key: `blocked-${project}`, kind: 'blocked', project, projectName: project, identity: `${project}:blocked`,
    label: `${project} blocked`, goal: 'G-1', task: 'T-2',
  });
  for (const [project, expectedTitle, expectedTab] of [['A', 'Related U', '개요'], ['B', 'Foreign U', '로그']] as const) {
    await navigate('/task/G-1/T-1?source=A&from=decisions&decision=51');
    const readsAtDecision = decisionReads().length;
    const href = noticePath(inboxNotice(project))!;
    expect(new URLSearchParams(href.split('?')[1]).has('decision')).toBe(false);
    await navigate(href);
    await screen.findByText(expectedTitle);
    expect(new URLSearchParams(location.search).has('decision')).toBe(false);
    expect(screen.getByRole('tab', { name: expectedTab }).getAttribute('aria-selected')).toBe('true');
    expect(decisionReads()).toHaveLength(readsAtDecision);
  }
});
