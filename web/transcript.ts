import { taskEndpoint } from './api'
import type { Session } from './detail'

export interface ShellCommand {
  acceptance?: boolean
  id: number
  at: string
  command: string
  exit_code: number | null
  stopped: string
  stop_text?: string
  not_run?: string
  error?: string
  cut?: boolean
  network?: string[]
  output_tail: string[]
  truncated: boolean
  output_bytes: number
  output_files?: { path: string; bytes: number }[]
}

export interface Transcript {
  commands: ShellCommand[]
  head: { contract_bytes: number; tool_bytes: number; input_bytes: number }
  memo_bytes: number
  tail_bytes: number
  context_tokens: number | null
  context_window: number
  compact_limit: number
  compacted_at?: string
}

export const sessionPath = (task: string, s: Session) => taskEndpoint(task) + '/sessions/' + s.id
export const filters = ['전체', '실패', '도는 중', '잘림'] as const
export type Filter = typeof filters[number]

const stopLabels: Record<string, string> = {stalled: '무진전', timeout: '시간 초과', canceled: '취소'}

export function commandResult(c: ShellCommand) {
  if (c.not_run) return '안 돌림'
  if (c.cut) return '결과 없음'
  if (c.stopped) return stopLabels[c.stopped] || c.stopped
  if (c.exit_code === null) return '도는 중'
  if (c.error && c.exit_code === 0) return '0 · 오류'
  return c.exit_code === 0 ? '' : String(c.exit_code)
}

export function matches(filter: Filter, c: ShellCommand) {
  switch (filter) {
    case '실패': return Boolean(c.not_run || c.cut || c.stopped || c.exit_code || c.error)
    case '도는 중': return c.exit_code === null && !c.stopped && !c.not_run && !c.cut
    case '잘림': return c.truncated
    case '전체': return true
  }
}
