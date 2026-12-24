import { useMemo, useState } from 'react'
import { conversationEndpoint, request } from './api'
import { Counts } from './Changes'
import { hunksOf, inPatch, type ChangedFile, type FileChange, type Gap } from './comparison'
import { CodeLines, type AddComment, type CodeLine, type LineHit, type Part } from './Code'
import { languageOf } from './colours'
import { canDiscard, discard, discardWords } from './discard'
import { copyLater, Icon, IconButton } from './icons'
import { Loading } from './Loading'
import type { Point } from './menu'
import { SureButton } from './Modal'
import { compareOutside, linesForFile, type Here } from './open'
import { Pictures } from './Pictures'
import { openMenu, openUnder } from './PointMenu'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import type { Known } from './useFileChanges'
import { useRead } from './useRead'

/** What the files of a comparison have in common on the screen. */
export interface Shown {
  conversation: string; range: string
  /** Where the comparison is read. */
  address: string
  two: boolean; commented: Set<string>; here?: Here
  /** The program that the person's Git compares files with, on the computer that has them. */
  tool?: string
  /** Not where the change is only looked at. */
  add?: AddComment; mention?: (words: string) => void; openFile?: (path: string) => void
  find?: {words: string; here?: {line: CodeLine; from: number}}
}

/** Copies the change of one file or of all, for git apply. */
export const copyPatch = (address: string, count: number, file = '') => {
  let left = 0
  return copyLater(request<{patch: string; left: number}>(address + '&' + new URLSearchParams({patch: '1', ...file && {file}})).then(got => { left = got.left; return got.patch }))
    .then(() => toast([file ? say('패치를 복사했습니다 · {file}', {file: file.split('/').pop()!}) : say('패치를 복사했습니다 · 파일 {n}개', {n: count - left}),
      left > 0 && say('줄로 견줄 수 없는 파일 {n}개는 뺌', {n: left})].filter(Boolean).join(' · ')))
}

/** One file of a comparison: its name and how much of it changed, and what when it is open. */
export function FileRow({file, known, open, flat, hit, toggle, ...shown}: Shown & {
  file: ChangedFile; known?: Known; open: boolean; /** Its folder stands over it. */ flat?: boolean; hit?: LineHit; toggle: () => void
}) {
  const {path, kind} = file, name = path.split('/').pop()!, {conversation, range, address, add, openFile, here, tool} = shown
  const said = kind && (range.startsWith('since:') ? {new: say('되살아남'), gone: say('지워짐')} : {new: say('새 파일'), gone: say('지움')})[kind], back = discardWords(range)
  const menu = add && openFile && ((pressed: Element) => openUnder(pressed, path, [
    [{name: say('이 파일에 대해 묻기'), icon: 'comment', run: () => add({path, line: 0, range, quote: '', text: ''})},
      ...inPatch(file) ? [{name: say('패치 복사'), icon: 'copy' as const, run: () => copyPatch(address, 1, path)}] : [],
      ...canDiscard(range) ? [{name: back.name, icon: 'undo' as const, run: (at: Point) => openMenu(path, at, [[{name: back.sure, icon: 'undo', run: () => discard(conversation, range, file)}]])}] : []],
    kind === 'gone' ? [] : [{name: say('패널에서 열기'), icon: 'panel', run: () => openFile(path)}, ...linesForFile(conversation, path, here),
      ...tool && !kind ? [{name: say('바깥 비교 도구로 열기'), icon: 'cols' as const, side: tool, run: () => compareOutside(conversation, path)}] : []]]))
  return <section className="df" data-file={path} data-open={open}>
    <div className="dh">{staging(range) && <Staged conversation={conversation} range={range} file={file}/>}<button type="button" className="dn" aria-expanded={open} title={path} onClick={toggle}><Icon name={open ? 'down' : 'chev'}/>
      {!flat && <span className="dir">{path.slice(0, -name.length)}</span>}<b>{name}</b>{said && <span className="dim">{said}</span>}</button>
      {file.large ? <span className="dim">{say('2MB 넘음')}</span> : !inPatch(file) ? !file.picture && <span className="dim">{say('이진')}</span>
        : <Counts of={[file]}/>}
      {menu && <IconButton name="more" label={say('파일 메뉴')} aria-haspopup="menu" onClick={e => menu(e.currentTarget)}/>}</div>
    {open && (file.picture && !inPatch(file) ? <Pictures conversation={conversation} range={range} file={file}/> : <Change file={file} known={known} hit={hit} {...shown}/>)}
  </section>
}

/** Whether some of a comparison can be staged from it. */
const staging = (range: string) => range === 'work' || range === 'staged'
const stage = (conversation: string, range: string, {path, sum}: ChangedFile, on: boolean, hunk?: number) =>
  request(conversationEndpoint(conversation) + '/stage', {range, path, sum, hunk, on}).catch(toastFailure)

/** The box before a file: whether the next commit holds none, some or all of what changed in it. */
function Staged({conversation, range, file}: {conversation: string; range: string; file: ChangedFile}) {
  const all = range === 'staged' || !!file.staged?.all, label = all ? say('스테이지에서 내리기') : say('스테이지에 올리기')
  return <button type="button" className="stg" role="checkbox" aria-checked={all || (file.staged ? 'mixed' : false)} aria-label={say('스테이지에 올리기') + ' · ' + file.path} title={label}
    onClick={() => void stage(conversation, range, file, !all)}><span>{all && <Icon name="check"/>}</span></button>
}

function Change({file, known, hit, ...shown}: Shown & {file: ChangedFile; known?: Known; hit?: LineHit}) {
  if (known?.error) return <div role="alert" className="interp">{known.error}</div>
  if (!known?.change) return <Loading/>
  if (file.large || !inPatch(file)) return <p className="dim dnote">{file.large ? say('2MB가 넘어 줄로 보일 수 없습니다') : say('이진 파일이라 줄로 보일 수 없습니다')}</p>
  if (!known.change.patch) return <p className="dim dnote">{say('바뀐 줄이 없습니다')}</p>
  return <><Lines change={known.change} hit={hit} {...shown}/>{known.change.truncated && <p className="dim dnote">{say('256KB에서 자름')}</p>}</>
}

/** The hunks of a file, with what lies between them one press away. */
function Lines({change, hit, conversation, address, here: _, tool: __, openFile: ___, ...code}: Shown & {change: FileChange; hit?: LineHit}) {
  const {path} = change, {hunks, gaps} = hunksOf(change)
  const holds = ({from, count}: Gap) => !!hit?.line && !hit.deleted && hit.line >= from && hit.line < from + count
  const [chosen, choose] = useState<ReadonlyMap<number, boolean>>(new Map()), isOpen = (gap: Gap) => chosen.get(gap.from) ?? holds(gap)
  const unfolded = gaps.filter(gap => gap.count > 0 && isOpen(gap)).map(gap => gap.from).join()
  // All of it is read once, and the gaps open and close from it.
  const read = useRead<FileChange>(unfolded || chosen.size ? address + '&' + new URLSearchParams({file: path, full: '1'}) : '', change.sum)
  const whole = read?.data?.sum === change.sum ? read.data : undefined
  const {lines, places} = useMemo(() => {
    const all = whole && hunksOf(whole).hunks.flat().filter(line => !line.kind), open = new Set(unfolded.split(',').map(Number))
    const lines: CodeLine[] = [], places: {from: number; to: number; gap?: Gap}[] = []
    const put = (some: CodeLine[], gap?: Gap) => { places.push({from: lines.length, to: lines.length + some.length, gap}); lines.push(...some) }
    gaps.forEach((gap, i) => {
      if (gap.count) put(open.has(gap.from) && all?.filter(line => line.n >= gap.from && line.n < gap.from + gap.count) || [], gap)
      if (hunks[i]) put(hunks[i])
    })
    return {lines, places}
  }, [hunks, gaps, unfolded, whole])
  const back = canDiscard(code.range) && discardWords(code.range), staged = staging(code.range) && !change.kind
  const parts = places.map(({from, to, gap}, i): Part => {
    if (!gap) {
      const hunk = places.slice(0, i).filter(place => !place.gap).length
      const on = code.range === 'staged' || !!change.hunks?.includes(hunk)
      return {key: i, from, to, hunk: true, over: (back || staged) && <div className="hkacts">
        {staged && <button type="button" className="btn" onClick={() => void stage(conversation, code.range, change, !on, hunk)}>{on ? say('내리기') : say('올리기')}</button>}
        {back && <SureButton key={change.sum} label={back.name} sure={back.sure} run={() => discard(conversation, code.range, change, hunk).catch(toastFailure)}/>}</div>}
    }
    const on = isOpen(gap)
    return {key: i, from, to, over: <button type="button" className="dgap" aria-expanded={on} onClick={() => choose(new Map(chosen).set(gap.from, !on))}>
      <Icon name={on ? 'fold' : 'unfold'}/>{on ? say('{n}줄 접기', {n: gap.count}) : say('안 바뀐 {n}줄', {n: gap.count})}{on && !whole && (read?.error ? ' · ' + read.error : ' · ' + say('불러오는 중…'))}</button>}
  })
  return <CodeLines {...code} path={path} lines={lines} parts={parts} language={languageOf(path)} hit={hit} label={say('{file} 변경', {file: path})}/>
}
