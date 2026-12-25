import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { errorText, request } from './api'
import { useFilesChanged } from './projectEvents'
import { say } from './text'

/** A pull request as GitHub had it when the console last read it. */
export interface PullRequest {
  number: number; title: string; url: string; state: 'open' | 'draft' | 'merged' | 'closed'; by: string; /** The branch that it goes into. */ base: string
  commit: string; commits: number; added: number; removed: number; body?: string
  /** How GitHub stands to merging it, in its own words. */ merging?: string
  checks: {name: string; state: 'ok' | 'failed' | 'running'; url?: string; seconds?: number}[]
  reviews: {by: string; approve: boolean; url?: string}[]
  /** What was said of a line and is not resolved. */
  threads: {path: string; /** Unset for a line that is gone. */ line?: number; url?: string; said: {by: string; text: string}[]}[]
  /** What GitHub does not show, or not all of, with the token there is. */ unseen?: ('checks' | 'reviews')[]
}
export interface Failed {why: 'token' | 'access' | 'limit' | 'offline' | 'moved' | 'refused'; until?: string; said?: string; server?: string}
export interface PullState {
  /** Where it is, such as almond-lab/demo-kit, unset for one that is at no GitHub. */ repository?: string
  /** That GitHub, such as github.com, while no server for it is on. */ off?: string
  pull?: PullRequest; /** When it was read. */ at?: string
  /** The one it is of, and what the one it goes into is called here. */ branch?: string; against?: string
  /** Why the last try to read it went wrong. */ failed?: Failed
  /** What one can be made of, where there is none and the branch has something for it. */ new?: {bases: string[]; base?: string; title?: string}
  /** In how many seconds something new is to be expected there. */ again?: number
}

/** What is known of the branch that a folder is on, shared by all that shows it. */
class Folder {
  /** Unset until it is read. */
  state?: PullState
  readers = new Set<() => void>()
  /** They show what of it is known, and have nothing read. */
  others = new Set<() => void>()
  private timer?: ReturnType<typeof setTimeout>
  constructor(private repo: string) {}

  /** Reads it, unless the console did so that many seconds ago or less, and tells whether it could. */
  async read(age: number) {
    clearTimeout(this.timer)
    try { this.state = await request<PullState>('/api/projects/pull-request?' + new URLSearchParams({repo: this.repo, age: String(age)})) }
    catch (e) { this.state = this.state?.repository && !this.state.off ? {...this.state, failed: {why: 'offline', said: errorText(e)}, again: undefined} : {} }
    this.tell()
    return !this.state.failed
  }
  /** Has the console change something at GitHub, as the person asked for, and tells how it is there now, or why it was refused. */
  async write(what: '' | '/merge' | '/finish', wish: object) {
    const {refused, ...state} = await request<PullState & {refused?: Failed}>('/api/projects/pull-request' + what, {repo: this.repo, ...wish})
    this.state = state
    this.tell()
    return {refused, pull: state.pull}
  }
  private tell() {
    for (const tell of [...this.readers, ...this.others]) tell()
    clearTimeout(this.timer)
    const {again} = this.state!
    if (again && this.watched()) this.timer = setTimeout(() => void this.read(again - 1), again * 1000)
  }
  /** Nobody is told of what goes on at GitHub, so it is asked now and then, but only while somebody looks. */
  watched = () => this.readers.size > 0 && !document.hidden
  rest = () => clearTimeout(this.timer)
}
const folders = new Map<string, Folder>()
const folderOf = (repo: string) => {
  if (!folders.has(repo)) folders.set(repo, new Folder(repo))
  return folders.get(repo)!
}
/** Reads again what is on the screen: something changed that may let the console read it, or not any more. */
export const rereadPulls = () => folders.forEach(folder => { if (folder.watched()) void folder.read(recent) })
document.addEventListener('visibilitychange', () => { if (document.hidden) folders.forEach(folder => folder.rest()); else rereadPulls() })

// Seconds that what was read counts as new, and minutes until it shows as old.
const recent = 60, lasts = 5

export function usePullRequest(repo: string) {
  const folder = folderOf(repo), changed = useFilesChanged(repo), [, draw] = useState(0)
  const state = useSyncExternalStore(useCallback(tell => {
    folder.readers.add(tell)
    return () => { folder.readers.delete(tell); if (!folder.readers.size) folder.rest() }
  }, [folder]), () => folder.state)
  useEffect(() => { if (repo) void folder.read(recent) }, [folder, changed])
  const left = state?.at ? Date.parse(state.at) + lasts * 6e4 - Date.now() : 0
  useEffect(() => {
    if (left <= 0) return
    const timer = setTimeout(() => draw(n => n + 1), left)
    return () => clearTimeout(timer)
  }, [state])
  return {...state, read: !!state, /** It may be otherwise by now. */ old: !!state?.at && left <= 0, refresh: () => folder.read(0), write: folder.write.bind(folder)}
}
/** What is known of a folder as far as something on the screen has read it. */
export function useKnownPull(repo: string) {
  const folder = folderOf(repo)
  return useSyncExternalStore(useCallback(tell => { folder.others.add(tell); return () => { folder.others.delete(tell) } }, [folder]), () => folder.state)
}

/** What keeps GitHub from merging it, as short words, empty when nothing does or that is not known. */
export const holds = ({state, merging, base}: PullRequest) => state !== 'open' ? '' : merging === 'dirty' ? say('겹치는 줄이 있음') : merging === 'behind' ? say('{name}보다 뒤처짐', {name: base}) : merging === 'blocked' ? say('병합 조건이 남음') : ''

/** A pull request in one dot and a few words. */
export function lookOf(pull: PullRequest): {dot: string; words: string[]} {
  if (pull.state === 'merged') return {dot: 'neu', words: [say('병합됨')]}
  if (pull.state === 'closed') return {dot: 'neu', words: [say('닫힘')]}
  const count = (state: string) => pull.checks.filter(c => c.state === state).length, failed = count('failed'), running = count('running')
  const approved = pull.reviews.filter(r => r.approve).length, asked = pull.reviews.length - approved, held = holds(pull), known = !!pull.merging && pull.merging !== 'unknown'
  const words = [pull.state === 'draft' && say('초안'), failed && say('검사 {n}개 실패', {n: failed}), !failed && pull.unseen?.includes('checks') && say('검사를 볼 수 없음'), running && say('검사 {n}개 남음', {n: running}), asked && say('변경 요청 {n}', {n: asked}), approved && say('승인 {n}', {n: approved}),
    held && (pull.merging !== 'blocked' || !failed && !running && !asked) && held, pull.state === 'open' && !failed && !running && !asked && !held && (known ? say('병합할 수 있음') : say('병합할 수 있는지 확인 중'))]
  return {dot: failed || asked ? 'err' : running ? 'run' : pull.state === 'draft' || held || !known ? 'neu' : 'ok', words: words.filter(w => typeof w === 'string' && !!w) as string[]}
}
