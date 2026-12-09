import { TokenUsage } from './TokenUsage'
import { commandResult, matches, type ShellCommand } from './transcript'
import { Fragment, useEffect, useState, type ReactNode } from 'react'
import { Findings } from './Reviews'
import { CopyButton, Icon, IconButton } from './icons'
import { endReason, errorText, isRunning, isStopped, request, taskEndpoint, type Decision } from './api'
import { byteSize, Elapsed, duration, stageNames, timeOf, type Check, type Detail, type Landing, type Piece, type Round, type Verdict } from './detail'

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
  return decision.provider_detail ? <details className="provider-detail"><summary>{decision.reason}</summary>
    <pre className="tail">{decision.provider_detail}</pre></details> : <span className="r">{decision.reason}</span>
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
  const stages = ['feedback', stage === 'piece_fix' ? 'piece_fix' : 'new_session', 'split', 'stop']
  const stageIndex = stages.indexOf(stage ?? '')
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
    <div className={'nowrow ' + (stopped ? '' : 'now-desktop')}><span className="lbl">개입 단계</span>
      <div className={'steps' + (!stage ? ' no-signal' : '')}>{stages.map(key =>
        <span key={key} className={stage === key ? 'here' : ''}>
          {stage === key && <i className={'dot ' + (key === 'stop' ? 'err' : 'warn')} />}{stageNames[key]}</span>)}</div>
</div>
    {stopped && stop && <div className="nowrow source-text"><DecisionReason decision={stop}/></div>}
    {!stopped && <>
      {signalText && <div className="nowrow now-desktop">
        <Pill tone="warn">무진전 · {signalText}</Pill>
        {latest && latest.number > 1 && <span className="dim">회차 {latest.number - 1}→{latest.number}</span>}</div>}
      <div className="now-phone"><div><span>{stageIndex >= 0 && <><i className="dot warn" /> 개입 {stageIndex + 1}/{stages.length} {stageNames[stages[stageIndex]]}</>}</span>
        <span className="dim">회차 {task.round} {currentRound && <TokenUsage usage={currentRound.usage}/>}</span></div>
        {signalText && <div className="dim compact-facts" title={signalText}>무진전 신호 · {signalText}</div>}</div>
      {current && (current.session_id == null ? <div className="stage-line">{stageLine}</div> :
        <button className="stage-line" onClick={() => openContext(current.session_id!)}>{stageLine}</button>)}
    </>}
  </div>
}

export function OutputPath({ path, bytes }: { path: string; bytes?: number }) {
  return <div className="raw">출력 원문 {bytes != null && byteSize(bytes)} · <code title={path}>{path}</code>
    <CopyButton text={path} label="원문 경로 복사" /></div>
}

function LastFailure({ task, sessions }: { task: string; sessions: string }) {
  const [command, setCommand] = useState<ShellCommand>()
  const [error, setError] = useState('')
  useEffect(() => {
    const abort = new AbortController()
    async function load() {
      // An implementer can cross sessions. Stop reading at the newest failed command.
      for (const id of sessions.split(',')) {
        const transcript = await request<{ commands: ShellCommand[] }>(
          taskEndpoint(task) + '/sessions/' + id + '/transcript', undefined, abort.signal)
        const failed = transcript.commands.findLast(c => matches('실패', c))
        if (failed) {
          if (!abort.signal.aborted) setCommand(failed)
          return
        }
      }
    }
    setCommand(undefined)
    setError('')
    load().catch(e => { if (!abort.signal.aborted) setError(errorText(e)) })
    return () => abort.abort()
  }, [task, sessions])
  if (error) return <div className="interp">출력 기록 · {error}</div>
  if (!command) return null
  return <><pre className="tail">{'$ ' + command.command + '   '}<span className="e">{commandResult(command)}</span>
    {command.output_tail.length > 0 && '\n' + command.output_tail.join('\n')}</pre>
    {command.output_files?.map((file, index) => <OutputPath key={index} path={file.path} bytes={file.bytes} />)}</>
}

type PieceNavigation = { path: string; navigate: (path: string) => void; returnPiece?: string }
function Pieces({ detail, pieces, live, navigate, path: taskURL }: { detail: Detail; pieces: Piece[]; live: boolean } & PieceNavigation) {
  if (!pieces.length) return null
  return <table className="piece-table"><colgroup><col className="c-dot" /><col className="c-id" /><col /><col className="c-num" /><col className="c-ctx" /></colgroup>
    <thead><tr><th aria-label="상태" /><th>조각</th><th>설명 · 마지막 명령</th><th className="num">시간</th><th title="맥락 · 사용량">맥락</th></tr></thead>
    <tbody>{pieces.map(piece => {
      const label = pieceLabels[piece.status] ?? piece.status
      const failed = piece.status === 'blocked' || piece.status === 'error'
      const tone = failed ? 'err' : piece.status === 'done' ? 'ring ok' : piece.status === 'running' && live ? 'run pulse' : piece.status === 'asking' ? 'warn' : 'ring neu'
      const elapsed = piece.started_at && (piece.ended_at || live) && <Elapsed start={piece.started_at} end={piece.ended_at} />
      const command = piece.last_command?.summary || piece.commands?.at(-1)?.command
      const sessions = failed ? detail.sessions.filter(s => s.role === 'implementer' && s.piece === piece.id)
        .map(s => s.id).reverse().join(',') : ''
      const path = taskURL + '/piece/' + encodeURIComponent(piece.id)
      return <Fragment key={piece.id}><tr className="piece-row" onClick={() => navigate(path)}><td className="c-dot"><i className={'dot ' + tone} title={label} /></td>
        <td className="id" title={piece.id}><a className="piece-link" id={'piece-' + piece.id} href={path} aria-label={piece.id + ' 조각 상세 열기'}
          onClick={e => { e.preventDefault(); e.stopPropagation(); navigate(path) }}>{piece.id}</a></td>
        <td className="piece-desc"><div title={piece.description}>{piece.description}{piece.acceptance && <span className="tag">인수</span>}</div>
          <div className="piece-command mono" title={[label, command].filter(Boolean).join(' · ')}>{label}{!!piece.report?.reviews?.length && ' · 리뷰 ' + piece.report.reviews.length + '회'}{command && ' · ' + command}</div></td>
        <td className="num">{elapsed}</td><td className="piece-context"><Meter ratio={piece.context_usage} /><TokenUsage usage={piece.usage}/></td>
      </tr>
      {failed && (piece.report?.summary || piece.report?.detail || sessions) && <tr className="piece-explanation"><td colSpan={5} className="expand">
        {(piece.report?.summary || piece.report?.detail) && <div className="interp"><b>구현자</b> {piece.report.summary}
          {piece.report.detail && (piece.report.summary ? '\n' : '') + piece.report.detail}</div>}
        {sessions && <LastFailure task={detail.summary.id} sessions={sessions} />}
      </td></tr>}</Fragment>
    })}</tbody></table>
}

function CheckRow({ check, base, excludedKeys }: { check: Check; base?: Check; excludedKeys?: string[] }) {
  const failed = !!check.stopped || check.exit !== 0
  const [open, setOpen] = useState(failed)
  const excluded = base?.observed_failures?.includes('cmd:' + check.command)
  const unjudged = excluded ? check.observed_failures?.filter(key => !excludedKeys?.includes(key)) : []
  const label = excluded ? '판정 제외' : check.new_failures?.length ? check.stopped || '새 실패' : failed ? '기준선 실패' : '통과'
  const stage = check.stage === 'checks' ? '' : (check.stage === 'acceptance' ? '인수' : check.stage) + ' · '
  return <>
    <tr className={open ? 'open' : ''}><td><i className={'dot ' + (check.new_failures?.length ? 'err' : excluded || failed ? 'warn' : 'ring ok')} /></td>
      <td className="cmd"><button className="check-toggle" title={label + ' · ' + check.command} aria-expanded={open} onClick={() => setOpen(!open)}>
        {stage}{check.command}</button></td><td className="num">{label}</td><td className="num">{duration(check.elapsed_ns / 1e6)}</td></tr>
    {open && <tr><td colSpan={4} className="expand">
      {!!check.new_failures?.length && <div className="interp">새 실패 · {check.new_failures.join(', ')}</div>}
      {!!excludedKeys?.length && <div className="interp">기준선과 같아 뺀 키 · {excludedKeys.join(', ')}</div>}
      {!!unjudged?.length && <div className="interp">관측된 실패 · {unjudged.join(', ')}</div>}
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
    {!!verdict.fixed?.length && <div className="interp">고침 · {verdict.fixed.join(", ")}</div>}
    {!!checks.length && <table><colgroup><col className="c-dot" /><col /><col className="c-result" /><col className="c-num" /></colgroup>
      <thead><tr><th aria-label="상태" /><th>검사</th><th className="num">결과</th><th className="num">시간</th></tr></thead>
      <tbody>{checks.map((check, index) => <CheckRow key={index} check={check} base={verdict.base_checks?.find(c => c.stage === check.stage && c.index === check.index)}
        excludedKeys={verdict.base_failures?.excluded_from.find(c => c.stage === check.stage && c.index === check.index)?.keys} />)}</tbody></table>}
    <div className="sect">Flag <Pill tone={flags.length ? 'warn' : 'neu'}>{flags.length}</Pill></div>
    {!!flags.length && <div className="chips">{flags.map((flag, index) =>
      <span className="chip" key={index} title={flag.Detail + ' · ' + flag.Path}>{flagNames[flag.Kind] ?? flag.Kind} · <span className="mono">{flag.Path}</span></span>)}</div>}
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
  const [open, setOpen] = useState(running || pieces.some(p => p.id === returnPiece))
  const landed = detail.landing?.complete && detail.landing.round === round.number
  const label = v ? (v.Pass ? (landed ? '통과 · 착륙' : '통과') : '미달') : running ? '진행 중' : '종료'
  const cause = v?.Reason || (!v && !running ? stopReason : '')
  return <><details className={'round' + (running ? ' active-round' : '')} open={open}
    onToggle={event => setOpen(event.currentTarget.open)}>
    <summary><Icon name="chev" className="chev" /><i className={'dot ' + (running ? 'run pulse' : v ? (v.Pass ? 'ok' : 'err') : 'ring neu')} />
      <span className="wname">회차 {round.number}</span><span className="why" title={cause}>{label}{cause && !(v && !v.Pass) && <span className="round-inline-reason"> · {cause}</span>}</span>
      <span className="round-count dim">조각 {pieces.length}{running && ' · 도는 것 ' + pieces.filter(p => p.status === 'running').length}</span>
      <TokenUsage usage={round.usage}/>
      {!running && cause && <span className="round-phone-reason dim" title={cause}>{cause.split('\n')[0]}</span>}</summary>
    {open && <div className="wbody"><Pieces path={path} detail={detail} pieces={pieces} live={running} navigate={navigate} />{v && <Gate verdict={v} />}</div>}</details>
    {v && !v.Pass && cause && <div className="cause" title={cause}>{cause.split('\n')[0]}</div>}</>
}

export function Progress({ detail, navigate, returnPiece, path, openContext }: { detail: Detail; openContext: (id: number) => void } & PieceNavigation) {
  const { rounds, acceptance, landing, summary: task } = detail
  const stopReason = task.display_status === '끊김' ? task.display_status :
    detail.decisions.findLast(d => d.kind === 'stop')?.reason || task.end_reason
  const baseline = detail.baseline?.failures ?? []
  const measuring = isRunning(task) && detail.baseline?.complete === false
  const unusable = baseline.filter(c => c.observed_failures?.includes("cmd:" + c.command)).length
  const pinnedPiece = acceptance && detail.pieces.find(p => p.acceptance && p.end_snapshot === acceptance.snapshot)
  useEffect(() => {
    if (returnPiece) document.getElementById('piece-' + returnPiece)?.focus()
  }, [returnPiece])
  const byRound = new Map<number, Piece[]>()
  for (const piece of detail.pieces) {
    const group = byRound.get(piece.round)
    if (group) group.push(piece)
    else byRound.set(piece.round, [piece])
  }
  return <><Now detail={detail} openContext={openContext}/>
    {detail.provider_switches.map(event => <div className="ev" key={event.id}>
      <time className="tm" dateTime={event.recorded_at}>{timeOf(event.recorded_at)}</time>
      <span className="source-text">{event.summary}</span></div>)}
    {(baseline.length > 0 || measuring) && <div className="land" title={baseline.map(c => c.observed_failures?.join(', ')).join('\n')}>{measuring && 'base 검사 중'}{baseline.length > 0 && (measuring ? ' · ' : '') + `원래 코드에서 실패한 검사 ${baseline.length}개`}{unusable > 0 && ` · 판정 제외 ${unusable}개`}</div>}
    {rounds.toReversed().map(round => <RoundCard path={path} key={round.number + ':' + (round.ended_at ?? task.display_status)} detail={detail} round={round} navigate={navigate} returnPiece={returnPiece} live={isRunning(task)}
      stopReason={round.number === task.round && isStopped(task) ? stopReason : ''} pieces={byRound.get(round.number) ?? []} />)}
    {acceptance && <div className="land"><i className="dot ring neu" />인수 테스트 고정{pinnedPiece && ' · ' + pinnedPiece.id}
      {' · ' + timeOf(acceptance.pinned_at)} · <span className="mono" title={acceptance.snapshot}>{acceptance.snapshot.slice(0, 9)}</span>
      <span className="mono">{acceptance.command}</span></div>}
    {landing && <div className="land"><i className={'dot ' + (landing.complete ? 'ok' : 'warn')} />
      {landing.complete ? '착륙' : '착륙 기록'} · 회차 {landing.round} · {timeOf(landing.recorded_at)}
      {landing.complete ? <span className="mono" title={landing.commit_hash}>{landing.commit_hash.slice(0, 7)}</span> : <LandingStatus landing={landing} />}</div>}
  </>
}

