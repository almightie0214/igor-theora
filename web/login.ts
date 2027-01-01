import { say } from './text'

// Only this page waits. None of its credentials, drafts or failures go into browser storage.
type Notice = {checking: boolean; message: string}
let notice: Notice | null = null
const listeners = new Set<() => void>()
export const loginNotice = () => notice
export function onLoginChange(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}
function show(next: Notice | null) {
  notice = next
  listeners.forEach(listener => listener())
}

let issued = 0, confirmed = 0
let checking = false
let pending: Promise<void> | undefined
let resume: () => void
const identity = document.documentElement.dataset.console
const waiting = say('로그인을 다시 확인하고 있습니다.')
export const unsaved = say('아직 저장되지 않았습니다. 이 창을 닫으면 작성 중인 글이 사라질 수 있습니다.')
export class LoginRefused extends Error {
  constructor() { super(say('요청을 처리하지 못했습니다. 다시 시도해 주세요.')) }
}

function ready(id: number) {
  confirmed = Math.max(confirmed,id)
  if (!pending) return
  pending = undefined
  resume()
  show(null)
}

// Check outside the ordinary request path: a refusal here is the answer, not another reason to check.
export async function checkLogin() {
  if (!pending || checking || document.hidden) return
  checking = true
  show({checking:true, message:waiting})
  const id = ++issued
  let message = say('연결 실패')
  try {
    const response = await fetch('/api/health', {cache:'no-store', redirect:'error', signal:AbortSignal.timeout(15000), headers:identity ? {'Theora-Console':identity} : {}})
    const data = await response.json().catch(() => null)
    if (response.ok && typeof data?.ok === 'boolean' && (!identity || response.headers.get('Theora-Console') === identity)) {
      ready(id)
      return
    }
    const reason = typeof data?.error === 'string' ? data.error : ''
    if (response.status === 401) message = reason || say('콘솔에 다시 로그인해 주세요.')
    else if (response.status === 403 && reason) message = reason
    else message += ' · HTTP ' + response.status
  } catch (err) {
    if (err instanceof Error) message += ' · ' + err.message
  } finally { checking = false }
  show({checking:false,message})
}

function refused(id: number) {
  if (pending || id < confirmed) return
  pending = new Promise<void>(resolve => { resume = resolve })
  if (document.hidden) show({checking:true,message:waiting})
  else void checkLogin()
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && notice?.checking) void checkLogin()
})

// A read can wait for a manual check too. Never queue or replay a command on a later login.
export async function consoleFetch(path: string, options: RequestInit = {}) {
  const read = !options.method || options.method === 'GET'
  const api = path.startsWith('/api/')
  if (!api && path !== '/diagram.html') return fetch(path, options)
  if (api && identity) options = {...options, headers:{...options.headers,'Theora-Console':identity}}
  let retried = false, checked = false
  for (;;) {
    if (pending) {
      if (!read) throw new LoginRefused()
      await pending
      checked = true
    }
    options.signal?.throwIfAborted()
    const id = ++issued
    const response = await fetch(path, options)
    if (response.status !== 401) {
      if (api && response.ok && !pending && (!identity || response.headers.get('Theora-Console') === identity)) ready(id)
      return response
    }
    options.signal?.throwIfAborted()
    // A stale refusal may be retried without a check. A fresh refusal of that read still needs confirmation.
    if (!checked) refused(id)
    if (!read || retried) throw new LoginRefused()
    retried = true
  }
}

// Only owners of autosaved state can decide what is still safe to save after login.
export function afterLogin() { return pending }
