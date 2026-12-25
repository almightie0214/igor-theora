import { useCallback, useEffect, useRef, useState } from 'react'
import { errorText, request, type AccountProvider } from './api'
import { IconButton } from './icons'
import { SettingsDialog } from './SettingsControls'
import { Loading } from './Loading'
import { say } from './text'

export type Target = {provider: string; model: string; effort: string; service_tier?: string; context_window?: number}
export type Model = {
  provider: string; model: string; context_window?: number; provider_context_window?: number
  configured: boolean; manual_only?: boolean; efforts: string[] | null; service_tiers: string[] | null
}
export const sameModel = (a: Pick<Target,'provider'|'model'>, b: Pick<Target,'provider'|'model'>) =>
  a.provider === b.provider && a.model === b.model
export const providerWindow = (m?: Model) => m?.provider_context_window
// A model reads as family and version: gemini-4-neon under gemini is "4 neon". The provider shows
// beside it, so an organization path and a leading provider name are dropped; the full id stays in titles.
export function modelLabel(model: string, provider: string) {
  let words = model.slice(model.lastIndexOf('/')+1).split('-')
  if (words.length > 1 && words[0].toLowerCase() === provider.toLowerCase()) words = words.slice(1)
  return words.reduce((out,w,i) => out + (i === 0 ? '' : /^\d+$/.test(w) && /^\d+$/.test(words[i-1]) ? '.' : ' ') + w, '')
}
/** A search finds a model by its full id or by the name shown. */
export const matches = (m: Pick<Target,'provider'|'model'>, query: string) =>
  [m.model,modelLabel(m.model,m.provider)].some(s => s.toLowerCase().includes(query.trim().toLowerCase()))
export const shortWindow = (n?: number) => !n ? '' : n >= 1e6 ? n/1e6+'M' : n >= 1000 ? Math.round(n/1000)+'k' : String(n)

function Options({label, values, value, set}: {label: string; values: string[]; value: string; set: (s: string) => void}) {
  return <div className="s-seg" role="group" aria-label={label}>{values.map(v =>
    <button key={v} aria-pressed={value === v} onClick={() => set(v)}>{v || say('기본')}</button>)}</div>
}

type Catalog = {models?: Model[]; error?: string; loading?: boolean}
function useCatalogs(providers: AccountProvider[], listed: (id: string) => boolean, changed: () => void) {
  const [lists,setLists] = useState<Record<string,Catalog>>({})
  const attempted = useRef(new Set<string>())
  const controller = useRef<AbortController>(undefined)
  useEffect(() => {
    controller.current = new AbortController()
    return () => {controller.current?.abort(); attempted.current.clear()}
  },[])
  const load = useCallback(async (provider: string) => {
    const signal = controller.current?.signal
    attempted.current.add(provider)
    setLists(prev => ({...prev,[provider]:{...prev[provider],loading:true,error:undefined}}))
    try {
      const result = await request<Catalog>('/api/models/refresh',{provider},signal)
      if (signal?.aborted) return
      setLists(prev => ({...prev,[provider]:result}))
      if (!result.error) changed()
    } catch (e) {
      if (!signal?.aborted) setLists(prev => ({...prev,[provider]:{...prev[provider],loading:false,error:errorText(e)}}))
    }
  },[changed])
  useEffect(() => {
    for (const p of providers) if (!listed(p.id) && !attempted.current.has(p.id)) void load(p.id)
  },[providers,listed,load])
  return {lists,load}
}

/** The judge's picker: every signed-in provider's list, judge-only providers included. */
export function ModelPicker({title, original, providers, models, targets, changed, close, commit}: {
  title: string; original?: Target; providers: AccountProvider[]; models?: Model[]; targets: Target[]
  changed: () => void; close: () => void; commit: (next: Target) => void
}) {
  const [query,setQuery] = useState('')
  const [choice,setChoice] = useState<Target | undefined>(original)
  // A provider with no list here is looked up once when the picker opens.
  const listed = useCallback((id: string) => !!models?.some(m => m.provider === id && !m.manual_only), [models])
  const {lists,load} = useCatalogs(providers,listed,changed)
  const needle = query.trim()
  const catalogs = providers.map(p => {
    const latest = lists[p.id]
    const source = latest?.models ?? models ?? []
    const items = source.filter(m => m.provider === p.id && !m.manual_only)
    const loading = latest?.loading || (!latest && (!listed(p.id) || !models))
    return {...p, items, loading, error:latest?.error}
  })
  const provider = catalogs.find(p => p.id === choice?.provider)
  const selected = choice && provider?.items.find(m => sameModel(m,choice))
  const duplicate = (t: Pick<Target,'provider'|'model'>) =>
    targets.some(other => sameModel(t,other) && !(original && sameModel(t,original)))
  function choose(p: typeof catalogs[number], name: string) {
    const info = p.items.find(m => m.model === name)
    const effort = choice?.effort || ''
    const tier = choice?.service_tier || ''
    setChoice({provider:p.id,model:name,effort:p.judge_only ? '' :
      info?.efforts?.includes(effort) ? effort : info?.efforts?.length === 1 ? info.efforts[0] : '',
      service_tier:['openai','codex','codex-cli'].includes(p.id) && info?.service_tiers?.includes(tier) ? tier : undefined})
  }
  const ready = choice && provider && selected && !duplicate(choice) &&
    (provider.judge_only || (selected.efforts ? selected.efforts.length ? selected.efforts.includes(choice.effort) : choice.effort === '' :
      provider.optional_key || !!choice.effort.trim())) &&
    (!choice.service_tier || choice.service_tier === 'default' || !selected?.service_tiers || selected.service_tiers.includes(choice.service_tier))
  return <SettingsDialog title={title} close={close} footer={<>
    <button className="s-text" onClick={close}>{say('취소')}</button>
    <button className="s-text primary" disabled={!ready} onClick={() => choice && commit({...choice,effort:choice.effort.trim()})}>{original ? say('바꾸기') : say('추가')}</button>
  </>}>
    <label className="s-field"><input aria-label={say('모델 찾기')} placeholder={say('모델 찾기')} data-autofocus value={query} onChange={e => setQuery(e.target.value)}/></label>
    {!providers.length && <p className="s-note">{say('로그인된 provider가 없습니다.')}</p>}
    {catalogs.map(p => {
      const filtered = p.items.filter(m => matches(m,needle))
      if (!filtered.length && !p.loading && !p.error) return null
      const option = (name: string, label: string, size?: number) => {
        const id = {provider:p.id,model:name}
        return <button key={name} role="option" className="model-option" disabled={duplicate(id)}
          aria-selected={!!choice && sameModel(choice,id)} title={name} onClick={() => choose(p,name)}>{label}<span>{shortWindow(size)}</span></button>
      }
      return <section className="model-options" key={p.id} aria-label={p.name}>
        <div className="model-options-head"><h3>{p.name}</h3>
          <IconButton name="refresh" label={say('{name} 모델 다시 조회', {name: p.name})} disabled={p.loading} onClick={() => void load(p.id)}/></div>
        {p.error && <p role="alert" className="model-error">{p.error}</p>}
        {p.loading && <Loading label={say('모델 목록을 읽는 중…')}/>}
        <div role="listbox" aria-label={say('{name} 모델', {name: p.name})}>{filtered.map(m => option(m.model,modelLabel(m.model,p.id),m.context_window))}</div>
      </section>
    })}
    {needle && catalogs.length > 0 && catalogs.every(p => !p.loading && !p.error &&
      !p.items.some(m => matches(m,needle))) && <p className="s-note">{say('맞는 모델이 없습니다.')}</p>}
    {choice && provider && !provider.judge_only && (selected?.efforts ?
      !!selected.efforts.length && <Options label="effort" values={selected.efforts} value={choice.effort} set={effort => setChoice({...choice,effort})}/> :
      selected && <label className="s-field">effort<input value={choice.effort} onChange={e => setChoice({...choice,effort:e.target.value})}/></label>)}
    {choice && ['openai','codex','codex-cli'].includes(choice.provider) && !!selected?.service_tiers?.length && <Options label={say('서비스 등급')}
      values={['',...selected.service_tiers.filter(v => v && v !== 'default')]} value={choice.service_tier === 'default' ? '' : choice.service_tier || ''}
      set={tier => setChoice({...choice,service_tier:tier || undefined})}/>}
  </SettingsDialog>
}

export function ContextDialog({target, model, close, save}: {
  target: Target; model?: Model; close: () => void; save: (n?: number) => void
}) {
  const [value,setValue] = useState(target.context_window?.toString() || '')
  const listed = providerWindow(model)
  const digits = value.replace(/[,\s_]/g,'')
  const size = Number(digits)
  const valid = /^\d+$/.test(digits) && Number.isSafeInteger(size) && size > 0
  return <SettingsDialog title={say('{name} 컨텍스트 크기', {name: modelLabel(target.model,target.provider)})} close={close} footer={<>
    <button className="s-text" onClick={() => save()}>{say('provider 값으로')}</button>
    <button className="s-text" onClick={close}>{say('취소')}</button>
    <button className="s-text primary" disabled={!valid} onClick={() => save(size)}>{say('저장')}</button>
  </>}>
    <p className="s-note">{listed ? say('provider가 알려 준 값은 {size}입니다.', {size: listed.toLocaleString()}) : say('provider가 알려 준 값은 없습니다.')} {say('지정하면 이 모델을 쓰는 모든 역할에 적용됩니다.')}</p>
    <label className="s-field">{say('토큰')}<input inputMode="numeric" data-autofocus placeholder={listed?.toString()} value={value} onChange={e => setValue(e.target.value)}/></label>
  </SettingsDialog>
}
