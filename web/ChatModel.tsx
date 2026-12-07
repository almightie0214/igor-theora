import { useRead } from './useRead'

export interface Target {provider: string; model: string; effort: string; service_tier?: string}
interface Choice {provider: string; model: string; efforts: string[]}
interface Models {default: Target | null; models: Choice[]}

const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model
// A model keeps the effort it can take; otherwise medium, as the apps start.
export const effortFor = (efforts: string[], wanted: string) => efforts.includes(wanted) ? wanted : efforts.includes('medium') ? 'medium' : efforts[0]

/** The models a logged-in account can use, and the default from roles.assistant. */
export function useChatModels() {
  return useRead<Models>('/api/conversations/models', 0)
}

/** Model and effort beside the composer. Each change goes to save; the next model call uses it. */
export function ChatModel({value, models, disabled, save}: {value?: Target; models: Choice[]; disabled?: boolean; save: (t: Target) => void}) {
  if (!value) return null
  const current = models.find(m => key(m) === key(value))
  const choices = current ? models : [...models, {provider: value.provider, model: value.model, efforts: [value.effort]}]
  const providers = [...new Set(choices.map(m => m.provider))]
  const efforts = current?.efforts.includes(value.effort) ? current.efforts : [...(current?.efforts || []), value.effort]
  return <>
    <select className="model" aria-label="대화 모델" value={key(value)} disabled={disabled} title={key(value)} onChange={e => {
      const m = choices.find(m => key(m) === e.target.value)!
      save({provider: m.provider, model: m.model, effort: effortFor(m.efforts, value.effort)})
    }}>{providers.map(p => <optgroup key={p} label={p}>{choices.filter(m => m.provider === p).map(m =>
      <option key={key(m)} value={key(m)}>{m.model}</option>)}</optgroup>)}</select>
    {efforts.length > 1 && <select aria-label="effort" value={value.effort} disabled={disabled}
      onChange={e => save({...value, effort: e.target.value})}>{efforts.map(v => <option key={v}>{v}</option>)}</select>}
  </>
}
