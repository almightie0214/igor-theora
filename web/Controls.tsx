import { useContext, useState } from 'react'
import { endReason, errorText, exceptionText, isRunning, request, taskEndpoint, type Controls } from './api'
import { Clock, type Detail } from './detail'
import './controls.css'
import { PriceDialog } from './Prices'
import { say } from './text'

export function ControlFields({value,update,policies}: {value:Controls; update:(v:Controls)=>void; policies?:boolean}) {
  return <div className="control-fields">
    {policies && <>
      <label>{say('통과 후')}<select value={value.landing_mode} onChange={e=>update({...value,landing_mode:e.target.value})}>
        <option value="auto">{say('자동 반영')}</option><option value="review">{say('검토 후 반영')}</option>
      </select></label>
      <label>{say('검사 충돌 예외')}<select disabled={value.landing_mode==='review'} value={value.landing_mode==='review'?'review':value.on_check_conflict}
        onChange={e=>update({...value,on_check_conflict:e.target.value})}>
        <option value="auto">{say('자동 반영')}</option><option value="review">{say('검토 후 반영')}</option>
      </select></label>
      <p>{say('반영할 때 origin이 있으면 원격에 먼저 전송하고 로컬 브랜치를 갱신합니다.')}</p>
    </>}
    <p>{say('누적 상한 · 0은 제한 없음')}</p>
    <label>{say('캐시 제외 토큰 수')}<input type="number" min="0" step="1" value={value.max_tokens} onChange={e=>update({...value,max_tokens:Number(e.target.value)})}/></label>
    <label>{say('비용(미국 달러)')}<input inputMode="decimal" value={value.max_cost_usd} onChange={e=>update({...value,max_cost_usd:e.target.value})}/></label>
    <label>{say('실행 시간(초)')}<input type="number" min="0" step="1" value={value.max_seconds} onChange={e=>update({...value,max_seconds:Number(e.target.value)})}/></label>
  </div>
}

type Preview = {review:{id:string}; destination:string; commits?:string; diffs:{base:string;patch?:string;patch_base64?:string;warning?:string}[]}
export function TaskControls({detail,refresh}: {detail:Detail;refresh:()=>void}) {
  const {summary:task, review, meter, landing_pending:pending} = detail
  const exceptions = exceptionText(task.exceptions?.filter(code => code !== 'check_conflict'))
  const policy = detail.controls!
  const now = useContext(Clock)
  const current = isRunning(task) && meter?.sampled_at ? Math.max(0,now-Date.parse(meter.sampled_at)) : 0
  const [values, update] = useState(policy)
  const [preview, setPreview] = useState<Preview>()
  const [busy, setBusy] = useState(false)
  const [discard, setDiscard] = useState(false)
  const [error, setError] = useState('')
  const [pricing, setPricing] = useState(''), [written, setWritten] = useState<string[]>([])
  const unpriced = meter?.no_price?.filter(m => !written.includes(m)) ?? []
  const path = taskEndpoint(task.id)
  const editable = !pending && !isRunning(task) && !['passed','no_progress','discarded','usage_unknown'].includes(task.end_reason)
  async function act(action:'apply'|'discard'|'limits'|'diff'|'run') {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (action==='diff') {
        const data = await request<Preview>(path+'/diff?review=1')
        if (data.review.id!==review?.id) throw new Error(say('검토 번호가 바뀌었습니다. 다시 확인하세요.'))
        setPreview(data)
      } else {
        await request(path+'/'+action,action==='limits'?values:action==='run'?{}:{review_id:review?.id})
      }
    } catch (e) { setError(errorText(e)); setPreview(undefined) }
    finally { setBusy(false); refresh() }
  }
  return <section className="card task-control">
    <strong>{policy.landing_mode==='review'?say('검토 후 반영'):policy.on_check_conflict==='review'?say('검사 충돌 예외만 검토'):say('자동 반영')}</strong>
    {pending && !isRunning(task) && <>
      <p role="alert">{say('반영 결과 미확정 · 복구가 끝날 때까지 보관과 삭제를 막습니다.')}</p>
      <button className="btn accept" disabled={busy} onClick={()=>act('run')}>{say('반영 결과 확인 및 로컬 복구')}</button>
    </>}
    <dl className="control-totals">
      <div><dt>{say('캐시 제외 토큰 수')}</dt><dd>{(meter?.tokens??0).toLocaleString()} / {!policy.max_tokens ? say('제한 없음') : policy.max_tokens.toLocaleString()}</dd></div>
      <div><dt>{say('환산 비용')}</dt><dd>{meter?.unpriced?say('단가 없음'):say('{usd}달러', {usd: Number(meter?.cost_usd??0)})} / {Number(policy.max_cost_usd)?say('{usd}달러', {usd: policy.max_cost_usd}):say('제한 없음')}</dd></div>
      <div><dt>{say('실행 시간')}{meter?.estimated?' ' + say('(추정 포함)'):''}</dt><dd>{say('{seconds}초', {seconds: ((meter?.elapsed_ns??0)/1e9 + current/1000).toFixed(1)})} / {policy.max_seconds?say('{seconds}초', {seconds: policy.max_seconds}):say('제한 없음')}</dd></div>
    </dl>
    {meter?.limits?.length ? <p>{meter.limits.map(endReason).join(' · ')}</p> : null}
    {editable && <details open={task.end_reason === 'price_missing' || undefined}><summary>{say('상한 변경')}</summary>
      <ControlFields value={values} update={update}/>
      {unpriced.length > 0 && <p>{say('비용 상한에는 쓰는 모델마다 단가가 필요합니다.')} {unpriced.map(m => <button type="button" className="btn" key={m} onClick={() => setPricing(m)}>{say('{model} 단가 적기', {model: m})}</button>)}</p>}
      {pricing && <PriceDialog provider={pricing.slice(0, pricing.indexOf('/'))} model={pricing.slice(pricing.indexOf('/') + 1)} close={saved => {if (saved) setWritten(w => [...w, pricing]); setPricing('')}}/>}
      <button className="btn" disabled={busy} onClick={()=>act('limits')}>{say('상한 저장')}</button></details>}
    {editable && review?.id && <>
      <p>{say('검토 번호')}{' '}<code>{review.id}</code></p>
      {review.Verdict.conflict_accepted && <div role="alert">{say('검사 실패 예외')} · {review.Verdict.check_conflict}
        {review.Verdict.failed_checks?.map((c,i)=><pre key={i}>{c.command} · {say('종료 코드 {code}', {code: c.exit})}{'\n'}{c.tail}</pre>)}</div>}
      {exceptions && <div role="alert">{exceptions}</div>}
      <p>{review.Verdict.proposal}</p>
      {review.stale ? <p>{say('기준이 바뀌었습니다. 다시 시작해 새로 검증하세요.')}</p> :
        <button className="btn accept" disabled={busy} onClick={()=>act('diff')}>{say('변경과 전송 대상 확인')}</button>}
      {preview && <>
        {preview.diffs.some(d=>d.patch_base64) && <p role="alert">{say('UTF-8이 아닌 패치가 있습니다. 승인 전에 원본을 확인하세요.')}</p>}
        {preview.diffs.map(({base,patch,patch_base64,warning},i)=><details key={base} open={i===0}><summary>{i?say('부모'):say('비교 기준')} {base}</summary>{warning && <p role="alert">{warning}</p>}<pre>{patch_base64||patch||say('변경 없음')}</pre></details>)}
        <p>{preview.destination} · {review.target.ref}</p>
        <p>{say('로컬 {local}', {local: review.target.local})}</p>
        {review.target.expected && <p>{say('원격 기대 커밋 {expected}', {expected: review.target.expected})}</p>}
        {preview.commits && <><strong>{say('함께 전송할 로컬 커밋')}</strong><pre>{preview.commits}</pre></>}
        <button className="btn accept" disabled={busy} onClick={()=>act('apply')}>{review.target.expected?say('승인 · 원격 전송 후 로컬 반영'):say('승인 · 로컬 반영')}</button>
      </>}
      {discard ? <p>{say('폐기하면 다시 실행할 수 없습니다.')}{' '}<button className="btn" disabled={busy} onClick={()=>act('discard')}>{say('폐기 확정')}</button>
        <button className="btn" onClick={()=>setDiscard(false)}>{say('취소')}</button></p> :
        <button className="btn" disabled={busy} onClick={()=>setDiscard(true)}>{say('폐기')}</button>}
    </>}
    {busy && <span role="status">{' '}{say('처리 중…')}</span>}
    {error && <p role="alert">{error}</p>}
  </section>
}
