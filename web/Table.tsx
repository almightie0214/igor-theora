import { lazy, Suspense, useEffect, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { downloadText } from './download'
import { CopyButton, Icon, IconButton, type Shape } from './icons'
import { asPng, copyPicture, pictureFrom, savePicture } from './picture'
import { say } from './text'
import { toast, toastFailure } from './Toast'

const Chart = lazy(() => import('./Chart'))

export interface Cell { text: string; body: ReactNode }
export type ChartKind = 'bar' | 'line' | 'pie'
const kinds: [ChartKind, Shape, string][] = [['bar', 'chart', say('막대')], ['line', 'line', say('선')], ['pie', 'pie', say('원')]]

const amount = /^([-+−]?)([$€£¥₩]?)(\d{1,3}(?:,\d{3})+|\d+)(\.\d+)?\s*(\D{0,6})$/
/** A column's numbers, when every cell holds one and all are of one unit. */
function numbers(rows: Cell[][], column: number) {
  let unit: string | undefined
  const values = rows.map(row => {
    const m = amount.exec(row[column].text.trim())
    if (!m || m[2] + m[5] !== (unit ??= m[2] + m[5])) return NaN
    return Number((m[1] === '−' ? '-' : m[1]) + m[3].replaceAll(',', '') + (m[4] ?? ''))
  })
  return values.length && !values.some(Number.isNaN) ? values : undefined
}
const tabbed = (rows: Cell[][]) => rows.map(row => row.map(cell => cell.text).join('\t')).join('\n')
const quoted = (text: string) => /[",\n]/.test(text) ? '"' + text.replaceAll('"', '""') + '"' : text
function asHtml(rows: Cell[][]) {
  const table = document.createElement('table')
  for (const row of rows) for (const [i, cell] of row.entries()) (i ? table.rows[table.rows.length - 1] : table.insertRow()).insertCell().textContent = cell.text
  return table.outerHTML
}

type Place = [row: number, column: number]
const placeOf = (e: PointerEvent): Place | undefined => {
  const cell = (e.target as Element).closest('td')
  return cell ? [(cell.parentElement as HTMLTableRowElement).sectionRowIndex, cell.cellIndex] : undefined
}
const between = (n: number, a: number, b: number) => n >= Math.min(a, b) && n <= Math.max(a, b)

/** A table of an answer or a file: its heads sort it, dragging over cells picks them for Ctrl+C, and its numbers can be a chart.
 * A narrow place shows each row as a list of names and values, unless the table is to stay whole. */
export function Table({head, rows, align, whole}: {head: Cell[]; rows: Cell[][]; align: (string | null)[]; whole?: boolean}) {
  const [sort, setSort] = useState<{column: number; down: boolean}>()
  const [kind, setKind] = useState<ChartKind>()
  const [picked, setPicked] = useState<{from: Place; to: Place}>()
  const columns = head.map((_, i) => numbers(rows, i)), measures = columns.flatMap((values, i) => values ? [i] : [])
  const [chosen, setChosen] = useState<number>(), box = useRef<HTMLDivElement>(null)
  const measure = chosen ?? measures.find(i => i > 0) ?? measures[0]
  const order = rows.map((_, i) => i)
  if (sort) {
    const values = columns[sort.column], texts = rows.map(row => row[sort.column].text)
    order.sort((a, b) => (values ? values[a] - values[b] : texts[a].localeCompare(texts[b])) * (sort.down ? -1 : 1))
  }
  const shown = order.map(i => rows[i])
  const inPick = (row: number, column: number) => !!picked && between(row, picked.from[0], picked.to[0]) && between(column, picked.from[1], picked.to[1])
  useEffect(() => {
    if (!picked) return
    const copy = (e: ClipboardEvent) => {
      if (String(getSelection())) return
      const cells = shown.map((row, r) => row.filter((_, c) => inPick(r, c))).filter(row => row.length)
      e.clipboardData!.setData('text/plain', tabbed(cells))
      e.preventDefault()
      toast(say('칸 {n}개를 복사했습니다', {n: cells.flat().length}))
    }
    const drop = () => setPicked(undefined)
    document.addEventListener('copy', copy)
    // The table's own press comes after this one and picks again.
    document.addEventListener('pointerdown', drop, true)
    return () => { document.removeEventListener('copy', copy); document.removeEventListener('pointerdown', drop, true) }
  })
  const sorted = (column: number) => setSort(sort?.column !== column ? {column, down: false} : sort.down ? undefined : {column, down: true})
  const side = (column: number) => columns[column] || align[column] === 'right' ? 'amount' : align[column] === 'center' ? 'centred' : undefined
  const all = [head, ...rows]
  // As it is drawn now, on the ground it stands on.
  const chart = () => asPng(pictureFrom(box.current!.querySelector<HTMLElement>('.chart')!), getComputedStyle(document.body).backgroundColor)
  return <div className={whole ? 'tbw whole' : 'tbw'} ref={box}>
    <div className={kind ? 'tools on' : 'tools'}>{kind ? <>
      {measures.length > 1 && <select aria-label={say('값')} value={measure} onChange={e => setChosen(Number(e.target.value))}>
        {measures.map(i => <option key={i} value={i}>{head[i].text}</option>)}</select>}
      {kinds.map(([id, icon, name]) => (id !== 'pie' || columns[measure!]!.every(n => n >= 0)) &&
        <IconButton key={id} name={icon} label={name} aria-pressed={kind === id} onClick={() => setKind(id)}/>)}
      <IconButton name="table" label={say('표로 보기')} onClick={() => setKind(undefined)}/>
      <CopyButton label={say('이미지 복사')} copy={() => copyPicture(chart())}/>
      <IconButton name="dl" label={say('PNG로 저장')} onClick={() => void savePicture(head[measure!].text, chart()).catch(toastFailure)}/>
    </> : <>
      {measure !== undefined && <IconButton name="chart" label={say('차트로 보기')} onClick={() => setKind(/^\d{1,4}[-/.]\d{1,2}\b/.test(rows[0][0].text) ? 'line' : 'bar')}/>}
      <CopyButton text={tabbed(all)} html={() => asHtml(all)} label={say('표 복사')}/>
      <IconButton name="dl" label={say('CSV로 받기')} onClick={() => downloadText(say('표') + '.csv', '\ufeff' + all.map(row => row.map(cell => quoted(cell.text)).join(',')).join('\r\n'), 'text/csv')}/>
    </>}</div>
    {kind ? <Suspense fallback={null}><Chart kind={kind} name={head[measure!].text} rows={rows.map((row, i) => ({name: row[0].text, value: columns[measure!]![i], text: row[measure!].text}))}/></Suspense>
      : <div className="tbl-c"><div className="md-table"><table>
        <thead><tr>{head.map((cell, i) => <th key={i} aria-sort={sort?.column === i ? sort.down ? 'descending' : 'ascending' : 'none'}>
          <button type="button" className={side(i)} onClick={() => sorted(i)}>{cell.body}{sort?.column === i && <Icon name={sort.down ? 'down' : 'up'}/>}</button></th>)}</tr></thead>
        <tbody onPointerDown={e => {
          const at = placeOf(e)
          if (e.pointerType !== 'mouse' || e.button || !at) return
          getSelection()?.removeAllRanges()
          setPicked({from: at, to: at})
        }} onPointerMove={e => {
          const to = e.buttons === 1 && picked && placeOf(e)
          if (to && String(to) !== String(picked.to)) setPicked({...picked, to})
        }}>{shown.map((row, r) => <tr key={r}>{row.map((cell, c) => <td key={c} className={[side(c), inPick(r, c) && 'incell'].filter(Boolean).join(' ')}>{cell.body}</td>)}</tr>)}</tbody></table></div>
        {!whole && <div className="kv">{shown.map((row, r) => <dl key={r}>{row.map((cell, c) => <div key={c}><dt>{head[c].text}</dt><dd>{cell.body}</dd></div>)}</dl>)}</div>}</div>}
  </div>
}
