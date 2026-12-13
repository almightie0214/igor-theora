import type { Visual } from './Render'
import type { UsageTotals } from './api'
import { isRunning, isStopped, type Task } from './api'
import type { Target } from './ChatModel'

export const modes = {default: '묻기', edit: '편집 자동', auto: '모두 자동', full: '전체 권한'}
export const modeHelp: Record<Mode,string> = {
  default: '읽기 전용으로 판정된 셸은 격리 안에서 바로 실행합니다. 파일 수정, 그 밖의 셸 명령과 격리 밖 실행은 묻습니다.',
  edit: '프로젝트 안 편집과 격리 안 셸은 바로 실행합니다. 프로젝트 밖 쓰기와 격리 밖 실행은 묻습니다.',
  auto: '프로젝트 안 편집과 격리 안 셸은 바로 실행합니다. 프로젝트 밖 쓰기, 격리 밖 실행, 목록 밖 접속과 MCP 호출은 판정 모델이 확인합니다.',
  full: '격리 없이 사용자 권한으로 실행합니다. 프로젝트 안 편집은 바로 하고 셸과 프로젝트 밖 쓰기는 판정 모델이 확인합니다.',
}
export type Mode = keyof typeof modes
export interface Conversation {
  ask_id?: string; ask_kind?: AskKind; ask_summary?: string
  archived?: boolean; session_active?: boolean
  id: string; repo: string; title: string; task?: string; status: string; error?: string
  active_at: string; unread: boolean; usage: UsageTotals; mode: Mode; model: Target
}
export interface Rule { action: string; target: string; effect: string; project?: string; default?: boolean; locked?: boolean }
/** Each rule action's label and an example target. */
export const ruleActions: Record<string, [string, string]> = {
  read: ['파일 읽기', '경로 예 · I:\\project\\x\\**'],
  write: ['파일 쓰기', '경로 예 · I:\\project\\x\\**'],
  web: ['웹', '도메인 예 · github.com'],
  mcp: ['MCP', '서버/도구 예 · github/search'],
  theora: ['Theora', 'Theora 도구 이름 예 · task_status'],
}
type AskKind = 'permission' | 'question'
export interface Question {
  header: string; question: string; multiSelect?: boolean
  options: {label: string; description: string; preview?: string}[]
}
export interface Pending {
  kind: AskKind; questions?: Question[]
  id: string; action: string; target: string; tool: string; rule: Rule | null; summary: string
  /** What a permission ask is for, in words; a question has none. */
  name?: string
  // Go sends an empty list as null.
  spec?: {repo: string; title: string; outcome: string; criteria: {text: string; verify: string}[] | null; out_of_scope: string[] | null; constraints: string[] | null; base: string; design?: string[] | null}
  human_words?: number[]; reason?: string; env?: Record<string,string>; dir?: string
  contract_name?: string; contract_text?: string; gate_text?: string
  repo_init?: {folder: string; files: number; bytes: number; steps: string[]}
}
export interface Answer {id: string; decision: string; reason?: string; answers?: Record<string,string[]>; seq?: number}
/** visual: a show_visual call's drawing, which the chat draws below the calls. */
export interface ToolCall {name: string; summary: string; exit_code: number | null; paths: string[]; visual?: Visual}
export interface Item {
  restorable?: boolean; file_restore?: boolean
  id: number; kind: string; text?: string; seq?: number; images?: string[]; files?: {name: string; url: string}[]; task?: string; recorded_at: string
  message_id?: number; delivered_at?: string; withdrawn?: boolean; calls?: ToolCall[]; data?: Pending | Answer
}
export interface Todo {body: string; status: 'todo' | 'doing' | 'done'; source_seq?: number}
/** A turn that changed files; its backup holds them as they were before. */
export interface TurnStart {seq: number; at: string}
export interface View extends Conversation {
  can_reveal?: boolean
  items: Item[]; tasks: Task[]; todos: Todo[]; pending: Pending | null; stream: string; turns: TurnStart[]
  /** How many frames the conversation's canvas holds, and its revision, which changes with every put or removal. */
  canvas: {frames: number; rev: number}
  /** waiting: words that can still go now or at the turn's end. sent: words the session takes as soon as it can. */
  waiting: Waiting[]; sent: Item[]
}
/** A word the assistant has not received: before its next model call (now) or after its turn (later). */
export interface Waiting {seq: number; body: string; images: string[]; files: WordFile[]; delivery: 'now' | 'later'}
/** A PDF or text file attached to a word: the name the person gave it and the name it is kept under. */
export interface WordFile {name: string; stored: string}
export const taskDot = (t: Task) => isRunning(t) ? (t.intervention_stage ? 'warn' : 'run pulse') : isStopped(t) ? 'ring err' : t.end_reason === 'passed' ? 'ok' : 'ring neu'
/** Whether a tool call can change files: everything but reading, searching, the web and the conversation's own records. */
export const writes = (name: string) => !['read','search','todo','tell','recall'].includes(name) && !name.startsWith('web_') && !name.startsWith('task_')
export function toolName(name: string) {
  const names: Record<string,string> = {read:'읽기',write:'쓰기',edit:'편집',search:'찾기',network:'네트워크',shell:'셸',shell_stop:'셸',shell_output:'셸',todo:'할 일',tell:'전달',recall:'기억'}
  if (name.startsWith('mcp__')) return 'MCP'
  if (name.startsWith('task_')) return 'Task'
  if (name.startsWith('web_')) return '웹'
  return names[name] || name
}
