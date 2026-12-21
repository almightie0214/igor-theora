import { Fragment, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { errorText, request, roleName, type AccountProvider } from './api'
import { readPreference, savePreference } from './layout'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import { matches, modelLabel, shortWindow } from './ModelPicker'

export type UsedModel = {
  // efforts: null when the provider's list does not say, [] when the model takes none.
  transport?: 'cli'|'direct'; isolation?: AccountProvider['isolation']; provider: string; model: string; endpoint?: string; context_window?: number; efforts: string[] | null; service_tiers?: string[]; used: boolean; roles?: string[]
  // The company whose accounts all try the model in one order.
  group?: string; group_name?: string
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

/** How a company's model connects: API, CLI or both. */
export function connections(same: UsedModel[]) {
  const kinds = new Set<string>(same.map(m => m.transport === 'cli' ? 'CLI' : 'API'))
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
  return efforts?.includes('') ? range ? '기본, ' + range : '기본' : range || '—'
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
    <div className="s-head"><h2>사용 모델</h2><small>대화와 역할이 고를 수 있는 모델</small></div>
    <div className="um-bar">{data && <Picker data={data} name={name} refresh={refresh}/>}<IconButton name="refresh" label="모델 목록 다시 조회" disabled={refreshing}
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
  const roles = (m: UsedModel) => (m.roles || []).map(r => roleName(r)).join('·')
  const fixed = (m: UsedModel) => !!m.roles?.length
  const used = (m: UsedModel) => fixed(m) || (pending[key(m)]?.used ?? m.used)
  const on = data.models.filter(used)
  function toggle() {
    if (!open) {
      rank.current.clear()
      setQuery('')
      setFailure('')
    }
    setOpen(!open)
  }
  for (const m of data.models.toSorted((a, b) => Number(used(b)) - Number(used(a))))
    if (!rank.current.has(key(m))) rank.current.set(key(m), rank.current.size)
  async function save(models: UsedModel[], value: boolean) {
    const edit = {data, used:value}
    setPending(old => ({...old,...Object.fromEntries(models.map(m => [key(m),edit]))}))
    setFailure('')
    try {
      await request(path, {models:models.map(({provider,model}) => ({provider,model})), used:value}, undefined, 'PUT')
    } catch (e) {
      setFailure((models.length === 1 ? models[0].model : name(models[0].provider)) + ': ' + errorText(e))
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
  const ids = [...new Set(data.models.map(companyOf))]
  const groupName = (id: string) => data.models.find(m => companyOf(m) === id)?.group_name || name(id)
  const groups = ids.map(id => {
    const all = data.models.filter(m => companyOf(m) === id)
    const rows = all.filter(m => !needle || matches(m, needle) || groupName(id).toLowerCase().includes(needle))
      .toSorted((a, b) => rank.current.get(key(a))! - rank.current.get(key(b))!)
    return {id, all, rows, count:all.filter(used).length, mixed:new Set(all.map(m => m.provider)).size > 1}
  }).filter(g => g.rows.length)
  return <div className="um" ref={box} onKeyDown={onKeyDown}>
    <button aria-label="사용 모델 선택" ref={pick} className="um-pick" aria-haspopup="true" aria-expanded={open} onClick={toggle}>
      <span className="um-count">{on.length} / {data.models.length}</span>
    </button>
    {open && <div className="um-pop">
      <label className="um-search"><Icon name="search"/><input ref={search} placeholder="모델 찾기" aria-label="모델 찾기" autoComplete="off"
        value={query} onChange={e => setQuery(e.target.value)}/></label>
      {failure && <p className="model-error um-failure" role="alert">{failure}</p>}
      <div className="um-list" role="group" aria-label="사용 모델">{groups.length ? groups.map(g => <Fragment key={g.id}>
        <h5><input type="checkbox" aria-label={groupName(g.id)+' 모델 전체 선택'} checked={g.count === g.all.length}
          ref={box => {if (box) box.indeterminate = g.count > 0 && g.count < g.all.length}}
          disabled={g.all.every(fixed) || g.all.some(m => key(m) in pending)}
          onChange={e => void save(g.all.filter(m => !fixed(m)),e.target.checked)}/>
          <button className="um-group" aria-expanded={!!needle || !folded.has(g.id)} onClick={() => fold(g.id)}>
          <Icon name="down"/>{groupName(g.id)}<small>{g.count} / {g.all.length}</small></button></h5>
        {(needle || !folded.has(g.id)) && g.rows.map(m => {
          const users = roles(m)
          return <label key={key(m)} className={'um-item' + (fixed(m) ? ' fixed' : '')}
            title={users ? users + '가 씀 · 역할에서 빼야 끌 수 있음' : undefined}>
            <input type="checkbox" checked={used(m)} disabled={fixed(m) || key(m) in pending} onChange={e => void save([m], e.target.checked)}/>
            <span title={m.model}><Marked text={modelLabel(m.model, m.provider)} query={needle}/>
              {g.mixed && <span className="tag">{name(m.provider)}</span>}{users && <span className="tag used">{users}</span>}</span>
            <small className="num">{shortWindow(m.context_window) || '—'}</small><small>{effortRange(m.efforts)}</small>
          </label>
        })}</Fragment>) : <div className="um-empty">맞는 모델 없음</div>}</div>
    </div>}
  </div>
}
