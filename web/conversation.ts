import type { UsageTotals } from './api'
import { isRunning, isStopped, type Task } from './api'
import type { Target } from './ChatModel'

export const modes = {default: '묻기', edit: '편집 자동', auto: '모두 자동'}
export const modeHelp: Record<Mode,string> = {default: '읽기 말고는 규칙에 없으면 묻습니다', edit: '프로젝트 안 편집과 샌드박스 셸은 묻지 않습니다', auto: '목록 밖 접속과 MCP 호출은 설정한 모델이 판정합니다'}
export type Mode = keyof typeof modes
export interface Conversation {
  ask_id?: string; ask_kind?: AskKind; ask_summary?: string
  archived?: boolean; session_active?: boolean
  id: string; repo: string; title: string; task?: string; status: string; error?: string
  active_at: string; unread: boolean; usage: UsageTotals; mode: Mode; model: Target
}
export interface Rule { action: string; target: string; effect: string; project?: string; default?: boolean; locked?: boolean }
type AskKind = 'permission' | 'question'
export interface Question {
  header: string; question: string; multiSelect?: boolean
  options: {label: string; description: string; preview?: string}[]
}
export interface Pending {
  kind: AskKind; questions?: Question[]
  id: string; action: string; target: string; tool: string; rule: Rule | null; summary: string
  spec?: {title: string; outcome: string; criteria: {text: string; verify: string}[]; out_of_scope: string[]; constraints: string[]; base: string; design?: string[]}
  human_words?: number[]; reason?: string; env?: Record<string,string>; dir?: string
  contract_name?: string; contract_text?: string
}
export interface Answer {id: string; decision: string; reason?: string; answers?: Record<string,string[]>; seq?: number}
export interface ToolCall {name: string; summary: string; exit_code: number | null; paths: string[]}
export interface Item {
  restorable?: boolean
  id: number; kind: string; text?: string; seq?: number; images?: string[]; task?: string; recorded_at: string
  message_id?: number; delivered_at?: string; withdrawn?: boolean; calls?: ToolCall[]; data?: Pending | Answer
}
export interface Todo {body: string; status: 'todo' | 'doing' | 'done'; source_seq?: number}
export interface View extends Conversation {
  items: Item[]; tasks: Task[]; todos: Todo[]; pending: Pending | null; stream: string
  /** waiting: words that can still go now or at the turn's end. sent: words the session takes as soon as it can. */
  waiting: Waiting[]; sent: Item[]
}
/** A word the assistant has not received: before its next model call (now) or after its turn (later). */
export interface Waiting {seq: number; body: string; images: string[]; delivery: 'now' | 'later'}
export const taskDot = (t: Task) => isRunning(t) ? (t.intervention_stage ? 'warn' : 'run pulse') : isStopped(t) ? 'ring err' : t.end_reason === 'passed' ? 'ok' : 'ring neu'
export function toolName(name: string) {
  const names: Record<string,string> = {read:'읽기',write:'쓰기',edit:'편집',search:'찾기',network:'네트워크',shell:'셸',shell_stop:'셸',shell_output:'셸',todo:'할 일',tell:'전달',recall:'기억'}
  if (name.startsWith('mcp__')) return 'MCP'
  if (name.startsWith('task_')) return 'Task'
  if (name.startsWith('web_')) return '웹'
  return names[name] || name
}
