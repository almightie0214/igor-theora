import { Fragment, useEffect, useRef, useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { errorText, request, roleName, type AccountProvider } from './api'
import { connections, type Connection } from './connection'
import { readPreference, savePreference } from './layout'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import { matches, modelLabel, shortWindow } from './models'
import { hidden, useLook } from './look'
import type { Price } from './Prices'
import { Setting } from './Setting'
import { say } from './text'

export type UsedModel = Connection & {
  // efforts: null when the provider's list does not say, [] when the model takes none.
  isolation?: AccountProvider['isolation']; provider: string; model: string; endpoint?: string; context_window?: number; efforts: string[] | null; service_tiers?: string[]; used: boolean; roles?: string[]
  /** It only answers judgments. */
  judge_only?: boolean
  /** What its versions share, and whether it is not the latest of them, which is off unless someone wants it. */
  family?: string; older?: boolean
  // The company whose accounts all try the model in one order; via is how those that answer it are reached.
  /** What the person wrote down for it. */
  price?: Price
  group?: string; group_name?: string; host?: string; via?: Connection[]
}
export type UsedModelList = {models: UsedModel[]; problems: Record<string,string>; effort_candidates: string[]; implementer?: {provider:string; model:string}}

/** A model under its company: every connection that lists it (same) tries it in the company's account order. */
export type CompanyModel = {model: UsedModel; same: UsedModel[]}
export const companyOf = (m: UsedModel) => m.group || m.provider

/** Groups models by company, each model once; prefer picks which connection's row stands for a model. */
export function byCompany(models: UsedModel[], prefer?: (m: UsedModel) => boolean) {
  const groups: {id: string; name: string; host?: string; models: CompanyModel[]}[] = []
  for (const m of models) {
    let group = groups.find(g => g.id === companyOf(m))
    if (!group) groups.push(group = {id: companyOf(m), name: m.group_name || m.provider, host: m.host, models: []})
    const entry = group.models.find(e => e.model.model === m.model)
    if (!entry) group.models.push({model: m, same: [m]})
    else {
      entry.same.push(m)
      if (prefer?.(m)) entry.model = m
    }
  }
  return groups
}

export const groupLabel = (name: string, host?: string) => host ? name + ' · ' + hidden(host) : name

/** How the accounts that answer a company's model are reached. A CLI judges nothing. */
export const waysTo = (same: UsedModel[], judges = false) => connections(same.flatMap(m => m.via ?? [m]).filter(way => !judges || way.transport !== 'cli'))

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
  return <section className="s-group"><div className="s-head"><h2>{say('고를 수 있는 모델')}</h2></div>
    <Setting of="used" note={say('대화와 역할이 고를 수 있는 모델. 새 버전이 나오면, 역할이 쓰지 않는 이전 버전은 꺼집니다')}><span className="s-end">{data && <Picker data={data} name={name} refresh={refresh}/>}<IconButton name="refresh" label={say('모델 목록 다시 조회')} disabled={refreshing}
      onClick={() => void lookUp()}/></span></Setting>
    {list?.error && <p className="model-error" role="alert">{list.error}</p>}
    {refreshError && <p className="model-error" role="alert">{refreshError}</p>}
    {data && Object.entries(data.problems).map(([id, reason]) => <p key={id} className="model-error" role="alert">{name(id)}: {reason}</p>)}
  </section>
}

function Picker({data, name, refresh}: {data: UsedModelList; name: (id: string) => string; refresh: () => void}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [pending, setPending] = useState<Record<string,{data: UsedModelList; used: boolean}>>({})
  const [failure, setFailure] = useState('')
  const [folded, setFolded] = useState(() => new Set((readPreference(foldedKey) || '').split('\n').filter(Boolean)))
  // The earlier versions that nobody wanted when the list opened, by company, and the companies that show theirs.
  const earlier = useRef(new Set<string>()), [aged, setAged] = useState(new Set<string>())
  const search = useRef<HTMLInputElement>(null)
  // Rows keep the order they had when the list opened, used first, so a click never moves the row under the pointer.
  const rank = useRef(new Map<string,number>())
  useEffect(() => {
    setPending(old => Object.fromEntries(Object.entries(old).filter(([, edit]) => edit.data === data)))
  }, [data])
  // A company lists a model once; every connection that lists it turns on and off with it.
  const companies = byCompany(data.models, m => !!m.context_window)
  const entries = companies.flatMap(g => g.models)
  const entryKey = (e: CompanyModel) => companyOf(e.model) + '/' + e.model.model
  const roles = (e: CompanyModel) => [...new Set(e.same.flatMap(m => m.roles || []))].map(r => roleName(r)).join('·')
  const fixed = (e: CompanyModel) => e.same.some(m => !!m.roles?.length)
  const used = (e: CompanyModel) => fixed(e) || e.same.some(m => pending[key(m)]?.used ?? m.used)
  const saving = (e: CompanyModel) => e.same.some(m => key(m) in pending)
  const on = entries.filter(used)
  const old = (e: CompanyModel) => e.same.every(m => m.older) && !used(e)
  function show(open: boolean) {
    if (open) {
      rank.current.clear()
      earlier.current = new Set(entries.filter(old).map(entryKey))
      setAged(new Set())
      setQuery('')
      setFailure('')
    }
    setOpen(open)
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
  useLook()
  const groups = companies.map(({id, host, models: all}) => {
    const groupName = groupLabel(all[0].model.group_name || name(id), host)
    const found = all.filter(e => !needle || matches(e.model, needle) || groupName.toLowerCase().includes(needle))
      .toSorted((a, b) => rank.current.get(entryKey(a))! - rank.current.get(entryKey(b))!)
    const latest = all.filter(e => !earlier.current.has(entryKey(e))), aside = needle ? [] : found.filter(e => !latest.includes(e))
    return {id, groupName, all:latest, aside, rows:found.filter(e => !aside.includes(e)), count:latest.filter(used).length, mixed:waysTo(all.flatMap(e => e.same)).length > 1}
  }).filter(g => g.rows.length || g.aside.length)
  function row(e: CompanyModel, mixed: boolean) {
    const users = roles(e), m = e.model
    return <label key={entryKey(e)} className={'um-item' + (fixed(e) ? ' fixed' : '')}
      title={users ? say('{users}이 씀 · 역할에서 빼야 끌 수 있음', {users}) : undefined}>
      <input type="checkbox" checked={used(e)} disabled={fixed(e) || saving(e)} onChange={ev => void save(e.same, ev.target.checked)}/>
      <span title={m.model}><Marked text={modelLabel(m.model)} query={needle}/>
        {mixed && waysTo(e.same).map(way => <span className="tag" key={way}>{way}</span>)}{users && <span className="tag used">{users}</span>}</span>
      <small className="num">{shortWindow(m.context_window) || '—'}</small><small>{effortRange(m.efforts)}</small>
    </label>
  }
  const unfold = (id: string) => setAged(was => { const next = new Set(was); if (!next.delete(id)) next.add(id); return next })
  return <Popover label={say('사용 모델')} padding={0} hasCloseButton={false} className="pick-pop" isOpen={open} onOpenChange={show} content={open && <div className="um-pop">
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
        {(needle || !folded.has(g.id)) && <>{g.rows.map(e => row(e, g.mixed))}
          {g.aside.length > 0 && <button type="button" className="um-older" aria-expanded={aged.has(g.id)} onClick={() => unfold(g.id)}><Icon name="down"/>{say('이전 버전 {n}개', {n: g.aside.length})}</button>}
          {aged.has(g.id) && g.aside.map(e => row(e, g.mixed))}</>}</Fragment>) : <div className="um-empty">{say('맞는 모델 없음')}</div>}</div>
    </div>}>
    {trigger => <button aria-label={say('사용 모델 선택')} className="um-pick" {...trigger}><span className="um-count">{on.length} / {entries.filter(e => !old(e)).length}</span><Icon name="down"/></button>}
  </Popover>
}
