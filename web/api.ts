import type { Attention } from './attention'
import { say } from './text'
const roleNames: Record<string, string> = {
  orchestrator: say('조율자'), implementer: say('구현자'), reviewer: say('리뷰어'), assistant: say('대화#역할'), reader: say('읽기#역할'),
  judge: say('판정#역할'), 'design-review': say('설계 판정'), review: say('변경 검토'), side: say('곁질문'),
}

export function roleName(role: string, piece?: string | null) {
  if (role === 'implementer' && piece) return piece
  return Object.hasOwn(roleNames, role) ? roleNames[role] : say('기타 역할')
}

export interface UsageTotals {
  unknown?: number
  cli?: number
  subscriptions?: number
  host_cli?: number
  calls: number
  input: number
  new_input: number
  cached_input: number
  cache_write: number
  output: number
  cache_percent: number | null
  cache_unknown: number
  cache_write_unknown: number
}

export interface Controls {
  max_tokens: number
  max_cost_usd: string
  max_seconds: number
  landing_mode: string
  on_check_conflict: string
}
export interface Task {
  landing_pending?: boolean
  needs_approval?: boolean
  archived?: boolean
  origin_conversation?: string
  id: string
  title: string
  repo: string
  base: string
  status: string
  display_status: string
  end_reason: string
  exceptions?: string[]
  /** It is over and there was nothing to change: nothing was committed or pushed. */
  unchanged?: boolean
  round: number
  intervention_stage: string | null
  usage: UsageTotals
  /** The model it used last. */
  model?: string
  elapsed_ms: number
  /** Only in the list of live Tasks. */
  attention?: Attention
  registered_at: string | null
  started_at: string | null
  ended_at: string | null
  last_event_at: string | null
  stop_reason: string | null
}

export interface Decision {
  origin_conversation?: string
  task_title?: string
  id: number
  task: string
  round: number | null
  kind: 'decision' | 'intervention' | 'landing' | 'stop'
  actor?: string
  situation?: string
  choice: string
  reason?: string
  recorded_at: string
}

export interface Project { repo: string; name: string }
export interface Account {
  provider: string
  account: string
  name?: string
  kind?: 'subscription' | 'no_key' | 'key' | 'service_account' | 'cli'
  auth_error?: string
  logged_in: boolean
  email?: string
  credits?: string
  organization_id?: string
  rejection?: { reason: string; status?: number }
  windows?: { label: string; remaining_percent: number | null; resets_at: string | null }[]
}

export const accountName = (a: Account) => a.name || a.account || a.provider
/** An account as a person tells it apart: its company, and its own name when the company has more than one. */
export function accountTitle(list: AccountList | undefined, at: {provider: string; account: string}) {
  const p = list?.providers.find(p => p.id === at.provider)
  if (!p) return at.account || at.provider
  const beside = list!.accounts.filter(a => a.account && list!.providers.find(o => o.id === a.provider)?.group === p.group)
  const a = beside.find(a => a.account === at.account)
  return (p.group_name || p.name) + (a && beside.length === 1 ? '' : ' ' + (a ? accountName(a) : at.account))
}
export const projectName = (projects: Project[], repo: string) => projects.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop() || say('플레이그라운드')
export const subscriptionName = (id:string) => id === 'claude' ? say('Claude 구독') : id === 'codex' ? say('ChatGPT 구독') : ''

export interface AccountProvider { multi_account?: boolean; transport?: 'cli'|'direct'; isolation?: 'agent'|'theora-srt'; id: string; name: string; group: string; group_name: string; optional_key?: boolean; key: boolean; service_account: boolean; judge_only: boolean }
export interface AccountLogin { provider: string; url?: string; code?: string; error?: string }
/** A Claude Console login reads the Anthropic API balance of its organizations; it answers no model calls. */
export interface ConsoleLogin { id: string; organizations: {uuid: string; name: string}[]; added_at: string }
export interface AccountList { accounts: Account[]; providers: AccountProvider[]; order_error?: string; login?: AccountLogin; consoles?: ConsoleLogin[]; console_error?: string }

export function dismissAccountLogin(failedProvider?:string) {
  const query = failedProvider ? '?failed='+encodeURIComponent(failedProvider) : ''
  return request('/api/accounts/login'+query,undefined,undefined,'DELETE')
}

let loginMessage = ''
export const loginNotice = () => loginMessage
export function onLoginRequired(listener: () => void) {
  window.addEventListener('theora-login-required', listener)
  return () => window.removeEventListener('theora-login-required', listener)
}

// How long ago the person last touched this screen goes with every request: the console holds back the phone while they are at it.
let touched = -Infinity
for (const kind of ['pointerdown', 'keydown', 'wheel']) addEventListener(kind, () => { touched = Date.now() }, {capture: true, passive: true})

export async function request<T>(path: string, body?: unknown, signal?: AbortSignal, method = body === undefined ? 'GET' : 'POST', keepalive = false): Promise<T> {
  if (loginMessage) throw new Error(loginMessage)
  const response = await fetch(path, {
    cache: 'no-store', signal, method, keepalive,
    headers: {...Number.isFinite(touched) && {'Theora-Idle': String(Math.round((Date.now() - touched) / 1000))}, ...body !== undefined && !(body instanceof Blob) && {'Content-Type': 'application/json'}},
    ...body !== undefined && {body: body instanceof Blob ? body : JSON.stringify(body)},
  })
  if (response.status === 401) {
    const data = await response.json().catch(() => null)
    if (!loginMessage) {
      loginMessage = typeof data?.error === 'string' && data.error ? data.error : say('콘솔에 다시 로그인해 주세요.')
      window.dispatchEvent(new Event('theora-login-required'))
    }
    throw new Error(loginMessage)
  }
  if (!response.ok) {
    const error = await response.text()
    let problem
    try { problem = JSON.parse(error) } catch { /* Plain HTTP error. */ }
    throw Object.assign(new Error(problem?.error || error || String(response.status)), {role: problem?.role, status: response.status})
  }
  return response.json()
}

const endReasons: Record<string, string> = {
  review_ready:say('검토 후 반영 대기'), review_stale:say('기준 변경 · 재검증 필요'), discarded:say('후보 폐기'),
  token_limit:say('토큰 상한 도달'), cost_limit:say('비용 상한 도달'), time_limit:say('실행 시간 상한 도달'),
  price_missing:say('모델 단가 필요'), usage_pending:say('사용량 확인 대기'), usage_unknown:say('사용량 복구 불가'),
  interrupted: say('끊김'), canceled: say('멈춤#상태'), error: say('오류로 멈춤'), passed: say('반영됨'), no_progress: say('진전이 없어 멈춤'), all_blocked: say('사용할 계정이 없어 멈춤'), landing_failed: say('반영 실패')}
export const statusOf = (e: unknown) => e instanceof Error && 'status' in e ? e.status : undefined
export const errorText = (e: unknown) => e instanceof Error ? e.message : String(e)
export const endReason = (code: string) => endReasons[code] || code
export const nothingToChange = say('바꿀 것이 없었음')
const exceptionNames: Record<string, string> = {
  check_conflict: say('실패한 검사를 예외로 인정함'),
  no_checks: say('실행된 검사 없음'),
  own_definition: say('기준과 다른 검사 정의로 판정함'),
}
export const exceptionText = (codes?: string[]) => codes?.map(code => exceptionNames[code]).join(' · ') || ''
export const isRunning = (task: Task) => ['running', 'landing'].includes(task.display_status)
export const isStopped = (task: Task) => task.display_status === 'interrupted' ||
  (task.display_status === 'stopped' && task.end_reason !== 'passed')
export const canStart = (task: Task) => !task.archived && !task.landing_pending && !task.needs_approval && !['no_progress','discarded','usage_unknown','review_ready'].includes(task.end_reason) && (task.display_status === 'waiting' || isStopped(task))
/** Where the words of a new conversation are written, by the number the server gave them. */
export const startPath = (number: number) => number ? '/new/' + number : '/'
export const conversationPath = (id: string) => '/c/' + encodeURIComponent(id)
export const conversationEndpoint = (id: string) => '/api/conversations/' + encodeURIComponent(id)
export const taskPath = (id: string, conversation?: string) => (conversation ? conversationPath(conversation) : '') + '/task/' + encodeURIComponent(id)
export const taskEndpoint = (id: string) => '/api/tasks/' + encodeURIComponent(id)
export const panelPath = (conversation: string, view: string, query: Record<string, string | number> = {}) => {
  const search = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== '' && v !== 0).map(([k, v]) => [k, String(v)])).toString()
  return conversationPath(conversation) + '/panel/' + view + (search ? '?' + search : '')
}
