import { useCallback, useRef, useState } from 'react'
import { request } from './api'
import { IconButton } from './icons'
import { useRead } from './useRead'
import './settings.css'

const roles = {orchestrator:'조율자', implementer:'구현자', reviewer:'리뷰어', assistant:'대화', reader:'읽기'}
type Role = keyof typeof roles
type Target = {provider: string; model: string; effort: string; service_tier?: string}
type Targets = Record<Role, Target[]>
type Model = {provider: string; model: string; context_window: number}
type Settings = {roles: Targets; providers: string[]; models: Model[]}
const endpoint = '/api/settings/roles'
const unique = (values: string[]) => [...new Set(values.filter(Boolean))].sort()

function Field({value, label, list, save}: {value: string; label: string; list: string; save: (value: string) => void}) {
  const [text, setText] = useState<string>()
  return <input aria-label={label} list={list} value={text ?? value} onChange={e => setText(e.target.value)}
    onBlur={() => { if (text !== undefined && text !== value) save(text); setText(undefined) }}
    onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) e.currentTarget.blur() }}/>
}

function TargetGroup({role, targets, settings, error, save}: {
  role: Role; targets: Target[]; settings: Settings; error?: string
  save: (targets: Target[]) => void
}) {
  const empty = (): Target => ({provider:settings.providers[0] || '', model:'', effort:''})
  const [draft,setDraft] = useState(empty)
  const roleName = roles[role]
  const title = (i: number) => roleName+' '+(i+1)+'번째 대상 '
  function update(i: number, change: Partial<Target>) {
    save(targets.map((target,index) => i === index ? {...target,...change} : target))
  }
  function move(i: number, offset: number) {
    const sorted = [...targets]
    sorted[i] = targets[i+offset]
    sorted[i+offset] = targets[i]
    save(sorted)
  }
  const providerOptions = settings.providers.map(p => <option key={p} value={p}>{p}</option>)
  return <section className="role-group" aria-labelledby={'role-'+role}>
    <div className="settings-heading"><h2 id={'role-'+role}>{roleName}</h2><span>
      {role === 'assistant' ? '비면 대화를 쓸 수 없음' : role === 'reader' ? '비면 웹 읽기 없음' : ''}
    </span></div>
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={roleName+' 설정 다시 저장'} onClick={() => save(targets)}/></div>}
    {!!targets.length && <table className="targets-table" aria-label={roleName+' 대상'}>
      <thead><tr>{['순서','Provider','모델','Effort','서비스 등급','맥락 크기',''].map(h => <th key={h} scope="col">{h}</th>)}</tr></thead>
      <tbody>{targets.map((t,i) => {
        const context = settings.models.find(m => m.provider === t.provider && m.model === t.model)?.context_window
        return <tr key={i}>
          <td className="target-order">{i+1}</td>
          <td data-label="Provider"><select aria-label={title(i)+'provider'} value={t.provider}
            onChange={e => update(i,{provider:e.target.value,service_tier:undefined})}>{providerOptions}</select></td>
          <td data-label="모델"><Field value={t.model} label={title(i)+'모델'} list={'models-'+t.provider} save={model => update(i,{model})}/></td>
          <td data-label="Effort"><Field value={t.effort} label={title(i)+'effort'} list="target-efforts" save={effort => update(i,{effort})}/></td>
          <td data-label="서비스 등급" className={t.provider === 'codex' ? '' : 'no-tier'}>{t.provider === 'codex' &&
            <Field value={t.service_tier || ''} label={title(i)+'서비스 등급'} list="target-tiers" save={service_tier => update(i,{service_tier})}/>}</td>
          <td className="target-window" data-label="맥락 크기">{context ? context.toLocaleString() : '모름'}</td>
          <td><div className="target-actions">
            <IconButton name="up" label={title(i)+'위로'} disabled={!i} onClick={() => move(i,-1)}/>
            <IconButton name="down" label={title(i)+'아래로'} disabled={i === targets.length-1} onClick={() => move(i,1)}/>
            <IconButton name="trash" label={title(i)+'지우기'} onClick={() => save(targets.filter((_,index) => index !== i))}/>
          </div></td>
        </tr>
      })}</tbody>
    </table>}
    <form className="target-add" aria-label={roleName+' 대상 추가'} onSubmit={e => e.preventDefault()}>
      <label>Provider<select value={draft.provider} onChange={e => setDraft({...draft,provider:e.target.value,service_tier:undefined})}>{providerOptions}</select></label>
      <label>모델<input list={'models-'+draft.provider} required value={draft.model} onChange={e => setDraft({...draft,model:e.target.value})}/></label>
      <label>Effort<input list="target-efforts" required value={draft.effort} onChange={e => setDraft({...draft,effort:e.target.value})}/></label>
      {draft.provider === 'codex' && <label>서비스 등급<input list="target-tiers" value={draft.service_tier || ''} onChange={e => setDraft({...draft,service_tier:e.target.value})}/></label>}
      <button className="btn" type="button" disabled={!draft.provider || !draft.model.trim() || !draft.effort.trim()} onClick={() => {
        save([...targets,draft])
        setDraft({...empty(),provider:draft.provider})
      }}>추가</button>
    </form>
  </section>
}

export function ModelSettings({version, refresh}: {version: number; refresh: () => void}) {
  const [draft,setDraft] = useState<Targets>()
  const current = useRef<Targets>(undefined)
  const queue = useRef(Promise.resolve())
  const submitted = useRef(0)
  const saved = useRef(0)
  const [errors,setErrors] = useState<Partial<Record<Role,string>>>({})
  const read = useCallback(async (path: string, _: unknown, signal?: AbortSignal) => {
    const revision = saved.current
    const settings = await request<Settings>(path,undefined,signal)
    if (!signal?.aborted && revision === submitted.current) {
      current.current = undefined
      setDraft(undefined)
    }
    return settings
  },[])
  const result = useRead(endpoint,version,read)
  const data = result?.data
  const displayed = draft ?? data?.roles
  function save(role: Role, targets: Target[]) {
    if (!displayed) return
    const next = {...(current.current ?? displayed),[role]:targets}
    current.current = next
    setDraft(next)
    const revision = ++submitted.current
    queue.current = queue.current.then(async () => {
      try {
        await request(endpoint,{roles:next},undefined,'PUT')
        saved.current = revision
        setErrors({})
        refresh()
      } catch (e) {
        setErrors(old => ({...old,[role]:e instanceof Error ? e.message : String(e)}))
      }
    })
  }
  const all = Object.values(displayed || {}).flatMap(list => list || []) as Target[]
  return <div className="col settings-page">
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {!data || !displayed ? !result?.error && <p role="status">모델 설정을 읽는 중…</p> : <>
      <p className="settings-note">역할마다 앞의 대상부터 사용합니다. 한도에 닿거나 요청이 거부되면 다음 대상으로 넘어갑니다.</p>
      {data.providers.map(provider => <datalist key={provider} id={'models-'+provider}>{unique([
        ...data.models.filter(m => m.provider === provider).map(m => m.model),
        ...all.filter(t => t.provider === provider).map(t => t.model),
      ]).map(m => <option key={m} value={m}/>)}</datalist>)}
      <datalist id="target-efforts">{unique(all.map(t => t.effort)).map(v => <option key={v} value={v}/>)}</datalist>
      <datalist id="target-tiers">{unique(all.map(t => t.service_tier || '')).map(v => <option key={v} value={v}/>)}</datalist>
      {(Object.keys(roles) as Role[]).map(role => <TargetGroup key={role} role={role} targets={displayed[role] || []}
        settings={data} error={errors[role]} save={targets => save(role,targets)}/>)}
      <p className="settings-note settings-foot">다음 Task부터 적용 · 대화는 다음 턴부터</p>
    </>}
  </div>
}
