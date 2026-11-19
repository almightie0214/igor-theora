import { expect, it } from 'vitest';
import { suggestedId } from './plan';

it.each([
  { ids: [], want: 'c0102-1' },
  { ids: ['c0102-1', 'c0102-2', 'c0102-4'], want: 'c0102-3' },
  { ids: ['c0101-1', 'other'], want: 'c0102-1' },
])('suggests an unused local-date comparison id: $want', ({ ids, want }) => {
  expect(suggestedId(ids, new Date(2026, 0, 2))).toBe(want);
});
