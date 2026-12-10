import { useEffect, useRef, useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { modes, toolName, type Mode, type Pending } from './conversation'
import { Modal } from './Modal'
import { byteSize } from './detail'

function ruleTarget(p: Pending) {
  if (p.action === 'read') {
    const path = p.target.replaceAll('/','\\')
    return (path.includes('\\') ? path.slice(0,path.lastIndexOf('\\')) : '.') + '\\**'
  }
  return p.target
}
function Specification({p, repo}: {p: Pending; repo: string}) {
  const spec = p.spec!
  const words = p.human_words
  const rows = [
    ...(!p.repo_init && spec.repo !== repo ? [['프로젝트',<code>{spec.repo}</code>] as const] : []),
    ['제목',spec.title], ['바라는 결과',spec.outcome],
    ['완료 기준',spec.criteria.map((c,i) => <div key={i}>{c.text} <span className="tag">{c.verify === 'auto' ? '자동 검사' : '리뷰'}</span></div>)],
    ...(spec.out_of_scope?.length ? [['범위 밖',spec.out_of_scope.join('\n')] as const] : []),
    ...(spec.constraints?.length ? [['제약',spec.constraints.join('\n')] as const] : []),
    ...(spec.design?.length ? [['설계서',spec.design.join('\n')] as const] : []),
    ['base',spec.base],
    ...(words?.length ? [['근거 사람 원문 순번',words.join(', ')] as const] : []),
    ['프로젝트 계약',<details><summary>{p.contract_name}</summary><pre>{p.contract_text}</pre></details>],
    ['검사 정의',<details><summary>theora.gate.json</summary><pre>{p.gate_text}</pre></details>],
  ] as const
  return <table><tbody>{rows.map(([label,value]) => <tr key={label}><th>{label}</th><td>{value}</td></tr>)}</tbody></table>
}
export function Permission({p, conversation, repo, mode, refresh}: {p: Pending; conversation: string; repo: string; mode: Mode; refresh: () => void}) {
  const [form,setForm] = useState('')
  const [target,setTarget] = useState(() => ruleTarget(p))
  const [local,setLocal] = useState(true)
  const [reason,setReason] = useState('')
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const title = useRef<HTMLHeadingElement>(null)
  useEffect(() => { if (document.activeElement === document.body) title.current?.focus({preventScroll:true}) }, [])
  async function reply(decision: string) {
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision,
        ...(decision === 'deny' ? {reason} : {}), ...(decision === 'rule' ? {rule:{action:p.action,target,effect:'allow',project:local ? repo : ''}} : {})})
      refresh()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  return <section className="card permit" aria-labelledby={'permit-'+p.id}>
    <h3 tabIndex={-1} ref={title} id={'permit-'+p.id}><i className="dot warn"/> 허락 기다림 · {toolName(p.tool)} <code>{p.target}</code></h3>
    {p.reason && <div>{p.reason}</div>}
    {p.rule ? <div>{p.rule.action} <code>{p.rule.target}</code> 묻기 규칙</div> : !p.reason && <div>규칙에 없음 · {modes[mode]} 모드</div>}
    {p.dir && <div>작업 폴더 <code>{p.dir}</code></div>}
    {p.env && Object.keys(p.env).length > 0 && <pre aria-label="모델이 준 환경 변수">{Object.entries(p.env).map(([name,value]) => `${name}=${value}`).join('\n')}</pre>}
    {p.action !== 'shell' && (p.summary.length > 90 ? <details><summary>인자 요약</summary><pre>{p.summary}</pre></details> : <pre>{p.summary}</pre>)}
    {p.repo_init && <>
      <div>git 저장소가 아님 · <code>{p.repo_init.folder}</code></div>
      <div>폴더 안 파일 {p.repo_init.files.toLocaleString('ko-KR')}개 · {byteSize(p.repo_init.bytes)}</div>
      <div>등록하면</div>
      {p.repo_init.steps.map((step, i) => <div key={step}>{i + 1}. {step}</div>)}
      <div>하지 않음 · 전역 git 설정 변경, 폴더 밖 쓰기</div>
    </>}
    {p.spec && <Specification p={p} repo={repo}/>}
    <fieldset disabled={busy}><div className="permit-actions">
      <button className="btn" onClick={() => reply('allow_once')}>{p.repo_init ? '저장소 만들고 등록' : p.tool === 'task_add' ? '등록' : '이번만 허용'}</button>
      <button className="btn" onClick={() => setForm('deny')}>거부…</button>
      {!['shell','mcp','write'].includes(p.action) && p.tool !== 'task_add' && !p.reason && !p.rule?.locked && <button className="btn" onClick={() => setForm('rule')}>규칙으로 허용…</button>}
    </div></fieldset>
    {error && <div role="alert">{error}</div>}
    {form === 'deny' && <Modal title="거부" close={() => setForm('')}><fieldset className="permit-fields" disabled={busy}>
      <input aria-label="거부 이유" placeholder="거부 이유" autoFocus value={reason} onChange={e => setReason(e.target.value)}/>
      <button className="btn" onClick={() => reply('deny')}>거부 보내기</button></fieldset>{error && <div role="alert">{error}</div>}</Modal>}
    {form === 'rule' && <Modal title="규칙으로 허용" close={() => setForm('')}><fieldset className="permit-fields" disabled={busy}><span>{p.action}</span>
      <input aria-label="규칙 대상" autoFocus value={target} onChange={e => setTarget(e.target.value)}/>
      <label><input type="checkbox" checked={local} onChange={e => setLocal(e.target.checked)}/> 이 프로젝트만</label>
      <button className="btn" disabled={!target.trim()} onClick={() => reply('rule')}>저장</button></fieldset>{error && <div role="alert">{error}</div>}</Modal>}
  </section>
}
