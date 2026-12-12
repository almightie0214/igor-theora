import { useMemo } from 'react'
import { checkUsedModels, useUsedModels, type UsedModel } from './UsedModels'

export interface Target {provider: string; model: string; effort: string; service_tier?: string}

const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model
// A model keeps the effort it can take; otherwise medium, as the apps start. A model that names none takes none.
export const effortFor = (efforts: string[], wanted: string) => efforts.includes(wanted) ? wanted : efforts.includes('medium') ? 'medium' : efforts[0] ?? ''
// A conversation needs the model's context size, from its list or a role.
const offered = (m: UsedModel) => m.used && !!m.context_window

/** The used models a conversation can pick, and the default from roles.assistant. */
export function useChatModels(version: number) {
  const result = useUsedModels(version)
  const data = result?.data
  // A model whose efforts nobody knows yet offers the candidates; its first request measures them.
  const ordered = useMemo(() => data && {
    ...data, models:data.models.map(m => ({...m, efforts:m.efforts ?? data.effort_candidates}))
      .toSorted((a,b) => Number(offered(b)) - Number(offered(a))),
  },[data])
  return result && {...result, data:ordered}
}

/** Model and effort beside the composer. Each change goes to save; the next model call uses it. */
export function ChatModel({value, models, disabled, save}: {value?: Target; models: UsedModel[]; disabled?: boolean; save: (t: Target) => void}) {
  if (!value) return null
  const current = models.find(m => key(m) === key(value))
  const visible = models.filter(m => offered(m) || m === current)
  if (!current) visible.push({...value, efforts:[value.effort], used:false})
  const providers = [...new Set(visible.map(m => m.provider))]
  const known = current?.efforts ?? []
  const none = current?.efforts?.length === 0
  const efforts = known.includes(value.effort) ? known : [...known, value.effort]
  return <>
    <select className="model" aria-label="대화 모델" value={key(value)} disabled={disabled} title={key(value)} onFocus={checkUsedModels} onChange={e => {
      const m = visible.find(m => key(m) === e.target.value)!
      save({provider: m.provider, model: m.model, effort: effortFor(m.efforts ?? [], value.effort)})
    }}>{providers.map(p => <optgroup key={p} label={p}>{visible.filter(m => m.provider === p).map(m =>
      <option key={key(m)} value={key(m)}>{m.model}</option>)}</optgroup>)}</select>
    {none && <span className="effort-none" aria-label="effort 없음">—</span>}
    {!none && efforts.length > 1 && <select aria-label="effort" value={value.effort} disabled={disabled}
      onChange={e => save({...value, effort: e.target.value})}>{efforts.map(v => <option key={v}>{v}</option>)}</select>}
  </>
}
