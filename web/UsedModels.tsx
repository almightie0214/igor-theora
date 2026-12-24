import { Fragment, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { errorText, request, roleName, type AccountProvider } from './api'
import { readPreference, savePreference } from './layout'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import { matches, modelLabel, shortWindow } from './ModelPicker'
import type { Price } from './Prices'
import { settingRows } from './settingRows'
import { say } from './text'

export type UsedModel = {
  // efforts: null when the provider's list does not say, [] when the model takes none.
  transport?: 'cli'|'direct'; isolation?: AccountProvider['isolation']; provider: string; model: string; endpoint?: string; context_window?: number; efforts: string[] | null; service_tiers?: string[]; used: boolean; roles?: string[]
  // The company whose accounts all try the model in one order; via is how those that answer it connect.
  /** What the person wrote down for it. */
  price?: Price
  group?: string; group_name?: string; via?: ('cli'|'direct')[]
}
export type UsedModelList = {models: UsedModel[]; problems: Record<string,string>; effort_candidates: string[]}

/** A model under its company: every connection that lists it (same) tries it in the company's account order. */
export type CompanyModel = {model: UsedModel; same: UsedModel[]}
export const companyOf = (m: UsedModel) => m.group || m.provider

/** Groups models by company, each model once; prefer picks which connection's row stands for a model. */
export function byCompany(models: UsedModel[], prefer?: (m: UsedModel) => boolean) {
  const groups: {id: string; name: string; models: CompanyModel[]}[] = []
  for (const m of models) {
    let group = groups.find(g => g.id === companyOf(m))
    if (!group) groups.push(group = {id: companyOf(m), name: m.group_name || m.provider, models: []})
    const entry = group.models.find(e => e.model.model === m.model)
    if (!entry) group.models.push({model: m, same: [m]})
    else {
      entry.same.push(m)
      if (prefer?.(m)) entry.model = m
    }
  }
  return groups
}

/** How a company's model connects: API, CLI or both, as the account order tries it. */
export function connections(same: UsedModel[]) {
  const kinds = new Set<string>(same.flatMap(m => m.via ?? [m.transport]).map(v => v === 'cli' ? 'CLI' : 'API'))
  return ['API','CLI'].filter(k => kinds.has(k)).join('·')
}

const path = '/api/models/used'
// Providers folded in the used-model dropdown, one id per line.
const foldedKey = 'theora.usedModels.folded'
const key = (m: {provider: string; model: string}) => m.provider + '/' + m.model

/** The models conversations and roles pick from. Reading it looks a provider up again in the background once its list is old. */
export function useUsedModels(version: number) {
  return useRead<UsedModelList>(path, version)
}

export function effortRange(efforts: string[] | null) {
  const levels = efforts?.filter(Boolean) ?? []
  const range = levels.length > 1 ? levels[0] + '–' + levels.at(-1) : levels[0]
  return efforts?.includes('') ? range ? say('기본, {range}', {range}) : say('기본') : range || '—'
}

/** Opening a picker reads the list, which looks a provider up again once its list is old; a new list arrives as a settings event. */
export function checkUsedModels() {
  request(path).catch(() => {/* The screen's own read shows why the list cannot be read. */})
}

function Marked({text, query}: {text: string; query: string}) {
  if (!query) return text
  const parts = []
  let from = 0
  for (let at = text.toLowerCase().indexOf(query); at >= 0; at = text.toLowerCase().indexOf(query, from)) {
    parts.push(text.slice(from, at), <mark key={at}>{text.slice(at, at + query.length)}</mark>)
    from = at + query.length
  }
  return <>{parts}{text.slice(from)}</>
}

export function UsedModels({list, providers, refresh}: {list?: {data?: UsedModelList; error?: string}; providers: AccountProvider[]; refresh: () => void}) {
  const data = list?.data
  const [refreshing, setRefreshing] = useState(false)
  const [refreshError, setRefreshError] = useState('')
  const name = (id: string) => providers.find(p => p.id === id)?.name || id
  async function lookUp() {
    setRefreshing(true)
    setRefreshError('')
    try {await request(path + '/refresh', {})} catch (e) {setRefreshError(errorText(e))} finally {setRefreshing(false); refresh()}
  }
  return <>
    <div className="s-head" data-setting="used"><h2>{settingRows.used.name}</h2><small>{say('대화와 역할이 고를 수 있는 모델')}</small></div>
    <div className="um-bar">{data && <Picker data={data} name={name} refresh={refresh}/>}<IconButton name="refresh" label={say('모델 목록 다시 조회')} disabled={refreshing}
      onClick={() => void lookUp()}/></div>
    {list?.error && <p className="model-error" role="alert">{list.error}</p>}
    {refreshError && <p className="model-error" role="alert">{refreshError}</p>}
    {data && Object.entries(data.problems).map(([id, reason]) => <p key={id} className="model-error" role="alert">{name(id)}: {reason}</p>)}
  </>
}

function Picker({data, name, refresh}: {data: UsedModelList; name: (id: string) => string; refresh: () => void}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [pending, setPending] = useState<Record<string,{data: UsedModelList; used: boolean}>>({})
  const [failure, setFailure] = useState('')
  const [folded, setFolded] = useState(() => new Set((readPreference(foldedKey) || '').split('\n').filter(Boolean)))
  const box = useRef<HTMLDivElement>(null)
  const pick = useRef<HTMLButtonElement>(null)
  const search = useRef<HTMLInputElement>(null)
  // Rows keep the order they had when the list opened, used first, so a click never moves the row under the pointer.
  const rank = useRef(new Map<string,number>())
  useEffect(() => {
    setPending(old => Object.fromEntries(Object.entries(old).filter(([, edit]) => edit.data === data)))
  }, [data])
  useEffect(() => {
    if (!open) return
    search.current?.focus()
    const outside = (e: PointerEvent) => {if (!box.current?.contains(e.target as Node)) setOpen(false)}
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])
  // A company lists a model once; every connection that lists it turns on and off with it.
  const companies = byCompany(data.models, m => !!m.context_window)
  const entries = companies.flatMap(g => g.models)
  const entryKey = (e: CompanyModel) => companyOf(e.model) + '/' + e.model.model
  const roles = (e: CompanyModel) => [...new Set(e.same.flatMap(m => m.roles || []))].map(r => roleName(r)).join('·')
  const fixed = (e: CompanyModel) => e.same.some(m => !!m.roles?.length)
  const used = (e: CompanyModel) => fixed(e) || e.same.some(m => pending[key(m)]?.used ?? m.used)
  const saving = (e: CompanyModel) => e.same.some(m => key(m) in pending)
  const on = entries.filter(used)
  function toggle() {
    if (!open) {
      rank.current.clear()
      setQuery('')
      setFailure('')
    }
    setOpen(!open)
  }
  for (const e of entries.toSorted((a, b) => Number(used(b)) - Number(used(a))))
    if (!rank.current.has(entryKey(e))) rank.current.set(entryKey(e), rank.current.size)
  async function save(models: UsedModel[], value: boolean) {
    const edit = {data, used:value}
    setPending(old => ({...old,...Object.fromEntries(models.map(m => [key(m),edit]))}))
    setFailure('')
    try {
      await request(path, {models:models.map(({provider,model}) => ({provider,model})), used:value}, undefined, 'PUT')
    } catch (e) {
      setFailure((new Set(models.map(m => m.model)).size === 1 ? models[0].model : models[0].group_name || name(models[0].provider)) + ': ' + errorText(e))
      setPending(old => Object.fromEntries(Object.entries(old).filter(([,v]) => v !== edit)))
    } finally {
      refresh()
      search.current?.focus()
    }
  }
  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !open) return
    e.preventDefault()
    setOpen(false)
    pick.current?.focus()
  }
  const needle = query.trim().toLowerCase()
  // While searching, every group with a match stays open.
  function fold(id: string) {
    if (needle) return
    const next = new Set(folded)
    if (!next.delete(id)) next.add(id)
    setFolded(next)
    savePreference(foldedKey, [...next].join('\n'))
  }
  // Models list under their company; a company with several connections names each row's.
  const groups = companies.map(({id, models: all}) => {
    const groupName = all[0].model.group_name || name(id)
    const rows = all.filter(e => !needle || matches(e.model, needle) || groupName.toLowerCase().includes(needle))
      .toSorted((a, b) => rank.current.get(entryKey(a))! - rank.current.get(entryKey(b))!)
    return {id, groupName, all, rows, count:all.filter(used).length, mixed:connections(all.flatMap(e => e.same)).includes('·')}
  }).filter(g => g.rows.length)
  return <div className="um" ref={box} onKeyDown={onKeyDown}>
    <button aria-label={say('사용 모델 선택')} ref={pick} className="um-pick" aria-haspopup="true" aria-expanded={open} onClick={toggle}>
      <span className="um-count">{on.length} / {entries.length}</span>
    </button>
    {open && <div className="um-pop">
      <label className="um-search"><Icon name="search"/><input ref={search} placeholder={say('모델 찾기')} aria-label={say('모델 찾기')} autoComplete="off"
        value={query} onChange={e => setQuery(e.target.value)}/></label>
      {failure && <p className="model-error um-failure" role="alert">{failure}</p>}
      <div className="um-list" role="group" aria-label={say('사용 모델')}>{groups.length ? groups.map(g => <Fragment key={g.id}>
        <h5><input type="checkbox" aria-label={say('{name} 모델 전체 선택', {name: g.groupName})} checked={g.count === g.all.length}
          ref={box => {if (box) box.indeterminate = g.count > 0 && g.count < g.all.length}}
          disabled={g.all.every(fixed) || g.all.some(saving)}
          onChange={e => void save(g.all.filter(m => !fixed(m)).flatMap(m => m.same),e.target.checked)}/>
          <button className="um-group" aria-expanded={!!needle || !folded.has(g.id)} onClick={() => fold(g.id)}>
          <Icon name="down"/>{g.groupName}<small>{g.count} / {g.all.length}</small></button></h5>
        {(needle || !folded.has(g.id)) && g.rows.map(e => {
          const users = roles(e), m = e.model
          return <label key={entryKey(e)} className={'um-item' + (fixed(e) ? ' fixed' : '')}
            title={users ? say('{users}가 씀 · 역할에서 빼야 끌 수 있음', {users}) : undefined}>
            <input type="checkbox" checked={used(e)} disabled={fixed(e) || saving(e)} onChange={ev => void save(e.same, ev.target.checked)}/>
            <span title={m.model}><Marked text={modelLabel(m.model, m.provider)} query={needle}/>
              {g.mixed && <span className="tag">{connections(e.same)}</span>}{users && <span className="tag used">{users}</span>}</span>
            <small className="num">{shortWindow(m.context_window) || '—'}</small><small>{effortRange(m.efforts)}</small>
          </label>
        })}</Fragment>) : <div className="um-empty">{say('맞는 모델 없음')}</div>}</div>
    </div>}
  </div>
}
