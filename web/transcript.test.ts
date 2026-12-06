import { expect, it } from 'vitest'
import { filters, matches } from './transcript'

it.each([
  [0, '', false, false, ['전체']],
  [1, '', true, true, ['전체', '실패', '잘림']],
  [null, 'timeout', false, false, ['전체', '실패']],
  [null, '', false, false, ['전체', '도는 중']],
  [null, '', false, true, ['전체']],
] as const)('명령 필터 %s %s %s %s', (exit_code, stopped, truncated, ended, expected) => {
  expect(filters.filter(f => matches(f, {exit_code, stopped, truncated}, ended))).toEqual(expected)
})
