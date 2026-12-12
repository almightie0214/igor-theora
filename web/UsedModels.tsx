import { Fragment, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { errorText, request, roleName, type AccountProvider } from './api'
import { relative } from './detail'
import { readPreference, savePreference } from './layout'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import { shortWindow, type Target } from './ModelPicker'

export type UsedModel = {
  // efforts: null when the provider's list does not say, [] when the model takes none.
  provider: string; model: string; context_window?: number; efforts: string[] | null; used: boolean; roles?: string[]; new?: boolean
}
export type UsedModelList = {default: Target | null; models: UsedModel[]; problems: Record<string,string>; queried_at: string | null; effort_candidates: string[]}

const path = '/api/models/used'
// Providers folded in the used-model dropdown, one id per line.
const foldedKey = 'theora.usedModels.folded'
const key = (m: {provider: string; model: string}) => m.provider + '/' + m.model

/** The models conversations and roles pick from. Reading it looks a provider up again in the background once its list is old. */
export function useUsedModels(version: number) {
  return useRead<UsedModelList>(path, version)
}

export const effortRange = (efforts: string[] | null) => !efforts?.length ? '—' : efforts.length > 1 ? efforts[0] + '–' + efforts.at(-1) : efforts[0]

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
  const queried = data?.queried_at ? relative(data.queried_at) : ''
  return <>
    <div className="s-head"><h2>사용 모델</h2><small>대화와 역할이 고를 수 있는 모델</small>
      <div className="s-end"><IconButton name="refresh" label="모델 목록 다시 조회" disabled={refreshing}
        title={'모델 목록 다시 조회' + (queried ? ' · 마지막 조회 ' + queried + (queried === '방금' ? '' : ' 전') : '')} onClick={() => void lookUp()}/></div></div>
    {list?.error && <p className="model-error" role="alert">{list.error}</p>}
    {refreshError && <p className="model-error" role="alert">{refreshError}</p>}
    {data && Object.entries(data.problems).map(([id, reason]) => <p key={id} className="model-error" role="alert">{name(id)}: {reason}</p>)}
    {data && !!data.models.length && <Picker data={data} name={name} refresh={refresh}/>}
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
  const isDefault = (m: UsedModel) => !!data.default && key(data.default) === key(m)
  const roles = (m: UsedModel) => (m.roles || []).map(r => roleName(r)).join('·')
  const fixed = (m: UsedModel) => isDefault(m) || !!m.roles?.length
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
  async function save(m: UsedModel, value: boolean) {
    const edit = {data, used: value}
    setPending(old => ({...old, [key(m)]: edit}))
    setFailure('')
    try {
      await request(path, {provider: m.provider, model: m.model, used: value}, undefined, 'PUT')
    } catch (e) {
      setFailure(m.model + ': ' + errorText(e))
      setPending(old => {
        if (old[key(m)] !== edit) return old
        const next = {...old}
        delete next[key(m)]
        return next
      })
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
  const ids = [...new Set(data.models.map(m => m.provider))]
  const groups = ids.map(id => {
    const all = data.models.filter(m => m.provider === id)
    const rows = all.filter(m => !needle || m.model.toLowerCase().includes(needle) || name(id).toLowerCase().includes(needle))
      .toSorted((a, b) => rank.current.get(key(a))! - rank.current.get(key(b))!)
    return {id, all, rows}
  }).filter(g => g.rows.length)
  return <div className="um" ref={box} onKeyDown={onKeyDown}>
    <button ref={pick} className="um-pick" aria-haspopup="true" aria-expanded={open} title={on.map(m => m.model).join(', ')} onClick={toggle}>
      <span className="names">{on.map((m, i) => <Fragment key={key(m)}>{i > 0 && <span className="sep">·</span>}{m.model}</Fragment>)}</span>
      <span className="um-count">{on.length} / {data.models.length}</span>
    </button>
    {open && <div className="um-pop">
      <label className="um-search"><Icon name="search"/><input ref={search} placeholder="모델 찾기" aria-label="모델 찾기" autoComplete="off"
        value={query} onChange={e => setQuery(e.target.value)}/></label>
      {failure && <p className="model-error um-failure" role="alert">{failure}</p>}
      <div className="um-list" role="group" aria-label="사용 모델">{groups.length ? groups.map(g => <Fragment key={g.id}>
        <h5><button className="um-group" aria-expanded={!!needle || !folded.has(g.id)} onClick={() => fold(g.id)}>
          <Icon name="down"/>{name(g.id)}<small>{g.all.filter(used).length} / {g.all.length}</small></button></h5>
        {(needle || !folded.has(g.id)) && g.rows.map(m => {
          const users = roles(m)
          return <label key={key(m)} className={'um-item' + (fixed(m) ? ' fixed' : '')}
            title={isDefault(m) ? '새 대화의 기본 모델' : users ? users + '가 씀 · 역할에서 빼야 끌 수 있음' : undefined}>
            <input type="checkbox" checked={used(m)} disabled={fixed(m) || key(m) in pending} onChange={e => void save(m, e.target.checked)}/>
            <span><Marked text={m.model} query={needle}/>{isDefault(m) && <span className="tag">기본</span>}{m.new && <span className="tag">새</span>}
              {users && <span className="tag used">{users}</span>}</span>
            <small className="num">{shortWindow(m.context_window) || '—'}</small><small>{effortRange(m.efforts)}</small>
          </label>
        })}</Fragment>) : <div className="um-empty">맞는 모델 없음</div>}</div>
    </div>}
  </div>
}
