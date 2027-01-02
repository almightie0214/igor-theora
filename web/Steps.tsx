import { useContext, useMemo, useState, type ReactNode } from 'react'
import { patchLines } from './comparison'
import { languageOf, painted, useChangeColours } from './colours'
import type { ToolCall } from './conversation'
import { duration } from './detail'
import { inProject } from './files'
import { CopyButton, Icon, IconButton, type Shape } from './icons'
import { Link } from './Link'
import { Markdown } from './Markdown'
import { modelLabel } from './models'
import { Leads, targetOf } from './open'
import { Output } from './Output'
import { deed } from './pages'
import { usePreferences } from './preferences'
import { hideSecrets, withSecrets } from './Secret'
import { say } from './text'
import { useRead } from './useRead'

/** What a call was given and gave back, read when a person opens it. */
interface Detail { input?: Record<string, unknown>; output: string; patch?: string; truncated?: boolean; files?: string[] }

/** Where the calls were made: the address each is read under, the folder they worked in, empty for the copy of a Task, which no panel opens,
 * and the change view of the turn when it changed files. */
export interface Place {
  steps: string; folder: string; changes?: (path: string) => void
}

const took = (c: ToolCall) => c.start && c.end ? Date.parse(c.end) - Date.parse(c.start) : 0
/** How long something took, when it is worth saying. */
function lasted(ms: number) {
  return ms < 1000 ? '' : ms < 10000 ? say('{seconds}초', {seconds: (ms / 1000).toFixed(1)}) : duration(ms)
}

/** The web pages calls read, each once. */
export const pagesOf = (calls: ToolCall[]) => [...new Set(calls.flatMap(c => c.pages ?? []))]
export const siteOf = (url: string) => { try { return new URL(url).hostname.replace(/^www\./, '') } catch { return url } }

const thought = (calls: ToolCall[]) => !calls.some(c => c.start) ? say('생각함') : say('{s} 생각함', {s: duration(Math.max(1000, calls.reduce((ms, c) => ms + took(c), 0)))})
const pushed = (c: ToolCall) => c.name === 'git_push'
const skipped = (c: ToolCall) => c.judge?.effect === 'deny'
/** What calls did, in a line. It counts what was done and never says what failed. */
export function deeds(calls: ToolCall[]) {
  const done = calls.filter(c => !c.status), of = (kind: ToolCall['kind']) => done.filter(c => c.kind === kind)
  const files = (kind: ToolCall['kind']) => new Set(of(kind).map(c => c.target)).size
  const pushes = done.filter(pushed).length, tools = of('mcp').length + of('other').length - pushes
  const counts = [
    [say('작업 {n}번 맡김', {n: of('delegate').length}), of('delegate').length],
    [say('파일 {n}개 고침', {n: files('edit')}), files('edit')],
    [say('명령 {n}번', {n: of('shell').length}), of('shell').length],
    [say('파일 {n}개 읽음', {n: files('read')}), files('read')],
    [say('{n}번 찾음', {n: of('search').length}), of('search').length],
    [say('웹 {n}곳 읽음', {n: pagesOf(done).length}), pagesOf(done).length],
    [say('브라우저 {n}번', {n: of('browser').length}), of('browser').length],
    [say('PC의 앱 {n}번', {n: of('computer').length}), of('computer').length],
    [say('도구 {n}번', {n: tools}), tools],
    [say('올림'), pushes],
  ] as const
  const summary = counts.filter(([, n]) => n > 0).map(([words]) => words).join(' · ')
  if (summary) return summary
  if (calls.some(skipped)) return say('작업 내역')
  const thoughts = of('think')
  return thoughts.length < calls.length ? say('도구 {n}번', {n: calls.length - thoughts.length}) : thought(thoughts)
}

/** One line of the opened work: a call, edits of one file one after another, or reads and searches that belong together. handed: what the
 * other model did with the work that the call handed over. There is no call while it goes on, and where a card splits what it did. */
type Row = {calls: ToolCall[]; group?: boolean; handed?: ToolCall[]}
function rowsOf(calls: ToolCall[]) {
  const rows: Row[] = []
  const looks = (c: ToolCall) => !c.status && (c.kind === 'read' || c.kind === 'search')
  for (const c of calls) {
    const row = rows.at(-1), before = row?.calls.at(-1)
    if (c.work) {
      const same = row && !before && row.handed![0].work === c.work
      if (c.kind !== 'delegate') { if (same) row.handed!.push(c); else rows.push({calls: [], handed: [c]}) }
      else if (same) row.calls.push(c)
      else rows.push({calls: [c]})
    }
    else if (row && before && looks(c) && looks(before)) { row.calls.push(c); row.group = true }
    else if (row && before && c.kind === 'edit' && before.kind === 'edit' && !c.status && !before.status && c.target === before.target) row.calls.push(c)
    else rows.push({calls: [c]})
  }
  return rows
}

const toolNames: Record<string, string> = {
  read: say('읽기'), write: say('쓰기'), edit: say('편집'), search: say('찾기'), shell: say('셸 명령'), shell_output: say('출력 확인'), shell_stop: say('명령 끝냄'),
  web_search: say('웹 검색'), web_read: say('웹 읽기'), todo: say('할 일'), tell: say('전달'), recall: say('기억'), past: say('지난 대화 찾기'), ask_human: say('질문'),
  ask: say('질문'), report: say('보고'), verdict: say('판정'), spawn: say('조각에 맡김'), wait: say('조각을 기다림'), answer: say('조각에 답함'), fix: say('고치게 함'), stop: say('조각을 멈춤'), review: say('리뷰를 맡김'),
  decide: say('결정'), rollback: say('되돌림'), propose_done: say('후보를 냄'), handoff: say('인계 적음'),
  delegate: say('작업 맡기기'), git_push: say('올리기'), git_fetch: say('원격 읽기'), show_visual: say('그림'), canvas_put: say('캔버스'), canvas_remove: say('캔버스'), nothing_to_report: say('볼 것 없음'),
}
const kindNames: Record<ToolCall['kind'], string> = {read: say('읽기'), search: say('찾기'), edit: say('편집'), shell: say('셸 명령'), web: say('웹'), browser: say('브라우저'), computer: say('PC의 앱'), mcp: 'MCP', delegate: say('작업 모델'), other: say('도구'), think: say('생각')}
const nameOf = (c: ToolCall) => toolNames[c.name] ?? (c.name.startsWith('task_') ? 'Task' : c.name.startsWith('agent_') || c.kind !== 'other' ? kindNames[c.kind] : c.name)
/** What the model did in the browser. The name of what it pressed is the page's own. */
const states = {running: say('도는 중'), blocked: say('막힘'), stopped: say('멈춤#상태'), taken: say('사람이 넘겨받음'), failed: say('실패')}
export const shapes: Record<ToolCall['kind'], Shape> = {read: 'fread', search: 'search', edit: 'fedit', shell: 'term', web: 'globe', browser: 'globe', computer: 'screen', mcp: 'plug', delegate: 'cube', other: 'plug', think: 'think'}

const risks: [string, string][] = [['loss', say('되돌릴 수 없는 손실')], ['export', say('자료 내보내기')], ['system', say('시스템과 보호 장치 변경')], ['critical', say('치명적인 작업')], ['refused', say('하지 말라고 함')], ['asked', say('사람이 시킴')], ['necessary', say('꼭 필요함')], ['read_only', say('읽기 전용')]]
const rulings = {allow: say('허락 판단 통과'), deny: say('허락 판단 모델이 막음'), ask: say('허락 판단 모델이 물어봄')}
type Judge = NonNullable<ToolCall['judge']>
/** The judge gives scores and no sentence, so the screen shows the same scores. The gravest question and what the person ruled out show when they count. */
const scoresOf = (judge: Judge) => risks.flatMap(([id, name]) => {
  const percent = Math.round((judge.scores[id] ?? -1) * 100), risk = id !== 'asked' && id !== 'read_only' && id !== 'necessary'
  return percent < 0 || (id === 'critical' || id === 'refused') && percent < 50 ? [] : [{name, percent, high: risk && percent >= 50}]
})
export function Judged({judge, head = true}: {judge: Judge; head?: boolean}) {
  return <div className="judge"><Icon name="shield"/>{head && <b>{rulings[judge.effect]}</b>}
    {scoresOf(judge).map(s => <span className={s.high ? 'hi' : undefined} key={s.name}>{s.name} {s.percent}%</span>)}<span>{modelLabel(judge.model)}</span></div>
}
const Shield = ({judge}: {judge: Judge}) => <span className="wm" title={[rulings[judge.effect], ...scoresOf(judge).map(s => s.name + ' ' + s.percent + '%')].join('\n')}><Icon name="shield"/></span>

/** Old records have no description. Do not guess what a program does from a command or what thresholds were in use. */
function proposed(c: ToolCall) {
  if (c.brief) return hideSecrets(c.brief)
  if (c.kind === 'shell') return say('명령 실행')
  if (c.kind === 'mcp') return say('외부 서비스 사용') + ' · ' + hideSecrets(c.target.split('/')[0])
  if (c.kind === 'browser' && c.did) return deed[c.did](hideSecrets(c.target))
  return (pushed(c) ? say('올리기') : nameOf(c)) + ' · ' + hideSecrets(c.target)
}

function Head({row, open, folder}: {row: Row; open: boolean; folder: string}) {
  const c = row.calls[0], ms = took(c)
  const line = (shape: Shape, verb: ReactNode, target: string, ...marks: (string | false | undefined)[]) => {
    const said = [c.status && states[c.status], ...marks].filter(Boolean).join(' · ')
    return <><Icon name={shape}/>{verb && <span className="wv">{verb}</span>}{target && <code>{hideSecrets(target)}</code>}
      {c.judge && <Shield judge={c.judge}/>}{said && <span className="wm">{said}</span>}</>
  }
  if (row.group) return <><Icon name="fread"/><span className="wv">{deeds(row.calls)}</span></>
  if (skipped(c)) return <><Icon name="shield"/><span className="wm">{say('실행하지 않음')}</span><span className="wv">{proposed(c)}</span></>
  const done = !c.status, shape = shapes[c.kind]
  switch (c.kind) {
    case 'read': return line(shape, done ? say('읽음#도구') : nameOf(c), inProject(c.target, folder), !!c.first_line && c.first_line + '–' + c.last_line)
    case 'search': return line(shape, done ? say('찾음') : nameOf(c), c.target, c.found !== undefined && (c.more ? say('{n}곳 넘음', {n: c.found}) : say('{n}곳', {n: c.found})))
    case 'shell': return line(shape, <span className="visually-hidden">{nameOf(c)}</span>, open ? c.target : c.target.split('\n')[0],
      !!c.exit_code && say('종료 {code}', {code: c.exit_code}), !!c.job && say('뒤에서 실행'), lasted(ms))
    case 'edit': {
      const sum = (side: 'added' | 'deleted') => row.calls.reduce((n, e) => n + (e.change?.[side] ?? 0), 0)
      return <>{line(shape, done ? say('고침') : nameOf(c), inProject(c.target, folder))}
        {sum('added') > 0 && <span className="plus">+{sum('added')}</span>}{sum('deleted') > 0 && <span className="minus">−{sum('deleted')}</span>}</>
    }
    case 'web': {
      const url = /^https?:/.test(c.target)
      return line(shape, done ? url ? say('웹 읽음') : say('웹에서 찾음') : nameOf(c), url ? siteOf(c.target) : c.target,
        !url && !!c.pages?.length && say('{n}곳', {n: c.pages.length}), c.model && modelLabel(c.model), lasted(ms))
    }
    case 'mcp': {
      const cut = c.target.indexOf('/')
      return line(shape, cut > 0 ? c.target.slice(0, cut) : nameOf(c), c.target.slice(cut + 1), lasted(ms))
    }
    case 'computer': return line(shape, c.app || nameOf(c), c.did === 'look' ? say('창 봄') : c.did ? deed[c.did](c.target) : '', lasted(ms))
    case 'browser': return line(shape, nameOf(c), c.did ? deed[c.did](c.target) : '', lasted(ms))
    case 'delegate': return line(shape, done ? say('작업을 맡김') : nameOf(c), c.target, c.model && modelLabel(c.model), lasted(ms))
    case 'think': return line(shape, thought([c]), '')
    default: return pushed(c) ? line('up', done ? say('올림') : say('올리지 못함'), c.target, done && !!c.commits && say('커밋 {n}개', {n: c.commits}), lasted(ms))
      : line(shape, nameOf(c), c.target, lasted(ms))
  }
}

/** The lines a call changed. */
export function Patch({path, patch, truncated}: {path: string; patch: string; truncated?: boolean}) {
  const lines = useMemo(() => patchLines(patch), [patch]), colours = useChangeColours(lines, languageOf(path))
  return <div className="code"><div className="rows">{lines.map((l, i) => l.kind === 'h' ? <div className="h" key={i}>{l.text}</div>
    : <div className={'l ' + l.kind} key={i}><span className="n">{l.n || ''}</span><span className="sg">{{a: '+', d: '−', '': ' '}[l.kind]}</span><span>{painted(l.text, colours[i])}</span></div>)}
    {truncated && <div className="h">{say('256KB에서 자름')}</div>}</div></div>
}

/** What the model that read the web found, in place of the form it answers in. */
function Found({text}: {text: string}) {
  type Result = {found?: boolean; title?: string; figures?: {name: string; value: string; unit?: string}[]; items?: string[]; quotes?: {text: string}[]}
  let result: Result
  try { result = JSON.parse(hideSecrets(text)) as Result } catch { return <Output text={text}/> }
  const {title, figures = [], items = [], quotes = []} = result
  return <div className="asked">{result.found === false && <p>{say('찾지 못함')}</p>}{title && <p><b>{title}</b></p>}
    {figures.map((f, i) => <p key={i}>{f.name}: {f.value}{f.unit && ' ' + f.unit}</p>)}
    {!!items.length && <ul>{items.map((item, i) => <li key={i}>{item}</li>)}</ul>}
    {quotes.map((q, i) => <blockquote key={i}>{q.text}</blockquote>)}</div>
}
export const PageLink = ({url}: {url: string}) => {
  const to = targetOf(url), words = <><span>{siteOf(url)}</span><small>{hideSecrets(url)}</small></>
  return to ? <Link className="srcrow" to={to}>{words}</Link> : <span className="srcrow">{words}</span>
}

/** All a call was given. Text with nothing in it is told apart from no text, for it may be what empties a file. */
const Values = ({input}: {input?: Record<string, unknown>}) => {
  const rows = Object.entries(input ?? {})
  return !!rows.length && <dl className="kvs">{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{withSecrets(v && typeof v === 'string' ? v : JSON.stringify(v))}</dd></div>)}</dl>
}

/** What tells a shell command from another of the same words. summary holds the arguments with no other place. */
export const Given = ({p}: {p: {stdin?: string; env?: Record<string,string>; summary?: string; dir?: string; scope?: string}}) => <>
  {p.stdin && <pre aria-label={say('표준 입력')}>{p.stdin}</pre>}
  {p.env && Object.keys(p.env).length > 0 && <pre aria-label={say('모델이 준 환경 변수')}>{Object.entries(p.env).map(([name, value]) => `${name}=${value}`).join('\n')}</pre>}
  {p.summary && <div className="where">{p.summary}</div>}
  {p.dir && <div className="where"><code>{p.dir}</code></div>}
  {p.scope && <div className="where">{p.scope}</div>}
</>

function Body({call: c, steps}: {call: ToolCall; steps: string}) {
  // What a call gives back can still come.
  const read = useRead<Detail>(steps + '/' + c.id, c.status === 'running' ? 0 : 1), d = read?.data
  if (read?.error) return <span role="alert">{read.error}</span>
  if (!d) return null
  if (c.kind === 'think') return <div className="think"><Markdown text={d.output}/></div>
  const copy = !!d.output.trim() && <CopyButton text={d.output} label={say('결과 복사')}/>
  const box = () => {
    if (c.kind === 'edit' && d.patch) return <Patch path={c.target} patch={d.patch} truncated={d.truncated}/>
    if (c.kind === 'web' && !c.status && c.pages) return <><div className="asked">{String(d.input?.question ?? '')}</div>
      {!!c.pages.length && <div className="pages">{c.pages.map(url => <PageLink url={url} key={url}/>)}</div>}<Found text={d.output}/></>
    // What the page of another site says came from the model that read it.
    if (c.kind === 'browser' || c.kind === 'computer') return <><Values input={d.input}/><Found text={d.output}/></>
    if (c.kind === 'mcp' || c.kind === 'other' || c.kind === 'delegate') return <><Values input={d.input}/><Output text={d.output}/></>
    return <>{copy}<Output text={d.output} numbers={c.kind === 'read' && !!c.first_line}/></>
  }
  // A call the judge blocked never ran, so there is only what it was given.
  return <><div className="wkc">{c.status === 'blocked' && c.judge ? <Values input={d.input}/> : box()}</div>
    {c.scope && <div className="where">{c.scope}</div>}
    {d.files?.map(path => <div className="full-output" key={path}><Link to={{kind: 'file', path}}>{say('전체 출력 보기')}</Link></div>)}
    {c.judge && <Judged judge={c.judge}/>}</>
}

/** The work log is read-only. Fetch the original call only when the reader asks to see it. */
function Skipped({call: c, place}: {call: ToolCall; place: Place}) {
  const [open, setOpen] = useState(false)
  const path = place.steps+'/'+c.id, read = useRead<Detail>(open ? path : '', 0)
  const {judge} = c, risks = judge?.risks ?? []
  const why = !judge?.model ? say('이 작업을 허용해도 되는지 확인하지 못했습니다.')
    : risks.includes('refused') ? say('하지 말라고 하신 일로 판단했습니다.')
    : !risks.length && !('necessary' in judge.scores) && 'refused' in judge.scores ? rulings.deny : say('요청하신 일에 포함되는지 확인할 수 없었습니다.')
  return <div className="skipped">
    <div>{risks.includes('loss') && say('자료가 사라지면 되돌리기 어려울 수 있습니다. ')}{risks.includes('export') && say('개인 자료가 외부로 전송될 수 있습니다. ')}{risks.includes('system') && say('시스템 설정이나 권한이 바뀔 수 있습니다. ')}{why}</div>
    <button type="button" className="wk" aria-expanded={open} onClick={() => setOpen(!open)}><Icon name="chev" className="chev"/>{say('원문과 판단 근거 보기')}</button>
    {open && <>
      {c.brief_error && <div>{say('설명을 쓰지 못한 까닭')} · {hideSecrets(c.brief_error)}</div>}
      {read?.error && <div role="alert">{read.error}</div>}
      {read?.data && <div className="wkc">
        {c.kind === 'mcp' && <div className="asked">{hideSecrets(c.target)}</div>}
        <Values input={read.data.input}/>
        {!judge?.model && <Output text={read.data.output}/>}
      </div>}
      {c.scope && <div className="where">{hideSecrets(c.scope)}</div>}
      {judge?.model && <Judged judge={judge}/>}
    </>}
  </div>
}

/** What the other model did, with no number of the work, so that it reads like any calls. */
const Handed = ({calls, place}: {calls: ToolCall[]; place: Place}) => <Steps calls={calls.map(c => ({...c, work: undefined}))} place={place}/>
function HandedRow({calls, place}: {calls: ToolCall[]; place: Place}) {
  const [open, setOpen] = useState(false)
  return <div><div className="wkr"><button type="button" className="wk" aria-expanded={open} onClick={() => setOpen(!open)}>
    <Icon name={shapes.delegate}/><span className="wv">{kindNames.delegate}</span><span className="wm">{deeds(calls)}</span></button></div>
    {open && <div className="wkb"><Handed calls={calls} place={place}/></div>}</div>
}

function StepRow({row, place}: {row: Row; place: Place}) {
  const [chosen, setOpen] = useState<boolean>()
  const {think} = usePreferences()
  const {files} = useContext(Leads), c = row.calls[0], opens = !!place.folder && files, open = chosen ?? (c.kind === 'think' && think === 'open'), path = !row.group && !c.status && (c.kind === 'read' || c.kind === 'edit') && c.target
  return <div><div className="wkr"><button type="button" className="wk" aria-expanded={open} onClick={() => { setOpen(!open); if (!open && c.page) files?.turnTo(c.page) }}><Head row={row} open={open} folder={place.folder}/></button>
    {open && !skipped(c) && c.kind === 'shell' && <CopyButton text={c.target} label={say('명령 복사')}/>}
    {open && path && opens && <IconButton name="file" label={say('파일 열기')} onClick={() => opens.open(path, c.first_line)}/>}
    {open && path && c.kind === 'edit' && place.changes && <IconButton name="changes" label={say('변경에서 보기')} onClick={() => place.changes!(inProject(path, place.folder))}/>}</div>
    {open && <div className="wkb">{row.handed && <Handed calls={row.handed} place={place}/>}{row.group ? <Steps calls={row.calls} place={place} apart/> : row.calls.map(call => skipped(call) ? <Skipped call={call} place={place} key={call.id}/> : <Body call={call} steps={place.steps} key={call.id}/>)}</div>}</div>
}

/** The calls of one place in a turn, a line each. apart keeps lines that would otherwise be put together. */
export function Steps({calls, place, apart}: {calls: ToolCall[]; place: Place; apart?: boolean}) {
  const rows = apart ? calls.map(c => ({calls: [c]})) : rowsOf(calls)
  return <div className="wkbox">{rows.map((row: Row) => row.calls.length ? <StepRow row={row} place={place} key={row.calls[0].id}/> : <HandedRow calls={row.handed!} place={place} key={row.handed![0].id}/>)}</div>
}
