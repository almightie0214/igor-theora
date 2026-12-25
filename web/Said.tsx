import { useMemo } from 'react'
import { roleName, taskEndpoint } from './api'
import { Folded } from './Chat'
import { isRole, pieceName, timeOf, type Detail, type Finding } from './detail'
import { Icon } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { ErrorBand } from './Panel'
import { Findings } from './Reviews'
import { WordsOnly } from './Talk'
import { say } from './text'
import { useRead } from './useRead'
import './said.css'

/** What one part of a Task told another. The parts are the orchestrator, the reviewer, the pieces and the person. */
interface Word { at: string; from: string; to: string; text: string; stop?: boolean; findings?: Finding[] }

const partName = (id: string) => id === 'person' ? say('나') : isRole(id) ? roleName(id) : pieceName(id)

/** What the record shows: all of it, or with `said` only what was said, between the orchestrator and one part when it names one. */
export function RecordFilter({said, choose}: {said: string | null; choose: (said: string | null) => void}) {
  return <div className="said-top"><div className="s-seg" role="group" aria-label={say('거르기')}>
    <button type="button" aria-pressed={said === null} onClick={() => choose(null)}>{say('전체#기록')}</button>
    <button type="button" aria-pressed={said !== null} onClick={() => choose('')}>{say('주고받은 말')}</button></div>
    {said && <button type="button" className="btn" onClick={() => choose('')} aria-label={say('{a}와 {b} 사이만 보기 끝내기', {a: partName('orchestrator'), b: partName(said)})}>{partName('orchestrator')} ↔ {partName(said)}<Icon name="close"/></button>}</div>
}

/** What the parts of a Task said to each other, in the order it was said. */
export function SaidList({detail, between, version}: {detail: Detail; between: string; version: number}) {
  const read = useRead<Word[] | null>(taskEndpoint(detail.summary.id) + '/said', version)
  const words = useMemo(() => {
    const given = detail.pieces.flatMap(p => {
      const first = detail.sessions.find(s => s.role === 'implementer' && s.piece === p.id)
      return first ? [{at: first.started_at, from: 'orchestrator', to: p.id, text: p.description}] : []
    })
    const told = detail.messages.flatMap(m => m.delivered_at ? [{at: m.recorded_at, from: 'person', to: 'orchestrator', text: m.body}] : [])
    return [...given, ...told, ...read?.data ?? []].filter((w: Word) => !between || w.from === between || w.to === between)
      .sort((a, b) => Date.parse(a.at) - Date.parse(b.at)) as Word[]
  }, [detail, read?.data, between])
  return <WordsOnly>{read?.error && <ErrorBand stage={say('주고받은 말')} text={read.error}/>}{!read && <Loading/>}
    {read && !words.length && <p className="dim">{say('아직 주고받은 말이 없습니다')}</p>}
    {words.map((w, i) => <div className="said-row" key={i}><time dateTime={w.at}>{timeOf(w.at)}</time><span className="who">{partName(w.from)} → {partName(w.to)}</span>
      <div>{w.stop && <b>{say('조각을 멈춤')}</b>}{w.text && <Folded><Markdown text={w.text}/></Folded>}{w.findings?.length ? <Findings findings={w.findings}/> : !w.text && say('지적 없음')}</div></div>)}</WordsOnly>
}
