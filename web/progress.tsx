import { TokenUsage } from './TokenUsage'
import { Fragment, useEffect, useState, type ReactNode } from 'react'
import { Findings } from './Reviews'
import { CopyButton, Icon, IconButton } from './icons'
import { endReason, isRunning, isStopped, type Account, type Decision } from './api'
import { byteSize, Elapsed, duration, failureName, stageNames, timeOf, type Check, type Detail, type Landing, type Piece, type Round, type Verdict } from './detail'

const signals: Record<string, string> = {
  same_failure: '같은 검사가 같은 방식으로 실패',
  no_diff: '앞 회차와 변경이 같음',
  returned_to_tree: '이전 회차의 상태로 돌아감',
}
const flagNames: Record<string, string> = {
  test_reduction: '테스트 감소', secret: '자격 증명 패턴', dependency: '의존성', build: '빌드',
  gate: 'gate 정의·명령·테스트 헬퍼', acceptance: '인수 테스트', unchecked: '검사 경로 밖',
}
export const pieceLabels: Record<string, string> = {
  running: '진행 중', done: '완료', blocked: '막힘', error: '오류', canceled: '취소', asking: '질문 중',
}

function Pill({ tone, children }: { tone: string; children: ReactNode }) {
  return <span className={'pill ' + tone}><span className="dot" aria-hidden="true" />{children}</span>
}

function Meter({ ratio, label = '' }: { ratio: number | null; label?: string }) {
  if (ratio === null) return null
  const percent = Math.round(ratio * 100)
  return <span className="meter"><span className={'bar' + (percent >= 80 ? ' hi' : '')}>
    <i style={{ width: Math.min(100, Math.max(0, percent)) + '%' }} /></span>{label}{percent}%</span>
}

function LandingStatus({ landing }: { landing: Landing }) {
  const push = landing.push_result === 'pushed' ? '성공' : landing.push_result === 'no_origin' ? 'origin 없음' : landing.push_result
  return <>
    <div className="nowrow"><span className="lbl">착륙</span><Pill tone={landing.complete ? 'ok' : 'warn'}>
      {[landing.base_branch, landing.commit_hash.slice(0, 7)].filter(Boolean).join(' ')}{push && ' · push ' + push}
    </Pill></div>
    {(landing.worktree_action || landing.backup_snapshot) && <div className="nowrow"><span className="lbl">실제 폴더</span>
      <span>{landing.worktree_action}{landing.backup_snapshot && <> · 백업 <span className="mono">{landing.backup_snapshot}</span></>}</span></div>}
  </>
}

export function DecisionReason({ decision }: { decision: Decision }) {
  if (!decision.reason) return null
  const [summary, ...rest] = decision.reason.split(/\r?\n/)
  if (decision.kind === 'stop' && decision.actor === 'provider' && decision.situation) rest.push(decision.situation)
  const more = rest.join('\n')
  return more ? <details className="provider-detail"><summary>{summary}</summary>
    <pre className="tail">{more}</pre></details> : <span className="r">{summary}</span>
}

function Now({ detail, openContext }: { detail: Detail; openContext: (id: number) => void }) {
  const { summary: task, stage: current, decisions, rounds, landing } = detail
  const stopped = isStopped(task)
  if (landing?.complete && !stopped) return <div className="card now"><LandingStatus landing={landing} /></div>
  const currentRound = rounds.find(round => round.number === task.round)
  const stage = task.intervention_stage
  const latest = rounds.findLast(round => round.verdict)
  const verdict = latest?.verdict
  const activeSignals = stage && stage === verdict?.intervention_stage ? verdict?.signals ?? [] : []
  const signalText = activeSignals.map(signal => signals[signal] ?? signal).join(' · ')
  const stop = task.display_status === 'stopped' && decisions.findLast(decision => decision.kind === 'stop')
  if (!isRunning(task) && !stopped) return null
  const stageLine = current && <>
    <span>{current.name}</span> · <time dateTime={current.started_at}><Elapsed start={current.started_at} end={null}/></time>
    {current.check_name && <span className="mono" title={current.check_name}>{current.check_name}</span>}
    {current.last_tool && <span className="mono" title={current.last_tool.name}>{current.last_tool.name}</span>}
    <Meter ratio={current.context_usage} />
  </>
  return <div className="card now">
    {stopped && <div className="nowrow"><Pill tone="err">{endReason(task.end_reason) || task.display_status}</Pill>
      {task.ended_at && <time className="dim" dateTime={task.ended_at}>{timeOf(task.ended_at)}</time>}</div>}
    {stopped && stop && stop.reason && <div className="nowrow source-text"><DecisionReason decision={stop}/></div>}
    {stage && <div className="nowrow"><span className="lbl">개입 단계</span>
      <Pill tone={stage === 'stop' ? 'err' : 'warn'}>{stageNames[stage]}</Pill>
      {signalText && <span>무진전 · {signalText}</span>}
      {signalText && latest && latest.number > 1 && <span className="dim">회차 {latest.number - 1}→{latest.number}</span>}</div>}
    {!stopped && <>
      <div className="now-phone dim">회차 {task.round} {currentRound && <TokenUsage usage={currentRound.usage}/>}</div>
      {current && (current.session_id == null ? <div className="stage-line">{stageLine}</div> :
        <button className="stage-line" onClick={() => openContext(current.session_id!)}>{stageLine}</button>)}
    </>}
  </div>
}

export function OutputPath({ path, bytes }: { path: string; bytes?: number }) {
  return <div className="raw">출력 원문 {bytes != null && byteSize(bytes)} · <code title={path}>{path}</code>
    <CopyButton text={path} label="원문 경로 복사" /></div>
}

type PieceNavigation = { path: string; navigate: (path: string) => void; returnPiece?: string }
function Pieces({ pieces, round, live, navigate, path: taskURL }: { pieces: Piece[]; round: number; live: boolean } & PieceNavigation) {
  if (!pieces.length) return null
  return <table className="piece-table"><colgroup><col className="c-dot" /><col className="c-id" /><col /><col className="c-num" /><col className="c-ctx" /></colgroup>
    <thead><tr><th aria-label="상태" /><th>조각</th><th>설명 · 마지막 명령</th><th className="num">시간</th><th title="컨텍스트 · 토큰 수">컨텍스트</th></tr></thead>
    <tbody>{pieces.map(piece => {
      const last = piece.rounds.at(-1) === round
      const label = last ? pieceLabels[piece.status] ?? piece.status : '다음 회차로 이어짐'
      const usage = piece.usage_by_round[round]
      const failed = last && (piece.status === 'blocked' || piece.status === 'error')
      const tone = !last ? 'ring neu' : failed ? 'err' : piece.status === 'done' ? 'ring ok' : piece.status === 'running' && live ? 'run pulse' : piece.status === 'asking' ? 'warn' : 'ring neu'
      const elapsed = last && piece.started_at && (piece.ended_at || live) && <Elapsed start={piece.started_at} end={piece.ended_at} />
      const command = last && (piece.last_command?.summary || piece.commands?.at(-1)?.command)
      const path = taskURL + '/piece/' + encodeURIComponent(piece.id)
      return <Fragment key={piece.id}><tr className="piece-row" onClick={() => navigate(path)}><td className="c-dot"><i className={'dot ' + tone} title={label} /></td>
        <td className="id" title={piece.id}><a className="piece-link" id={last ? 'piece-' + piece.id : undefined} href={path} aria-label={piece.id + ' 조각 상세 열기'}
          onClick={e => { e.preventDefault(); e.stopPropagation(); navigate(path) }}>{piece.id}</a></td>
        <td className="piece-desc"><div title={piece.description}>{piece.description}{piece.acceptance && <span className="tag">인수</span>}</div>
          <div className="piece-command mono" title={[label, command].filter(Boolean).join(' · ')}>{label}{last && !!piece.report?.reviews?.length && ' · 리뷰 ' + piece.report.reviews.length + '회'}{command && ' · ' + command}</div></td>
        <td className="num">{elapsed}</td><td className="piece-context">{last && <Meter ratio={piece.context_usage} />}{usage && <TokenUsage usage={usage}/>}</td>
      </tr>
      {failed && (piece.report?.summary || piece.report?.detail) && <tr className="piece-explanation"><td colSpan={5} className="expand">
        <div className="interp"><b>구현자</b> {piece.report.summary}
          {piece.report.detail && (piece.report.summary ? '\n' : '') + piece.report.detail}</div>
      </td></tr>}</Fragment>
    })}</tbody></table>
}

function CheckRow({ check }: { check: Check }) {
  const failed = !!check.stopped || check.exit !== 0
  const [open, setOpen] = useState(failed)
  const label = check.stopped || (failed ? '실패' : '통과')
  const stage = check.stage === 'checks' ? '' : (check.stage === 'acceptance' ? '인수' : check.stage) + ' · '
  return <>
    <tr className={open ? 'open' : ''}><td><i className={'dot ' + (failed ? 'err' : 'ring ok')} /></td>
      <td className="cmd"><button className="check-toggle" title={label + ' · ' + check.command} aria-expanded={open} onClick={() => setOpen(!open)}>
        {stage}{check.command}</button></td><td className="num">{label}</td><td className="num">{duration(check.elapsed_ns / 1e6)}</td></tr>
    {open && <tr><td colSpan={4} className="expand">
      {!!check.failure_keys?.length && <><div className="interp">실패 항목 {check.failure_keys.length}개</div>
        <div className="chips">{check.failure_keys.map((key, index) => <span className="chip mono" key={index} title={failureName(key)}>{failureName(key)}</span>)}</div></>}
      {check.tail && <pre className="tail">{check.tail}</pre>}
      {check.output_file && <OutputPath path={check.output_file} />}
    </td></tr>}
  </>
}

function Gate({ verdict }: { verdict: Verdict }) {
  const { Review: review } = verdict
  const flags = verdict.Flags ?? []
  const checks = verdict.Checks ?? []
  const prepare = checks.filter(check => check.stage === 'prepare')
  return <div className="gate"><div className="sect">gate 판정 <Pill tone={verdict.Pass ? 'ok' : 'err'}>{verdict.Pass ? '통과' : '미달'}</Pill>
    {verdict.Snapshot && <span className="dim" title={verdict.Snapshot}>스냅샷 {verdict.Snapshot.slice(0, 9)}</span>}
    {prepare.length > 0 && <span className="dim">prepare {duration(prepare.reduce((sum, c) => sum + c.elapsed_ns, 0) / 1e6)}</span>}
    {verdict.current_check_times && <span className="dim">검사 {duration(verdict.current_check_times.checks_total_ns / 1e6)}</span>}</div>
    {verdict.Reason && <div className="interp source-text">{verdict.Reason}</div>}
    {!!checks.length && <table><colgroup><col className="c-dot" /><col /><col className="c-num" /><col className="c-num" /></colgroup>
      <thead><tr><th aria-label="상태" /><th>검사</th><th className="num">결과</th><th className="num">시간</th></tr></thead>
      <tbody>{checks.map((check, index) => <CheckRow key={index} check={check} />)}</tbody></table>}
    {!!flags.length && <><div className="sect">Flag <Pill tone="warn">{flags.length}</Pill></div>
      <div className="chips">{flags.map((flag, index) =>
        <span className="chip" key={index} title={flag.Detail + ' · ' + flag.Path}>{flagNames[flag.Kind] ?? flag.Kind} · <span className="mono">{flag.Path}</span></span>)}</div></>}
    {review.findings && <><div className="sect">리뷰 <Pill tone={review.findings.length ? 'err' : 'ok'}>
      {review.findings.length ? '지적 ' + review.findings.length + '건' : '통과'}</Pill></div>
      {!!review.findings.length && <Findings findings={review.findings}/>}</>}
  </div>
}

function RoundCard({ detail, round, pieces, live, stopReason, navigate, returnPiece, path }: {
  detail: Detail; round: Round; pieces: Piece[]; live: boolean; stopReason: string
} & PieceNavigation) {
  const v = round.verdict
  const running = live && !round.ended_at
  const [open, setOpen] = useState(running || pieces.some(p => p.id === returnPiece && p.rounds.at(-1) === round.number))
  const landed = detail.landing?.complete && detail.landing.round === round.number
  const label = v ? (v.Pass ? (landed ? '통과 · 착륙' : '통과') : '미달') : running ? '진행 중' : '종료'
  const cause = v?.Reason || (!v && !running ? stopReason : '')
  return <><details className={'round' + (running ? ' active-round' : '')} open={open}
    onToggle={event => setOpen(event.currentTarget.open)}>
    <summary><Icon name="chev" className="chev" /><i className={'dot ' + (running ? 'run pulse' : v ? (v.Pass ? 'ok' : 'err') : 'ring neu')} />
      <span className="wname">회차 {round.number}</span><span className="why" title={cause}>{label}{cause && !(v && !v.Pass) && <span className="round-inline-reason"> · {cause}</span>}</span>
      <span className="round-count dim">조각 {pieces.length}{running && ' · 도는 것 ' + pieces.filter(p => p.status === 'running' && p.rounds.at(-1) === round.number).length}</span>
      <TokenUsage usage={round.usage}/>
      {!running && cause && <span className="round-phone-reason dim" title={cause}>{cause.split('\n')[0]}</span>}</summary>
    {open && <div className="wbody"><Pieces round={round.number} path={path} pieces={pieces} live={running} navigate={navigate} />{v && <Gate verdict={v} />}</div>}</details>
    {v && !v.Pass && cause && <div className="cause" title={cause}>{cause.split('\n')[0]}</div>}</>
}

// A skipped model has a provider in place of an account. Only the final answer always has an account.
function switchSummary(event:Detail['provider_switches'][number], accounts:Account[]) {
  return event.summary.split(' → ').map((step,i) => {
    const key = i === event.attempt_accounts.length ? step.split('/',1)[0] : event.attempt_accounts[i]
    const name = key && accounts.find(a => a.account === key)?.name
    return name && step.startsWith(key+'/') ? name + step.slice(key.length) : step
  }).join(' → ')
}

export function Progress({ accounts, detail, navigate, returnPiece, path, openContext }: { accounts: Account[]; detail: Detail; openContext: (id: number) => void } & PieceNavigation) {
  const { rounds, acceptance, landing, summary: task } = detail
  const stopReason = task.display_status === '끊김' ? task.display_status :
    detail.decisions.findLast(d => d.kind === 'stop')?.reason?.split('\n')[0] || endReason(task.end_reason)
  const pinnedPiece = acceptance && detail.pieces.find(p => p.acceptance && p.end_snapshot === acceptance.snapshot)
  useEffect(() => {
    if (returnPiece) document.getElementById('piece-' + returnPiece)?.focus()
  }, [returnPiece])
  return <><Now detail={detail} openContext={openContext}/>
    {detail.provider_switches.map(event => <div className="ev" key={event.id}>
      <time className="tm" dateTime={event.recorded_at}>{timeOf(event.recorded_at)}</time>
      <span className="source-text">{switchSummary(event,accounts)}</span></div>)}
    {rounds.toReversed().map(round => <RoundCard path={path} key={round.number + ':' + (round.ended_at ?? task.display_status)} detail={detail} round={round} navigate={navigate} returnPiece={returnPiece} live={isRunning(task)}
      stopReason={round.number === task.round && isStopped(task) ? stopReason : ''} pieces={detail.pieces.filter(p => p.rounds.includes(round.number))} />)}
    {acceptance && <div className="land"><i className="dot ring neu" />인수 테스트 고정{pinnedPiece && ' · ' + pinnedPiece.id}
      {' · ' + timeOf(acceptance.pinned_at)} · <span className="mono" title={acceptance.snapshot}>{acceptance.snapshot.slice(0, 9)}</span>
      <span className="mono">{acceptance.command}</span></div>}
    {landing && <div className="land"><i className={'dot ' + (landing.complete ? 'ok' : 'warn')} />
      {landing.complete ? '착륙' : '착륙 기록'} · 회차 {landing.round} · {timeOf(landing.recorded_at)}
      {landing.complete ? <span className="mono" title={landing.commit_hash}>{landing.commit_hash.slice(0, 7)}</span> : <LandingStatus landing={landing} />}</div>}
  </>
}

