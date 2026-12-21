import { TaskControls } from './Controls'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ConfirmAction } from './Modal'
import { canStart, endReason, errorText, isRunning, request, roleName, taskEndpoint, taskPath, type Account, type Decision } from './api'
import { hasTokens, TokenUsage } from './TokenUsage'
import { Clock, Elapsed, timeOf, type Detail } from './detail'
import { Withdraw } from './Chat'
import { conversationEndpoint, conversationPath } from './api'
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
import './panel.css'
import './inspection.css'

export function VisibleClock({ active, children }: { active: boolean; children: ReactNode }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!active) return
    let timer: ReturnType<typeof setInterval> | undefined
    const sync = () => {
      clearInterval(timer)
      if (!document.hidden) {
        setNow(Date.now())
        timer = setInterval(() => setNow(Date.now()), 1000)
      }
    }
    sync()
    document.addEventListener('visibilitychange', sync)
    return () => { document.removeEventListener('visibilitychange', sync); clearInterval(timer) }
  }, [active])
  return <Clock value={now}>{children}</Clock>
}

export function ErrorBand({ stage, text }: { stage: string; text: string }) {
  return <div className={'banner' + (stage === '연결' ? '' : ' err')} role="alert"><i className="dot" />
    <b>{stage}</b><span className="bt source-text">{text}</span>
    <CopyButton text={text} label="진단 복사" /></div>
}

const actors: Record<string, string> = {orchestrator: roleName('orchestrator'), harness: '하네스', provider: '모델 제공자'}
const kinds = {
  decision: ['결정', 'info'], intervention: ['개입', 'warn'], stop: ['멈춤', 'err'], landing: ['착륙', 'ok'],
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
  return <>{detail.origin && <details className="blk" open><summary>사람 원문(참고, 완료 기준은 명세가 정본)</summary>
    <div className="blkbody origin">{detail.origin.words.map(w => <div key={w.seq} className="source-text"><a href={conversationPath(detail.origin!.conversation_id)+'#word-'+w.seq}>원문 {w.seq} · {timeOf(w.recorded_at)}</a> {w.body}
      {!!w.images?.length && <ImageViewer namesOnly images={w.images.map(name => ({name,url:conversationEndpoint(detail.origin!.conversation_id)+'/images/'+encodeURIComponent(name)}))}/>}
      {!!w.files?.length && <FileChips files={w.files.map(f => ({name:f.name,url:conversationEndpoint(detail.origin!.conversation_id)+'/files/'+encodeURIComponent(f.stored)}))}/>}</div>)}</div></details>}
    {entries.map(({ time, key, decision, message }) => {
    const [kind, tone] = decision ? kinds[decision.kind] : ['tell', 'info']
    return <div className={'ev' + (decision ? '' : ' me')} key={key}>
      <time className="tm" dateTime={time} title={time}>{timeOf(time)}</time>
      <span className="who"><i className={'dot ' + tone} /><b>{decision ?
        (decision.actor && (actors[decision.actor] || decision.actor)) : '전해진 말'}</b>{kind}</span>
      <div className="txt source-text">{decision ? <>{decision.kind === 'stop' ? (decision.choice !== 'canceled' && endReason(decision.choice)) : decision.choice}
        <DecisionReason decision={decision}/></> : <>{message?.body} {message?.conversation_id && <a href={conversationPath(message.conversation_id)}>{message.conversation_title || message.conversation_id}</a>}</>}</div></div>
  })}
    {detail.pieces.map(p => !!p.report?.reviews?.length && <details key={p.id} className="blk"><summary>{p.id} · {p.description} · 리뷰 {p.report.reviews.length}회</summary>
      <div className="blkbody"><ReviewHistory reviews={p.report.reviews}/></div></details>)}
    {!!pending.length && <div className="queue"><div className="qh"><i className="dot ring neu" />아직 전해지지 않음 · {isRunning(detail.summary) ? '조율자 다음 요청 때 들어감' : '다음 실행의 첫 요청 때 들어감'}</div>
    {pending.map(m => <div className="qi source-text" key={m.id}>{m.body} <Withdraw task={detail.summary.id} id={m.id} refresh={refresh}/></div>)}</div>}</>
}

interface PanelProps {
  accounts: Account[]
  detail: Detail
  picker: ReactNode
  quick: ReactNode
  route: { conversation:string; tab: string; piece: string; session: string | null }
  version: number
  navigate: (path: string) => void
  close?: () => void
  connectionError: string
  refresh: () => void
  archive: () => Promise<void>
}

export function Panel({ accounts, detail, route, version, navigate, close, connectionError, refresh, picker, quick, archive }: PanelProps) {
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
        setActionError({stage: action === 'run' ? '시작' : '멈춤', text: errorText(error)})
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
  const sessions = detail.sessions.filter(s => !route.piece || s.piece === route.piece).reverse()
  const current = sessions.find(s => String(s.id) === route.session) ||
    sessions.find(s => s.id === detail.stage?.session_id) || sessions[0]
  const base = path + (route.piece ? '/piece/' + encodeURIComponent(route.piece) : '')
  const choose = (tab: string) => {
    const session = (tab === 'context' || tab === 'report') && route.session && current ? '?session=' + current.id : ''
    navigate(base + (tab === (route.piece ? 'log' : 'progress') ? '' : '/' + tab) + session)
  }
  const chooseSession = (id: number, tab = selected) => navigate(base + '/' + tab + '?session=' + id)
  if (route.piece) return <VisibleClock active={active}><PieceView key={route.piece} {...{quick, detail, piece, sessions, current, selected, version, choose, chooseSession}}
    back={() => navigate(path)}/></VisibleClock>
  return <VisibleClock active={active}>
    <div className="phead">{picker}
      {(sending || active || (canStart(task) && (!detail.review?.id || detail.review.stale || detail.landing_pending))) && <IconButton name={sending ? 'later' : active ? 'stop' : 'play'}
        label={sending ? (sending.action === 'run' ? '시작 중' : '멈추는 중') : active ? '멈춤…' : '시작'}
        disabled={!!sending || archiving} onClick={() => active ? setConfirm(true) : changeRun('run')}/>}
      {!active && !sending && !detail.landing_pending && <IconButton name="inbox" label="Task 보관" disabled={archiving} onClick={async () => {
        setArchiving(true)
        try { await archive() }
        catch (e) { setActionError({stage:'보관', text:errorText(e)}) }
        finally { setArchiving(false) }
      }}/>}
      {close && <IconButton name="close" label="패널 닫기" onClick={close} />}</div>
    {quick}
    <PanelTabs selected={selected} choose={choose}>
      {(task.round > 0 || elapsed || used) && <div className="meta task-meta">
        {(task.round > 0 || elapsed) && <span>{task.round > 0 && <>회차 {task.round}</>}{task.round > 0 && elapsed && ' · '}{elapsed}</span>}
        {used && <details className="role-usage"><summary aria-label="역할별 토큰 수"><TokenUsage usage={task.usage}/></summary>
          <div>{detail.roles.filter(r => hasTokens(r.usage)).map(r => <div key={r.role}>
            <span>{roleName(r.role)}</span>
            <TokenUsage usage={r.usage}/></div>)}</div></details>}</div>}</PanelTabs>
    <div className="pbody" id="panel-body" key={selected} role="tabpanel" aria-labelledby={'tab-' + selected}>
      {actionError && actionError.text !== task.stop_reason && <ErrorBand stage={actionError.stage} text={actionError.text}/>}
      {selected === 'record' && <RecordTab detail={detail} refresh={refresh} />}
      {selected === 'progress' && <>
        {connectionError && <ErrorBand stage="연결" text={connectionError} />}
        {detail.controls && <TaskControls key={task.id + detail.review?.id + JSON.stringify(detail.controls)} detail={detail} refresh={refresh}/>}
        <Progress accounts={accounts} detail={detail} path={path} navigate={navigate} returnPiece={previousPiece.current} openContext={id => chooseSession(id, 'context')}/></>}
      {selected === 'log' && <Commands task={task.id} sessions={sessions.filter(s => s.role === 'implementer')} version={version}/>}
      {(selected === 'context' || selected === 'report') && <><SessionPicker sessions={sessions} selected={current} choose={chooseSession}/>
        {current && (selected === 'context' ? <Context key={current.id} task={task.id} s={current} version={version}/> :
          <Reports task={task.id} s={current} version={version}/>)}</>}
      {selected === 'changes' && <Changes task={task.id} piece="" version={JSON.stringify([task.status,
        detail.rounds.map(r => r.candidate_snapshot), detail.pieces.map(p => p.end_snapshot)])}/>}

    </div>
    {confirm && <ConfirmAction action="멈춤" close={() => setConfirm(false)} confirm={() => changeRun('stop')}
      title={task.id + '를 멈출까요?'} description="도는 조각과 조율자 세션을 끝냅니다. 마지막 스냅샷과 기록은 남고, 다시 시작하면 이어 갑니다."/>}
  </VisibleClock>
}

