import { errorText, request, conversationEndpoint } from './api'
import type { PanelComment } from './Code'

/** A file attached to words not sent yet. It went to the server when it was attached. */
export interface DraftFile { name: string; stored: string }
/** What the message box holds until it is sent. */
export interface Words { text: string; files: DraftFile[]; comments: PanelComment[] }

const none: Words = {text: '', files: [], comments: []}

/** The words in one conversation's message box, kept on the server so that a reload and another device find them. */
class Draft {
  private state = {words: none, error: ''}
  private listeners = new Set<() => void>()
  private timer?: ReturnType<typeof setTimeout>
  /** Requests go one after another, so an older save never lands on a newer one. */
  private queue = Promise.resolve()
  /** The words the server has. */
  private kept = JSON.stringify(none)
  constructor(private path: string) {}

  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener) } }
  read = () => this.state
  comments = () => this.state.words.comments
  private set(change: Partial<typeof this.state>) {
    this.state = {...this.state, ...change}
    this.listeners.forEach(listener => listener())
  }
  private run(work: () => Promise<void>) {
    this.queue = this.queue.then(work).then(() => { if (this.state.error) this.set({error: ''}) }, e => this.set({error: errorText(e)}))
  }

  /** Reads what another device or an earlier visit left. Words typed here and not saved yet stay. */
  load = () => this.run(async () => {
    const {input} = await request<{input: Words}>(this.path)
    const words = {text: input.text, files: input.files, comments: input.comments}
    if (JSON.stringify(this.state.words) === this.kept) this.set({words})
    this.kept = JSON.stringify(words)
  })

  change(change: Partial<Words>) {
    this.set({words: {...this.state.words, ...change}})
    clearTimeout(this.timer)
    this.timer = setTimeout(this.save, 1000)
  }

  save = () => {
    clearTimeout(this.timer)
    this.run(async () => {
      const {words} = this.state, body = JSON.stringify(words)
      if (body === this.kept) return
      // A browser finishes a small save after the page closes; it refuses to promise that for more than 64 KiB.
      await request(this.path, {input: words}, undefined, 'PUT', body.length < 20_000)
      this.kept = body
    })
  }

  attach = (file: File) => request<DraftFile>(this.path + '/files?name=' + encodeURIComponent(file.name), file)
  link = (file: DraftFile) => this.path + '/files/' + file.stored

  /** Sends the words. The server takes them out of the box with the same step that records them. */
  async send(post: (words: Words) => Promise<unknown>) {
    // A save still on its way would put them back.
    clearTimeout(this.timer)
    await this.queue
    const {words} = this.state, kept = this.kept
    // The box shows the words until they arrive; leaving it meanwhile must not save them again.
    this.kept = JSON.stringify(words)
    try {
      await post(words)
      this.kept = JSON.stringify(none)
      // Comments added while the words were on their way stay for the next ones.
      this.set({words: {...none, comments: this.state.words.comments.filter(c => !words.comments.includes(c))}})
    } catch (e) {
      this.kept = kept
      throw e
    } finally { this.save() }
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
