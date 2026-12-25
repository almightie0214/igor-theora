import { useMemo, useState } from 'react'
import { conversationEndpoint, request } from './api'
import { Counts } from './Changes'
import { hunksOf, inPatch, type ChangedFile, type FileChange, type Gap } from './comparison'
import { CodeLines, type AddComment, type CodeLine, type LineHit, type Part } from './Code'
import { languageOf } from './colours'
import { canDiscard, discard, discardWords } from './discard'
import { copyLater, Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import type { Point } from './menu'
import { SureButton } from './Modal'
import { compareOutside, linesForFile, type Here } from './open'
import { Pictures } from './Pictures'
import { openMenu, openUnder } from './PointMenu'
import { Note, type FileReview } from './Review'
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
  /** What a model said of the file. */
  review?: FileReview
}

/** Copies the change of one file or of all, for git apply. */
export const copyPatch = (address: string, count: number, file = '') => {
  let left = 0
  return copyLater(request<{patch: string; left: number}>(address + '&' + new URLSearchParams({patch: '1', ...file && {file}})).then(got => { left = got.left; return got.patch }))
    .then(() => toast([file ? say('패치를 복사했습니다 · {file}', {file: file.split('/').pop()!}) : say('패치를 복사했습니다 · 파일 {n}개', {n: count - left}),
      left > 0 && say('줄로 견줄 수 없는 파일 {n}개는 뺌', {n: left})].filter(Boolean).join(' · ')))
}

/** One file of a comparison: its name and how much of it changed, and what when it is open. */
export function FileRow({file, known, open, flat, hit, toggle, seen, mark, note, ...shown}: Shown & {
  file: ChangedFile; known?: Known; open: boolean; /** Its folder stands over it. */ flat?: boolean; hit?: LineHit; toggle: () => void
  seen?: boolean; /** Marks what changed in it as seen, or lets go of that. */ mark?: () => void; note?: string
}) {
  const {path, kind} = file, name = path.split('/').pop()!, {conversation, range, address, add, openFile, here, tool, review} = shown, picture = !!file.picture && !inPatch(file)
  const said = file.conflict ? say('충돌') : kind && (/^(since|undo):/.test(range) ? {new: say('되살아남'), gone: say('지워짐')} : {new: say('새 파일'), gone: say('지움')})[kind], back = discardWords(range)
  const menu = add && openFile && ((pressed: Element) => openUnder(pressed, path, [
    [{name: say('이 파일에 대해 묻기'), icon: 'comment', run: () => add({path, line: 0, range, quote: '', text: ''})},
      ...inPatch(file) ? [{name: say('패치 복사'), icon: 'copy' as const, run: () => copyPatch(address, 1, path)}] : [],
      ...canDiscard(range) ? [{name: back.name, icon: 'undo' as const, run: (at: Point) => openMenu(path, at, [[{name: back.sure, icon: 'undo', run: () => discard(conversation, range, file)}]])}] : []],
    kind === 'gone' ? [] : [{name: say('패널에서 열기'), icon: 'panel', run: () => openFile(path)}, ...linesForFile(conversation, path, here),
      ...tool && !kind ? [{name: say('바깥 비교 도구로 열기'), icon: 'cols' as const, side: tool, run: () => compareOutside(conversation, path)}] : []]]))
  return <section className={seen ? 'df seen' : 'df'} data-file={path} data-open={open}>
    <div className="dh">{staging(range) && <Staged conversation={conversation} range={range} file={file}/>}<button type="button" className="dn" aria-expanded={open} title={path} onClick={toggle}><Icon name={open ? 'down' : 'chev'}/>
      {!flat && <span className="dir">{path.slice(0, -name.length)}</span>}<b>{name}</b>{said && <span className="dim">{said}</span>}</button>{note && <span className="noted">{note}</span>}
      {file.large ? <span className="dim">{say('2MB 넘음')}</span> : !inPatch(file) ? !file.picture && <span className="dim">{say('이진')}</span>
        : <Counts of={[file]}/>}
      {mark && <IconButton name="check" className="seenb" label={seen ? say('본 표시 풀기') : say('봤음')} aria-pressed={!!seen} onClick={mark}/>}
      {menu && <IconButton name="more" label={say('파일 메뉴')} aria-haspopup="menu" onClick={e => menu(e.currentTarget)}/>}</div>
    {review && (review.about || review.mechanical || !open && review.findings.length > 0) && <div className="fsay">{review.about && <Markdown text={review.about}/>}
      {review.mechanical && <span className="dim">{say('기계적으로 바뀜')}</span>}{!open && review.findings.length > 0 && <span className="lv neu">{say('지적 {n}개', {n: review.findings.length})}</span>}</div>}
    {open && picture && <Notes review={review}/>}
    {open && (picture ? <Pictures conversation={conversation} range={range} file={file}/> : <Change file={file} known={known} hit={hit} {...shown}/>)}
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
  const none = file.large ? say('2MB가 넘어 줄로 보일 수 없습니다') : !inPatch(file) ? say('이진 파일이라 줄로 보일 수 없습니다') : !known.change.patch && say('바뀐 줄이 없습니다')
  if (none) return <><Notes review={shown.review}/><p className="dim dnote">{none}</p></>
  return <><Lines change={known.change} hit={hit} {...shown}/>{known.change.truncated && <p className="dim dnote">{say('256KB에서 자름')}</p>}</>
}

/** The findings that have no line to stand under. */
const Notes = ({review, only = review?.findings}: {review?: FileReview; only?: FileReview['findings']}) => only?.map(of => <Note key={of[0]} of={of} review={review!} apart/>)

/** The line of each finding among those on the screen. In a file that is another one since, it is the nearest line with the same words. */
function placeNotes({findings, old}: FileReview, lines: CodeLine[]) {
  const under = new Map<CodeLine, FileReview['findings']>(), apart: FileReview['findings'] = []
  for (const of of findings) {
    const {line, quote} = of[1], stays = line > 0 ? lines.filter(l => l.kind !== 'd' && (old ? !!quote && l.text.trim() === quote : l.n === line)) : []
    const at = stays.toSorted((a, b) => Math.abs(a.n - line) - Math.abs(b.n - line))[0]
    if (at) under.set(at, [...under.get(at) ?? [], of]); else apart.push(of)
  }
  return {under, apart}
}

/** The hunks of a file, with what lies between them one press away. */
function Lines({change, hit, conversation, address, here: _, tool: __, openFile: ___, review, ...code}: Shown & {change: FileChange; hit?: LineHit}) {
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
  const {under, apart} = useMemo(() => review ? placeNotes(review, lines) : {under: undefined, apart: []}, [review, lines])
  // One in lines that are folded stands over them.
  const inGap = ({from, count}: Gap) => apart.filter(([, f]) => !review!.old && f.line >= from && f.line < from + count)
  const loose = apart.filter(of => !places.some(({gap}) => gap && inGap(gap).includes(of)))
  const back = canDiscard(code.range) && discardWords(code.range), staged = staging(code.range) && !change.kind
  const parts = places.map(({from, to, gap}, i): Part => {
    if (!gap) {
      const hunk = places.slice(0, i).filter(place => !place.gap).length
      const on = code.range === 'staged' || !!change.hunks?.includes(hunk)
      return {key: i, from, to, hunk: true, over: (back || staged) && <div className="hkacts">
        {staged && <button type="button" className="btn" onClick={() => void stage(conversation, code.range, change, !on, hunk)}>{on ? say('스테이지에서 내리기') : say('스테이지에 올리기')}</button>}
        {back && <SureButton key={change.sum} label={back.name} sure={back.sure} run={() => discard(conversation, code.range, change, hunk).catch(toastFailure)}/>}</div>}
    }
    const on = isOpen(gap)
    return {key: i, from, to, over: <>{apart.length > 0 && <Notes review={review} only={inGap(gap)}/>}<button type="button" className="dgap" aria-expanded={on} onClick={() => choose(new Map(chosen).set(gap.from, !on))}>
      <Icon name={on ? 'fold' : 'unfold'}/>{on ? say('{n}줄 접기', {n: gap.count}) : say('안 바뀐 {n}줄', {n: gap.count})}{on && !whole && (read?.error ? ' · ' + read.error : ' · ' + say('불러오는 중…'))}</button></>}
  })
  const notes = under && new Map([...under].map(([line, only]) => [line, only.map(of => <Note key={of[0]} of={of} review={review!}/>)]))
  return <><Notes review={review} only={loose}/><CodeLines {...code} path={path} lines={lines} parts={parts} under={notes} language={languageOf(path)} hit={hit} label={say('{file} 변경', {file: path})}/></>
}
