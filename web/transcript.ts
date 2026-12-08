import { taskEndpoint } from './api'
import type { Session } from './detail'

export interface ShellCommand {
  event_id?: number
  id: number
  command: string
  exit_code: number | null
  stopped: string
  output_tail: string[]
  truncated: boolean
  output_bytes: number
  output_files?: { path: string; bytes: number }[]
}

export interface Segment {
  first_id: number
  last_id: number
  recorded_at: string | null
  changed_files: string[]
  read_files: number
  commands: number
  failed: number
  stopped: number
  memo: {
    plan: string
    remaining: string[] | null
    findings: string[] | null
    blockers: string[] | null
    discarded: string[] | null
    decisions: string[] | null
  }
  dropped_ids: number[] | null
  memo_error?: string
}

export interface Transcript {
  commands: ShellCommand[]
  head: { contract_bytes: number; tool_bytes: number; tool_count: number; input_bytes: number }
  segments: Segment[]
  tail: { id: number; kind: string; summary: string }[]
}

export const sessionPath = (task: string, s: Session) => taskEndpoint(task) + '/sessions/' + s.id
export const filters = ['전체', '실패', '도는 중', '잘림'] as const
export type Filter = typeof filters[number]

export function matches(filter: Filter, c: Pick<ShellCommand, 'stopped' | 'exit_code' | 'truncated'>, ended: boolean) {
  switch (filter) {
    case '실패': return Boolean(c.stopped) || (c.exit_code !== null && c.exit_code !== 0)
    case '도는 중': return c.exit_code === null && !c.stopped && !ended
    case '잘림': return c.truncated
    case '전체': return true
  }
}
