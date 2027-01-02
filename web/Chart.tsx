import { useTextScale } from './look'
import type { ChartKind } from './Table'
import { locale, say } from './text'
import { ownTip } from './Tips'

interface Point { name: string; value: number; text: string }

const compact = new Intl.NumberFormat(locale, {notation: 'compact', maximumFractionDigits: 1})
const short = (n: number) => Math.abs(n) < 1e4 ? n.toLocaleString(locale) : compact.format(n)
const cut = (text: string, letters: number) => text.length > letters ? text.slice(0, letters - 1) + '…' : text
/** How wide a drawing is in its own dots. It is stretched to the place it gets, so the fewer there are, the larger its letters. */
const useWidth = () => 640 / useTextScale()

/** One measure of a table at a time: one axis and one colour. Only a pie needs a colour for each part. */
export default function Chart({kind, name, rows}: {kind: ChartKind; name: string; rows: Point[]}) {
  const Drawing = {bar: Bars, line: Line, pie: Pie}[kind]
  return <div className="chart"><Drawing name={name} rows={rows}/></div>
}
const tip = (row: Point, name: string, more = '') => ownTip(row.name + '\n' + name + ' ' + row.text + more)

function Bars({name, rows}: {name: string; rows: Point[]}) {
  const width = useWidth(), height = 30, left = 130, right = width - 80
  const low = Math.min(0, ...rows.map(r => r.value)), high = Math.max(0, ...rows.map(r => r.value)), span = high - low || 1
  const x = (value: number) => left + (right - left) * (value - low) / span
  return <svg viewBox={`0 0 ${width} ${rows.length * height + 6}`} fontSize={11} role="img" aria-label={name}>
    <line x1={x(0)} x2={x(0)} y1={0} y2={rows.length * height} stroke="var(--line)"/>
    {rows.map((row, i) => {
      const long = Math.max(4, Math.abs(x(row.value) - x(0))), y = i * height + 6
      return <g key={i}><text x={left - 10} y={y + 13} textAnchor="end">{cut(row.name, 16)}</text>
        {/* Only the end that tells the value is rounded. */}
        <path d={`M0 0h${long - 4}q4 0 4 4v10q0 4 -4 4h${4 - long}z`} transform={`translate(${x(0)} ${y})` + (row.value < 0 ? ' scale(-1 1)' : '')} fill="var(--c1)"/>
        <text className="val" x={Math.max(x(row.value), x(0)) + 8} y={y + 13}>{row.text}</text>
        <rect className="hit" x={0} y={i * height} width={width} height={height} {...tip(row, name)}/></g>
    })}</svg>
}

function Line({name, rows}: {name: string; rows: Point[]}) {
  const width = useWidth(), height = 210, left = 46, bottom = height - 26
  const low = Math.min(0, ...rows.map(r => r.value)), high = Math.max(0, ...rows.map(r => r.value))
  const step = 10 ** Math.floor(Math.log10(Math.max(high, -low) || 1)), top = Math.ceil(high / step) * step, base = Math.floor(low / step) * step, span = top - base || 1
  const x = (i: number) => left + 20 + (width - left - 80) * i / Math.max(1, rows.length - 1)
  const y = (value: number) => bottom - (bottom - 20) * (value - base) / span
  const every = Math.ceil(rows.length * 80 / width), last = rows.length - 1, wide = (width - left) / rows.length
  return <svg viewBox={`0 0 ${width} ${height}`} fontSize={11} role="img" aria-label={name}>
    {[0, .5, 1].map(f => <g key={f}><line x1={left} x2={width} y1={y(base + span * f)} y2={y(base + span * f)} stroke="var(--line)"/>
      <text x={left - 8} y={y(base + span * f) + 4} textAnchor="end">{short(base + span * f)}</text></g>)}
    <polyline points={rows.map((row, i) => x(i) + ',' + y(row.value)).join(' ')} fill="none" stroke="var(--c1)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round"/>
    {rows.map((row, i) => <g className="spot" key={i}>
      <line className="mark" x1={x(i)} x2={x(i)} y1={14} y2={bottom} stroke="var(--line-strong)"/>
      <circle className={i === last ? undefined : 'mark'} cx={x(i)} cy={y(row.value)} r={4.5} fill="var(--c1)" stroke="var(--bg)" strokeWidth={2}/>
      {i % every === 0 && <text x={x(i)} y={height - 8} textAnchor="middle">{cut(row.name, 10)}</text>}
      <rect className="hit" x={x(i) - wide / 2} y={0} width={wide} height={height} {...tip(row, name)}/></g>)}
    <text className="val" x={x(last) + 10} y={y(rows[last].value) + 4}>{rows[last].text}</text></svg>
}

function Pie({name, rows}: {name: string; rows: Point[]}) {
  const largest = [...rows].sort((a, b) => b.value - a.value), total = rows.reduce((n, row) => n + row.value, 0) || 1
  const parts = rows.length > 5 ? largest.slice(0, 4) : largest
  if (rows.length > 5) {
    const rest = largest.slice(4).reduce((n, row) => n + row.value, 0)
    parts.push({name: say('그 밖에'), value: rest, text: String(Number(rest.toFixed(2)))})
  }
  const share = (row: Point) => Math.round(100 * row.value / total) + '%'
  const at = (angle: number, r: number) => (90 + r * Math.cos(angle)).toFixed(2) + ' ' + (90 + r * Math.sin(angle)).toFixed(2)
  let from = -Math.PI / 2
  return <div className="piebox"><svg viewBox="0 0 180 180" role="img" aria-label={name}>{parts.map((row, i) => {
    // An arc that ends where it starts would not be drawn.
    const to = from + Math.min(2 * Math.PI * row.value / total, 2 * Math.PI - .0001), big = to - from > Math.PI ? 1 : 0
    const path = `M${at(from, 82)}A82 82 0 ${big} 1 ${at(to, 82)}L${at(to, 48)}A48 48 0 ${big} 0 ${at(from, 48)}z`
    from = to
    return <path key={i} d={path} fill={`var(--c${i + 1})`} stroke="var(--bg)" strokeWidth={2} {...tip(row, name, ' · ' + share(row))}/>
  })}</svg><div className="legend">{parts.map((row, i) => <span key={i}><i style={{background: `var(--c${i + 1})`}}/>{row.name}<b>{share(row)}</b></span>)}</div></div>
}
