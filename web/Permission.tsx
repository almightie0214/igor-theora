import { ControlFields } from './Controls'
import { useLayoutEffect, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useCardKeys } from './actions'
import { AskCard, Num, type AskProps } from './AskCard'
import { conversationEndpoint, errorText, request } from './api'
import { ruleActions, type Pending, type View } from './conversation'
import { Link } from './Link'
import { inProject } from './files'
import { BasePushNotice, Registrations, Specification } from './Registration'
import { briefly } from './schedule'
import { Planned } from './ScheduleCard'
import { Given, Judged, Patch } from './Steps'
import { say } from './text'
import { useStored } from './useStored'

/** What the card first offers to allow: the same thing again, or everything in the folder that is searched. A file of a
 * worktree goes by where the project has it, for a rule outlives the worktree. */
function ownTarget(p: Pending, {project, folder}: Worker) {
  if (p.action !== 'read' && p.action !== 'write') return p.target
  const own = project === folder ? p.target : inProject(p.target, folder), target = own === p.target ? own : project + '/' + own
  return p.tool === 'search' || p.tool === 'past' ? target.replace(/[\\/]+$/,'') + '/**' : target
}
type Worker = Pick<View, 'project' | 'folder' | 'worktree'>

const undo = {all: [say('됩니다.'), 'good'], some: [say('일부만 됩니다.'), 'part'], none: [say('안 됩니다.'), 'bad']} as const

/** What the person decides by: what it does, what it changes and whether going back takes that back. */
function Plainly({p}: {p: Pending}) {
  const w = p.plain!, row = (name: string, text: ReactNode) => text && <div><dt>{name}</dt><dd>{text}</dd></div>
  return <dl className="card-words">
    {row(say('하는 일'), w.writing ? <span className="dim">{say('쉬운 말로 풀어 쓰는 중…')}</span> : w.does)}
    {row(say('바뀌는 것'), w.changes)}
    {row(say('사라지는 것'), w.loses)}
    {w.undo && row(say('되돌리기'), <><b className={undo[w.undo][1]}>{undo[w.undo][0]}</b> {w.undoing}</>)}
    {(p.action === 'browser' || p.action === 'computer' || p.judge?.effect === 'ask' && p.judge.scores.necessary != null && !p.keep) && row(say('알아 둘 것'), p.reason)}
    {w.failed && row(say('설명을 쓰지 못한 까닭'), w.failed)}
  </dl>
}

/** The call itself, for who reads it. Once opened it is open on the next card too. */
function Raw({p}: {p: Pending}) {
  const [kept, keep] = useStored('theora.card.raw', false), [chosen, choose] = useState<boolean>()
  const open = chosen ?? (kept || !p.plain || !!p.plain.failed)
  return <details className="card-call" open={open}><summary onClick={e => {e.preventDefault(); choose(!open); keep(!open)}}>
    {p.action === 'shell' ? say('실행할 명령 보기') : p.action === 'write' ? say('바뀌는 줄 보기') : say('자세히 보기')}</summary><Asked p={p}/></details>
}

/** What a tool call would do: the lines it changes, the command, or what it was given. */
function Asked({p}: {p: Pending}) {
  const {change} = p
  const words = p.action === 'shell' || p.action === 'read' && p.tool !== 'past' || p.action === 'write' && !p.summary ? p.target : p.summary || p.target
  return <>
    {p.reason ? <div>{p.reason}</div> : p.rule && !p.rule.default && <div>{ruleActions[p.rule.action][0]} <code>{p.rule.target}</code>{' '}{say('묻기 규칙')}</div>}
    {change ? <><div className="diffhead"><Link className="" to={{kind: 'file', path: p.target}}>{p.target}</Link>
      <span className="plus">+{change.added}</span><span className="minus">−{change.deleted}</span></div>
      {change.patch && <Patch path={p.target} patch={change.patch} truncated={change.truncated}/>}</> : <pre>{words}</pre>}
    {p.action === 'shell' && <Given p={p}/>}
    {p.judge && <Judged judge={p.judge} head={false}/>}
  </>
}

type Form = '' | 'deny' | 'keep'
const spans = ['conversation','project','everywhere'] as const
/** What the person can have it stop asking of, by what the card asks. The last ones have more to choose. */
const quiet: Record<string, string> = {
  shell: say('똑같은 명령은 이 대화에서 그만 묻기'), mcp: say('이 기능은 이 대화에서 그만 묻기'), browser: say('이 사이트는 이 대화에서 그만 묻기'),
  computer: say('이 앱은 이 대화에서 그만 묻기'), theora: say('이 일은 이 대화에서 그만 묻기'),
  web: say('이 사이트는 그만 묻기…'), read: say('이 파일은 그만 묻기…'), write: say('이 파일은 그만 묻기…'),
}
export function Permission({p, conversation, view, refresh, setCard, openCard, folded, fold, back}: AskProps & {view: Worker}) {
  const repo = view.project
  const tasks = p.tasks ?? [], several = tasks.length > 1
  const [skipped,setSkipped] = useState<number[]>([])
  const [shown,setShown] = useState(() => Math.max(0, tasks.findIndex(t => !t.refused)))
  const task = tasks.at(shown), left = tasks.filter((t,i) => !t.refused && !skipped.includes(i)), none = several && !left.length
  const [controls,setControls] = useState(task?.spec.controls)
  // What the row under the card asks for: which answer, why not, or what to allow for how long.
  const [form,setForm] = useState<Form>('')
  const [picked,setPicked] = useState(0)
  const [target,setTarget] = useState(() => ownTarget(p, view))
  const [span,setSpan] = useState<typeof spans[number]>('conversation')
  const [reason,setReason] = useState('')
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  useLayoutEffect(() => {
    if (!task) return
    setCard({id:p.id, title:task.spec.title, body:<Specification p={p} task={task} repo={repo}/>})
    return () => setCard(undefined)
  }, [p, task, repo, setCard])
  async function reply(answer: 'allow_once' | 'deny' | 'keep', ease = false) {
    const decision = answer !== 'keep' ? answer : span === 'conversation' ? 'conversation' : 'rule'
    setBusy(true); setError('')
    try {
      if (ease) await request(conversationEndpoint(conversation)+'/mode', {mode: 'auto'}, undefined, 'PUT')
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision, ...(answer === 'allow_once' && controls ? {controls} : {}), ...(answer === 'allow_once' && skipped.length ? {skip: skipped} : {}),
        ...(answer === 'deny' ? {reason} : {}), ...(answer === 'keep' ? {rule:{action:p.action,target:target.trim(),effect:'allow',project:span === 'project' ? repo : ''}} : {})})
      refresh()
      back()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  // The same command or the same tool is all that can be meant by the first two; the rest can be drawn wider.
  const own = p.action === 'shell' || p.action === 'mcp' || p.action === 'browser' || p.action === 'computer' || p.action === 'theora', always = p.keep === 'always'
  const options = [
    {name: p.schedule ? say('예약 만들기') : several ? say('{n}개 등록하고 시작', {n: left.length}) : task?.repo_init ? say('저장소 만들고 등록') : task ? say('등록') : say('이번만 허용'),
      off: none, run: () => {if (!none) void reply('allow_once')}},
    {name: say('거부…'), run: () => setForm('deny')},
    ...p.keep ? [{name: quiet[p.action], quiet: true, run: () => own && !always ? void reply('keep') : setForm('keep')}] : [],
    ...p.ease ? [{name: say('파일과 명령은 이 대화에서 그만 묻기'), quiet: true, run: () => void reply('allow_once', true)}] : [],
  ]
  const leave = () => {setForm(''); setPicked(0); back()}
  // The number only picks; Enter does it. Escape asks why first, so one stray press refuses nothing.
  useCardKeys(key => {
    if (folded || form || busy) return false
    if (key === 'Enter') options[picked].run()
    else if (key === 'Escape') setForm('deny')
    else if (options[Number(key)-1]) setPicked(Number(key)-1)
    else return false
    return true
  })
  const rowKeys = (answer: 'deny' | 'keep') => (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
    if (e.key === 'Escape') leave()
    else if (e.key === 'Enter' && !busy && (answer === 'deny' || target.trim())) void reply(answer)
    else return
    e.preventDefault()
  }
  return <AskCard p={p} className={p.plain ? 'permit plainly' : 'permit'} folded={folded} fold={fold} line={p.schedule ? p.schedule.name + ' · ' + briefly(p.schedule.every) : several ? tasks.map(t => t.spec.title).join(' · ') : task ? task.spec.outcome : p.plain?.does}
    title={p.schedule ? task ? say('Task 예약을 만들까요?') : say('예약을 만들까요?') : several ? say('Task {n}개를 등록할까요?', {n: tasks.length}) : task ? task.spec.title
      : p.plain?.ask ?? p.name ?? ''}>
    {p.schedule ? <Planned s={p.schedule} spec={task?.spec} review={controls?.landing_mode === 'review'}/>
      : several ? <Registrations tasks={tasks} repo={repo} skipped={skipped} skip={setSkipped} open={i => {setShown(i); openCard(p.id)}}/>
        : task ? <>
          {task.spec.outcome && <div className="registration-outcome" title={task.spec.outcome}>{task.spec.outcome}</div>}
          <BasePushNotice task={task} className="dim"/>
        </> : <>{p.plain && <Plainly p={p}/>}<Raw p={p}/></>}
    {tasks.some(t => t.spec.repo === repo) && view.worktree?.state === 'made' && <p className="dim">{say('이 대화의 작업 사본에 있는 변경은 Task에 들어가지 않습니다.')}</p>}
    {several && <p className="dim">{controls?.landing_mode === 'review' ? say('끝나면 저마다 사람이 검토한 뒤 반영합니다.')
      : say('끝나는 대로 저마다 {base}에 반영합니다.', {base: Array.from(new Set(left.map(t => t.spec.base))).join(', ') || task!.spec.base})}</p>}
    {controls && (several ? <details><summary>{say('설정 · 고른 Task에 똑같이 적용합니다')}</summary><ControlFields value={controls} update={setControls} policies/></details>
      : <ControlFields value={controls} update={setControls} policies/>)}
    <fieldset className="card-acts" disabled={busy}>
      {!form && <>{options.map(({name,run,off,quiet},i) => <button type="button" key={i} className={'btn'+(quiet ? ' quiet' : '')+(i === picked ? ' picked' : '')} disabled={off} onClick={run}><Num n={i+1}/>{name}</button>)}
        {task && !several && <button type="button" className="btn" onClick={() => openCard(p.id)}>{say('패널에서 보기')}</button>}</>}
      {form === 'deny' && <><input autoFocus aria-label={say('거부 이유')} placeholder={say('거부 이유 · 비워 두어도 됩니다')} value={reason} onChange={e => setReason(e.target.value)} onKeyDown={rowKeys('deny')}/>
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn sure" onClick={() => reply('deny')}>{say('거부')}</button>
        {p.plain && <p className="dim">{say('거부해도 대화는 이어집니다. 모델이 다른 방법을 찾습니다.')}</p>}</>}
      {form === 'keep' && <>{!own && <input autoFocus className="mono" aria-label={p.action === 'web' ? say('허용할 사이트') : say('허용할 파일')} value={target} onChange={e => setTarget(e.target.value)} onKeyDown={rowKeys('keep')}/>}
        {always && <select autoFocus={own} aria-label={say('허용할 동안')} value={span} onChange={e => setSpan(e.target.value as typeof span)} onKeyDown={rowKeys('keep')}>
          {spans.map(name => <option value={name} key={name}>{{conversation:say('이 대화 동안'),project:say('이 프로젝트에서 늘'),everywhere:say('어디서나 늘')}[name]}</option>)}</select>}
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn picked" disabled={!target.trim()} onClick={() => reply('keep')}>{say('허용')}</button></>}
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}
