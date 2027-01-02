import type { UsageTotals } from './api'
import type { Attention } from './attention'
import { isRunning, isStopped, type Task } from './api'
import type { Target } from './ChatModel'
import type { StreamPart } from './events'
import type { Job } from './Sandbox'
import type { Shape } from './icons'
import type { McpLogin } from './McpLogins'
import type { Deed } from './pages'
import type { Schedule } from './schedule'
import { say } from './text'
import type { Reviewing } from './useReview'

export const modes = {default: say('묻기'), auto: say('자동'), full: say('전체 권한')}
/** What the person lets a conversation do: only to plan, or one of the modes. */
export const leaves = {plan: say('계획'), ...modes}
export type Leave = keyof typeof leaves
export const leaveOf = ({mode, planning}: {mode: Mode; planning?: boolean}): Leave => planning ? 'plan' : mode
export const leaveIcons: Record<Leave,Shape> = {plan: 'plan', default: 'shield', auto: 'fast', full: 'alert'}
export const leaveHelp: Record<Leave,string> = {
  plan: say('읽기만 하면서 계획을 씁니다. 승인하면 고치기 시작합니다'),
  default: say('파일을 고치거나 무언가를 바꾸는 명령을 실행하기 전에, 무엇을 하려는지 쉬운 말로 보여 주고 묻습니다. 읽기만 하는 명령은 바로 실행합니다. 허락 판단 모델이 없으면 아무 파일도 쓸 수 없는 격리에서 먼저 실행합니다.'),
  auto: say('되돌릴 수 있는 일은 묻지 않고 합니다. 파일은 바꾸기 전에 백업하고, 셸은 격리 안에서 실행합니다. 내려받은 라이브러리처럼 Git이 무시하는 폴더는 백업하지 않습니다. 되돌릴 수 없는 일은 시키신 일인지 허락 판단 모델이 확인하고, 치명적인 작업은 묻습니다.'),
  full: say('격리 없이 사용자 권한으로 실행합니다. 파일은 바꾸기 전에 백업하지만, 명령에 적히지 않은 곳이나 Git이 무시하는 폴더에서 바뀐 것은 되돌리지 못할 수 있습니다. 되돌릴 수 없는 일은 시키신 일인지 허락 판단 모델이 확인하고, 치명적인 작업은 묻습니다.'),
}
export type Mode = keyof typeof modes
export interface Changed { added: number; deleted: number; files: number; /** Of the first two. */ names: string[] }
interface Named { id: string; /** The folder of its project. */ project: string; title: string; task?: string; status: string; created_at: string; opened_at: string }
/** What is known of an archived conversation without restoring it. */
interface ArchivedConversation extends Named { archived: true }
/** A conversation as the list names it. */
export type Conversation = LiveConversation | ArchivedConversation
export interface LiveConversation extends Named {
  archived?: undefined
  /** Only in the list. */
  attention?: Attention
  sandbox_pending?: boolean
  /** Where the files are that it works on: the folder of its project, or a checkout of its own. */
  folder: string
  worktree?: {folder: string; branch: string; /** The branch it started from, empty for a commit of none. */ origin: string; /** cleared: the folder was removed, and is made again when the work goes on. */ state: 'new' | 'made' | 'cleared'; /** The first of those that got the same words, to be compared. */ compared?: string}
  /** The schedule that began it. held: nobody is there yet, for the turn that it began is not over. */
  scheduled?: {name: string; held: boolean}
  // playground: started without a project, in an empty folder of its own.
  playground?: boolean
  error?: string
  /** How its last reply starts, and what the last turn left: the branch and what the conversation changed so far. */
  answer?: string; branch?: string; changed?: Changed
  /** Where the person put it: among the pinned, under a label, and in which place there. */
  pinned?: boolean; label?: Label; place?: number
  active_at: string; /** Up to when the person has seen what it told. */ seen_at: string; draft?: boolean; usage: UsageTotals; elapsed_ms: number; mode: Mode; /** It only reads until the person lets a plan begin. */ planning?: boolean; model: Target
  answered?: Target[]
}
/** One that is not archived. */
export const living = (c?: Conversation) => c?.archived ? undefined : c
export interface Label { id: number; name: string }
export interface Rule { action: string; target: string; effect: string; project?: string; default?: boolean; locked?: boolean }
/** Each rule action's label and an example target. */
export const ruleActions: Record<string, [string, string]> = {
  read: [say('파일 읽기'), say('경로 예 · I:\\project\\x\\**')],
  write: [say('파일 쓰기'), say('경로 예 · I:\\project\\x\\**')],
  web: [say('웹'), say('도메인 예 · github.com')],
  mcp: ['MCP', say('서버/도구 예 · github/search')],
  computer: [say('PC의 앱'), say('프로그램 파일 이름 예 · kakaotalk.exe')],
  theora: ['Theora', say('Theora 도구 이름 예 · task_status')],
}
export const ruleEffects: Record<string, [string, string]> = {allow: [say('허용'), 'ok'], ask: [say('묻기'), 'warn'], deny: [say('거부'), 'err']}
/** Who made a rule. */
export const ruleGroups = {user: say('사용자'), default: say('기본#규칙'), locked: say('잠금')}
export const ruleMaker = (r: Rule) => r.locked ? 'locked' : r.default ? 'default' : 'user'
type AskKind = 'permission' | 'question' | 'plan'
export interface Question {
  header: string; question: string; multiSelect?: boolean
  options: {label: string; description: string; preview?: string}[]
}
/** A Task on a card that asks to register it. */
export interface Registration {
  // Go sends an empty list as null.
  spec: {controls?: import('./api').Controls; repo: string; title: string; outcome: string; criteria: {text: string; verify: string}[] | null; out_of_scope: string[] | null; constraints: string[] | null; base: string; design?: string[] | null}
  human_words?: number[]; contract_name?: string; contract_text?: string; gate_text?: string
  repo_init?: {folder: string; files: number; bytes: number; steps: string[]}
  base_push?: {commit: string; untracked?: boolean; count?: string}
  /** Why it cannot be registered, while others of the card can. */
  refused?: string
}
export interface Pending {
  kind: AskKind; questions?: Question[]
  id: string; action: string; target: string; tool: string; rule: Rule | null; summary: string
  /** What a permission ask is for, in words; a question has none. */
  name?: string
  /** stdin: what a command reads, which can be a whole script. */
  reason?: string; stdin?: string; env?: Record<string,string>; dir?: string; scope?: string
  /** How long it can be allowed; without it only this once. */
  keep?: 'conversation' | 'always'
  /** The card in words for who reads no code. undo: whether going back takes it back; without it nothing changes. writing: a model is at it. failed: why none wrote it. */
  plain?: {ask: string; does?: string; changes?: string; loses?: string; undo?: 'all' | 'some' | 'none'; undoing?: string; writing?: boolean; failed?: string}
  /** The person can have it stop asking of commands and files. */
  ease?: boolean
  /** What a file tool would change, and the scores that led to the question. */
  change?: {added: number; deleted: number; patch?: string; truncated?: boolean}; judge?: ToolCall['judge']
  /** The Tasks that it asks to register. */
  tasks?: Registration[]
  /** What it asks to make, of the Task of tasks if there is one. */
  schedule?: Schedule
}
/** step: the blocked call this lets pass, when no card asked. A decision of lapsed after it ended that before the call came again. */
export interface Answer {id: string; decision: string; /** The question of the card, where it was in plain words. */ asked?: string; reason?: string; answers?: Record<string,string[]>; file_names?: Record<string,string[]>; seq?: number; rule?: Rule | null; step?: number; /** Where the plan began. */ conversation?: string}
/** What a person decided about something the assistant asked to do. */
export const decisions: Record<string,string> = {allow_once:say('이번만 허용함'),conversation:say('이 대화 동안 허용함'),rule:say('늘 허용함'),taken_back:say('허용을 거둠'),lapsed:say('허용이 쓰이지 않고 끝남'),deny:say('거부함'),canceled:say('취소됨'),words:say('말을 보내 거부함')}
/** One tool call. What went in and came out is read by its id when a person opens it. */
export interface ToolCall {
  /** think: no call but a stretch of the model's thinking, with a summary to open. */
  id: number; kind: 'read' | 'search' | 'edit' | 'shell' | 'web' | 'browser' | 'computer' | 'mcp' | 'delegate' | 'other' | 'think'; name: string; target: string
  /** None for a call that did its work. blocked: it was not allowed. stopped: it never ended. taken: a person took the browser over. running: one of a Task that still goes on. */
  status?: 'running' | 'blocked' | 'stopped' | 'taken' | 'failed'; start?: string; end?: string
  /** job: the number of a command left running. */
  exit_code?: number; job?: number; first_line?: number; last_line?: number
  /** more: there were more matches than the output holds. */
  found?: number; more?: boolean; change?: {added: number; deleted: number}
  /** model: the one that read the web, and pages where, or the one that work was handed to. */
  model?: string; pages?: string[]
  /** The number of the work that the call handed over or, for any other call, of the work that the other model made it for. */
  work?: number
  /** visual: the title of a drawing, which the chat draws below the calls. */
  visual?: string
  /** Of a push. */
  commits?: number
  /** What was done in the browser or in a program, and the page or the program. */
  did?: Deed; page?: string; app?: string
  /** What the judge decided, with a score from 0 to 1 for each question. */
  judge?: {effect: 'allow' | 'deny' | 'ask'; model: string; scores: Record<string,number>}
  /** Set when the judge blocked it and the person can let it pass once, and scope with where a command would have written. */
  request?: string; scope?: string
  /** What later conversations take in that it wrote: user or project for a memory, skill/ and a name for a skill. */
  kept?: string
}
/** What a turn took. new_input is the input no cache held; stopped: the person ended the turn. */
export interface Spent {provider?: string; model?: string; effort?: string; ms: number; new_input: number; cached_input: number; output: number; stopped?: boolean}
export interface GrantRequest {ticket: string; path: string; tree: boolean}
export interface Answering {provider: string; model: string; account: string}
/** Why the conversation stopped: how a model request failed, and the accounts that could not answer. */
export interface Failure {kind?: string; /** What the provider said, when the reason is told in other words. */ raw?: string; /** An account that could have answered cannot be held to reading. */ held?: boolean; accounts?: {provider: string; account: string; kind: string; opens_at?: string}[]; /** What brings back the files that were being put back. */ undo?: number}
/** What the person may want to say after an answer. apart: it is about something else, for a conversation of its own. */
export interface NextWord { text: string; apart?: boolean }
export interface Item {
  starred?: boolean
  next?: NextWord[]
  id: number; kind: string; text?: string; looking?: string; seq?: number; images?: string[]; files?: {name: string; url: string}[]; task?: string; recorded_at: string
  grants?: GrantRequest[]; message_id?: number; delivered_at?: string; withdrawn?: boolean; calls?: ToolCall[]; data?: Pending | Answer
  /** The end of a turn. */
  spent?: Spent
  /** Which one of a plan it is, from 1. */
  version?: number
  /** Input tokens before and after a compaction; to is unknown until the model answers. */
  compacted?: {from: number; to?: number}
  /** Another account answered. kind says why the one before could not, and window which of its limits was full. */
  switched?: {from: Answering; to: Answering; kind?: string; window?: string}
  /** The person went back over what stood here: so many of their words, with files put back. undo: the copy of what those held. open: it can be undone. again: to have the word before it answered again. A fresh item has it too: the assistant only begins without what stands before. */
  rewound?: {again?: boolean; words: number; files: number; undo?: number; open?: boolean}
}
export interface Todo {body: string; status: 'todo' | 'doing' | 'done'; source_seq?: number}
/** A turn that changed files; its backup holds them as they were before. */
export interface TurnStart {seq: number; at: string}
/** starts: it began a turn, to which the person can go back. chapters: the things to do that the assistant turned to after it. */
export interface WordOutline {seq: number; summary: string; answer: string; recorded_at: string; starts?: boolean; chapters?: {event: number; title: string}[]}
export interface View extends LiveConversation {
  words: WordOutline[]
  /** What the turn is at. working_since leaves out waits for the person; tokens are what it took so far. */
  working_since?: string; tokens?: number; activity?: string; kind?: ToolCall['kind']; compacting?: boolean
  /** The model thinks now. title: the last heading of its summary, from a model that sends one meanwhile. */
  thinking?: {title?: string}
  /** The command the turn waits for. Its output can be read once it has a number. */
  command?: {n?: number; line: string; last?: string}
  retry?: {busy?: boolean; at: string; try: number; of: number}
  /** Background commands still running, numbered within this run of the console. */
  jobs: Job[]; run: string
  /** The review of its changes that runs. */
  reviewing?: Reviewing
  /** Waits for the assistant to merge both sides before the worktree comes into the project's folder, or tells why it did not. */
  pulling?: {failed?: string}
  /** The MCP servers that it cannot call before the person logs in. */
  logins?: McpLogin[]
  can_reveal?: boolean
  failure?: Failure | null
  /** When the turn that stopped goes on by itself, as the person chose. */
  resumes?: string
  /** What the last request took in, what its model can take and where Theora compacts. Missing when not known. */
  context?: {tokens: number; window: number; limit: number; /** When the provider forgets it, left out when that is not known. */ cached_until?: string}
  items: Item[]; tasks: Task[]; todos: Todo[]; pending: Pending | null; stream: StreamPart[]; turns: TurnStart[]
  /** The last time the person went back: the message box holds other words after that, and after it is undone. */
  rewind?: number
  /** The conversation this one forked off, with the message there to go to, and those that forked off answers of this one. */
  origin?: Origin; forks: Fork[]
  /** It is a question on the side of its origin. */
  side?: boolean
  /** Its questions on the side. */
  sides: SideQuestion[]
  /** How many things the person let this conversation do. */
  allowed: number
  /** How many frames the conversation's canvas holds, and its revision, which changes with every put or removal. */
  canvas: {frames: number; rev: number}
  /** waiting: words that can still go now or at the turn's end. sent: words the session takes as soon as it can. */
  waiting: Waiting[]; sent: Item[]
}
/** carried: this one goes on from all of the other, which is compacted first while compacts says so. */
export interface Origin {id: string; title: string; event: number; carried?: boolean; compacts?: boolean}
export interface Fork {id: string; title: string; answer: number}
export interface SideQuestion {id: string; title: string; at: string}
/** A word the assistant has not received: before its next model call (now) or after its turn (later). */
export interface Waiting {seq: number; body: string; images: string[]; files: WordFile[]; delivery: 'now' | 'later'; /** When it goes, if the person chose a time. */ at?: string; /** That passed without it. */ missed?: boolean}
/** A PDF or text file attached to a word: the name the person gave it and the name it is kept under. */
export interface WordFile {name: string; stored: string}
export const taskDot = (t: Task) => isRunning(t) ? (t.intervention_stage ? 'warn' : 'run pulse') : isStopped(t) ? 'ring err' : t.end_reason === 'passed' ? 'ok' : 'ring neu'
export const isWorking = (view?: View) => view?.status === 'working' || view?.status === 'asking'
