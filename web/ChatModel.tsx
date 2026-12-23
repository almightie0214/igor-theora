import { useMemo } from 'react'
import { modelLabel } from './ModelPicker'
import { byCompany, checkUsedModels, connections, useUsedModels, type UsedModel } from './UsedModels'
import { say } from './text'

export interface Target {provider: string; model: string; effort: string; service_tier?: string; endpoint?: string}

const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model
// A model keeps the effort it can take; otherwise medium, as the apps start. A model that names none takes none.
const effortFor = (efforts: string[], wanted: string) => efforts.includes(wanted) ? wanted : efforts.includes('medium') ? 'medium' : efforts[0] ?? ''
// A conversation needs the model's context size, from its list or a role.
const offered = (m: UsedModel) => m.used && (m.transport === 'cli' || !!m.context_window)

export function availableModel(models: UsedModel[] | undefined, target?: Target | null) {
  return target && models?.some(m => offered(m) && key(m) === key(target) && m.endpoint === target.endpoint) ? target : undefined
}

/** The used models a conversation can pick. */
export function useChatModels(version: number) {
  const result = useUsedModels(version)
  const data = result?.data
  // A model whose efforts nobody knows yet offers the candidates; its first request measures them.
  const ordered = useMemo(() => data && {
    ...data, models:data.models.map(m => ({...m, efforts:m.efforts ?? (m.transport === 'cli' ? [] : m.provider.startsWith('custom:') ? ['', ...data.effort_candidates] : data.effort_candidates)}))
      .toSorted((a,b) => Number(offered(b)) - Number(offered(a))),
  },[data])
  return result && {...result, data:ordered}
}

/** Model and effort beside the composer. Each change goes to save; the next model call uses it. */
export function ChatModel({value:chosen, models, disabled, save}: {value?: Target; models: UsedModel[]; disabled?: boolean; save: (t: Target) => void}) {
  const current = chosen && models.find(m => key(m) === key(chosen))
  const value = chosen?.endpoint && current?.endpoint !== chosen.endpoint ? undefined : chosen
  const listed = models.filter(m => offered(m) || m === current)
  if (value && !current) listed.push({...value, efforts:[value.effort], used:false})
  // Every account of a company tries a model any of its providers lists, so the menu shows each model once per company.
  const groups = byCompany(listed, m => m === current)
  const visible = groups.flatMap(g => g.models.map(e => e.model))
  const same = groups.flatMap(g => g.models).find(e => e.model === current)?.same ?? []
  const tiers = current?.service_tiers?.filter(v => v && v !== 'default') ?? []
  const known = current?.efforts ?? []
  const efforts = !value ? [] : known.includes(value.effort) ? known : [...known, value.effort]
  return <>
    {current?.transport && <small title={current.transport === 'cli' && current.isolation !== 'theora-srt' ? say('에이전트 자체 격리 · 제공자 보고가 없으면 사용량 확인 불가') : say('Theora 도구 · 격리 모드에서는 theora-srt')}>{connections(same)}</small>}
    <select className="model" aria-label={say('대화 모델')} value={value ? key(value) : ''} disabled={disabled} title={value && key(value)} onFocus={checkUsedModels} onChange={e => {
      const m = visible.find(m => key(m) === e.target.value)!
      save({provider: m.provider, model: m.model, endpoint: m.endpoint, effort: effortFor(m.efforts ?? [], m.efforts?.includes('') ? '' : value?.effort ?? 'medium')})
    }}>{!value && <option value="" disabled>{say('모델 고르기')}</option>}{groups.map(g => <optgroup key={g.id} label={g.name}>{g.models.map(({model:m}) =>
      <option key={key(m)} value={key(m)}>{modelLabel(m.model, m.provider)}</option>)}</optgroup>)}</select>
    {value && efforts.length > 1 && <select aria-label="effort" value={value.effort} disabled={disabled}
      onChange={e => save({...value, effort: e.target.value})}>{efforts.map(v => <option key={v} value={v}>{v || say('기본')}</option>)}</select>}
    {value && !!tiers.length && <select aria-label={say('서비스 등급')} value={value.service_tier || ''} disabled={disabled}
      onChange={e => save({...value, service_tier:e.target.value || undefined})}>
      <option value="">{say('기본')}</option>{tiers.map(v => <option key={v} value={v}>{v === 'priority' ? say('우선 처리') : v}</option>)}</select>}
  </>
}
