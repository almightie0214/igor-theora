import { ControlFields } from './Controls'
import { createElement, useLayoutEffect, useState, type KeyboardEvent } from 'react'
import { useCardKeys } from './actions'
import { AskCard, Num, type AskProps } from './AskCard'
import { conversationEndpoint, errorText, request } from './api'
import { modes, ruleActions, type Mode, type Pending } from './conversation'
import { byteSize } from './detail'
import { locale, say } from './text'

function ruleTarget(p: Pending) {
  if (p.action === 'read') {
    const path = p.target.replaceAll('/','\\')
    return (path.includes('\\') ? path.slice(0,path.lastIndexOf('\\')) : '.') + '\\**'
  }
  return p.target
}
function Why({p, mode}: {p: Pending; mode: Mode}) {
  return <>
    {p.reason && <div>{p.reason}</div>}
    {p.rule ? <div>{ruleActions[p.rule.action][0]} <code>{p.rule.target}</code>{' '}{say('묻기 규칙')}</div> : !p.reason && <div>{say('규칙에 없음 · {name} 모드', {name: modes[mode]})}</div>}
    {p.scope && <div className="source-text"><strong>{p.scope}</strong></div>}
    {p.dir && <div>{say('작업 폴더')}{' '}<code>{p.dir}</code></div>}
    {p.env && Object.keys(p.env).length > 0 && <pre aria-label={say('모델이 준 환경 변수')}>{Object.entries(p.env).map(([name,value]) => `${name}=${value}`).join('\n')}</pre>}
  </>
}

function Specification({p, repo, mode}: {p: Pending; repo: string; mode: Mode}) {
  const spec = p.spec!
  function section(label: string, values?: string[] | null, mark?: 'list' | 'code') {
    if (!values?.length) return null
    const rows = values.map((value, i) => createElement(mark === 'list' ? 'li' : 'p', {key:i, className:'source-text'}, mark === 'code' ? <code>{value}</code> : value))
    return <><h3>{label}</h3>{mark === 'list' ? <ul>{rows}</ul> : rows}</>
  }
  return <div className="registration-spec">
    {spec.repo !== repo && <h3>{say('프로젝트')}</h3>}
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
    <div className="registration-why"><Why p={p} mode={mode}/></div>
    {p.contract_name && <details className="blk"><summary>{say('프로젝트 계약 · {contract_name}', {contract_name: p.contract_name})}</summary><pre className="blkbody source-text">{p.contract_text}</pre></details>}
    {p.gate_text && <details className="blk"><summary>{say('검사 정의 · theora.gate.json')}</summary><pre className="blkbody source-text">{p.gate_text}</pre></details>}
  </div>
}
export function Permission({p, conversation, repo, mode, refresh, setCard, openCard, folded, fold, back}: AskProps & {repo: string; mode: Mode}) {
  const [controls,setControls] = useState(p.spec?.controls)
  // What the row under the card asks for: which answer, why not, or the rule.
  const [form,setForm] = useState<'' | 'deny' | 'rule'>('')
  const [picked,setPicked] = useState(0)
  const [target,setTarget] = useState(() => ruleTarget(p))
  const [local,setLocal] = useState(true)
  const [reason,setReason] = useState('')
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  useLayoutEffect(() => {
    if (!p.spec) return
    setCard({id:p.id, title:p.spec.title, body:<Specification p={p} repo={repo} mode={mode}/>})
    return () => setCard(undefined)
  }, [p, repo, mode, setCard])
  async function reply(decision: string) {
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision, ...(decision === 'allow_once' && controls ? {controls} : {}),
        ...(decision === 'deny' ? {reason} : {}), ...(decision === 'rule' ? {rule:{action:p.action,target,effect:'allow',project:local ? repo : ''}} : {})})
      refresh()
      back()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  const options = [
    {name: p.repo_init ? say('저장소 만들고 등록') : p.tool === 'task_add' ? say('등록') : say('이번만 허용'), run: () => void reply('allow_once')},
    ...!['shell','mcp','write'].includes(p.action) && p.tool !== 'task_add' && !p.reason && !p.rule?.locked ? [{name: say('규칙으로 허용…'), run: () => setForm('rule')}] : [],
    {name: say('거부…'), run: () => setForm('deny')},
  ]
  const leave = () => {setForm(''); setPicked(0); back()}
  // The number only picks; Enter does it. Escape asks why first, so one stray press refuses nothing.
  useCardKeys(p.id, key => {
    if (folded || form || busy) return false
    if (key === 'Enter') options[picked].run()
    else if (key === 'Escape') setForm('deny')
    else if (options[Number(key)-1]) setPicked(Number(key)-1)
    else return false
    return true
  })
  const rowKeys = (decision: string) => (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
    if (e.key === 'Escape') leave()
    else if (e.key === 'Enter' && !busy && (decision === 'deny' || target.trim())) void reply(decision)
    else return
    e.preventDefault()
  }
  return <AskCard p={p} className="permit" folded={folded} fold={fold} line={p.spec ? p.spec.outcome : p.action === 'shell' ? p.target : p.reason || p.scope}
    title={p.spec ? p.spec.title : say('허락 기다림 · {name}', {name: p.action === 'shell' ? say('셸 명령') : p.name || ''})}>
    {p.spec ? p.spec.outcome && <div className="registration-outcome" title={p.spec.outcome}>{p.spec.outcome}</div> : <>
      <Why p={p} mode={mode}/>
      {p.action === 'shell' ? <pre>{p.target}</pre> : p.summary && (p.summary.length > 90 ? <details><summary>{say('인자 요약')}</summary><pre>{p.summary}</pre></details> : <pre>{p.summary}</pre>)}
    </>}
    {controls && <ControlFields value={controls} update={setControls} policies/>}
    <fieldset className="card-acts" disabled={busy}>
      {!form && <>{options.map(({name,run},i) => <button type="button" key={name} className={'btn'+(i === picked ? ' picked' : '')} onClick={run}><Num n={i+1}/>{name}</button>)}
        {p.spec && <button type="button" className="btn" onClick={() => openCard(p.id)}>{say('패널에서 보기')}</button>}</>}
      {form === 'deny' && <><input autoFocus aria-label={say('거부 이유')} placeholder={say('거부 이유 · 비워 두어도 됩니다')} value={reason} onChange={e => setReason(e.target.value)} onKeyDown={rowKeys('deny')}/>
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn sure" onClick={() => reply('deny')}>{say('거부')}</button></>}
      {form === 'rule' && <><span>{ruleActions[p.action]?.[0] || p.action}</span><input autoFocus aria-label={say('규칙 대상')} value={target} onChange={e => setTarget(e.target.value)} onKeyDown={rowKeys('rule')}/>
        <label><input type="checkbox" checked={local} onChange={e => setLocal(e.target.checked)}/>{' '}{say('이 프로젝트만')}</label>
        <button type="button" className="btn" onClick={leave}>{say('취소')}</button><button type="button" className="btn picked" disabled={!target.trim()} onClick={() => reply('rule')}>{say('규칙으로 허용')}</button></>}
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}
