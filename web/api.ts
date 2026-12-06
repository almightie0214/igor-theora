export interface Task {
  id: string
  title: string
  repo: string
  base: string
  status: string
  display_status: string
  end_reason: string
  round: number
  intervention_stage: string | null
  tokens: number
  unread: number
  started_at: string | null
  ended_at: string | null
  last_event_at: string | null
  stop_reason: string | null
}

export interface Decision {
  id: number
  task: string
  round: number | null
  kind: 'decision' | 'intervention' | 'landing' | 'stop'
  actor: string
  situation: string
  choice: string
  reason: string
  summary: string
  recorded_at: string
  read: boolean
}

export interface Project { repo: string; name: string }
export interface Account {
  provider: string
  account: string
  windows: { label: string; remaining_percent: number | null }[]
}

export async function request<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, {
    cache: 'no-store', signal,
    ...(body === undefined ? {} : {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  })
  if (!response.ok) {
    const error = await response.text()
    let reason = error
    try { reason = JSON.parse(error).error || error } catch { /* Plain HTTP error. */ }
    throw new Error(reason || String(response.status))
  }
  return response.json()
}

export const isRunning = (task: Task) => ['running', 'landing'].includes(task.display_status)
export const isStopped = (task: Task) => task.display_status === '끊김' ||
  (task.display_status === 'stopped' && task.end_reason !== 'passed')
export const taskPath = (id: string) => '/task/' + encodeURIComponent(id)
export const taskEndpoint = (id: string) => '/api/tasks/' + encodeURIComponent(id)
