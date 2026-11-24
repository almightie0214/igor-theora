import { expect, it } from 'vitest';
import { applyLanguage } from '../app/language';
import { executionName, processText, progress, roleName, runHeading, runMeta, runRole, stageName, statusName } from './names';

it('labels execution, roles and stages without confusing ready with active or closed with done', () => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  for (const [input, expected] of [['ready', '대기'], ['running', '실행 중'], ['closed', '닫힘'], ['succeeded', '완료'], ['unknown', 'unknown']]) {
    expect(statusName(input)).toBe(expected);
  }
  expect(roleName('advisor')).toBe('검토자'); expect(roleName('librarian')).toBe('사서');
  expect(stageName('capture')).toBe('후보 기록'); expect(stageName('gate')).toBe('Gate');
  expect(executionName('waiting')).toBe('실행 대기'); expect(executionName('active')).toBe('실행 중');
  expect(progress(7, 3)).toBe('전체 7 / 완료 3'); expect(processText(null, null)).toBe('시도 — · 검토 0회차');
  expect(runRole('merge')).toBe('조율자');
});

it.each([
  ['run 42 g/t/a3/review-r2 [succeeded] · model', 'run 42 g/t · 검토 · 시도 3 · 검토 2회차 [완료] · model', { role: '검토자', attempt: 3, round: '2회차', extra: ' · model' }],
  ['병합 tree gate · run 8 [running]', '병합 tree gate · run 8 [실행 중]', { role: 'Gate', attempt: 0, round: '', extra: '' }],
  ['run 9 g/t/a1/curate [running]', 'run 9 g/t · 정리 · 시도 1 · 검토 0회차 [실행 중]', { role: '회고자', attempt: 1, round: '', extra: '' }],
  ['raw header', 'raw header', { role: 'raw header', attempt: 0, round: '', extra: '' }],
])('keeps run identity and original metadata in %s', (input, heading, meta) => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  expect(runHeading(input)).toBe(heading); expect(runMeta(input)).toEqual(meta);
});
