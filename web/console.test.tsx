// The whole console page against a fake console API: fetch and the SSE stream are the only fakes.
import { afterEach, expect, it, vi } from 'vitest'
import type { Task } from './api'
import type { View } from './conversation'
import type { Detail } from './detail'

const roots = vi.hoisted(() => [] as {unmount(): void}[])
// main.tsx renders on import; keep its root so each test can close the page.
vi.mock('react-dom/client', async original => {
  const client = await original<typeof import('react-dom/client')>()
  return {...client, createRoot: (...args: Parameters<typeof client.createRoot>) => {
    const root = client.createRoot(...args)
    roots.push(root)
    return root
  }}
})

class FakeSource extends EventTarget {
  static all: FakeSource[] = []
  closed = false
  onerror?: () => void
  constructor(readonly url: string) { super(); FakeSource.all.push(this) }
  close() { this.closed = true }
  emit(kind: string, data: unknown, id = '') {
    this.dispatchEvent(new MessageEvent(kind, {data: JSON.stringify(data), lastEventId: id}))
  }
}

const emptyUsage = {new_input: 0, cached_input: 0, output: 0, cache_percent: null, cache_unknown: 0}

function task(id: string, over: Partial<Task> = {}): Task {
  return {id, title: id+' 작업', repo: 'I:/repo', base: 'main', status: 'running', display_status: 'running', end_reason: '',
    round: 1, intervention_stage: null, usage: emptyUsage, unread: 0, started_at: '2026-12-08T00:00:00Z', ended_at: null,
    last_event_at: null, stop_reason: null, ...over}
}
function view(id: string, over: Partial<View> = {}): View {
  return {id, repo: 'I:/repo', title: id+' 대화', status: 'idle', active_at: '2026-12-08T00:00:00Z', unread: false, usage: emptyUsage,
    mode: 'default', model: {provider: 'fake', model: 'fake-1', effort: ''}, items: [], tasks: [], todos: [], pending: null, stream: '', waiting: [], sent: [], ...over}
}
function detail(summary: Task, over: Partial<Detail> = {}): Detail {
  return {summary, roles: [], rounds: [], pieces: [], sessions: [], decisions: [], origin: null, messages: [], coordinator: null,
    acceptance: null, landing: null, provider_error: null, ...over}
}

let hidden = false
let server: ReturnType<typeof fakeServer>
function fakeServer() {
  return {
    tasks: [] as Task[],
    conversations: [] as View[],
    details: {} as Record<string, Detail>,
    transcripts: {} as Record<string, unknown>,
    requests: [] as {path: string; body?: unknown}[],
  }
}
function answer(path: string): unknown {
  const url = new URL(path, 'http://console')
  let m: RegExpExecArray | null
  if (url.pathname === '/api/tasks') return server.tasks
  if ((m = /^\/api\/tasks\/([^/]+)$/.exec(url.pathname))) return server.details[decodeURIComponent(m[1])]
  if ((m = /^\/api\/tasks\/([^/]+)\/sessions\/(\d+)\/transcript$/.exec(url.pathname))) return server.transcripts[m[1]+'/'+m[2]]
  if (url.pathname === '/api/conversations') return server.conversations
  if ((m = /^\/api\/conversations\/([^/]+)$/.exec(url.pathname))) return server.conversations.find(c => c.id === decodeURIComponent(m![1]))
  if (url.pathname === '/api/projects') return [{repo: 'I:/repo', name: 'repo'}]
  if (url.pathname === '/api/accounts') return []
  if (url.pathname === '/api/permissions') return {mode: 'default', rules: []}
  if (url.pathname === '/api/projects/branch') return {branch: 'main'}
  if (/\/(seen|permissions\/[^/]+)$/.test(url.pathname) || url.pathname === '/api/health') return {}
  return undefined
}

const requested = (path: string) => server.requests.filter(r => r.path === path).length
const text = (selector = 'body') => document.querySelector(selector)?.textContent || ''
const until = (check: () => void) => vi.waitFor(check, {interval: 5})
const source = () => FakeSource.all.at(-1)!
const status = () => text('nav .status')
// Time runs on its own; tests jump over the console's one-second detail limit and three-second notice.
const fakeClock = () => vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout', 'Date'], shouldAdvanceTime: true})

async function open(path: string) {
  history.replaceState(null, '', path)
  document.body.innerHTML = '<div id="root"></div>'
  vi.stubGlobal('EventSource', FakeSource)
  vi.stubGlobal('fetch', async (path: string, init: RequestInit = {}) => {
    server.requests.push({path, body: init.body ? JSON.parse(String(init.body)) : undefined})
    const body = answer(path)
    return body === undefined ? Response.json({error: 'no '+path}, {status: 404}) : Response.json(body)
  })
  vi.resetModules()
  await import('./main')
  await until(() => expect(FakeSource.all).toHaveLength(1))
}
// The first ready frame starts the screen from a fresh snapshot.
async function ready() {
  source().emit('ready', 0, '1')
  await until(() => expect(status()).toBe('연결됨'))
}
function setHidden(value: boolean) {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}

Object.defineProperty(document, 'hidden', {configurable: true, get: () => hidden})
// A wide desktop window: sidebar, conversation and task panel side by side.
;(window as unknown as {happyDOM: {setViewport(size: {width: number}): void}}).happyDOM.setViewport({width: 1400})
server = fakeServer()
afterEach(() => {
  for (const root of roots.splice(0)) root.unmount()
  FakeSource.all = []
  hidden = false
  server = fakeServer()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const selectedTab = () => document.querySelector('[role=tab][aria-selected=true]')?.getAttribute('title')
function click(label: string, scope = 'body') {
  const button = Array.from(document.querySelectorAll<HTMLButtonElement>(scope+' button')).find(b => b.textContent?.includes(label) || b.title === label)
  expect(button, label).toBeDefined()
  button!.click()
}
const round = {usage: emptyUsage, number: 1, started_at: '2026-12-08T00:00:00Z', ended_at: null, candidate_snapshot: null, intervention_stage: null, verdict: null}
const piece = (id: string, description: string) => ({id, usage: emptyUsage, round: 1, description, acceptance: false, status: 'running',
  start_snapshot: null, end_snapshot: null, report: null, commands: null, started_at: null, ended_at: null, context_usage: null, last_command: null})

it.each([
  ['/', '새 대화', undefined], ['/inbox', '받은편지함', undefined], ['/c/C-1', 'C-1 대화', undefined],
  ['/task/T-2', 'T-2 T-2 작업', '진행'], ['/c/C-1/task/T-2/record', 'C-1 대화', '기록'],
  ['/c/C-1/task/T-2/piece/p4/context', 'C-1 대화', '맥락'], ['/task/T-2/piece/p4', 'T-2 T-2 작업', '명령'],
  ['/settings/models', '모델', undefined], ['/settings/models/', '모델', undefined], ['/usage', '사용량', undefined], ['/usage/', '사용량', undefined],
  ['/settings/models/extra', '새 대화', undefined], ['/task/usage', 'usage usage 작업', '진행'],
])('the address %s opens %s', async (path, heading, tab) => {
  const waiting = task('usage', {round: 0, started_at: null, display_status: 'waiting', status: 'waiting'})
  server.tasks = [task('T-2'), waiting]
  server.details = {'T-2': detail(task('T-2'), {pieces: [piece('p4', '네 번째 조각')]}), usage: detail(waiting)}
  server.conversations = [view('C-1')]
  await open(path)
  await until(() => {
    expect(text('h1')).toBe(heading)
    expect(selectedTab()).toBe(tab)
  })
  if (path === '/task/usage') expect(document.querySelector('.task-meta')).toBeNull()
  if (path.includes('/piece/')) expect(text('.piece-title')).toBe('네 번째 조각')
})

it('streams the answer into the open conversation, restarts it and replaces it with the finished turn', async () => {
  server.conversations = [view('C-1', {status: 'working', stream: 'alpha'}), view('C-2', {status: 'working'})]
  await open('/c/C-1')
  await ready()
  await until(() => expect(text('.chat')).toContain('alpha'))
  const send = (conversation: string, words: string, restart = false) => {
    // The server's view keeps the same text, so a reread agrees with the stream.
    if (conversation === 'C-1') server.conversations[0].stream = (restart ? '' : server.conversations[0].stream) + words
    source().emit('delta', {conversation, restart, text: words})
  }
  send('C-2', 'other')
  send('C-1', ' beta')
  await until(() => expect(text('.chat')).toContain('alpha beta'))
  expect(text('.chat')).not.toContain('other')
  send('C-1', 'gamma', true)
  await until(() => expect(text('.chat')).toContain('gamma'))
  expect(text('.chat')).not.toContain('alpha')
  Object.assign(server.conversations[0], {status: 'idle', stream: '',
    items: [{id: 1, kind: 'assistant', text: 'final answer', recorded_at: '2026-12-08T00:00:00Z'}]})
  source().emit('turn', {conversation: 'C-1', role: 'assistant'}, '2')
  source().emit('status', {conversation: 'C-1', role: 'idle'}, '3')
  await until(() => expect(text('.chat')).toContain('final answer'))
  expect(text('.chat')).not.toContain('gamma')
})

it('stops reading while the tab is hidden and resumes after the last event when it is shown again', async () => {
  fakeClock()
  server.tasks = [task('T-1', {title: 'loaded'})]
  await open('/')
  await until(() => expect(text('nav')).toContain('loaded'))
  // Wait for the first ready's reread so later reads can only come from later events.
  server.tasks = [task('T-1', {title: 'snapshot'})]
  await ready()
  await until(() => expect(text('nav')).toContain('snapshot'))
  server.tasks = [task('T-1', {title: 'snapshot', round: 2})]
  source().emit('piece', {task: 'T-1'}, '17')
  setHidden(true)
  expect(FakeSource.all[0].closed).toBe(true)
  const reads = requested('/api/tasks')
  await vi.advanceTimersByTimeAsync(2000)
  expect(requested('/api/tasks')).toBe(reads)
  expect(text('nav')).toContain('회차 1')
  setHidden(false)
  setHidden(false)
  expect(FakeSource.all.map(s => s.url)).toEqual(['/api/events', '/api/events?after=17'])
  source().emit('check', {task: 'T-9'}, '18')
  source().emit('ready', 1, '18')
  await until(() => {
    expect(status()).toBe('놓친 사건 1개를 받음')
    expect(text('nav')).toContain('회차 2')
  })
  await vi.advanceTimersByTimeAsync(3000)
  await until(() => expect(status()).toBe('연결됨'))
})

it('a dropped stream reconnects by itself, shows the missed count and rereads only what changed', async () => {
  server.tasks = [task('T-1', {title: 'before ready'})]
  await open('/')
  await until(() => expect(text('nav')).toContain('before ready'))
  server.tasks = [task('T-1', {title: 'first snapshot'})]
  await ready()
  await until(() => expect(text('nav')).toContain('first snapshot'))
  const projects = requested('/api/projects')
  source().onerror!()
  await until(() => expect(status()).toBe('다시 연결 중… (놓친 사건만 받음)'))
  expect(requested('/api/health')).toBe(1)
  server.tasks = [task('T-1', {title: 'missed'})]
  source().emit('decision', {task: 'T-1'}, '1')
  source().emit('ready', 1, '1')
  await until(() => {
    expect(status()).toBe('놓친 사건 1개를 받음')
    expect(text('nav')).toContain('missed')
  })
  expect(FakeSource.all).toHaveLength(1)
  expect(requested('/api/projects')).toBe(projects)
})

it('task events refresh the task list and a reset frame rereads the screen once', async () => {
  server.tasks = [task('T-1')]
  server.details = {'T-1': detail(task('T-1'))}
  await open('/task/T-1')
  await ready()
  for (const kind of ['decision', 'piece', 'round_end', 'task_status', 'landing', 'message']) {
    server.tasks = [task('T-1', {title: kind+' seen'})]
    source().emit(kind, {task: 'T-1'}, kind)
    await until(() => expect(text('nav')).toContain(kind+' seen'))
  }
  const before = {tasks: requested('/api/tasks'), detail: requested('/api/tasks/T-1'), projects: requested('/api/projects')}
  server.tasks = [task('T-1', {title: 'after reset'})]
  server.details = {'T-1': detail(task('T-1', {title: 'after reset'}))}
  source().emit('model_response', {task: 'T-1'}, '7')
  source().emit('decision', {task: 'T-1'}, '8')
  source().emit('reset', 509, '509')
  await until(() => {
    expect(text('nav')).toContain('after reset')
    expect(text('h1')).toContain('after reset')
    expect(requested('/api/projects')).toBe(before.projects+1)
  })
  expect(requested('/api/tasks')).toBe(before.tasks+1)
  expect(requested('/api/tasks/T-1')).toBe(before.detail+1)
})

it('the task panel rereads only for the task it shows', async () => {
  fakeClock()
  server.tasks = [task('T-1'), task('T-2')]
  server.details = {'T-1': detail(task('T-1'), {rounds: [round], pieces: [piece('p1', 'first step')]}), 'T-2': detail(task('T-2'), {rounds: [round], pieces: [piece('p1', 'other step')]})}
  await open('/task/T-1')
  await until(() => expect(text('#panel-body')).toContain('first step'))
  server.details['T-1'] = detail(task('T-1'), {rounds: [round], pieces: [piece('p1', 'snapshot step')]})
  await ready()
  await until(() => expect(text('#panel-body')).toContain('snapshot step'))
  const reads = requested('/api/tasks/T-1')
  // Counts are checked after a later visible change, so a stray read would already have happened.
  source().emit('model_request', {task: 'T-2'}, '1')
  await vi.advanceTimersByTimeAsync(1000)
  const old = 'go:pkg/TestOld', fresh = 'go:pkg/TestNew'
  const suite = {stage: 'checks', index: 0, command: 'go test ./...', exit: 1, elapsed_ns: 3e9, tail: '', observed_failures: [old]}
  const acceptance = {...suite, stage: 'acceptance', command: 'go test -short .', observed_failures: [old, fresh], new_failures: [fresh]}
  const missing = {...suite, index: 1, command: 'npm test', observed_failures: ['cmd:npm test']}
  const verdict = {Snapshot: '', Checks: [suite, acceptance], base_checks: [suite, missing],
    base_failures: {keys: [old, 'cmd:npm test'], excluded_from: [suite, acceptance].map(({stage, index, command}) => ({stage, index, command, keys: [old]}))},
    new_failures: [fresh], unusable_checks: [missing.command], Flags: null, Review: {findings: null},
    current_check_times: {checks_total_ns: 3e9}, Pass: false, Reason: '', repeat_count: 2, intervention_stage: 'piece_fix'}
  const usage = {new_input: 80, cached_input: 20, output: 9, cache_percent: 20, cache_unknown: 0}
  server.details['T-1'] = detail(task('T-1', {intervention_stage: 'piece_fix', usage: {...usage, new_input: 119800000, cache_unknown: 1}}), {
    baseline: {complete:true, failures: verdict.base_checks},
    roles: [{role: 'implementer', usage}, {role: 'gate-init', usage}], rounds: [{...round, verdict, usage: {...usage, new_input: 160}}],
    pieces: [{...piece('p1', 'second step'), usage}]})
  source().emit('baseline', {task: 'T-1'}, '2')
  await vi.advanceTimersByTimeAsync(1000)
  await until(() => expect(text('#panel-body')).toContain('second step'))
  expect(text('.piece-context .token-usage')).toBe('80 · 9 · 20%')
  expect(text('.now-phone .token-usage')).toBe('160 · 9 · 20%')
  expect(text('.round > summary .token-usage')).toBe('160 · 9 · 20%')
  expect(text('.role-usage summary')).toBe('119.8m · 9 · 20% · ?1')
  document.querySelector<HTMLElement>('.role-usage summary')!.click()
  expect(document.querySelector('.role-usage[open]')?.textContent).toContain('구현자80 · 9 · 20%')
  expect(text('.role-usage[open]')).toContain('검사 정의 생성80 · 9 · 20%')
  expect(text('.gate .sect')).toContain('검사 3초')
  expect(text('.now-phone')).toContain('개입 2/4 담당 조각 재수정')
  expect(text('#panel-body')).toContain('원래 코드에서 실패한 검사 2개 · 판정 제외 1개')
  const pinnedRow = Array.from(document.querySelectorAll('.gate tr')).find(row => row.textContent?.includes('인수 · go test -short .'))
  expect(pinnedRow?.textContent).toContain('새 실패')
  expect(pinnedRow?.nextElementSibling?.textContent).toContain('기준선과 같아 뺀 키 · ' + old)
  expect(pinnedRow?.nextElementSibling?.textContent).toContain('새 실패 · ' + fresh)
  expect(requested('/api/tasks/T-1')).toBe(reads+1)
  // An event just before the person switches tasks does not reread the panel they moved to.
  source().emit('function_call_output', {task: 'T-1'}, '3')
  click('T-2 T-2 작업', 'nav')
  await until(() => expect(text('#panel-body')).toContain('other step'))
  expect(text('#panel-body')).not.toContain('원래 코드에서 실패한 검사')
  const other = requested('/api/tasks/T-2')
  await vi.advanceTimersByTimeAsync(1000)
  server.details['T-2'] = detail(task('T-2'), {rounds: [round], pieces: [piece('p1', 'other step 2')]})
  source().emit('model_response', {task: 'T-2'}, '4')
  await vi.advanceTimersByTimeAsync(1000)
  await until(() => expect(text('#panel-body')).toContain('other step 2'))
  expect(requested('/api/tasks/T-2')).toBe(other+1)
  expect(requested('/api/tasks/T-1')).toBe(reads+1)
})

it('the log tab filters commands by failure, running state and truncated output', async () => {
  fakeClock()
  const session = {id: 1, role: 'implementer', piece: 'p1', started_at: '2026-12-08T00:00:00Z', ended_at: null as string | null,
    context_tokens: null, context_window: null, context_usage: null, usage: emptyUsage}
  const command = (id: number, command: string, exit_code: number | null, stopped = '', truncated = false) =>
    ({id, command, exit_code, stopped, truncated, output_tail: [], output_bytes: 0})
  server.tasks = [task('T-1')]
  server.details = {'T-1': detail(task('T-1'), {sessions: [session]})}
  server.transcripts = {'T-1/1': {commands: [command(1, 'cmd-ok', 0), command(2, 'cmd-fail', 1, '', true),
    command(3, 'cmd-live', null), command(4, 'cmd-timeout', null, 'timeout')]}}
  await open('/task/T-1/log')
  await ready()
  const visible = () => ['cmd-fail', 'cmd-live', 'cmd-ok', 'cmd-timeout'].filter(c => text('#panel-body').includes(c))
  await until(() => expect(visible()).toEqual(['cmd-fail', 'cmd-live', 'cmd-ok', 'cmd-timeout']))
  for (const [label, want] of [['실패', ['cmd-fail', 'cmd-timeout']], ['도는 중', ['cmd-live']], ['잘림', ['cmd-fail']]] as const) {
    click(label, '#panel-body')
    await until(() => expect(visible()).toEqual(want))
  }
  // Once the session ends, nothing in it is still running.
  server.details['T-1'] = detail(task('T-1'), {sessions: [{...session, ended_at: '2026-12-08T00:10:00Z'}]})
  source().emit('model_response', {task: 'T-1'}, '2')
  await vi.advanceTimersByTimeAsync(1000)
  click('도는 중', '#panel-body')
  await until(() => expect(visible()).toEqual([]))
})

it('an answer shows safe links, tables and code but no raw HTML', async () => {
  const answer = '[안전](https://example.com) [위험](javascript:alert) <img src=x>\n\n```go\n<x>\n```\n\n| 이름 | 값 |\n| --- | --- |\n| **회차** | 2 |'
  server.conversations = [view('C-1', {items: [{id: 1, kind: 'assistant', text: answer, recorded_at: '2026-12-08T00:00:00Z'}]})]
  await open('/c/C-1')
  await until(() => expect(text('.chat')).toContain('안전'))
  const chat = document.querySelector('.chat')!
  expect(Array.from(chat.querySelectorAll('a'), a => [a.textContent, a.getAttribute('href'), a.rel])).toEqual([['안전', 'https://example.com/', 'noopener noreferrer']])
  expect(chat.textContent).toContain('위험')
  expect(chat.querySelector('img')).toBeNull()
  expect(chat.querySelector('pre code')?.textContent).toBe('<x>')
  expect(Array.from(chat.querySelectorAll('th'), th => th.textContent)).toEqual(['이름', '값'])
  expect(chat.querySelector('td strong')?.textContent).toBe('회차')
})

const asking = (over: object) => view('C-1', {status: 'permission',
  pending: {id: 'p', action: 'shell', target: 'echo ok', tool: 'shell', rule: null, summary: '…', ...over}})

it('a one-time approval card shows the reason and the whole environment', async () => {
  const env = {LABEL: '가'.repeat(160), COLOR: 'blue'}
  server.conversations = [asking({env, reason: '모델이 준 환경 변수'})]
  await open('/c/C-1')
  await until(() => expect(text('.permit')).toContain('허락 기다림'))
  expect(text('.permit')).toContain('모델이 준 환경 변수')
  for (const [name, value] of Object.entries(env)) expect(text('.permit')).toContain(name+'='+value)
  expect(Array.from(document.querySelectorAll('.permit button'), b => b.textContent)).toEqual(['이번만 허용', '거부…'])
})

it('a registration card lists the design files and shows the project contract folded', async () => {
  server.conversations = [asking({action: 'theora', target: 'task_add', tool: 'task_add', summary: '',
    spec: {design: ['docs/설계.md', 'docs/흐름.md'], outcome: '원문 보존', criteria: [], out_of_scope: [], constraints: [], base: 'main'},
    contract_name: 'AGENTS.md', contract_text: 'go test ./...'})]
  await open('/c/C-1')
  await until(() => expect(text('.permit')).toContain('원문 보존'))
  expect(text('.permit')).toContain('docs/설계.md\ndocs/흐름.md')
  const row = Array.from(document.querySelectorAll('.permit tr')).find(r => r.querySelector('th')?.textContent === '프로젝트 계약')
  expect(row?.querySelector('details:not([open]) > summary')?.textContent).toBe('AGENTS.md')
  expect(row?.querySelector('details > pre')?.textContent).toBe('go test ./...')
})

it('denying asks for the reason in a dialog and sends it', async () => {
  server.conversations = [asking({reason: 'r'})]
  await open('/c/C-1')
  await until(() => expect(text('.permit')).toContain('허락 기다림'))
  click('거부…', '.permit')
  const input = await vi.waitUntil(() => document.querySelector<HTMLInputElement>('input[aria-label="거부 이유"]'))
  expect(input.closest('dialog[aria-modal="true"]')).toBeTruthy()
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, '필요 없음')
  input.dispatchEvent(new Event('input', {bubbles: true}))
  click('거부 보내기', 'dialog')
  await until(() => expect(server.requests).toContainEqual({path: '/api/conversations/C-1/permissions/p', body: {decision: 'deny', reason: '필요 없음'}}))
})
