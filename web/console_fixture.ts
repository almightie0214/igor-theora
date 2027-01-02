import { afterEach, beforeEach, expect, vi } from 'vitest'
import type { Root } from 'react-dom/client'
import type { Conversation, View } from './conversation'
import type { Task } from './api'
import type { Detail } from './detail'

const page = vi.hoisted(() => ({root: undefined as Root | undefined}))
// The production entry point mounts on import. Retain its real root to close or reload the page.
vi.mock('react-dom/client', async load => {
  const client = await load<typeof import('react-dom/client')>()
  return {...client, createRoot: (...args: Parameters<typeof client.createRoot>) => page.root = client.createRoot(...args)}
})

// Use one recorded time for console entries in the sample project.
export const stamp = '2026-12-01T12:00:00Z'
// Supply the initial token totals of an unused Task.
export const usage = {calls: 0, input: 0, new_input: 0, cached_input: 0, cache_write: 0, output: 0, cache_percent: null, cache_unknown: 0, cache_write_unknown: 0}
const repo = '/orchard'
// Supply the waiting Task shown in both the sidebar and the detail panel.
export const task: Task = {id: 'T-12', title: 'Harvest report', repo, base: 'main', status: 'waiting', display_status: 'waiting',
  end_reason: '', round: 0, intervention_stage: null, usage, elapsed_ms: 0, registered_at: stamp, started_at: null, ended_at: null, last_event_at: null, stop_reason: null}
let replies: Map<string, unknown>
let inflight = 0

// Keep the words not sent yet as the server does: a save replaces them, words put aside join a list whose last cleared
// one is replaced, and a file is stored under the extension of its kind.
function keepDrafts(path: string) {
  let input = {text: '', files: [], comments: []}
  let stash: {id: number; erased?: boolean}[] = []
  let last = 0
  replies.set(path + '/drafts', (options: RequestInit) => {
    if (options.method === 'PUT') {
      const change = JSON.parse(String(options.body))
      input = change.input ?? input
      stash = stash.filter(aside => aside.id !== change.drop && !(aside.erased && change.stash?.erased))
      if (change.stash) stash = [...stash, {...change.stash, id: ++last}]
    }
    return Response.json({input, stash})
  })
  replies.set(path + '/drafts/files', (_: RequestInit, url: URL) => {
    const name = url.searchParams.get('name')!
    return Response.json({name, stored: 'stored-' + name})
  })
}

// Serve a conversation, its list entry beside other served conversations and its read receipt, and return its browser address.
/** A row as the server lists an archived conversation: nothing of what a live one has. */
export function archivedConversation(id: string, title: string) {
  const row: Conversation = {id, title, project: repo, status: 'idle', created_at: stamp, opened_at: stamp, archived: true}
  replies.set('/api/conversations', [row, ...(replies.get('/api/conversations') as Conversation[] | undefined ?? [])])
}
export function conversation(fields: Partial<View> = {}) {
  const view: View = {id: 'spring', title: 'Spring planting', project: repo, folder: repo, status: 'idle', created_at: stamp, opened_at: stamp, active_at: stamp, seen_at: stamp, usage, elapsed_ms: 0,
    mode: 'default', model: {provider: 'openai', model: 'fixture', effort: 'medium'}, tasks: [], items: [], words: [], todos: [], turns: [], forks: [], sides: [], allowed: 0, canvas: {frames: 0, rev: 0},
    sent: [], waiting: [], stream: [], pending: null, jobs: [], run: 'r1', ...fields}
  view.words = fields.words ?? view.items.flatMap(it => it.kind === 'human' ? [{seq: it.seq!, summary: it.text!, answer: '', recorded_at: it.recorded_at}] : [])
  const listed = replies.get('/api/conversations')
  replies.set('/api/conversations', [view, ...(Array.isArray(listed) ? listed.filter((c: View) => c.id !== view.id) : [])])
  replies.set('/api/conversations/' + view.id, view)
  replies.set('/api/seen', {})
  if (!replies.has('/api/conversations/' + view.id + '/drafts')) keepDrafts('/api/conversations/' + view.id)
  replies.set('/api/places', (options: RequestInit) => {
    const {ids, ...to} = JSON.parse(String(options.body))
    replies.set('/api/conversations', (replies.get('/api/conversations') as View[]).map(c => ids.includes(c.id) ? {...c, ...to} : c))
    sendEvent('list', {})
    return Response.json({ok: true})
  })
  return '/c/' + view.id
}

// Serve a Task in both the sidebar and its detail panel, and return its browser address.
export function taskDetails(fields: Partial<Detail> = {}) {
  const detail: Detail = {summary: task, roles: [], rounds: [], pieces: [], sessions: [], decisions: [], origin: null,
    messages: [], stage: null, landing: null, provider_switches: [], ...fields}
  replies.set('/api/tasks', [detail.summary])
  replies.set('/api/tasks/' + detail.summary.id, detail)
  replies.set('/api/tasks/' + detail.summary.id + '/spans', {spans: []})
  return '/task/' + detail.summary.id
}

let connection: ConsoleEvents | undefined
// Deliver named SSE events only while the console has an active subscription.
class ConsoleEvents extends EventTarget {
  static readonly CLOSED = 2
  ready = false
  readyState = 1
  onerror?: () => void
  constructor(readonly url: string) {
    super()
    connection = this
    queueMicrotask(() => {this.send('ready', 1); this.ready = true})
  }
  send(kind: string, data: unknown) {
    if (this.url.endsWith('only=attention') && kind !== 'attention') return
    this.dispatchEvent(new MessageEvent(kind, {data: JSON.stringify(data), lastEventId: '1'}))
  }
  close() { if (connection === this) connection = undefined }
}

// A terminal's WebSocket to the console: the test reads what the page sent and plays the console's side.
export class ConsoleSocket extends EventTarget {
  static opened: ConsoleSocket[] = []
  static readonly OPEN = 1
  static readonly CLOSED = 3
  readyState = 0
  binaryType = 'blob'
  sent: unknown[] = []
  onopen: ((e: Event) => void) | null = null
  onmessage: ((e: MessageEvent) => void) | null = null
  onclose: ((e: CloseEvent) => void) | null = null
  constructor(readonly url: string) {
    super()
    ConsoleSocket.opened.push(this)
    queueMicrotask(() => { this.readyState = 1; this.onopen?.(new Event('open')) })
  }
  send(data: unknown) { this.sent.push(data) }
  close() { this.readyState = 3 }
  /** The connection drops without the console ending the stream, as a phone's does while asleep. */
  drop() { this.readyState = 3; this.onclose?.(new CloseEvent('close', {code: 1006})) }
  /** The console sends output bytes, or its {"end"} message. */
  receive(data: string | Uint8Array) { this.onmessage?.(new MessageEvent('message', {data: typeof data === 'string' ? data : data.buffer})) }
}

// Wake on DOM updates and repeat the lookup until the requested content appears.
function find<T>(read: () => T | undefined | null, description: string): Promise<T> {
  const found = read()
  if (found) return Promise.resolve(found)
  return new Promise((resolve, reject) => {
    const changes = new MutationObserver(() => {
      const value = read()
      if (value) {clearTimeout(timeout); changes.disconnect(); resolve(value)}
    })
    const timeout = setTimeout(() => {changes.disconnect(); reject(new Error('Missing on screen: ' + description))}, 3000)
    changes.observe(document.documentElement, {childList: true, attributes: true, characterData: true, subtree: true})
  })
}
// Find rendered content by selector and optional visible text.
export function element(selector: string, text = '') {
  return find(() => Array.from(document.querySelectorAll<HTMLElement>(selector)).find(node => node.textContent?.includes(text)), selector + ' ' + text)
}
// Find rendered content the person can see: outside inert and hidden parts of the page.
export function visible(selector: string, text = '') {
  return find(() => Array.from(document.querySelectorAll<HTMLElement>(selector)).find(node =>
    !node.closest('[inert],[hidden]') && node.textContent?.includes(text)), 'visible ' + selector + ' ' + text)
}
// Find a console action by its visible or accessible label.
// What a button says, without the marks only the eye gets.
const said = (node: HTMLElement) => [...node.childNodes].filter(n => !(n instanceof Element) || n.getAttribute('aria-hidden') !== 'true').map(n => n.textContent).join('').trim()
export function button(label: string) {
  return find(() => Array.from(document.querySelectorAll('button')).find(node =>
    node.getAttribute('aria-label') === label || said(node) === label), label)
}
// Open one of the message box's choices and read its rows, each with what it does when picked.
export async function choices(name: string) {
  (await element(`.cbox button[aria-label^="${name}: "]`)).click()
  await element('.pick-pop [role=option]')
  return Array.from(document.querySelectorAll<HTMLElement>('.pick-pop [role=option]'))
}
// Pick one of them by its name.
export async function choose(name: string, value: string) {
  const row = (await choices(name)).find(row => row.querySelector('.ell')?.textContent === value)
  expect(row, value).toBeDefined()
  row!.click()
}
// Put words in a box as typing does, with the cursor after them or where it is asked to be.
export function write(input: HTMLTextAreaElement | HTMLInputElement, value: string, cursor = value.length) {
  input.focus()
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(input), 'value')!.set!.call(input, value)
  input.setSelectionRange(cursor, cursor)
  input.dispatchEvent(new Event('input', {bubbles: true}))
}
// Open the full console at a browser address in a new window, or again in the one it is in. Saved preferences stay.
export async function open(path: string, again = false) {
  page.root?.unmount()
  if (!again) sessionStorage.clear()
  document.documentElement.classList.remove('light', 'dark')
  history.replaceState(null, '', path)
  document.body.innerHTML = '<div id="root"></div>'
  vi.resetModules()
  await import('./main')
  // Ready once the event stream has replayed and the reads it starts in the next frame have answered and been drawn.
  await vi.waitFor(() => expect(connection?.ready).toBe(true), {timeout: 3000, interval: 5})
  await new Promise(requestAnimationFrame)
  await new Promise(resolve => setTimeout(resolve))
  await vi.waitFor(() => expect(inflight === 0 && !!document.querySelector('nav .quota-menu')).toBe(true), {timeout: 3000, interval: 5})
}

const browser = (window as unknown as {happyDOM: {setViewport(size: {width: number}): void}}).happyDOM
beforeEach(() => {
  browser.setViewport({width: 1440})
  replies = new Map<string, unknown>([
    ['/api/voice/engine', {mode:'none',models:[],supported:true}], ['/api/voice/ready', {ok:true}], ['/api/voice/speaker', {supported:true,installed:false,installing:false,voice:'F1',voices:['F1','F2','M1'],size_bytes:154e6,disk_bytes:0,error:'',last_error:''}],
    ['/api/settings/providers', {custom_providers:[]}], ['/api/settings/console', (options: RequestInit) => {
      if (options.method === 'PUT') settings = {...settings, ...JSON.parse(String(options.body))}
      return Response.json(settings)
    }],
    ['/api/layouts/wide', null], ['/api/layouts/phone', null], ['/api/tasks', []], ['/api/conversations', []], ['/api/unsent', []], ['/api/find', {found: []}], ['/api/accounts', {accounts: [], providers: []}], ['/api/settings/auto', {companies: []}], ['/api/settings/roles', {roles: {orchestrator: [], implementer: [], reviewer: [], reader: [], judge: []}, auto: [], newer: []}], ['/api/health', {ok:true}],
    ['/api/projects', [{repo, name: 'Orchard'}]], ['/api/projects/branch', {branch: 'main'}], ['/api/projects/changed', {paths: []}],
    ['/api/models/used', {models: [], problems: {}, effort_candidates: []}], ['/api/conversations/defaults', {mode: 'default',model:null}], ['/api/permissions', {rules: []}],
  ])
  keepDrafts('/api')
  let settings = {theme: 'system', accent: 'blue', diff: 'green', keys: {}, group: 'none', rows: [], send: 'enter', reveal: 'word', smooth: true, wrap: false, notify: {ask: {notice: true, sound: false}, done: {notice: true, sound: false}}, notify_when: 'back', notify_words: true, daily: '', favorites: [],
    language: 'ko', languages: [{id: 'ko', name: '한국어'}, {id: 'en', name: 'English'}], editor: '', editors: [], programs: [], shell: '', shells: [{id: 'bash', name: 'Git Bash'}, {id: 'cmd', name: '명령 프롬프트'}]}
  vi.stubGlobal('EventSource', ConsoleEvents)
  inflight = 0
  ConsoleSocket.opened = []
  vi.stubGlobal('WebSocket', ConsoleSocket)
  vi.stubGlobal('fetch', async (path: string, options: RequestInit) => {
    const url = new URL(path, location.href)
    const key = replies.has(url.pathname + url.search) ? url.pathname + url.search : url.pathname
    const value = replies.get(key)
    inflight++
    try {
      if (typeof value === 'function') return await value(options, url)
      return replies.has(key) ? Response.json(value) : Response.json({error: 'Missing fixture for ' + path}, {status: 404})
    } finally { queueMicrotask(() => {inflight--}) }
  })
})
afterEach(async () => {
  page.root?.unmount()
  page.root = undefined
  // Leaving the page saves the words left in the message box.
  await new Promise(resolve => setTimeout(resolve))
  document.body.replaceChildren()
  localStorage.clear()
  document.documentElement.classList.remove('dark', 'light')
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

// Supply the JSON for a console API endpoint, including its query string when needed.
export function reply(path: string, body: unknown) {
  replies.set(path, body)
}

// Send a provider or Task event to the currently connected console tab.
export function sendEvent(kind: string, data: unknown) {
  connection?.send(kind, data)
}

// End the event stream as a proxy does that answers while the console is away: the browser does not try again by itself.
export function endEvents() {
  const ended = connection!
  ended.readyState = ConsoleEvents.CLOSED
  ended.onerror?.()
  return () => connection !== undefined && connection !== ended
}

// Change the emulated browser viewport used by the full console layout.
export function setWidth(width: number) {
  browser.setViewport({width})
}

// Open the models of a role, from the list of roles or from another role.
export async function openRole(name: string) {
  document.querySelector<HTMLButtonElement>('.s-inner button[aria-label="뒤로"]')?.click()
  ;(await element('.s-open button', name)).click()
  await element('.s-inner h2', name)
}
// Choose in a list the browser draws itself.
export function select(list: HTMLElement, value: string) {
  (list as HTMLSelectElement).value = value
  list.dispatchEvent(new Event('change', {bubbles: true}))
}

// Press all four shortcuts on whichever handle the preceding move left focused.
export function moveDownAndBack(handle:HTMLElement, identity:(row:Element)=>string) {
  const row = handle.closest('[data-order-row]')!
  const list = row.parentElement!
  const name = identity(row)
  handle.focus()
  for (const [key,index] of [['ArrowDown',1],['ArrowDown',2],['ArrowUp',1],['ArrowUp',0]] as const) {
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown',{key,altKey:true,bubbles:true}))
    const moved = list.querySelectorAll(':scope > [data-order-row]')[index]
    expect(identity(moved)).toBe(name)
    expect(document.activeElement).toBe(moved.querySelector('.s-grip'))
  }
}
export function press(input: HTMLElement, key: string) {
  input.dispatchEvent(new KeyboardEvent('keydown', {key, bubbles:true, cancelable:true}))
}
