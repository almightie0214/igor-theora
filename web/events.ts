import { request } from './api'
import { loginNotice, onLoginChange } from './login'
import type { Attention } from './attention'
import { listenBehind } from './behind'
import { tellProject } from './projectEvents'
import type { NoticeKind } from './sound'
import { hearUpdate } from './updates'

const stateKinds = ['decision', 'piece', 'round_end', 'task_status', 'landing', 'message']

// EventSource only dispatches named events to listeners for that exact name.
const detailKinds = [
  'round_start', 'gate_verdict', 'check', 'task_stage', 'model_request', 'model_response',
  'function_call', 'function_call_output', 'snapshot', 'mcp', 'compaction',
  'window_refresh', 'memo_model_request', 'memo_model_response', 'memo_window_refresh', 'attachment_refused',
]

/** One message of the reply being written: its words so far and when it began. ended is set once it is written:
 * it stays in sight until the conversation is read with it. */
export interface StreamPart { text: string; at: string; ended?: number }
/** What the reply gained. start is set when the words begin another message of the turn. */
export interface Delta { conversation: string; restart?: boolean; text: string; start?: string }
export function streamParts(previous: StreamPart[], delta: Delta): StreamPart[] {
  const parts = delta.restart ? [] : [...previous]
  if (!delta.text) return parts
  if (delta.start || !parts.length) parts.push({text: '', at: delta.start ?? new Date().toISOString()})
  const last = parts.length - 1
  parts[last] = {...parts[last], text: parts[last].text + delta.text}
  return parts
}

/** What the stream tells a conversation that is on the screen. */
export interface ChatHooks {
  /** The reply went on, or without words, a message of it ended. */
  stream(delta?: Delta): void
  commandOutput(line: string): void
  /** Tasks whose sessions, pieces or status changed, and whether background commands of the conversation did. */
  agents(taskIds: Set<string>, background: boolean): void
  /** Its shell tabs or background commands changed. */
  terminals(): void
  /** Its pages of the browser are others, or one shows something else. */
  pages(): void
  /** What a model or the person made of its changes is another. run: a review of them started or ended. */
  review(run: boolean): void
  reread(): void
  /** The stream broke off, and words may have been missed. */
  broken(): void
  /** The stream is back. What it tells of only once may have been missed. */
  back(): void
}

/** The conversations on the screen, each once. */
const shown = new Map<string, ChatHooks>()
/** Tells a conversation what goes on in it, until what this returns is called. */
export function watchChat(id: string, hooks: ChatHooks) {
  shown.set(id, hooks)
  return () => { if (shown.get(id) === hooks) shown.delete(id) }
}

/** What shows more of a Task than its line, besides the panel. */
const watchers = new Map<() => void, string>()
/** Tells when something in a Task changed, until what this returns is called. */
export function watchTask(id: string, reread: () => void) {
  watchers.set(reread, id)
  return () => { watchers.delete(reread) }
}

export const rereadChats = () => shown.forEach(chat => chat.reread())

type Hooks = {
  settings(): void
  /** Something that runs by itself, or a turn of it. */
  schedules(): void
  /** Conversations changed that the lists tell of. */
  conversations(): void
  /** The Tasks on the screen. */
  currentTasks(): string[]
  refreshState(taskIds: Set<string>): void
  /** What the conversations and Tasks named show now, null for one that is gone. whole: these are all there are. */
  attention(items: Record<string, Attention | null>, whole: boolean): void
  /** Something the person wants to hear of. */
  sound(told: {kind: NoticeKind; at: string}): void
  refreshDetail(): void
  reset(): void
  connection(state: 'connecting' | 'open' | 'error'): void
}

const soonest = 3000, latest = 30_000

export function connectEvents(hooks: Hooks) {
  let stream: EventSource | null = null, behind: (() => void) | undefined, gone = false
  let cursor = ''
  let reconnecting = false, reopened = false
  let retry: ReturnType<typeof setTimeout> | undefined, pause = soonest

  let frame: number | undefined
  let detailTimer: ReturnType<typeof setTimeout> | undefined
  let lastDetail = -Infinity
  let dirtyTasks = new Set<string>()
  let dirtyState = new Set<string>()
  let conversations = new Set<string>()
  let agentTasks = new Set<string>()
  let background = new Set<string>()
  let terminals = new Set<string>()
  let files = new Set<string>()
  let resetPending = false

  function schedule() {
    if (frame === undefined && !document.hidden) frame = requestAnimationFrame(flush)
  }

  function flush() {
    frame = undefined
    const ids = dirtyState
    dirtyState = new Set()
    if (resetPending) {
      dirtyTasks = new Set()
      lastDetail = Date.now()
      clearTimeout(detailTimer)
      detailTimer = undefined
    }
    if (conversations.size) {
      hooks.conversations()
      for (const id of conversations) shown.get(id)?.reread()
      conversations = new Set()
    }
    if (agentTasks.size || background.size) {
      for (const [id, chat] of shown) chat.agents(agentTasks, background.has(id))
      agentTasks = new Set()
      background = new Set()
    }
    for (const id of terminals) shown.get(id)?.terminals()
    terminals = new Set()
    for (const repo of files) tellProject(repo)
    files = new Set()
    if (resetPending) {
      resetPending = false
      tellProject()
      hooks.reset()
      watchers.forEach((_, reread) => reread())
    } else if (ids.size) {
      hooks.refreshState(ids)
    }
    if (!dirtyTasks.size) return
    const remaining = lastDetail + 1000 - Date.now()
    if (remaining > 0) {
      detailTimer ??= setTimeout(() => {
        detailTimer = undefined
        schedule()
      }, remaining)
      return
    }
    const ready = dirtyTasks
    dirtyTasks = new Set()
    lastDetail = Date.now()
    if (hooks.currentTasks().some(id => ready.has(id))) hooks.refreshDetail()
    for (const [reread, id] of watchers) if (ready.has(id)) reread()
  }

  /** The Tasks on the screen that are read again when something in them changes. */
  const seen = () => new Set([...hooks.currentTasks(), ...watchers.values()])

  function interrupted() {
    reconnecting = true
    shown.forEach(chat => chat.broken())
  }

  function close() {
    stream?.close()
    stream = null
    clearTimeout(retry)
    behind?.()
    behind = undefined
    if (frame !== undefined) cancelAnimationFrame(frame)
    frame = undefined
    clearTimeout(detailTimer)
    detailTimer = undefined
    interrupted()
  }

  function hear(type: string, data: string) {
    if (type === 'sound') return hooks.sound(JSON.parse(data))
    const {items, whole} = JSON.parse(data)
    hooks.attention(items, whole)
  }

  // In the background a tab hears only of new states and of sounds. A phone hears nothing: its battery counts, and it gets notices.
  function open() {
    if (gone || loginNotice()) return
    if (document.hidden) {
      if (!matchMedia('(hover: none)').matches) behind = listenBehind(hear)
      return
    }
    hooks.connection('connecting')
    const source = new EventSource(cursor ? '/api/events?after=' + cursor : '/api/events')
    stream = source
    source.onerror = () => {
      if (stream !== source) return
      interrupted()
      hooks.connection('error')
      const ended = () => stream === source && source.readyState === EventSource.CLOSED
      // The browser itself tries again after a lost connection, but not after an answer like the one a proxy gives while
      // the console is away.
      function later() {
        if (!ended()) return
        clearTimeout(retry)
        retry = setTimeout(() => { if (ended()) { close(); open() } }, pause)
        pause = Math.min(pause * 2, latest)
      }
      // EventSource hides the HTTP status. Check the same authenticated origin.
      void request('/api/health').then(() => {
        if (!ended() || reopened) return later()
        reopened = true
        close()
        open()
      }, later)
    }
    const receive = (event: MessageEvent<string>) => {
      if (stream !== source) return
      if (event.type === 'attention' || event.type === 'sound') return hear(event.type, event.data)
      if (event.type === 'settings') {
        hooks.settings()
        return
      }
      if (event.type === 'schedules') return hooks.schedules()
      if (event.type === 'update') return hearUpdate(JSON.parse(event.data))
      if (event.type === 'files' || event.type === 'git_line') {
        const {repo, line} = JSON.parse(event.data)
        if (event.type === 'git_line') return tellProject(repo, line)
        files.add(repo)
        return schedule()
      }
      if (event.type === 'background' || event.type === 'terminal') {
        const {conversation} = JSON.parse(event.data)
        if (shown.has(conversation)) {
          terminals.add(conversation)
          if (event.type === 'background') background.add(conversation)
          schedule()
        }
        return
      }
      if (event.type === 'page') {
        shown.get(JSON.parse(event.data).conversation)?.pages()
        return
      }
      if (event.type === 'review') {
        const {conversation, run} = JSON.parse(event.data)
        shown.get(conversation)?.review(run)
        return
      }
      if (event.type === 'canvas') {
        shown.get(JSON.parse(event.data).conversation)?.reread()
        return
      }
      if (event.type === 'command_output') {
        const {conversation, line} = JSON.parse(event.data)
        shown.get(conversation)?.commandOutput(line)
        return
      }
      if (event.type === 'delta') {
        const delta: Delta = JSON.parse(event.data)
        shown.get(delta.conversation)?.stream(delta)
        return
      }
      if (event.type === 'list') {
        // A conversation's row changed without an event of its own: pinned, or words left in its box. One that is named is
        // read again itself: another forked off it.
        conversations.add(JSON.parse(event.data).conversation ?? '')
        schedule()
        return
      }
      const first = !cursor
      cursor = event.lastEventId
      if (event.type === 'ready') {
        // Without a cursor the stream starts at the server tip, so reread the snapshot once.
        if (first) resetPending = true
        else if (reconnecting) {
          hooks.settings()
          tellProject()
          shown.forEach(chat => chat.back())
          dirtyTasks = seen()
        }
        reconnecting = false
        reopened = false
        pause = soonest
        hooks.connection('open')
      } else if (event.type === 'reset') {
        resetPending = true
      } else {
        const {task, conversation, role} = JSON.parse(event.data)
        if (conversation) {
          conversations.add(conversation)
          if (event.type === 'turn' && role === 'assistant' || event.type === 'status' && role !== 'asking') shown.get(conversation)?.stream()
        }
        if (event.type === 'message') for (const id of shown.keys()) conversations.add(id)
        if (stateKinds.includes(event.type)) dirtyState.add(task)
        if (task && (event.type === 'session' || stateKinds.includes(event.type))) agentTasks.add(task)
        if (task && seen().has(task)) dirtyTasks.add(task)
      }
      if (conversations.size || agentTasks.size || resetPending || dirtyState.size || (dirtyTasks.size && detailTimer === undefined)) schedule()
    }
    for (const kind of [...stateKinds, ...detailKinds, 'settings', 'schedules', 'update', 'attention', 'sound', 'list', 'delta', 'command_output', 'sandbox', 'background', 'terminal', 'page', 'files', 'git_line', 'review', 'canvas', 'session', 'turn', 'permission', 'question', 'plan', 'status', 'todo', 'reset', 'ready']) {
      source.addEventListener(kind, receive as EventListener)
    }
    schedule()
  }

  function visibility() {
    reopened = false
    pause = soonest
    close()
    open()
  }

  // A browser keeps a page that was left, to go back to. Until then it is of no use to anyone.
  function turn(e: PageTransitionEvent) {
    if (!e.persisted) return
    gone = e.type === 'pagehide'
    visibility()
  }

  const unsubscribe = onLoginChange(() => {
    const notice = loginNotice()
    if (notice && !notice.checking) close()
    if (!notice && !stream && !behind) open()
  })
  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pagehide', turn)
  window.addEventListener('pageshow', turn)
  open()
  return () => {
    unsubscribe()
    document.removeEventListener('visibilitychange', visibility)
    window.removeEventListener('pagehide', turn)
    window.removeEventListener('pageshow', turn)
    close()
  }
}
