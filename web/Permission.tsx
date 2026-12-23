import { ControlFields } from './Controls'
import { createElement, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CardPanelProps } from './Chat'
import { conversationEndpoint, errorText, request } from './api'
import { modes, ruleActions, type Mode, type Pending } from './conversation'
import { Modal } from './Modal'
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
export function Permission({p, conversation, repo, mode, refresh, setCard, openCard}: CardPanelProps & {p: Pending; conversation: string; repo: string; mode: Mode; refresh: () => void}) {
  const [controls,setControls] = useState(p.spec?.controls)
  const [form,setForm] = useState('')
  const [target,setTarget] = useState(() => ruleTarget(p))
  const [local,setLocal] = useState(true)
  const [reason,setReason] = useState('')
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const title = useRef<HTMLHeadingElement>(null)
  useLayoutEffect(() => {
    if (!p.spec) return
    setCard({id:p.id, title:p.spec.title, body:<Specification p={p} repo={repo} mode={mode}/>})
    return () => setCard(undefined)
  }, [p, repo, mode, setCard])
  useEffect(() => { if (document.activeElement === document.body) title.current?.focus({preventScroll:true}) }, [])
  async function reply(decision: string) {
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision, ...(decision === 'allow_once' && controls ? {controls} : {}),
        ...(decision === 'deny' ? {reason} : {}), ...(decision === 'rule' ? {rule:{action:p.action,target,effect:'allow',project:local ? repo : ''}} : {})})
      refresh()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  return <section className="card permit" aria-labelledby={'permit-'+p.id}>
    <h3 tabIndex={-1} ref={title} id={'permit-'+p.id}><i className="dot warn"/> {p.spec ? p.spec.title : <>{say('허락 기다림 · {name}', {name: p.name || ''})}</>}</h3>
    {p.spec ? p.spec.outcome && <div className="registration-outcome" title={p.spec.outcome}>{p.spec.outcome}</div> : <>
      <Why p={p} mode={mode}/>
      {/* The name shortens a long command; the card shows it whole. */}
      {p.action === 'shell' ? <pre>{p.target}</pre> : p.summary && (p.summary.length > 90 ? <details><summary>{say('인자 요약')}</summary><pre>{p.summary}</pre></details> : <pre>{p.summary}</pre>)}
    </>}
    {controls && <ControlFields value={controls} update={setControls} policies/>}
    <fieldset disabled={busy}><div className="permit-actions">
      <button className="btn" onClick={() => reply('allow_once')}>{p.repo_init ? say('저장소 만들고 등록') : p.tool === 'task_add' ? say('등록') : say('이번만 허용')}</button>
      <button className="btn" onClick={() => setForm('deny')}>{say('거부…')}</button>
      {p.spec && <button className="btn" onClick={() => openCard(p.id)}>{say('패널에서 보기')}</button>}
      {!['shell','mcp','write'].includes(p.action) && p.tool !== 'task_add' && !p.reason && !p.rule?.locked && <button className="btn" onClick={() => setForm('rule')}>{say('규칙으로 허용…')}</button>}
    </div></fieldset>
    {error && <div role="alert">{error}</div>}
    {form === 'deny' && <Modal title={say('거부')} close={() => setForm('')}><fieldset className="permit-fields" disabled={busy}>
      <input aria-label={say('거부 이유')} placeholder={say('거부 이유')} data-autofocus value={reason} onChange={e => setReason(e.target.value)}/>
      <button className="btn" onClick={() => reply('deny')}>{say('거부 보내기')}</button></fieldset>{error && <div role="alert">{error}</div>}</Modal>}
    {form === 'rule' && <Modal title={say('규칙으로 허용')} close={() => setForm('')}><fieldset className="permit-fields" disabled={busy}><span>{p.action}</span>
      <input aria-label={say('규칙 대상')} data-autofocus value={target} onChange={e => setTarget(e.target.value)}/>
      <label><input type="checkbox" checked={local} onChange={e => setLocal(e.target.checked)}/>{' '}{say('이 프로젝트만')}</label>
      <button className="btn" disabled={!target.trim()} onClick={() => reply('rule')}>{say('저장')}</button></fieldset>{error && <div role="alert">{error}</div>}</Modal>}
  </section>
}
