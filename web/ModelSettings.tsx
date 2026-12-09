import { useCallback, useRef, useState } from 'react'
import { errorText, request, roleName } from './api'
import { IconButton } from './icons'
import { useRead } from './useRead'
import './settings.css'

const configurableRoles = ['orchestrator', 'implementer', 'reviewer', 'assistant', 'reader', 'judge'] as const
type Role = typeof configurableRoles[number]
type Target = {provider: string; model: string; effort: string; service_tier?: string; context_window?: number}
type Targets = Record<Role, Target[]>
// null: the provider did not say; []: the model supports none.
// configured: context_window comes from the target's setting, not the provider's list.
type Model = {provider: string; model: string; context_window: number; configured: boolean; efforts: string[] | null; service_tiers: string[] | null}
type Settings = {roles: Targets; providers: string[]; judge_problems?: Record<string,string>}
type Info = (provider: string, model: string) => Model | undefined
const endpoint = '/api/settings/roles'
const unique = (values: string[]) => [...new Set(values.filter(Boolean))].sort()

function Field({value, label, list, hint, save}: {value: string; label: string; list?: string; hint?: string; save: (value: string) => void}) {
  const [text, setText] = useState<string>()
  return <input aria-label={label} placeholder={hint} list={list} value={text ?? value} onChange={e => setText(e.target.value)}
    onBlur={() => { if (text !== undefined && text !== value) save(text); setText(undefined) }}
    onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) e.currentTarget.blur() }}/>
}

const isDefaultTier = (v: string) => v === '' || v === 'default'
const supported = (known: string[] | null | undefined, value: string, tier = false) =>
  !known || known.includes(value) || tier && isDefaultTier(value)

// Known lists become a select; unknown ones stay free text.
function Choice({value, label, known, what, tier, live, list, save}: {
  value: string; label: string; known?: string[] | null; what: string; tier?: boolean; live?: boolean; list: string
  save: (value: string) => void
}) {
  // An empty box says nothing without a column name, so it carries a hint that goes once there is a value.
  const hint = tier ? '기본' : live ? what : undefined
  if (!known) return live ? <input aria-label={label} placeholder={hint} list={list} value={value} onChange={e => save(e.target.value)}/> :
    <Field value={value} label={label} list={list} hint={hint} save={save}/>
  const bad = value !== '' && !supported(known, value, tier)
  // A failure stays on screen; that the model takes none only rides the title.
  const none = !known.length ? '이 모델은 '+what+'를 지원하지 않음' : undefined
  const options = [...new Set([...(tier ? [''] : value ? [] : ['']), ...known, ...(value ? [value] : [])])]
  return <span className="choice">
    <select aria-label={label} aria-invalid={bad || undefined} title={none} aria-description={none} disabled={!known.length}
      value={value} onChange={e => save(e.target.value)}>
      {options.map(v => <option key={v} value={v}>{v || (tier ? '기본' : '고르기')}</option>)}
    </select>
    {bad && <small className="choice-note">지원하지 않는 값 · 지원: {known.join(', ')}</small>}
  </span>
}

function TargetGroup({role, targets, settings, info, error, save}: {
  role: Role; targets: Target[]; settings: Settings; info: Info; error?: string
  save: (targets: Target[]) => void
}) {
  const empty = (): Target => ({provider:settings.providers[0] || '', model:'', effort:''})
  const [draft,setDraft] = useState(empty)
  const label = roleName(role)
  const title = (i: number) => label+' '+(i+1)+'번째 대상 '
  function update(i: number, change: Partial<Target>) {
    save(targets.map((target,index) => i === index ? {...target,...change} : target))
  }
  function move(i: number, offset: number) {
    const sorted = [...targets]
    sorted[i] = targets[i+offset]
    sorted[i+offset] = targets[i]
    save(sorted)
  }
  const known = info(draft.provider,draft.model.trim())
  const providers = role === 'judge' ? ['typesafe', ...settings.providers] : settings.providers
  const providerOptions = providers.map(p => <option key={p} value={p}>{p === 'typesafe' ? 'TypeSafe (Jev)' : p}</option>)
  return <section className="role-group" aria-labelledby={'role-'+role}>
    <div className="settings-heading"><h2 id={'role-'+role}>{label}</h2><span>
      {role === 'assistant' ? '비면 대화를 쓸 수 없음' : role === 'reader' ? '비면 웹 읽기 없음' : role === 'judge' ? "비면 목록 밖 접속과 '모두 자동'의 MCP 호출은 거부" : ''}
    </span></div>
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={label+' 설정 다시 저장'} onClick={() => save(targets)}/></div>}
    {!!targets.length && <table className="targets-table" aria-label={label+' 대상'}>
      <tbody>{targets.map((t,i) => {
        const model = info(t.provider,t.model)
        const context = model?.context_window
        const problem = role === 'judge' && settings.judge_problems?.[t.provider+'/'+t.model]
        return <tr key={i}>
          <td className="target-order">{i+1}</td>
          <td><select aria-label={title(i)+'provider'} value={t.provider}
            onChange={e => update(i,{provider:e.target.value,service_tier:undefined,context_window:undefined})}>{providerOptions}</select></td>
          <td><Field value={t.model} label={title(i)+'모델'} list={'models-'+t.provider} save={model => update(i,{model,context_window:undefined})}/>
            {problem && <small className="choice-note">{problem}</small>}</td>
          <td>{t.provider !== 'typesafe' && <Choice value={t.effort} label={title(i)+'effort'} known={model?.efforts} what="effort" list="target-efforts" save={effort => update(i,{effort})}/>}</td>
          <td className={t.provider === 'codex' ? '' : 'no-tier'}>{t.provider === 'codex' &&
            <Choice value={t.service_tier || ''} label={title(i)+'서비스 등급'} known={model?.service_tiers} what="서비스 등급" tier list="target-tiers"
              save={service_tier => update(i,{service_tier: service_tier || undefined})}/>}</td>
          <td className="target-window" title="맥락 크기">
            {t.provider !== 'typesafe' && <Field value={t.context_window ? String(t.context_window) : ''} label={title(i)+'맥락 크기'}
              hint={context && !model.configured ? context.toLocaleString() : '맥락 크기'}
              save={v => update(i,{context_window: Number(v.replace(/[,_\s]/g,'')) || undefined})}/>}</td>
          <td><div className="target-actions">
            <IconButton name="up" label={title(i)+'위로'} disabled={!i} onClick={() => move(i,-1)}/>
            <IconButton name="down" label={title(i)+'아래로'} disabled={i === targets.length-1} onClick={() => move(i,1)}/>
            <IconButton name="trash" label={title(i)+'지우기'} onClick={() => save(targets.filter((_,index) => index !== i))}/>
          </div></td>
        </tr>
      })}</tbody>
    </table>}
    {(role !== 'assistant' || !targets.length) && <form className="target-add" aria-label={label+' 대상 추가'} onSubmit={e => e.preventDefault()}>
      <label><select aria-label={label+' 추가 provider'} value={draft.provider} onChange={e => setDraft({...draft,provider:e.target.value,service_tier:undefined})}>{providerOptions}</select></label>
      <label><input aria-label={label+' 추가 모델'} placeholder="모델" list={'models-'+draft.provider} required value={draft.model} onChange={e => setDraft({...draft,model:e.target.value})}/></label>
      {draft.provider !== 'typesafe' && <label><Choice live value={draft.effort} label={label+' 추가 effort'} known={known?.efforts} what="effort" list="target-efforts"
        save={effort => setDraft({...draft,effort})}/></label>}
      {draft.provider === 'codex' && <label><Choice live tier value={draft.service_tier || ''} label={label+' 추가 서비스 등급'}
        known={known?.service_tiers} what="서비스 등급" list="target-tiers" save={service_tier => setDraft({...draft,service_tier: service_tier || undefined})}/></label>}
      <button className="btn" type="button" disabled={!draft.provider || !draft.model.trim() || (draft.provider !== 'typesafe' && !draft.effort.trim()) ||
        !supported(known?.efforts,draft.effort) || !supported(known?.service_tiers,draft.service_tier || '',true)} onClick={() => {
        save([...targets,draft])
        setDraft({...empty(),provider:draft.provider})
      }}>추가</button>
    </form>}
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
  const models = useRead<Model[]>('/api/models',version)?.data || []
  const info: Info = (provider, model) => models.find(m => m.provider === provider && m.model === model)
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
        setErrors(old => ({...old,[role]:errorText(e)}))
      }
    })
  }
  const all = Object.values(displayed || {}).flatMap(list => list || []) as Target[]
  return <div className="col settings-page">
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {!data || !displayed ? !result?.error && <p role="status">모델 설정을 읽는 중…</p> : <>
      <p className="settings-note">역할마다 앞의 대상부터 사용합니다. 한도에 닿거나 요청이 거부되면 다음 대상으로 넘어갑니다.</p>
      {data.providers.map(provider => <datalist key={provider} id={'models-'+provider}>{unique([
        ...models.filter(m => m.provider === provider).map(m => m.model),
        ...all.filter(t => t.provider === provider).map(t => t.model),
      ]).map(m => <option key={m} value={m}/>)}</datalist>)}
      <datalist id="target-efforts">{unique(all.map(t => t.effort)).map(v => <option key={v} value={v}/>)}</datalist>
      <datalist id="models-typesafe"><option value="jev-preview"/><option value="jev-latest"/></datalist>
      <datalist id="target-tiers">{unique(all.map(t => t.service_tier || '')).map(v => <option key={v} value={v}/>)}</datalist>
      {configurableRoles.map(role => <TargetGroup key={role} role={role} targets={displayed[role] || []}
        settings={data} info={info} error={errors[role]} save={targets => save(role,targets)}/>)}
      <p className="settings-note settings-foot">다음 Task부터 적용 · 대화는 다음 턴부터 · 판정은 다음 호출부터</p>
    </>}
  </div>
}
