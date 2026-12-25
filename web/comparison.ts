import { panelPath } from './api'
import type { CodeLine } from './Code'
import { say } from './text'

/** A file that a comparison names. */
export interface ChangedFile {
  path: string; added: number | null; deleted: number | null; large?: boolean
  kind?: 'new' | 'gone'; picture?: boolean
  /** It says that a program wrote it. */
  made?: boolean
  /** Git takes no commit before it is staged as it shall be. */
  conflict?: boolean
  /** Names what both sides hold: another one as soon as either changes. */
  sum: string
  /** That the next commit holds something of it: all there is now, or less. Another blob as soon as it holds more or less. */
  staged?: {all: boolean; blob: string}
}
/** Names a file as it is, and what of it is staged. */
export const stateOf = ({sum, staged}: ChangedFile) => sum + (staged ? ' ' + staged.blob : '')
/** What happened to it. `total` counts the lines it has now, and `hunks` tells which of them the next commit holds as they are. */
export interface FileChange extends ChangedFile { patch: string; truncated?: boolean; total: number; hunks?: number[] }
/** What a commit would hold now: what is staged, or without any of it all. */
export interface NextCommit {
  branch: string; /** The branch is the start of a commit's id: it is on none. */ detached?: boolean
  files: number; staged: number; sum: string
  /** Folders that no commit takes: each is a repository of its own. */
  apart?: string[]
  /** What is committed and not sent yet. */
  push?: Outgoing
  /** What the commit under way said last, or the push. */
  running?: string; pushing?: boolean
  /** Why the last commit did not go through. */
  failed?: string
}
/** What a push of the branch in use would send, as far as this computer knows what origin has. */
export interface Outgoing {
  /** Such as github.com/almond-lab/demo-kit. */
  place: string; branch: string; /** Origin has no such branch. */ new?: boolean
  count: number; /** The last one. */ commit: string
  /** The latest of them, only from GET /api/projects/push. */
  commits?: {id: string; title: string; at: string}[]
  /** Why the last push of them did not go through. */
  unsent?: Refusal
}
/** Why a push or a receive did not go through. Without why only the words of Git tell. */
export interface Refusal {
  why?: 'taken' | 'login' | 'hook' | 'refused' | 'split' | 'covered'; said?: string; /** That wants a login. */ place?: string
  /** Of a split: how many commits only this computer has and only the remote, the last one there and the latest titles. */
  others?: {here: number; count: number; commit: string; commits: {id: string; title: string}[]}
}
/** A conversation or a Task that a model works on. */
export interface AtWork { id: string; title: string }
/** GET /api/projects/git: nothing of a project that is in no repository. */
export interface ProjectGit {
  branch: string; commit: string; branches: string[]; remotes: string[]; base?: string
  /** Where the branches of origin are, such as github.com/almond-lab/demo-kit. */ origin?: string
  commits: {id: string; title: string; at: string}[]
  /** How many files are not committed, and of how many something is staged. */
  work: number; staged: number
  /** What a model works on there. The branch stays as long as there is some. */
  busy?: AtWork[]
  /** The branches that other folders are on, with the conversation whose worktree the folder is, if any. */
  elsewhere?: (AtWork & {branch: string; folder: string})[]
  /** The branches of the worktrees that were cleared. */
  cleared?: (AtWork & {branch: string; folder: string})[]
  /** How many commits there are since the worktree of a conversation began. */
  ahead?: number
}

/** The address of the changes of a conversation, or of a file or a line in them. */
export const changesPath = (conversation: string, range: string, at: Record<string, string | number> = {}) =>
  panelPath(conversation, 'changes', {range: range === 'all' ? '' : range, ...at})

/** Names what a comparison is of. The server reads the same words: Engine.difference. */
export function rangeName(range: string) {
  const [kind, name = ''] = range.split(/:(.*)/)
  switch (kind) {
    case 'turn': return say('턴 {t}', {t: name})
    case 'work': return say('커밋 안 한 변경')
    case 'staged': return say('스테이지에 올린 것')
    case 'commit': return say('커밋 {id}', {id: name})
    case 'base': return say('{b}와의 차이', {b: name})
  }
  return say('대화 전체')
}

const tests = /(_test\.go|\.(test|spec)\.\w+)$|(^|\/)(tests|__tests__)\/|(^|\/)test_[^/]*\.py$/
const made = /(^|\/)(package-lock\.json|go\.sum|[^/]+\.lock|[^/]+\.pb\.go)$|\.min\.\w+$|\.map$|(^|\/)dist\//
/** What stands at the end of the list, folded: files that programs write, and tests. */
export const asideOf = ({path, made: said}: ChangedFile) => said || made.test(path) ? 'made' : tests.test(path) ? 'tests' : ''
/** Whether git apply takes its change, which it does of lines. */
export const inPatch = (file: ChangedFile) => file.added !== null

// A deleted line keeps its old number; the others take the new one. A hunk that names no line leaves them without.
export function patchLines(patch: string): CodeLine[] {
  const lines: CodeLine[] = []
  let old = 0, next = 0, inHunk = false
  for (const line of patch.replace(/\n$/, '').split('\n')) {
    const start = /^@@(?: -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@.*)?$/.exec(line)
    if (start) {
      old = Number(start[1]); next = Number(start[2]); inHunk = true
      lines.push({n: 0, kind: 'h', text: line})
    } else if (inHunk && [' ', '-', '+'].includes(line[0])) {
      const kind = line[0] === '+' ? 'a' : line[0] === '-' ? 'd' : ''
      lines.push({n: kind === 'd' ? old : next, old, kind, text: line.slice(1)})
      if (kind !== 'a') old++
      if (kind !== 'd') next++
    } else lines.push({n: 0, kind: 'h', text: line.startsWith('\\ ') ? say('파일 끝에 줄바꿈 없음') : line})
  }
  return lines
}

/** Lines that a change leaves as they were, by the number of the first one now. */
export interface Gap { from: number; count: number }
/** A change as the screen shows it: its hunks, and before each one and after the last what lies between. */
export interface Hunks { hunks: CodeLine[][]; gaps: Gap[] }

const read = new WeakMap<FileChange, Hunks>()
export function hunksOf(change: FileChange): Hunks {
  let known = read.get(change)
  if (!known) read.set(change, known = parse(change))
  return known
}
function parse({patch, total, kind, truncated}: FileChange): Hunks {
  const hunks: CodeLine[][] = [], gaps: Gap[] = []
  if (!patch) return {hunks, gaps}
  let end = 1, head: CodeLine[] = []
  const until = (start: number) => { gaps.push({from: end, count: kind ? 0 : Math.max(0, start - end)}) }
  for (const line of patchLines(patch)) {
    const start = line.kind === 'h' && /^@@ -\S+ \+(\d+)(?:,(\d+))?/.exec(line.text)
    if (start) {
      // One without lines on this side names the line before it.
      const first = Number(start[1]) + (start[2] === '0' ? 1 : 0)
      until(first)
      end = first + Number(start[2] ?? 1)
      hunks.push(head)
      head = []
    } else (hunks.at(-1) ?? head).push(line)
  }
  // What Git says of the mode of a file whose lines stay.
  if (head.length) { hunks.push(head); until(1) }
  hunks.forEach(markWords)
  gaps.push({from: end, count: kind || truncated ? 0 : Math.max(0, total + 1 - end)})
  return {hunks, gaps}
}

const wordsOf = (text: string) => text.match(/[\p{L}\p{N}_]+|\s+|[^\p{L}\p{N}_\s]/gu) ?? []
/** In a line that went and the line that came for it, marks the words that differ, unless most of them do. */
function markWords(lines: CodeLine[]) {
  for (const [gone, came] of pairsOf(lines, 0, lines.length)) {
    const was = gone !== undefined && lines[gone], is = came !== undefined && lines[came]
    if (!was || !is || was === is || was.text.length > 400 || is.text.length > 400) continue
    const [a, b] = differ(wordsOf(was.text), wordsOf(is.text)) ?? []
    was.words = a
    is.words = b
  }
}
type Spans = [from: number, to: number][]
function differ(a: string[], b: string[]): [Spans, Spans] | undefined {
  let head = 0, tail = 0
  while (head < a.length && head < b.length && a[head] === b[head]) head++
  while (tail < a.length - head && tail < b.length - head && a.at(-1 - tail) === b.at(-1 - tail)) tail++
  const n = a.length - tail, m = b.length - tail
  // How many words both share from each place on.
  const shared = Array.from({length: n - head + 1}, () => new Uint16Array(m - head + 1))
  for (let i = n - head - 1; i >= 0; i--) for (let j = m - head - 1; j >= 0; j--)
    shared[i][j] = a[head + i] === b[head + j] ? shared[i + 1][j + 1] + 1 : Math.max(shared[i + 1][j], shared[i][j + 1])
  if ((head + tail + shared[0][0]) * 2 < Math.max(a.length, b.length)) return
  const spans: [Spans, Spans] = [[], []]
  let i = 0, j = 0, atA = lengthOf(a, head), atB = lengthOf(b, head)
  const mark = (list: Spans, at: number, word: string) => {
    const last = list.at(-1)
    if (last?.[1] === at) last[1] += word.length
    else list.push([at, at + word.length])
    return at + word.length
  }
  while (head + i < n || head + j < m) {
    const x = a[head + i], y = b[head + j], more = head + i < n, other = head + j < m
    if (more && other && x === y) { i++; j++; atA += x.length; atB += y.length }
    else if (more && (!other || shared[i + 1][j] >= shared[i][j + 1])) { atA = mark(spans[0], atA, x); i++ }
    else { atB = mark(spans[1], atB, y); j++ }
  }
  return spans
}
const lengthOf = (words: string[], count: number) => words.slice(0, count).reduce((n, word) => n + word.length, 0)

/** The lines of two columns, by their places: one that stays stands in both, and what went beside what came for it. */
export function pairsOf(lines: CodeLine[], from: number, to: number) {
  const pairs: [gone?: number, came?: number][] = []
  for (let i = from; i < to;) {
    if (lines[i].kind === '' || lines[i].kind === 'h') { pairs.push([i, i++]); continue }
    const went: number[] = [], came: number[] = []
    for (; i < to && lines[i].kind !== ''; i++) if (lines[i].kind === 'd') went.push(i); else if (lines[i].kind === 'a') came.push(i)
    for (let k = 0; k < Math.max(went.length, came.length); k++) pairs.push([went[k], came[k]])
  }
  return pairs
}

const lower = (text: string) => { const low = text.toLowerCase(); return low.length === text.length ? low : text }
/** Where words stand in a line, whatever their case. */
export function placesIn(text: string, words: string) {
  const places: number[] = [], all = lower(text), wanted = lower(words)
  for (let at = wanted ? all.indexOf(wanted) : -1; at >= 0; at = all.indexOf(wanted, at + wanted.length)) places.push(at)
  return places
}
