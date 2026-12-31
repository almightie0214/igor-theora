import { useEffect, useRef, useSyncExternalStore } from 'react'
import { errorText, request, conversationEndpoint, startPath } from './api'
import type { Target } from './ChatModel'
import type { PanelComment } from './Code'
import type { Mode } from './conversation'
import { renamed } from './page'
import { say } from './text'
import { toast } from './Toast'
import { afterLogin, LoginRefused, unsaved } from './login'

/** A file attached to words not sent yet. It went to the server when it was attached. */
export interface DraftFile { name: string; stored: string }
/** What the message box holds until it is sent. */
export interface Words { text: string; files: DraftFile[]; comments: PanelComment[] }

/** Words put aside for later, or cleared from the box in one go. */
export interface Aside extends Words { id: number; erased?: boolean }

/** Where a new conversation begins. */
export interface Start { project: string; task: string; mode: Mode | ''; planning: boolean; model: Target | null; /** What stays out of it, as LeaveOut names it. */ left_out?: string[] | null; /** Not in the folder of the project. */ apart?: Apart | null }
/** A worktree of its own: from which branch, empty for the one that the project is on, and whether with what is not committed there. */
export interface Apart { branch: string; changes: boolean; /** Each of these gets the words, in a worktree of its own. */ models?: Target[] }
/** A new conversation whose words were not sent, as the list shows it. */
export interface Unsent { id: number; text: string; attached: number; project: string; task?: string }
interface Kept { input: Words & {id?: number}; stash: Aside[]; start?: Start }

const maxBytes = 10*1024*1024
/** Sends files to the server and tells which it kept and why it refused the others. */
export async function attachAll(files: File[], post: (file: File) => Promise<DraftFile>) {
  // The server refuses a larger file by breaking the upload off, and the browser would show only that.
  const results = await Promise.allSettled(files.map(async file => {
    if (file.size > maxBytes) throw new Error(say('{name} · 파일 하나는 10MiB까지 붙일 수 있습니다', {name: file.name}))
    return post(file)
  }))
  return {kept: results.flatMap(r => r.status === 'fulfilled' ? [r.value] : []), error: results.flatMap(r => r.status === 'rejected' ? [errorText(r.reason)] : []).join('\n')}
}

const none: Words = {text: '', files: [], comments: []}
const wordsOf = ({text, files, comments}: Words): Words => ({text, files, comments})
export const hasWords = (w: Words) => !!w.text.trim() || w.files.length > 0 || w.comments.length > 0
const joined = (a: Words, b: Words): Words => ({text: [a.text, b.text].filter(Boolean).join('\n'), files: [...a.files, ...b.files], comments: [...a.comments, ...b.comments]})

let made = 0
/** The words in one conversation's message box, kept on the server so that a reload and another device find them. */
class Draft {
  /** Tells the boxes of new conversations apart while the page lives. */
  readonly key = 'new' + ++made
  /** What the person chose for a new conversation, or what the server kept. The rest follows the last conversation. */
  private state = {words: none, stash: [] as Aside[], error: '', sending: false, start: {} as Partial<Start>}
  private listeners = new Set<() => void>()
  private timer?: ReturnType<typeof setTimeout>
  /** Requests go one after another, so an older save never lands on a newer one. */
  private queue = Promise.resolve()
  /** The words the server has. */
  private kept = JSON.stringify(none)
  /** The start the words were last saved with. */
  private chosen = '{}'
  /** Where the new conversation would begin, as its box shows it. It has only a mode that was picked, for that of the project may change. */
  begins?: Start
  /** Words aside that go for good once the way back has passed. */
  private leaving = new Set<number>()
  /** A new conversation has a number once the server has kept its words, and a Task if it is about one. */
  constructor(private path: string, public number = 0, readonly task?: string) {}

  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  read = () => this.state
  comments = () => this.state.words.comments
  private set(change: Partial<typeof this.state>) {
    this.state = {...this.state, ...change}
    this.state.stash = this.state.stash.filter(aside => !this.leaving.has(aside.id))
    this.listeners.forEach(listener => listener())
  }
  private run(work: () => Promise<void>) {
    this.queue = this.queue.then(work).then(() => { if (this.state.error) this.set({error: ''}) }, e => this.set({error: errorText(e)}))
  }

  /** The number stays when the box is emptied. With it goes the address, which the person may have open beside that of another box. */
  private numbered(number?: number) {
    if (this.task === undefined || !number || number === this.number) return
    const was = this.number
    this.number = number
    this.set({})
    // The address follows the number, so a reload finds the words again.
    if (!this.task) renamed(startPath(was), startPath(number))
  }

  private async put(change: {stash?: Words & {erased?: boolean}; drop?: number} = {}) {
    const {words, start} = this.state, body = JSON.stringify(words)
    // A browser finishes a small save after the page closes; it refuses to promise that for more than 64 KiB.
    const {input, stash} = await request<Kept>(this.path, {input: {...words, id: this.number}, start: this.begins, ...change}, undefined, 'PUT', body.length < 20_000)
    this.kept = body
    this.chosen = JSON.stringify(start)
    this.numbered(input.id)
    this.set({stash})
    const left = new Set([input, ...stash].flatMap(w => w.files.map(f => f.stored)))
    const gone = [...words.files, ...change.stash?.files || []].filter(f => !left.has(f.stored))
    if (!gone.length) return
    const without = (w: Words) => ({...w, files: w.files.filter(f => !gone.includes(f))})
    this.kept = JSON.stringify(without(words))
    this.set({words: without(this.state.words)})
    toast(say('다른 화면에서 보냈거나 지워서 뺐습니다: {names}', {names: gone.map(f => f.name).join(', ')}))
  }

  /** Reads what another device or an earlier visit left. Words typed here and not saved yet stay, and the others wait aside. */
  load = () => this.run(() => this.readLatest())
  private async readLatest() {
    const {input, stash, start} = await request<Kept>(this.path + (this.task ? '?task=' + encodeURIComponent(this.task) : this.number ? '?box=' + this.number : ''))
    this.numbered(input.id)
    if (start && JSON.stringify(this.state.start) === this.chosen) {
      this.chosen = JSON.stringify(start)
      this.set({start})
    }
    const words = wordsOf(input), theirs = JSON.stringify(words), mine = JSON.stringify(this.state.words)
    this.set({stash})
    if (mine !== theirs) {
      if (mine === this.kept) this.set({words})
      else if (theirs !== this.kept && hasWords(words)) return this.put({stash: words})
    }
    this.kept = theirs
  }

  private saveSoon() {
    clearTimeout(this.timer)
    this.timer = setTimeout(this.save, 1000)
  }
  change(change: Partial<Words>) {
    this.set({words: {...this.state.words, ...change}})
    this.saveSoon()
  }
  /** A mode was picked for the project it was picked in, so it does not go along to another. */
  choose(start: Partial<Start>) {
    const was = this.state.start, moved = start.project !== undefined && start.project !== was.project
    this.set({start: {...was, ...moved ? {mode: ''} : {}, ...start}})
    this.saveSoon()
  }
  /** Forgets what was chosen in an empty box. */
  restart = (project?: string) => this.set({start: project === undefined ? {} : {project}})

  dirty() {
    const {words, start} = this.state
    return JSON.stringify(words) !== this.kept || hasWords(words) && JSON.stringify(start) !== this.chosen
  }
  save = () => {
    clearTimeout(this.timer)
    this.run(async () => {
      if (!this.dirty()) return
      try { await this.put() }
      catch (err) {
        if (!(err instanceof LoginRefused)) throw err
        this.set({error:unsaved})
        await afterLogin()
        await this.readLatest()
        if (this.dirty()) await this.put()
      }
    })
  }
  /** Saves and waits until the server has the words, or could not take them. */
  settle = () => { this.save(); return this.queue }

  // The box changes at once. When the server could not do the step, the box gets back what it held.
  private replace(words: Words, change: {stash?: Words & {erased?: boolean}; drop?: number}) {
    const before = this.state.words
    clearTimeout(this.timer)
    this.set({words})
    this.run(async () => {
      try { await this.put(change) }
      catch (e) {
        const now = this.state.words
        this.set({words: JSON.stringify(now) === JSON.stringify(words) ? before : joined(before, now)})
        throw e
      }
    })
  }

  /** What the person types. Long words cleared in one go can still be taken back. */
  type = (text: string) => {
    const {words} = this.state
    if (!text.trim() && words.text.trim().length >= 20) this.replace({...words, text}, {stash: {...none, text: words.text, erased: true}})
    else this.change({text})
  }
  /** Adds words after the ones in the box, with a file they are about. */
  add = (text: string, about?: File) => {
    this.change({text: [this.state.words.text.trimEnd(), text].filter(Boolean).join('\n')})
    // Sending waits for the queue, so the words never leave without their file.
    if (about) this.run(async () => {
      const file = await this.attach(about)
      this.change({files: [...this.state.words.files, file]})
    })
  }
  /** Adds what the person picked in a drawing, in place of what they picked there before. Nothing takes it out again. */
  pick = (picture: string, event: number, text: string) => {
    const comments = this.comments(), at = comments.findIndex(c => c.pick === event), picked = text.trim() ? [{path: '', line: 0, range: '', quote: '', picture, pick: event, text}] : []
    this.change({comments: at < 0 ? [...comments, ...picked] : comments.toSpliced(at, 1, ...picked)})
  }
  /** Adds the name of something to the words, which go on after it. */
  mention = (name: string) => {
    const {text} = this.state.words
    this.change({text: text + (/\S$/.test(text) ? ' ' : '') + name + ' '})
  }
  putAside = () => { if (hasWords(this.state.words)) this.replace(none, {stash: this.state.words}) }
  /** The words in the box change places with the ones aside. */
  takeBack({id, ...aside}: Aside) {
    const {words} = this.state
    this.replace(wordsOf(aside), {drop: id, ...hasWords(words) ? {stash: words} : {}})
  }
  /** Takes words aside out of sight. The server deletes them and their files only when the notice has gone without being undone. */
  drop = (aside: Aside) => {
    this.leaving.add(aside.id)
    this.set({})
    toast(aside.erased ? say('지운 글을 버렸습니다') : say('치워 둔 글을 지웠습니다'), () => { this.leaving.delete(aside.id); this.load() },
      () => this.run(async () => {
        try { await this.put({drop: aside.id}) }
        catch (e) {
          this.leaving.delete(aside.id)
          this.set({stash: [...this.state.stash, aside]})
          throw e
        }
      }))
  }

  /** Attaches files dropped on the conversation's row, after the words it already has. */
  take(files: File[]) {
    this.load()
    this.run(async () => {
      const {kept, error} = await attachAll(files, this.attach)
      this.change({files: [...this.state.words.files, ...kept]})
      if (error) toast(error)
    })
  }

  attach = (file: File) => request<DraftFile>(this.path + '/files?name=' + encodeURIComponent(file.name), file)
  link = (file: DraftFile) => this.path + '/files/' + file.stored

  /** Sends the words. The server takes them out of the box with the same step that records them.
   * The box stays shut until then, also when the person leaves the conversation and comes back. Another new conversation
   * begins where the last one did only if the person stays to write it. */
  async send(post: (words: Words) => Promise<unknown>, stay = false) {
    this.set({sending: true})
    clearTimeout(this.timer)
    // It takes its turn like a save: one still on its way would put the words back, and a reading meanwhile would drop them.
    const sent = this.queue.then(async () => {
      const {words} = this.state
      await post(words)
      this.kept = JSON.stringify(none)
      if (!stay) this.restart()
      // What was added while the words were on their way stays for the next ones.
      const now = this.state.words, text = words.text.trimEnd()
      this.set({words: {
        text: now.text.startsWith(text) ? now.text.slice(text.length).trimStart() : now.text,
        files: now.files.filter(f => !words.files.includes(f)), comments: now.comments.filter(c => !words.comments.includes(c)),
      }})
    })
    this.queue = sent.catch(() => {})
    try { await sent }
    finally {
      this.set({sending: false})
      this.save()
    }
  }
}

const drafts = new Map<string, Draft>()
export function draftOf(conversation: string) {
  let draft = drafts.get(conversation)
  if (!draft) drafts.set(conversation, draft = new Draft(conversationEndpoint(conversation) + '/drafts'))
  return draft
}

const starts: Draft[] = []
export const hasUnsavedDraft = () => [...starts, ...drafts.values()].some(d => d.dirty())
/** The words for a new conversation by their number, or by the Task it is about. Zero is the one box the server has not
 * numbered yet: an empty one, or one whose words it does not have. */
export function startOf(number: number, task = '') {
  let draft = starts.find(d => d.task === task && (task || d.number === number))
  if (!draft) starts.push(draft = new Draft('/api/drafts', number, task))
  return draft
}
/** An empty box for a new conversation, in the folder if one is given. Words the server does not have yet go there first, so the list has them. */
export async function emptyStart(project?: string) {
  const last = startOf(0)
  if (hasWords(last.read().words)) await last.settle()
  const next = startOf(0)
  if (!hasWords(next.read().words)) next.restart(project)
  return next
}
export type { Draft }

/** What a box shows of a draft. The words are saved when the person leaves it, and read again when they come back:
 * another device may have changed them. They change as well when the conversation goes back: `rewind` is the last time it did. */
export function useDraft(draft: Draft, rewind?: number) {
  useEffect(() => {
    const look = () => document.hidden ? draft.save() : draft.load()
    draft.load()
    document.addEventListener('visibilitychange', look)
    return () => { document.removeEventListener('visibilitychange', look); draft.save() }
  }, [draft])
  const last = useRef(rewind)
  useEffect(() => {
    if (last.current !== rewind) draft.load()
    last.current = rewind
  }, [draft, rewind])
  return useSyncExternalStore(draft.subscribe, draft.read)
}
