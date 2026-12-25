import { useEffect, useRef } from 'react'
import { isRunning, roleName } from './api'
import { unmarked } from './ChatOutline'
import { pieceName, type Detail, type Piece, type Session } from './detail'
import { PanelTabs } from './PanelTabs'
import { pieceLabels } from './progress'
import { hasTokens, TokenUsage } from './TokenUsage'
import { Context, SessionPicker, Usage } from './Context'
import { Reports } from './Reports'
import { Changes } from './Changes'
import { Icon } from './icons'
import { ReviewHistory } from './Reviews'
import { StopPiece } from './StopPiece'
import { Talk, TellTask } from './Talk'
import { say } from './text'

export function PieceView({ detail, role, piece, selected, sessions, current, back, choose, chooseSession, version }: {
  detail: Detail; role?: string; piece?: Piece; selected: string; sessions: Session[]; current?: Session
  back: () => void; choose: (tab: string) => void; chooseSession: (id: number) => void; version: number
}) {
  const button = useRef<HTMLButtonElement>(null)
  useEffect(() => { button.current?.focus() }, [])
  const spans: string[] = []
  if (piece) {
    for (let i = 0; i < piece.rounds.length; i++) {
      const start = piece.rounds[i]
      while (piece.rounds[i + 1] === piece.rounds[i] + 1) i++
      spans.push(start === piece.rounds[i] ? String(start) : start + '–' + piece.rounds[i])
    }
  }
  const label = piece ? say('회차 {list}', {list: spans.join(', ')}) : say('진행')
  const status = piece?.status || ''
  const tone = {running: 'run', done: 'ok', asking: 'warn', error: 'err', blocked: 'err'}[status] || 'neu'
  return <div className="piece-cover"><div className="fbar">
    <button ref={button} className="piece-back" title={say('{label}으로 돌아가기', {label})} aria-label={say('{label}으로 돌아가기', {label})} onClick={back}><Icon name="back"/>{label}</button>
    {piece && <><span className="piece-no">{pieceName(piece.id)}</span><strong className="piece-title" title={piece.description}>{unmarked(piece.description)}</strong>
    <span className={'pill ' + tone}><i className={'dot' + (status === 'running' ? ' pulse' : '')}/>{pieceLabels[status] || status}</span>
    {isRunning(detail.summary) && (status === 'running' || status === 'asking') && <StopPiece task={detail.summary.id} piece={piece}/>}</>}
    {role && <strong className="piece-title">{roleName(role)}</strong>}</div>
    {piece || role ? <>{piece && hasTokens(piece.usage) && <div className="usage">{say('조각 전체')}{' '}<TokenUsage usage={piece.usage}/></div>}<Usage s={current}/>
      {piece && selected !== 'talk' && (piece.report?.summary || piece.report?.detail || !!piece.report?.reviews?.length) && <div className="piece-report interp">
        {[piece.report.summary, piece.report.detail].filter(Boolean).join('\n')}
        {piece.report.reviews && <ReviewHistory reviews={piece.report.reviews}/>}
      </div>}
      <PanelTabs selected={selected} piece={role ? 'role' : 'piece'} choose={choose}>{piece?.start_snapshot && <div className="meta">
        <span className="mono" title={piece.start_snapshot}>{piece.start_snapshot.slice(0, 7)} → <span title={piece.end_snapshot || ''}>{piece.end_snapshot?.slice(0, 7)}</span></span></div>}</PanelTabs>
      <div className="pbody" key={selected} id="panel-body" role="tabpanel" aria-labelledby={'tab-' + selected}>
        {selected === 'changes' && piece && <Changes task={detail.summary.id} piece={piece.id} version={[piece.start_snapshot,piece.end_snapshot].join(':')}/>}
        {selected !== 'changes' && <>{sessions.length > 1 && <SessionPicker sessions={sessions} selected={current} choose={chooseSession}/>}
          {!current ? <p className="dim">{role === 'reviewer' ? say('아직 시작하지 않았습니다. 조각이 끝나고 검사를 통과하면 시작합니다.') : say('아직 시작하지 않았습니다')}</p>
            : selected === 'context' ? <Context key={current.id} task={detail.summary.id} s={current} version={version}/>
            : selected === 'report' ? <Reports task={detail.summary.id} s={current} version={version}/>
            : <Talk key={current.id} task={detail.summary.id} s={current} version={version} words={piece?.description} changes={piece && (() => choose('changes'))}/>}</>}
      </div>{selected === 'talk' && role !== 'reviewer' && <TellTask task={detail.summary}/>}</> : <div className="pbody">{say('없는 조각')}</div>}</div>
}
