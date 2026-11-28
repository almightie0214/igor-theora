import { expect, it } from 'vitest';
import { comparisonPlan, suggestedTitle } from './plan';
import { newArm } from './types';

it.each([
  { titles: [], want: '비교 01-02 #1' },
  { titles: ['비교 01-02 #1', '비교 01-02 #2', '비교 01-02 #4'], want: '비교 01-02 #3' },
  { titles: ['비교 01-01 #1', 'other'], want: '비교 01-02 #1' },
])('suggests an unused local-date comparison title: $want', ({ titles, want }) => {
  expect(suggestedTitle(titles, new Date(2026, 0, 2))).toBe(want);
});

it('validates comparison title length and line breaks without language restriction', () => {
  const arms = [
    { ...newArm(1, 'a'), implementer: { provider: 'codex' as const, model: 'm' } },
    { ...newArm(2, 'b'), implementer: { provider: 'claude' as const, model: 'n' } },
  ];
  const grader = { provider: 'xai' as const, model: 'g' };
  expect(comparisonPlan('  Model A/B 비교 #1 🚀  ', grader, arms, ['G-1/T-1']).title).toBe('Model A/B 비교 #1 🚀');
  expect(() => comparisonPlan('   ', grader, arms, ['G-1/T-1'])).toThrow();
  expect(() => comparisonPlan('line1\nline2', grader, arms, ['G-1/T-1'])).toThrow();
  expect(() => comparisonPlan('가'.repeat(41), grader, arms, ['G-1/T-1'])).toThrow();
});
