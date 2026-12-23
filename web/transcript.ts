import { taskEndpoint } from './api'
import type { Session } from './detail'
import { say } from './text'

export interface ShellCommand {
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
export const filters = {all: say('전체'), failed: say('실패'), running: say('도는 중'), cut: say('잘림')}
export type Filter = keyof typeof filters

const stopLabels: Record<string, string> = {stalled: say('무진전'), timeout: say('시간 초과'), canceled: say('취소됨')}

export function commandResult(c: ShellCommand) {
  if (c.not_run) return say('안 돌림')
  if (c.cut) return say('결과 없음')
  if (c.stopped) return stopLabels[c.stopped] || c.stopped
  if (c.exit_code === null) return say('도는 중')
  if (c.error && c.exit_code === 0) return say('0 · 오류')
  return c.exit_code === 0 ? '' : String(c.exit_code)
}

export function matches(filter: Filter, c: ShellCommand) {
  switch (filter) {
    case 'failed': return Boolean(c.not_run || c.cut || c.stopped || c.exit_code || c.error)
    case 'running': return c.exit_code === null && !c.stopped && !c.not_run && !c.cut
    case 'cut': return c.truncated
    case 'all': return true
  }
}
