import { useEffect, useSyncExternalStore } from 'react'
import { errorText, request, conversationEndpoint } from './api'
import type { PanelComment } from './Code'
import { say } from './text'
import { toast } from './Toast'

/** A file attached to words not sent yet. It went to the server when it was attached. */
export interface DraftFile { name: string; stored: string }
/** What the message box holds until it is sent. */
export interface Words { text: string; files: DraftFile[]; comments: PanelComment[] }

/** Words put aside for later, or cleared from the box in one go. */
export interface Aside extends Words { id: number; erased?: boolean }

const none: Words = {text: '', files: [], comments: []}
const wordsOf = ({text, files, comments}: Words): Words => ({text, files, comments})
export const hasWords = (w: Words) => !!w.text.trim() || w.files.length > 0 || w.comments.length > 0
const joined = (a: Words, b: Words): Words => ({text: [a.text, b.text].filter(Boolean).join('\n'), files: [...a.files, ...b.files], comments: [...a.comments, ...b.comments]})

/** The words in one conversation's message box, kept on the server so that a reload and another device find them. */
class Draft {
  private state = {words: none, stash: [] as Aside[], error: '', sending: false}
  private listeners = new Set<() => void>()
  private timer?: ReturnType<typeof setTimeout>
  /** Requests go one after another, so an older save never lands on a newer one. */
  private queue = Promise.resolve()
  /** The words the server has. */
  private kept = JSON.stringify(none)
  /** Words aside that go for good once the way back has passed. */
  private leaving = new Set<number>()
  constructor(private path: string) {}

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

  private async put(change: {stash?: Words & {erased?: boolean}; drop?: number} = {}) {
    const {words} = this.state, body = JSON.stringify(words)
    // A browser finishes a small save after the page closes; it refuses to promise that for more than 64 KiB.
    const {input, stash} = await request<{input: Words; stash: Aside[]}>(this.path, {input: words, ...change}, undefined, 'PUT', body.length < 20_000)
    this.kept = body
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
  load = () => this.run(async () => {
    const {input, stash} = await request<{input: Words; stash: Aside[]}>(this.path)
    const words = wordsOf(input), theirs = JSON.stringify(words), mine = JSON.stringify(this.state.words)
    this.set({stash})
    if (mine !== theirs) {
      if (mine === this.kept) this.set({words})
      else if (theirs !== this.kept && hasWords(words)) return this.put({stash: words})
    }
    this.kept = theirs
  })

  change(change: Partial<Words>) {
    this.set({words: {...this.state.words, ...change}})
    clearTimeout(this.timer)
    this.timer = setTimeout(this.save, 1000)
  }

  save = () => {
    clearTimeout(this.timer)
    this.run(async () => { if (JSON.stringify(this.state.words) !== this.kept) await this.put() })
  }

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

  attach = (file: File) => request<DraftFile>(this.path + '/files?name=' + encodeURIComponent(file.name), file)
  link = (file: DraftFile) => this.path + '/files/' + file.stored

  /** Sends the words. The server takes them out of the box with the same step that records them.
   * The box stays shut until then, also when the person leaves the conversation and comes back. */
  async send(post: (words: Words) => Promise<unknown>) {
    this.set({sending: true})
    clearTimeout(this.timer)
    // It takes its turn like a save: one still on its way would put the words back, and a reading meanwhile would drop them.
    const sent = this.queue.then(async () => {
      const {words} = this.state
      await post(words)
      this.kept = JSON.stringify(none)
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
/** An empty id is the next new conversation's. */
export function draftOf(conversation: string) {
  let draft = drafts.get(conversation)
  if (!draft) drafts.set(conversation, draft = new Draft((conversation ? conversationEndpoint(conversation) : '/api') + '/drafts'))
  return draft
}
export type { Draft }

/** What a box shows of a draft. The words are saved when the person leaves it, and read again when they come back:
 * another device may have changed them. */
export function useDraft(draft: Draft) {
  useEffect(() => {
    const look = () => document.hidden ? draft.save() : draft.load()
    draft.load()
    document.addEventListener('visibilitychange', look)
    return () => { document.removeEventListener('visibilitychange', look); draft.save() }
  }, [draft])
  return useSyncExternalStore(draft.subscribe, draft.read)
}
