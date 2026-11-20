import { expect, it } from 'vitest';
import { failureNews, taskNews, timeline } from './timeline';

it('interleaves Goal completion, question and failure-choice facts at their actual times without turning blocked into failure', () => {
  const tasks = [
    { id: 'done', goal: 'g', seq: 1, title: 'Finished', status: 'done', updated_at: '2026-01-01T00:02:00Z' },
    { id: 'blocked', goal: 'g', seq: 2, title: 'Blocked', status: 'blocked', updated_at: '2026-01-01T00:04:00Z' },
    { id: 'closed', goal: 'g', seq: 3, status: 'blocked', blocked_reason: 'closed: by user', updated_at: '2026-01-01T00:04:00Z' },
    { id: 'question', goal: 'g', seq: 4, human_questions: [{ seq: 9, at: '2026-01-01T00:03:00Z' }] },
    { id: 'foreign-goal', goal: 'h', status: 'done', updated_at: '2026-01-01T00:01:00Z' },
    { id: 'unknown-time', goal: 'g', status: 'done', updated_at: '' },
  ];
  const inbox = [
    { kind: 'failure_choice', key: 'choice:1', goal: 'g', task: 'failed', task_title: 'Failed', text: 'gate failed — retrying', run: 5, at: '2026-01-01T00:04:00Z' },
    { kind: 'failure_choice', key: 'choice:2', goal: 'h', task: 'foreign', text: 'other Goal', run: 6, at: '2026-01-01T00:04:00Z' },
    { kind: 'blocked', goal: 'g', task: 'blocked', text: 'not failure', at: '2026-01-01T00:04:00Z' },
    { kind: 'failure_choice', goal: 'g', task: 'bad-time', text: 'unknown time', run: 7, at: '' },
  ];
  const news = [...taskNews(tasks, 'B & C', 'g'), ...failureNews(inbox, 'B & C', 'g')];
  expect(news.map(item => item.key)).toEqual(['done:done:2026-01-01T00:02:00Z', 'question:9', 'failure:choice:1']);
  expect(news[0].href).toBe('/task/g/done?source=B%20%26%20C');
  expect(news[2].text).toBe('gate failed — retrying');
  const items = timeline([{ id: 1, created_at: '2026-01-01T00:01:00Z' }, { id: 2, created_at: '2026-01-01T00:05:00Z' }], news);
  expect(items.map(item => item.key)).toEqual(['turn:1', `news:${news[0].key}`, 'news:question:9', 'news:failure:choice:1', 'turn:2']);
  expect(taskNews(tasks, 'A')).toEqual([]); expect(failureNews(inbox, 'A')).toEqual([]);
  expect(failureNews([], 'A', 'g')).toEqual([]);
});
