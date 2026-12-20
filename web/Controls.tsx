import { useContext, useState } from 'react'
import { endReason, errorText, isRunning, request, taskEndpoint, type Controls } from './api'
import { Clock, type Detail } from './detail'
import './controls.css'

export function ControlFields({value,update,policies}: {value:Controls; update:(v:Controls)=>void; policies?:boolean}) {
  return <div className="control-fields">
    {policies && <>
      <label>통과 후<select value={value.landing_mode} onChange={e=>update({...value,landing_mode:e.target.value})}>
        <option value="auto">자동 반영</option><option value="review">검토 후 반영</option>
      </select></label>
      <label>검사 충돌 예외<select disabled={value.landing_mode==='review'} value={value.landing_mode==='review'?'review':value.on_check_conflict}
        onChange={e=>update({...value,on_check_conflict:e.target.value})}>
        <option value="auto">자동 반영</option><option value="review">검토 후 반영</option>
      </select></label>
      <p>반영할 때 origin이 있으면 원격에 먼저 전송하고 로컬 브랜치를 갱신합니다.</p>
    </>}
    <p>누적 상한 · 0은 제한 없음</p>
    <label>캐시 제외 토큰 수<input type="number" min="0" step="1" value={value.max_tokens} onChange={e=>update({...value,max_tokens:Number(e.target.value)})}/></label>
    <label>비용(미국 달러)<input inputMode="decimal" value={value.max_cost_usd} onChange={e=>update({...value,max_cost_usd:e.target.value})}/></label>
    <label>실행 시간(초)<input type="number" min="0" step="1" value={value.max_seconds} onChange={e=>update({...value,max_seconds:Number(e.target.value)})}/></label>
  </div>
}

type Preview = {review:{id:string}; destination:string; commits?:string; diffs:{base:string;patch?:string;patch_base64?:string;warning?:string}[]}
export function TaskControls({detail,refresh}: {detail:Detail;refresh:()=>void}) {
  const {summary:task, review, meter, landing_pending:pending} = detail
  const policy = detail.controls!
  const now = useContext(Clock)
  const current = isRunning(task) && meter?.sampled_at ? Math.max(0,now-Date.parse(meter.sampled_at)) : 0
  const [values, update] = useState(policy)
  const [preview, setPreview] = useState<Preview>()
  const [busy, setBusy] = useState(false)
  const [discard, setDiscard] = useState(false)
  const [error, setError] = useState('')
  const path = taskEndpoint(task.id)
  const editable = !pending && !isRunning(task) && !['passed','no_progress','discarded','usage_unknown'].includes(task.end_reason)
  async function act(action:'apply'|'discard'|'limits'|'diff'|'run') {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (action==='diff') {
        const data = await request<Preview>(path+'/diff?review=1')
        if (data.review.id!==review?.id) throw new Error('검토 번호가 바뀌었습니다. 다시 확인하세요.')
        setPreview(data)
      } else {
        await request(path+'/'+action,action==='limits'?values:action==='run'?{}:{review_id:review?.id})
      }
    } catch (e) { setError(errorText(e)); setPreview(undefined) }
    finally { setBusy(false); refresh() }
  }
  return <section className="card task-control">
    <strong>{policy.landing_mode==='review'?'검토 후 반영':policy.on_check_conflict==='review'?'검사 충돌 예외만 검토':'자동 반영'}</strong>
    {pending && !isRunning(task) && <>
      <p role="alert">반영 결과 미확정 · 복구가 끝날 때까지 보관과 삭제를 막습니다.</p>
      <button className="btn accept" disabled={busy} onClick={()=>act('run')}>반영 결과 확인 및 로컬 복구</button>
    </>}
    <dl className="control-totals">
      <div><dt>캐시 제외 토큰 수</dt><dd>{(meter?.tokens??0).toLocaleString()} / {!policy.max_tokens ? '제한 없음' : policy.max_tokens.toLocaleString()}</dd></div>
      <div><dt>환산 비용</dt><dd>{meter?.unpriced?'단가 없음':Number(meter?.cost_usd??0)+'달러'} / {Number(policy.max_cost_usd)?policy.max_cost_usd+'달러':'제한 없음'}</dd></div>
      <div><dt>실행 시간{meter?.estimated?' (추정 포함)':''}</dt><dd>{((meter?.elapsed_ns??0)/1e9 + current/1000).toFixed(1)}초 / {policy.max_seconds?policy.max_seconds+'초':'제한 없음'}</dd></div>
    </dl>
    {meter?.limits?.length ? <p>{meter.limits.map(endReason).join(' · ')}</p> : null}
    {editable && <details><summary>상한 변경</summary>
      <ControlFields value={values} update={update}/>
      <button className="btn" disabled={busy} onClick={()=>act('limits')}>상한 저장</button></details>}
    {editable && review?.id && <>
      <p>검토 번호 <code>{review.id}</code></p>
      {review.Verdict.conflict_accepted && <div role="alert">검사 실패 예외 · {review.Verdict.check_conflict}
        {review.Verdict.failed_checks?.map((c,i)=><pre key={i}>{c.command} · 종료 코드 {c.exit}{'\n'}{c.tail}</pre>)}</div>}
      <p>{review.Verdict.proposal}</p>
      {review.stale ? <p>기준이 바뀌었습니다. 다시 시작해 새로 검증하세요.</p> :
        <button className="btn accept" disabled={busy} onClick={()=>act('diff')}>변경과 전송 대상 확인</button>}
      {preview && <>
        {preview.diffs.some(d=>d.patch_base64) && <p role="alert">UTF-8이 아닌 패치가 있습니다. 승인 전에 원본을 확인하세요.</p>}
        {preview.diffs.map(({base,patch,patch_base64,warning},i)=><details key={base} open={i===0}><summary>{i?'부모':'비교 기준'} {base}</summary>{warning && <p role="alert">{warning}</p>}<pre>{patch_base64||patch||'변경 없음'}</pre></details>)}
        <p>{preview.destination} · {review.target.ref}</p>
        <p>로컬 {review.target.local}</p>
        {review.target.expected && <p>원격 기대 커밋 {review.target.expected}</p>}
        {preview.commits && <><strong>함께 전송할 로컬 커밋</strong><pre>{preview.commits}</pre></>}
        <button className="btn accept" disabled={busy} onClick={()=>act('apply')}>{review.target.expected?'승인 · 원격 전송 후 로컬 반영':'승인 · 로컬 반영'}</button>
      </>}
      {discard ? <p>폐기하면 다시 실행할 수 없습니다. <button className="btn" disabled={busy} onClick={()=>act('discard')}>폐기 확정</button>
        <button className="btn" onClick={()=>setDiscard(false)}>취소</button></p> :
        <button className="btn" disabled={busy} onClick={()=>setDiscard(true)}>폐기</button>}
    </>}
    {busy && <span role="status"> 처리 중…</span>}
    {error && <p role="alert">{error}</p>}
  </section>
}
