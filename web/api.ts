const roleNames: Record<string, string> = {
  orchestrator: '조율자', implementer: '구현자', reviewer: '리뷰어', assistant: '대화', reader: '읽기',
  judge: '판정', 'design-review': '설계 판정',
}

export function roleName(role: string, piece?: string | null) {
  if (role === 'reviewer' && piece !== undefined) return piece ? '리뷰 · 조각 ' + piece : '최종 리뷰'
  if (role === 'implementer' && piece) return piece
  return Object.hasOwn(roleNames, role) ? roleNames[role] : '기타 역할'
}

export interface UsageTotals {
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

export interface Task {
  archived?: boolean
  origin_conversation?: string
  id: string
  title: string
  repo: string
  base: string
  status: string
  display_status: string
  end_reason: string
  round: number
  intervention_stage: string | null
  usage: UsageTotals
  unread: number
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
  read: boolean
}

export interface Project { repo: string; name: string }
export interface Account {
  provider: string
  account: string
  name?: string
  kind?: 'subscription' | 'key' | 'service_account'
  auth_error?: string
  logged_in: boolean
  email?: string
  plan?: string
  credits?: string
  rejection?: { reason: string; status?: number }
  windows?: { label: string; remaining_percent: number | null; resets_at: string | null }[]
}

export const accountName = (a: Account) => a.name || a.account || a.provider

export interface AccountProvider { id: string; name: string; login: boolean; key: boolean; service_account: boolean; judge_only: boolean }
export interface AccountLogin { provider: string; url?: string; code?: string; error?: string }
export interface AccountList { accounts: Account[]; providers: AccountProvider[]; order_error?: string; login?: AccountLogin }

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

export async function request<T>(path: string, body?: unknown, signal?: AbortSignal, method = body === undefined ? 'GET' : 'POST'): Promise<T> {
  if (loginMessage) throw new Error(loginMessage)
  const response = await fetch(path, {
    cache: 'no-store', signal, method,
    ...(body === undefined ? {} : {
      headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  })
  if (response.status === 401) {
    const data = await response.json().catch(() => null)
    if (!loginMessage) {
      loginMessage = typeof data?.error === 'string' && data.error ? data.error : '콘솔에 다시 로그인해 주세요.'
      window.dispatchEvent(new Event('theora-login-required'))
    }
    throw new Error(loginMessage)
  }
  if (!response.ok) {
    const error = await response.text()
    let problem
    try { problem = JSON.parse(error) } catch { /* Plain HTTP error. */ }
    throw Object.assign(new Error(problem?.error || error || String(response.status)), {role:problem?.role})
  }
  return response.json()
}

const endReasons: Record<string, string> = {canceled: '멈춤', error: '오류로 멈춤', passed: '착륙', no_progress: '진전이 없어 멈춤', all_blocked: '사용할 계정이 없어 멈춤', landing_failed: '착륙 실패'}
export const errorText = (e: unknown) => e instanceof Error ? e.message : String(e)
export const endReason = (code: string) => endReasons[code] || code
export const isRunning = (task: Task) => ['running', 'landing'].includes(task.display_status)
export const isStopped = (task: Task) => task.display_status === '끊김' ||
  (task.display_status === 'stopped' && task.end_reason !== 'passed')
export const canStart = (task: Task) => !task.archived && task.end_reason !== 'no_progress' && (task.display_status === 'waiting' || isStopped(task))
export const conversationPath = (id: string) => '/c/' + encodeURIComponent(id)
export const conversationEndpoint = (id: string) => '/api/conversations/' + encodeURIComponent(id)
export const taskPath = (id: string, conversation?: string) => (conversation ? conversationPath(conversation) : '') + '/task/' + encodeURIComponent(id)
export const taskEndpoint = (id: string) => '/api/tasks/' + encodeURIComponent(id)
export const panelPath = (conversation: string, view: string, query: Record<string, string | number> = {}) => {
  const search = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== '' && v !== 0).map(([k, v]) => [k, String(v)])).toString()
  return conversationPath(conversation) + '/panel/' + view + (search ? '?' + search : '')
}
