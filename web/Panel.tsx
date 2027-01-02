import { TaskControls } from './Controls'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ConfirmAction } from './Modal'
import { canStart, endReason, errorText, isRunning, request, roleName, taskEndpoint, taskPath, type Account, type Decision } from './api'
import { hasTokens, TokenUsage } from './TokenUsage'
import { Elapsed, isRole, pieceName, stageNames, timeOf, type Detail } from './detail'
import { VisibleClock } from './VisibleClock'
import { Withdraw } from './Chat'
import { conversationEndpoint, conversationPath } from './api'
import { taskDot } from './conversation'
import { FileChips } from './FileChips'
import { ImageViewer } from './ImageViewer'
import { CopyButton, IconButton } from './icons'
import { DecisionReason, Progress } from './progress'
import { PanelTabs } from './PanelTabs'
import { Commands } from './Commands'
import { Reports } from './Reports'
import { Context, SessionPicker } from './Context'
import { Changes } from './Changes'
import { PieceView } from './Piece'
import { ReviewHistory } from './Reviews'
import { RecordFilter, SaidList } from './Said'
import { Strip } from './Stages'
import { Times } from './Times'
import './panel.css'
import './inspection.css'
import { withSecrets } from './Secret'
import { say } from './text'

/** source: what the program said, to copy, when text puts it in other words. children: what to do next. */
export function ErrorBand({ stage, text, passing, source = text, children }: { stage: string; text: string; passing?: boolean; source?: string; children?: ReactNode }) {
  return <div className={'banner' + (passing ? '' : ' err')} role="alert"><i className="dot" />
    <b>{stage}</b><span className="bt source-text">{withSecrets(text)}</span>
    {children}<CopyButton text={source} label={say('진단 복사')} /></div>
}

const actors: Record<string, string> = {orchestrator: roleName('orchestrator'), harness: say('하네스'), provider: say('모델 제공자'), user: say('사람')}
const kinds = {
  decision: [say('결정'), 'info'], intervention: [say('개입'), 'warn'], stop: [say('멈춤#상태'), 'err'], landing: [say('반영'), 'ok'],
}
function RecordTab({ detail, refresh }: { detail: Detail; refresh: () => void }) {
  type Entry = { time: string; key: string; decision?: Decision; message?: Detail['messages'][number] }
  const entries: Entry[] = detail.decisions.map(d => ({ time: d.recorded_at, key: 'd' + d.id, decision: d }))
  const pending: Detail['messages'] = []
  detail.messages.forEach((message, index) => {
    if (message.delivered_at) entries.push({ time: message.delivered_at, key: 'm' + index, message })
    else pending.push(message)
  })
  entries.sort((a, b) => Date.parse(a.time) - Date.parse(b.time))
  return <>{detail.origin && <details className="blk" open><summary>{say('사람 원문(참고, 완료 기준은 명세가 정본)')}</summary>
    <div className="blkbody origin">{detail.origin.words.map(w => <div key={w.seq} className="source-text"><a href={conversationPath(detail.origin!.conversation_id)+'#word-'+w.seq}>{say('원문 {seq} · {time}', {seq: w.seq, time: timeOf(w.recorded_at)})}</a> {withSecrets(w.body)}
      {!!w.images?.length && <ImageViewer namesOnly images={w.images.map(name => ({name,url:conversationEndpoint(detail.origin!.conversation_id)+'/images/'+encodeURIComponent(name)}))}/>}
      {!!w.files?.length && <FileChips files={w.files.map(f => ({name:f.name,url:conversationEndpoint(detail.origin!.conversation_id)+'/files/'+encodeURIComponent(f.stored)}))}/>}</div>)}</div></details>}
    {entries.map(({ time, key, decision, message }) => {
    const failed = decision?.kind === 'landing' && decision.choice.startsWith('landing_failed ')
    const [kind, tone] = failed ? [endReason('landing_failed'), 'err'] : decision ? kinds[decision.kind] : ['tell', 'info']
    return <div className={'ev' + (decision ? '' : ' me')} key={key}>
      <time className="tm" dateTime={time} title={time}>{timeOf(time)}</time>
      <span className="who"><i className={'dot ' + tone} /><b>{decision ?
        (decision.actor && (actors[decision.actor] || decision.actor)) : say('전해진 말')}</b>{kind}</span>
      <div className="txt source-text">{decision ? <>{decision.kind === 'stop' ? (decision.choice !== 'canceled' && endReason(decision.choice))
        : decision.kind === 'intervention' ? stageNames[decision.choice] ?? decision.choice
        : withSecrets(failed ? decision.choice.slice('landing_failed '.length) : decision.choice)}
        <DecisionReason decision={decision}/></> : <>{withSecrets(message?.body ?? '')} {message?.conversation_id && <a href={conversationPath(message.conversation_id)}>{message.conversation_title || message.conversation_id}</a>}</>}</div></div>
  })}
    {detail.pieces.map(p => !!p.report?.reviews?.length && <details key={p.id} className="blk"><summary>{say('{id} · {description} · 리뷰 {n}회', {id: pieceName(p.id), description: p.description, n: p.report.reviews.length})}</summary>
      <div className="blkbody"><ReviewHistory reviews={p.report.reviews}/></div></details>)}
    {!!pending.length && <div className="queue"><div className="qh"><i className="dot ring neu" />{say('아직 전해지지 않음')}{' · '}{isRunning(detail.summary) ? say('총괄 모델 다음 요청 때 들어감') : say('다음 실행의 첫 요청 때 들어감')}</div>
    {pending.map(m => <div className="qi source-text" key={m.id}>{withSecrets(m.body)} <Withdraw task={detail.summary.id} id={m.id} refresh={refresh}/></div>)}</div>}</>
}

interface PanelProps {
  accounts: Account[]
  detail: Detail
  route: { conversation:string; tab: string; piece: string; session: string | null; said: string | null }
  version: number
  navigate: (path: string) => void
  connectionError: string
  refresh: () => void
  archive: () => Promise<void>
}

export function Panel({ accounts, detail, route, version, navigate, connectionError, refresh, archive }: PanelProps) {
  const task = detail.summary
  const path = taskPath(task.id,route.conversation)
  const active = isRunning(task)
  const elapsed = task.started_at && (active || task.ended_at) && <Elapsed start={task.started_at} end={task.ended_at}/>
  const used = hasTokens(task.usage)
  const [confirm, setConfirm] = useState(false)
  const [archiving, setArchiving] = useState(false)
  const [sending, setSending] = useState<{action: 'run'|'stop'; ended: string | null}>()
  const [actionError, setActionError] = useState<{stage: string; text: string}>()
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  useEffect(() => {
    if (!sending) return
    if (sending.action === 'run' ? active || task.ended_at !== sending.ended : !active) {
      setSending(undefined)
    }
  }, [sending, active, task.ended_at])

  const changeRun = async (action: 'run'|'stop') => {
    if (sending) return
    setSending({action, ended: task.ended_at})
    setActionError(undefined)
    setConfirm(false)
    try {
      await request(taskEndpoint(task.id) + '/' + action, {})
    } catch (error) {
      if (mounted.current) {
        setActionError({stage: action === 'run' ? say('시작') : say('멈춤'), text: errorText(error)})
        setSending(undefined)
      }
    }
  }
  const selected = route.tab
  const previousPiece = useRef('')
  useEffect(() => {
    previousPiece.current = route.piece
  }, [route.piece])
  const piece = detail.pieces.find(p => p.id === route.piece)
  const role = isRole(route.piece) ? route.piece : undefined
  const sessions = detail.sessions.filter(s => role ? s.role === role : !route.piece || s.piece === route.piece).reverse()
  const current = sessions.find(s => String(s.id) === route.session) ||
    sessions.find(s => s.id === detail.stage?.session_id) || sessions[0]
  const base = path + (route.piece ? '/piece/' + encodeURIComponent(route.piece) : '')
  const choose = (tab: string) => {
    const session = (route.piece ? tab !== 'changes' : tab === 'context' || tab === 'report') && route.session && current ? '?session=' + current.id : ''
    navigate(base + (tab === (route.piece ? 'talk' : 'progress') ? '' : '/' + tab) + session)
  }
  const chooseSession = (id: number, tab = selected) => navigate(base + (tab === 'talk' ? '' : '/' + tab) + '?session=' + id)
  if (route.piece) return <VisibleClock active={active}><PieceView key={route.piece} {...{detail, role, piece, sessions, current, selected, version, choose, chooseSession}}
    back={() => navigate(path)}/></VisibleClock>
  return <VisibleClock active={active}>
    <div className="fbar"><i className={'dot ' + taskDot(task)}/><span className="id">{task.id}</span><b className="what" title={task.title}>{task.title}</b>
      {(sending || active || (canStart(task) && (!detail.review?.id || detail.review.stale || detail.landing_pending))) && <IconButton name={sending ? 'later' : active ? 'stop' : 'play'}
        label={sending ? (sending.action === 'run' ? say('시작 중') : say('멈추는 중')) : active ? say('멈춤…') : say('시작')}
        disabled={!!sending || archiving} onClick={() => active ? setConfirm(true) : changeRun('run')}/>}
      {!active && !sending && !detail.landing_pending && <IconButton name="inbox" label={say('Task 보관')} disabled={archiving} onClick={async () => {
        setArchiving(true)
        try { await archive() }
        catch (e) { setActionError({stage:say('보관'), text:errorText(e)}) }
        finally { setArchiving(false) }
      }}/>}</div>
    <PanelTabs selected={selected} choose={choose}>
      {(task.round > 0 || elapsed || used) && <div className="meta task-meta">
        {(task.round > 0 || elapsed) && <span>{task.round > 0 && <>{say('회차 {n}', {n: task.round})}</>}{task.round > 0 && elapsed && ' · '}{elapsed}</span>}
        {used && <details className="role-usage"><summary aria-label={say('역할별 토큰 수')}><TokenUsage usage={task.usage}/></summary>
          <div>{detail.roles.filter(r => hasTokens(r.usage)).map(r => <div key={r.role}>
            <span>{roleName(r.role)}</span>
            <TokenUsage usage={r.usage}/></div>)}</div></details>}</div>}</PanelTabs>
    <div className="pbody" id="panel-body" key={selected} role="tabpanel" aria-labelledby={'tab-' + selected}>
      {actionError && actionError.text !== task.stop_reason && <ErrorBand stage={actionError.stage} text={actionError.text}/>}
      {selected === 'record' && <RecordFilter said={route.said} choose={said => navigate(path + '/record' + (said === null ? '' : '?said=' + encodeURIComponent(said)))}/>}
      {selected === 'record' && (route.said !== null ? <SaidList detail={detail} between={route.said} version={version}/> : <><Times fold address={taskEndpoint(task.id) + '/spans'} version={[task.status, detail.rounds.length, detail.sessions.length].join()} detail={detail}/><RecordTab detail={detail} refresh={refresh}/></>)}
      {selected === 'progress' && <>
        {connectionError && <ErrorBand passing stage={say('연결#상태')} text={connectionError} />}
        <Strip detail={detail}/>
        {detail.controls && <TaskControls key={task.id + detail.review?.id + JSON.stringify(detail.controls)} detail={detail} refresh={refresh}/>}
        <Progress accounts={accounts} detail={detail} path={path} navigate={navigate} returnPiece={previousPiece.current} openContext={id => chooseSession(id, 'context')}/></>}
      {selected === 'log' && <Commands task={task.id} sessions={sessions.filter(s => s.role === 'implementer')} version={version}/>}
      {(selected === 'context' || selected === 'report') && <><SessionPicker sessions={sessions} selected={current} choose={chooseSession}/>
        {current && (selected === 'context' ? <Context key={current.id} task={task.id} s={current} version={version}/> :
          <Reports task={task.id} s={current} version={version}/>)}</>}
      {selected === 'changes' && <Changes task={task.id} piece="" version={JSON.stringify([task.status,
        detail.rounds.map(r => r.candidate_snapshot), detail.pieces.map(p => p.end_snapshot)])}/>}

    </div>
    {confirm && <ConfirmAction action="stop" close={() => setConfirm(false)} confirm={() => changeRun('stop')}
      title={say('{id}를 멈출까요?', {id: task.id})} description={say('도는 조각과 총괄 모델 세션을 끝냅니다. 마지막 스냅샷과 기록은 남고, 다시 시작하면 이어 갑니다.')}/>}
  </VisibleClock>
}

