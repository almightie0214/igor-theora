import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { isRunning, isStopped, request, taskEndpoint, taskPath, type Decision } from './api'
import { Clock, Elapsed, timeOf, type Detail } from './detail'
import { Icon, IconButton } from './icons'
import { Progress } from './progress'
import './panel.css'

function VisibleClock({ active, children }: { active: boolean; children: ReactNode }) {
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

function ErrorBand({ stage, text }: { stage: string; text: string }) {
  const [copyError, setCopyError] = useState('')
  return <><div className={'banner' + (stage === '연결' ? '' : ' err')} role="alert"><i className="dot" />
    <b>{stage}</b><span className="bt source-text" title={text}>{text}</span>
    <IconButton name="copy" label="진단 복사" onClick={async () => {
      try { await navigator.clipboard.writeText(text); setCopyError('') }
      catch { setCopyError('클립보드에 복사할 수 없음') }
    }} /></div>{copyError && <div role="status" className="dim">{copyError}</div>}</>
}

const kinds = {
  decision: ['결정', 'info'], intervention: ['개입', 'warn'], stop: ['멈춤', 'err'], landing: ['착륙', 'ok'],
}
function RecordTab({ detail }: { detail: Detail }) {
  type Entry = { time: string; key: string; decision?: Decision; body?: string }
  const entries: Entry[] = detail.decisions.map(d => ({ time: d.recorded_at, key: 'd' + d.id, decision: d }))
  const pending: string[] = []
  detail.messages.forEach((message, index) => {
    if (message.delivered_at) entries.push({ time: message.delivered_at, key: 'm' + index, body: message.body })
    else pending.push(message.body)
  })
  entries.sort((a, b) => Date.parse(a.time) - Date.parse(b.time))
  return <>{entries.map(({ time, key, decision, body }) => {
    const [kind, tone] = decision ? kinds[decision.kind] : ['tell', 'info']
    return <div className={'ev' + (decision ? '' : ' me')} key={key}>
      <time className="tm" dateTime={time} title={time}>{timeOf(time)}</time>
      <span className="who"><i className={'dot ' + tone} /><b>{decision ?
        (decision.actor === 'orchestrator' ? '조율자' : decision.actor === 'harness' ? '하네스' : decision.actor) : '전해진 말'}</b>{kind}</span>
      <div className="txt source-text">{decision ? <>{decision.choice}
        <span className="r">이유: {decision.reason}</span></> : body}</div></div>
  })}
  {!!pending.length && <div className="queue"><div className="qh"><i className="dot ring neu" />아직 전해지지 않음 · {isRunning(detail.summary) ? '조율자 다음 요청 때 들어감' : '다음 실행의 첫 요청 때 들어감'}</div>
    {pending.map((body, i) => <div className="qi source-text" key={i}>{body}</div>)}</div>}</>
}

interface PanelProps {
  detail: Detail
  record: boolean
  navigate: (path: string) => void
  close: () => void
  connectionError: string
  refresh: () => void
}

export function Panel({ detail, record, navigate, close, connectionError, refresh }: PanelProps) {
  const task = detail.summary
  const path = taskPath(task.id)
  const active = isRunning(task)
  const [confirm, setConfirm] = useState(false)
  const [sending, setSending] = useState(false)
  const [stopError, setStopError] = useState('')
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  const stop = async () => {
    if (sending) return
    setSending(true)
    setStopError('')
    try {
      await request(taskEndpoint(task.id) + '/stop', {})
      if (mounted.current) refresh()
    } catch (error) {
      if (mounted.current) {
        setStopError(error instanceof Error ? error.message : String(error))
        if (record) navigate(path)
      }
    } finally {
      if (mounted.current) { setSending(false); setConfirm(false) }
    }
  }
  const dot = active ? 'run pulse' : isStopped(task) ? 'ring err' : task.end_reason === 'passed' ? 'ring ok' : 'ring neu'
  const status = active ? '진행 중' : task.display_status === '끊김' ? '끊김' : isStopped(task) ? '멈춤' : task.end_reason === 'passed' ? '착륙' : '대기'
  const title = task.id + ' ' + task.title
  const selected = record ? 'record' : 'progress'
  const tokens = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 2 }).format(task.tokens).replace('K', 'k')
  return <VisibleClock active={active}>
    <div className="phead"><div className="tpick" title={title + ' · ' + status}>
      <i className={'dot ' + dot} aria-label={status} /><span className="id">{task.id}</span><span className="tt">{task.title}</span></div>
      {active && <IconButton name="stop" label="멈춤…" onClick={() => setConfirm(true)} />}
      <IconButton name="close" label="패널 닫기" onClick={close} /></div>
    <div className="ptabs" role="tablist" aria-label="Task 패널 보기">
      {(['progress', 'record'] as const).map(tab => {
        const label = tab === 'progress' ? '진행' : '기록'
        const setTab = (next: typeof tab) => navigate(path + (next === 'record' ? '/record' : ''))
        return <button key={tab} id={'tab-' + tab} className="ptab" role="tab" aria-selected={selected === tab}
          aria-controls="panel-body" tabIndex={selected === tab ? 0 : -1} title={label} aria-label={label}
          onClick={() => { if (selected !== tab) setTab(tab) }}
          onKeyDown={event => {
            if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
            event.preventDefault()
            const next = event.key === 'Home' ? 'progress' : event.key === 'End' ? 'record' : tab === 'record' ? 'progress' : 'record'
            document.getElementById('tab-' + next)?.focus()
            if (selected !== next) setTab(next)
          }}><Icon name={tab} /><span className="lb">{label}</span></button>
      })}
      <div className="meta">회차 {task.round}
        {task.started_at && (active || task.ended_at) && <> · <Elapsed start={task.started_at} end={task.ended_at} /></>} · <span title={task.tokens.toLocaleString() + ' 토큰'}>{tokens}</span></div></div>
    <div className="pbody" id="panel-body" key={selected} role="tabpanel" aria-labelledby={'tab-' + selected}>
      {record ? <RecordTab detail={detail} /> : <>
        {detail.provider_error && <ErrorBand stage="provider" text={detail.provider_error.summary} />}
        {connectionError && <ErrorBand stage="연결" text={connectionError} />}
        {stopError && <ErrorBand stage="멈춤" text={stopError} />}
        <Progress detail={detail} /></>}
    </div>
    <AlertDialog className="stop-dialog" width={420} isOpen={confirm} onOpenChange={setConfirm}
      title={task.id + '를 멈출까요?'} description="도는 조각과 조율자 세션을 끝냅니다. 마지막 스냅샷과 기록은 남고, 다시 run하면 이어 갑니다."
      cancelLabel="취소" actionLabel="멈춤" isActionLoading={sending} onAction={stop}
      onKeyDownCapture={event => {
        if (event.key === 'Enter') { event.preventDefault(); event.stopPropagation(); setConfirm(false) }
      }} />
  </VisibleClock>
}

