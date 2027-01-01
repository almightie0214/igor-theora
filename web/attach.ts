import { errorText } from './api'
import type { DraftFile } from './draft'
import { say } from './text'

/** A file on its way to the server. */
export interface Arriving {
  from: File
  /** The page's own copy of it, if it is a picture. */
  url: string
  /** What the server keeps it as, once it is there. It then waits only for those given before it. */
  file?: DraftFile
  stop: () => void
}

/** Takes the files that are there off the front of the list, so they keep the order they were given in. */
export function arrived(list: Arriving[]) {
  const first = list.findIndex(a => !a.file), there = first < 0 ? list : list.slice(0, first)
  return {files: there.map(a => a.file!), arriving: list.slice(there.length)}
}

// The pictures this page sent, by the name the server keeps them under. A page may stay open for weeks, so it lets go of the oldest.
const copies = new Map<string, string>(), mostCopies = 50
/** Where to draw a picture from: the page's own copy of one it sent, which needs no reading back. */
export const atHand = (url: string) => copies.get(url.slice(url.lastIndexOf('/') + 1)) ?? url
function keepCopy(stored: string, url: string) {
  copies.set(stored, url)
  if (copies.size <= mostCopies) return
  const [[oldest, gone]] = copies
  copies.delete(oldest)
  URL.revokeObjectURL(gone)
}

const maxBytes = 10*1024*1024
/** Sends files to the server. change edits the list of those on their way: each is there from the start, so the page shows it before
 * the server has it. tell hears why any were not taken as soon as one leaves the list for that, and at first that none was. */
export function attachAll(files: File[], post: (file: File, signal: AbortSignal) => Promise<DraftFile>, change: (edit: (list: Arriving[]) => Arriving[]) => void, tell: (why: string) => void) {
  const failures: string[] = []
  tell('')
  files.forEach(async from => {
    const stopped = new AbortController(), url = /^image\/(png|jpeg|gif|webp)$/.test(from.type) ? URL.createObjectURL(from) : ''
    const leave = () => change(list => list.filter(a => a.from !== from))
    change(list => [...list, {from, url, stop: () => { stopped.abort(); leave() }}])
    try {
      // The server refuses a larger file by breaking the upload off, and the browser would show only that.
      if (from.size > maxBytes) throw new Error(say('{name} · 파일 하나는 10MiB까지 붙일 수 있습니다', {name: from.name}))
      const file = await post(from, stopped.signal)
      if (url) keepCopy(file.stored, url)
      change(list => list.map(a => a.from === from ? {...a, file} : a))
    } catch (e) {
      leave()
      URL.revokeObjectURL(url)
      if (stopped.signal.aborted) return
      failures.push(errorText(e))
      tell(failures.join('\n'))
    }
  })
}
