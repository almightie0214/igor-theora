import { createContext, useContext } from 'react'
import type { Decision, Task, UsageTotals } from './api'
import type { WordFile } from './conversation'
import { locale, say } from './text'

export interface Check {
  stage: string
  command: string
  exit: number
  stopped?: string
  elapsed_ns: number
  tail: string
  failure_keys?: string[]
  output_file: string
}

export const failureName = (key: string) => key.replace(/^(cmd|go):/, '')

export interface Verdict {
  Snapshot: string
  Checks: Check[] | null
  Skipped: string[] | null
  Flags: { Kind: string; Path: string; Detail: string }[] | null
  Review: { findings: Finding[] | null; reason?: string }
  current_check_times?: { checks_total_ns: number }
  Pass: boolean
  Reason: string
  signals?: string[]
  repeat_count: number
  intervention_stage?: string
}

export interface Finding {
  number: number
  location: string
  observation: string
  expected: string
  reraises?: number
}

export interface Disposition {
  number: number
  action: 'fixed' | 'rejected'
  reason: string
  cause?: string
}

export interface PieceReview {
  findings: Finding[]
  dispositions?: Disposition[]
  checks?: { number: number; closed: boolean; reason: string }[]
}

export interface Round {
  usage: UsageTotals
  number: number
  started_at: string
  ended_at: string | null
  candidate_snapshot: string | null
  intervention_stage: string | null
  verdict: Verdict | null
}

export interface Piece {
  usage: UsageTotals
  id: string
  rounds: number[]
  usage_by_round: Record<number, UsageTotals>
  description: string
  status: string
  start_snapshot: string | null
  end_snapshot: string | null
  report: { summary?: string; detail?: string; reviews?: PieceReview[] } | null
  commands: { command: string; exit_code: number | null; stopped?: string }[] | null
  started_at: string | null
  ended_at: string | null
  context_usage: number | null
  last_command: { summary: string } | null
}

export interface Landing {
  round: number
  complete: boolean
  base_branch: string
  commit_hash: string
  push_result: string
  worktree_action: string
  backup_snapshot: string | null
  recorded_at: string
}

export interface Session {
  id: number
  role: string
  piece: string | null
  started_at: string
  ended_at: string | null
  /** What answered last in it. */
  model: string | null
  usage: UsageTotals
}

export interface Detail {
  controls?: import('./api').Controls
  meter?: {sampled_at?:string;elapsed_ns?: number; cost_usd?: string; tokens?: number; unpriced?: boolean; /** Models that a cost limit needs a price of, as provider/model. */ no_price?: string[]; estimated?: boolean; limits?: string[]}
  landing_pending?: boolean
  review?: {id?: string; stale: boolean; target: {ref:string; local:string; expected:string};
    Verdict: {proposal:string; check_conflict?:string; conflict_accepted:boolean; failed_checks?:Check[]}}
  summary: Task
  roles: {role: string; usage: UsageTotals}[]
  rounds: Round[]
  pieces: Piece[]
  sessions: Session[]
  decisions: Decision[]
  origin: {conversation_id: string; words: {seq:number; body:string; recorded_at:string; images:string[]; files:WordFile[]}[]} | null
  messages: { id: number; conversation_id: string | null; conversation_title: string | null; body: string; recorded_at: string; delivered_at: string | null }[]
  stage: { name: string; started_at: string; session_id: number | null; check_name: string | null
    context_usage: number | null; last_tool: { name: string } | null } | null
  landing: Landing | null
  provider_switches: { id: number; recorded_at: string; summary: string; attempt_accounts: string[] }[]
}

/** Who of a Task has a view of its own besides the pieces, in place of the number of a piece. */
export const isRole = (piece: string) => piece === 'orchestrator' || piece === 'reviewer'
export const pieceNumber = (id: string) => id.replace(/^p(?=\d+$)/, '')
export const pieceName = (id: string) => say('조각 {n}#번호', {n: pieceNumber(id)})

/** The steps of the way of a Task. */
export const steps = [say('나누기'), say('구현'), say('검사'), say('리뷰'), say('반영')]
/** What a Task does now, by its name on the server: what the screen calls it and the step it belongs to. Without a step it is the one that the pieces tell. */
const stages: Record<string, {name: string; step?: number}> = {
  definition: {name: say('검사 정의 확인'), step: 0}, workspace: {name: say('작업 환경 준비')}, pieces: {name: say('조각 진행')}, piece_review: {name: say('조각 리뷰')}, causes: {name: say('원인 확인')},
  checks: {name: say('검사'), step: 2}, review: {name: say('최종 리뷰'), step: 3}, catch_up: {name: say('따라잡기'), step: 4}, landing: {name: say('착륙#단계'), step: 4},
}
export const stageName = (stage: string) => stages[stage]?.name ?? stage
export const stepOf = (stage: string | undefined, pieces: number) => stages[stage ?? '']?.step ?? (pieces ? 1 : 0)

const compactNumber = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })
export const compact = (n: number) => compactNumber.format(n).replace('K', 'k')

export function byteSize(bytes: number) {
  for (const unit of ['B', 'KB', 'MB']) {
    if (bytes < 1024) return +bytes.toFixed(1) + unit
    bytes /= 1024
  }
  return +bytes.toFixed(1) + 'GB'
}

export function duration(milliseconds: number) {
  const seconds = Math.max(0, Math.floor(milliseconds / 1000))
  if (seconds < 60) return say('{seconds}초', {seconds})
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return say('{minutes}분 {seconds}초', {minutes, seconds: seconds % 60})
  return say('{hours}시간 {minutes}분', {hours: Math.floor(minutes / 60), minutes: minutes % 60})
}

const shortTime = new Intl.DateTimeFormat(locale, { hourCycle: 'h23', hour: '2-digit', minute: '2-digit' })
export function relative(at: string | null, now = Date.now()) {
  if (!at) return ''
  const minutes = Math.max(0, Math.floor((now - Date.parse(at)) / 60000))
  if (!minutes) return say('방금')
  if (minutes < 60) return say('{minutes}분', {minutes})
  if (minutes < 1440) return say('{hours}시간', {hours: Math.floor(minutes / 60)})
  return say('{days}일', {days: Math.floor(minutes / 1440)})
}

export function ago(at: string, now = Date.now()) {
  return now - Date.parse(at) < 60000 ? say('방금') : say('{age} 전', {age: relative(at, now)})
}

export function rowTime(at: string) {
  if (!at) return ''
  const date = new Date(at)
  const hhmm = shortTime.format(date)
  return date.toDateString() === new Date().toDateString() ? hhmm + ':' + String(date.getSeconds()).padStart(2, '0') :
    (date.getMonth() + 1) + '/' + date.getDate() + ' ' + hhmm
}

export const timeOf = (stamp: string) => shortTime.format(new Date(stamp))
/** A time to come: the day only when it is not today. */
export function soon(at: string) {
  const date = new Date(at), tomorrow = new Date()
  if (date.toDateString() === tomorrow.toDateString()) return timeOf(at)
  tomorrow.setDate(tomorrow.getDate() + 1)
  return date.toDateString() === tomorrow.toDateString() ? say('내일 {time}', {time: timeOf(at)}) : date.toLocaleDateString(locale, {month: 'long', day: 'numeric'}) + ' ' + timeOf(at)
}

export const stageNames: Record<string, string> = {reset: say('초기화'), feedback: say('피드백 강화'), new_session: say('새 세션'), piece_fix: say('담당 조각 재수정'), split: say('분할'), stop: say('멈춤')}

export function dayLabel(at: string) {
  const date = new Date(at), today = new Date(), yesterday = new Date()
  yesterday.setDate(today.getDate() - 1)
  return date.toDateString() === today.toDateString() ? say('오늘') : date.toDateString() === yesterday.toDateString() ? say('어제') : date.toLocaleDateString(locale)
}

export const Clock = createContext(0)

export function Elapsed({ start, end }: { start: string; end: string | null }) {
  const now = useContext(Clock)
  return duration((end ? Date.parse(end) : now) - Date.parse(start))
}

