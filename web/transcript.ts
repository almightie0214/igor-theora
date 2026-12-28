import type { Worth } from './Prices'
import { taskEndpoint } from './api'
import type { Session } from './detail'
import { say } from './text'

export interface ShellCommand {
  id: number
  at: string
  command: string
  exit_code: number | null
  stopped: string
  stop_text?: string
  not_run?: string
  error?: string
  cut?: boolean
  network?: string[]
  output_tail: string[]
  truncated: boolean
  output_bytes: number
  output_files?: { path: string; bytes: number }[]
}

/** A stretch of what every request begins with. The name tells the plugin, the MCP server or the file it came from. */
export interface HeadPart { kind: string; name?: string; bytes: number }
export interface Transcript {
  commands: ShellCommand[]
  head: HeadPart[]
  /** What the first input would have held. rule: a permission rule does not let it be read, person: they kept it out. */
  left_out?: { kind: string; name?: string; why: 'rule' | 'person' }[]
  memo_bytes: number
  tail_bytes: number
  context_tokens: number | null
  context_window: number
  compact_limit: number
  compacted_at?: string
  /** What the conversation cost, once any model has a price. */
  worth?: Worth; /** What reading all of it again costs. */ reread_usd?: number
}

const headNames: Record<string, string> = {contract: say('계약'), tools: say('Theora 도구'), task: say('Task 설계서'), project: say('프로젝트 정보'), user_memory: say('사용자 기억'),
  project_memory: say('프로젝트 기억'), skills: say('스킬 목록'), mcp: say('연결하지 못한 MCP 서버'), worktree: say('작업 사본'), schedule: say('예약'), brief: say('그 밖의 첫 입력')}
export const headName = ({kind, name}: {kind: string; name?: string}) => name || headNames[kind] || kind

export interface ContextPart { name: string; tokens: number; /** What it is made of. */ parts: {of: HeadPart; tokens: number}[] }
/** What fills the model, oldest first. The provider counts only the whole, so each part is its share by size. */
export function contextParts(view: Transcript): ContextPart[] {
  const total = view.head.reduce((sum, p) => sum + p.bytes, 0) + view.memo_bytes + view.tail_bytes
  let before = 0
  const share = () => total ? Math.round((view.context_tokens || 0) * before / total) : 0
  const take = (bytes: number) => { const from = share(); before += bytes; return share() - from }
  const heads = [{name: headNames.contract, has: (k: string) => k === 'contract'}, {name: say('도구 정의'), has: (k: string) => k === 'tools' || k === 'server'},
    {name: say('첫 입력'), has: (k: string) => !['contract','tools','server'].includes(k)}].map(({name, has}) => {
    const parts = view.head.filter(p => has(p.kind)).map(of => ({of, tokens: take(of.bytes)}))
    return {name, tokens: parts.reduce((sum, p) => sum + p.tokens, 0), parts}
  })
  return [...heads, {name: say('압축 메모'), tokens: take(view.memo_bytes), parts: []}, {name: say('대화 원문'), tokens: take(view.tail_bytes), parts: []}]
}
/** What the person can keep out: memory, skills, or else an MCP server by its name. */
export const leftOutName = (kind: string) => kind === 'memory' ? say('기억') : say('스킬과 플러그인')
/** What the model did not get, and why. */
export function leftOut(view: Transcript) {
  const all = view.left_out ?? [], chosen = all.filter(p => p.why === 'person').map(p => p.name || leftOutName(p.kind))
  return [...chosen.length ? [say('뺀 것: {names}', {names: chosen.join(', ')})] : [], ...all.filter(p => p.why === 'rule').map(p => say('{name}는 권한 규칙이 막아 빠짐', {name: headName(p)}))]
}

export const sessionPath = (task: string, s: Session) => taskEndpoint(task) + '/sessions/' + s.id
export const filters = {all: say('전체'), failed: say('실패'), running: say('도는 중'), cut: say('잘림')}
export type Filter = keyof typeof filters

export const stopLabels: Record<string, string> = {closed: say('세션이 끝나 멈춤'), stalled: say('무진전'), timeout: say('시간 초과'), canceled: say('취소됨')}

export function commandResult(c: ShellCommand) {
  if (c.not_run) return say('안 돌림')
  if (c.cut) return say('결과 없음')
  if (c.stopped) return stopLabels[c.stopped] || c.stopped
  if (c.exit_code === null) return say('도는 중')
  if (c.error && c.exit_code === 0) return say('0 · 오류')
  return c.exit_code === 0 ? '' : String(c.exit_code)
}

export function matches(filter: Filter, c: ShellCommand) {
  switch (filter) {
    case 'failed': return Boolean(c.not_run || c.cut || c.stopped || c.exit_code || c.error)
    case 'running': return c.exit_code === null && !c.stopped && !c.not_run && !c.cut
    case 'cut': return c.truncated
    case 'all': return true
  }
}
