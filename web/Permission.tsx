import { ControlFields } from './Controls'
import { createElement, useLayoutEffect, useState, type KeyboardEvent } from 'react'
import { useCardKeys } from './actions'
import { AskCard, Num, type AskProps } from './AskCard'
import { conversationEndpoint, errorText, request } from './api'
import { ruleActions, type Pending, type View } from './conversation'
import { byteSize } from './detail'
import { Link } from './Link'
import { inProject } from './files'
import { briefly } from './schedule'
import { Planned } from './ScheduleCard'
import { Given, Judged, Patch } from './Steps'
import { locale, say } from './text'

/** What the card first offers to allow: the same thing again, or everything in the folder that is searched. A file of a
 * worktree goes by where the project has it, for a rule outlives the worktree. */
function ownTarget(p: Pending, {project, folder}: Worker) {
  if (p.action !== 'read' && p.action !== 'write') return p.target
  const own = project === folder ? p.target : inProject(p.target, folder), target = own === p.target ? own : project + '/' + own
  return p.tool === 'search' || p.tool === 'past' ? target.replace(/[\\/]+$/,'') + '/**' : target
}
type Worker = Pick<View, 'project' | 'folder' | 'worktree'>

/** Why a Task registration asks, and where it was asked. */
function Why({p}: {p: Pending}) {
  return <>
    {p.reason && <div>{p.reason}</div>}
    {p.rule && <div>{ruleActions[p.rule.action][0]} <code>{p.rule.target}</code>{' '}{say('묻기 규칙')}</div>}
    {p.dir && <div>{say('작업 폴더')}{' '}<code>{p.dir}</code></div>}
  </>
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

function Specification({p, repo}: {p: Pending; repo: string}) {
  const spec = p.spec!
  function section(label: string, values?: string[] | null, mark?: 'list' | 'code') {
    if (!values?.length) return null
    const rows = values.map((value, i) => createElement(mark === 'list' ? 'li' : 'p', {key:i, className:'source-text'}, mark === 'code' ? <code>{value}</code> : value))
    return <><h3>{label}</h3>{mark === 'list' ? <ul>{rows}</ul> : rows}</>
  }
  return <div className="registration-spec">
    {spec.repo !== repo && <h3>{say('프로젝트#하나')}</h3>}
    {p.repo_init ? <>
      <div>{say('git 저장소가 아님')}{' · '}<code>{p.repo_init.folder}</code></div>
      <div>{say('폴더 안 파일 {files}개 · {size}', {files: p.repo_init.files.toLocaleString(locale), size: byteSize(p.repo_init.bytes)})}</div>
      <h3>{say('등록하면')}</h3>
      {p.repo_init.steps.map((step, i) => <div key={step}>{i + 1}. {step}</div>)}
      <div>{say('하지 않음 · 전역 git 설정 변경, 폴더 밖 쓰기')}</div>
    </> : spec.repo !== repo && <code>{spec.repo}</code>}
    {section(say('바라는 결과'),[spec.outcome])}
    {!!spec.criteria?.length && <><h3>{say('완료 기준')}</h3><ol>{spec.criteria.map((c,i) =>
      <li key={i} className="source-text">{c.text} <span className="tag">{c.verify === 'auto' ? say('자동 검사') : say('리뷰')}</span></li>)}</ol></>}
    {section(say('범위 밖'),spec.out_of_scope,'list')}
    {section(say('제약'),spec.constraints,'list')}
    {section(say('설계서'),spec.design,'code')}
    {section('base',[spec.base],'code')}
    {section(say('근거 사람 원문 순번'),p.human_words?.length ? [p.human_words.join(', ')] : null)}
    <div className="registration-why"><Why p={p}/></div>
    {p.contract_name && <details className="blk"><summary>{say('프로젝트 계약 · {contract_name}', {contract_name: p.contract_name})}</summary><pre className="blkbody source-text">{p.contract_text}</pre></details>}
    {p.gate_text && <details className="blk"><summary>{say('검사 정의 · theora.gate.json')}</summary><pre className="blkbody source-text">{p.gate_text}</pre></details>}
  </div>
}
type Form = '' | 'deny' | 'keep'
const spans = ['conversation','project','everywhere'] as const
export function Permission({p, conversation, view, refresh, setCard, openCard, folded, fold, back}: AskProps & {view: Worker}) {
  const repo = view.project
  const [controls,setControls] = useState(p.spec?.controls)
  // What the row under the card asks for: which answer, why not, or what to allow for how long.
  const [form,setForm] = useState<Form>('')
  const [picked,setPicked] = useState(0)
  const [target,setTarget] = useState(() => ownTarget(p, view))
  const [span,setSpan] = useState<typeof spans[number]>('conversation')
  const [reason,setReason] = useState('')
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  useLayoutEffect(() => {
    if (!p.spec) return
    setCard({id:p.id, title:p.spec.title, body:<Specification p={p} repo={repo}/>})
    return () => setCard(undefined)
  }, [p, repo, setCard])
  async function reply(answer: 'allow_once' | 'deny' | 'keep') {
    const decision = answer !== 'keep' ? answer : span === 'conversation' ? 'conversation' : 'rule'
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision, ...(answer === 'allow_once' && controls ? {controls} : {}),
        ...(answer === 'deny' ? {reason} : {}), ...(answer === 'keep' ? {rule:{action:p.action,target:target.trim(),effect:'allow',project:span === 'project' ? repo : ''}} : {})})
      refresh()
      back()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  // The same command or the same tool is all that can be meant by the first two; the rest can be drawn wider.
  const own = p.action === 'shell' || p.action === 'mcp' || p.action === 'theora', always = p.keep === 'always'
  const options = [
    {name: p.repo_init ? say('저장소 만들고 등록') : p.schedule ? say('예약 만들기') : p.tool === 'task_add' ? say('등록') : say('이번만 허용'), run: () => void reply('allow_once')},
    ...p.keep ? [own && !always ? {name: say('이 대화 동안 허용'), run: () => void reply('keep')}
      : {name: always ? say('계속 허용…') : say('이 대화 동안 허용…'), run: () => setForm('keep')}] : [],
    {name: say('거부…'), run: () => setForm('deny')},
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
  return <AskCard p={p} className="permit" folded={folded} fold={fold} line={p.schedule ? p.schedule.name + ' · ' + briefly(p.schedule.every) : p.spec ? p.spec.outcome : p.target}
    title={p.schedule ? p.spec ? say('Task 예약을 만들까요?') : say('예약을 만들까요?') : p.spec ? p.spec.title : say('허락 기다림 · {name}', {name: p.action === 'shell' ? say('셸 명령') : p.tool === 'past' ? p.name || '' : p.action === 'read' ? say('읽기') : p.action === 'write' ? say('편집') : p.name || ''})}>
    {p.schedule ? <Planned s={p.schedule} spec={p.spec} review={controls?.landing_mode === 'review'}/>
      : p.spec ? p.spec.outcome && <div className="registration-outcome" title={p.spec.outcome}>{p.spec.outcome}</div> : <Asked p={p}/>}
    {p.spec?.repo === repo && view.worktree?.state === 'made' && <p className="dim">{say('이 대화의 작업 사본에 있는 변경은 Task에 들어가지 않습니다.')}</p>}
    {controls && <ControlFields value={controls} update={setControls} policies/>}
    <fieldset className="card-acts" disabled={busy}>
      {!form && <>{options.map(({name,run},i) => <button type="button" key={name} className={'btn'+(i === picked ? ' picked' : '')} onClick={run}><Num n={i+1}/>{name}</button>)}
        {p.spec && <button type="button" className="btn" onClick={() => openCard(p.id)}>{say('패널에서 보기')}</button>}</>}
      {form === 'deny' && <><input autoFocus aria-label={say('거부 이유')} placeholder={say('거부 이유 · 비워 두어도 됩니다')} value={reason} onChange={e => setReason(e.target.value)} onKeyDown={rowKeys('deny')}/>
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn sure" onClick={() => reply('deny')}>{say('거부')}</button></>}
      {form === 'keep' && <>{!own && <input autoFocus className="mono" aria-label={p.action === 'web' ? say('허용할 사이트') : say('허용할 파일')} value={target} onChange={e => setTarget(e.target.value)} onKeyDown={rowKeys('keep')}/>}
        {always && <select autoFocus={own} aria-label={say('허용할 동안')} value={span} onChange={e => setSpan(e.target.value as typeof span)} onKeyDown={rowKeys('keep')}>
          {spans.map(name => <option value={name} key={name}>{{conversation:say('이 대화 동안'),project:say('이 프로젝트에서 늘'),everywhere:say('어디서나 늘')}[name]}</option>)}</select>}
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn picked" disabled={!target.trim()} onClick={() => reply('keep')}>{say('허용')}</button></>}
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}
