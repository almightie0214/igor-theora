import { useSyncExternalStore } from 'react'
import { request } from './api'

/** A text that new conversations take in whole: a memory (user, project) or a file of instructions in the project. */
export interface Guide {name: string; path: string; text: string; /** None while there is no such file. */ at?: string; hash: string; /** A permission rule keeps it out. */ barred?: boolean}
export interface Guides {guides: Guide[]; /** This screen is on the computer the files are on. */ here: boolean}
export const readingOf = (repo: string) => '/api/memory?' + new URLSearchParams(repo ? {repo} : {})
/** Opens the text of one in the settings. */
export const guidePath = (name: string) => '/settings/memory#text-' + name

/** What the person wrote and the text it was written over. The server may have it since, or it could not take it. */
export interface Written {text: string; hash: string; state?: 'saved' | 'failed'}
/** By the project of the memory, empty for the person's own. It stays as long as this page lives. */
let written: Record<string, Written | undefined> = {}
const listeners = new Set<() => void>(), saving = new Set<string>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
export const useWritten = () => useSyncExternalStore(subscribe, () => written)
export function write(repo: string, next?: Written) {
  written = {...written, [repo]: next}
  listeners.forEach(listener => listener())
}
/** A read that came after the save shows what the person wrote. */
export function dropSaved(repo: string) { if (written[repo]?.state === 'saved') write(repo) }

/** Saves what is not saved yet. It fails while the file holds another text than the one written over. */
export async function save(repo: string, leaving = false) {
  if (saving.has(repo)) return
  saving.add(repo)
  try {
    for (let mine = written[repo]; mine && mine.state !== 'saved'; mine = written[repo]) {
      const {hash} = await request<Guide>('/api/memory', {repo, text: mine.text, hash: mine.hash}, undefined, 'PUT', leaving)
      const {text} = written[repo]!
      write(repo, {text, hash, state: text === mine.text ? 'saved' : undefined})
    }
  } catch (e) {
    write(repo, {...written[repo]!, state: 'failed'})
    throw e
  } finally { saving.delete(repo) }
}
