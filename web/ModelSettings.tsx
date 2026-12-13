import { Fragment, useCallback, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { errorText, request, roleName, type AccountList, type AccountProvider } from './api'
import { IconButton } from './icons'
import { useMenu } from './menu'
import { useRead } from './useRead'
import { OrderHandle, reordered } from './SettingsControls'
import { checkUsedModels, UsedModels, useUsedModels, type UsedModel } from './UsedModels'
import { ContextDialog, ModelPicker, providerWindow, sameModel, shortWindow, type Model, type Target } from './ModelPicker'
import './models.css'

const roles = ['orchestrator','implementer','reviewer','assistant','reader','judge'] as const
type Role = typeof roles[number]
type Targets = Record<Role,Target[]>
// target_problems: per role, the targets a call skips for their effort, by provider/model.
type Settings = {roles: Targets; judge_problems?: Record<string,string>; target_problems?: Partial<Record<Role,Record<string,string>>>}
type Editing = {kind: 'model'|'context'; role: Role; original?: Target}
const endpoint = '/api/settings/roles'
const emptyHint: Partial<Record<Role,string>> = {
  assistant:'없으면 대화를 쓸 수 없음', reader:'없으면 웹 읽기 없음', judge:"없으면 목록 밖 접속과 '자동'의 MCP 호출을 거부",
}

function useRoleSettings(version: number, refresh: () => void) {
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
  const displayed = draft ?? result?.data?.roles
  function save(role: Role, edit: (targets: Targets) => Targets) {
    if (!displayed) return
    const next = edit(current.current ?? displayed)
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
  return {result,displayed,save,errors}
}

function InlineSelect({name, value, options, save}: {name: string; value: string; options?: string[] | null; save: (s: string) => void}) {
  if (!options?.length) return value ? <span className="model-fixed">{value}</span> : null
  return <select className="s-quiet" aria-label={name} value={value} onChange={e => save(e.target.value)}>
    {!options.includes(value) && <option value={value}>{value || '고르기'}</option>}
    {options.map(v => <option key={v} value={v}>{v || '기본'}</option>)}
  </select>
}

// A model whose list names no effort takes the one a person writes; an empty field keeps the last.
function EffortField({name, value, save}: {name: string; value: string; save: (s: string) => void}) {
  return <input key={value} className="s-quiet model-effort" aria-label={name} defaultValue={value} placeholder="effort" size={Math.max(value.length,6)}
    onKeyDown={e => {if (e.key === 'Enter') e.currentTarget.blur()}}
    onBlur={e => {
      const next = e.currentTarget.value.trim()
      if (next && next !== value) save(next)
      else e.currentTarget.value = value
    }}/>
}

// Effort for a model picked from the menu: none for a model that takes none; the one it had if the
// new model takes it, or the list says nothing; else high as the role default.
function effortOf(m: UsedModel, had?: string) {
  if (!m.efforts) return had || 'high'
  if (!m.efforts.length) return ''
  if (had && m.efforts.includes(had)) return had
  return m.efforts.includes('high') ? 'high' : m.efforts.includes('medium') ? 'medium' : m.efforts[0]
}

/** Roles other than the judge pick from the used models, grouped by provider. */
function RoleMenu({label, used, failure, providers, taken, original, choose}: {
  label: string; used: UsedModel[]; failure?: string; providers: AccountProvider[]; taken: Target[]; original?: Target; choose: (m: UsedModel) => void
}) {
  if (!used.length) return failure ? <div className="role-menu" role="menu" aria-label={label}><p role="alert" className="model-error">{failure}</p></div> : null
  const ids = [...new Set(used.map(m => m.provider))]
  return <div className="role-menu" role="menu" aria-label={label}>{ids.map(id => <Fragment key={id}>
    <h5>{providers.find(p => p.id === id)?.name || id}</h5>
    {used.filter(m => m.provider === id).map(m => <button key={m.model} role="menuitem" aria-current={!!original && sameModel(original,m) || undefined}
      disabled={taken.some(t => sameModel(t,m) && !(original && sameModel(t,original)))} onClick={() => choose(m)}>
      <span>{m.model}</span><small>{shortWindow(m.context_window)}</small></button>)}</Fragment>)}</div>
}

function ModelGroup({role, targets, providers, models, used, usedFailure, problems, skipped, error, edit, place, change}: {
  role: Role; targets: Target[]; providers: AccountProvider[]; models: Model[]; used?: UsedModel[]; usedFailure?: string
  problems?: Record<string,string>; skipped?: Record<string,string>; error?: string; edit: (kind: Editing['kind'], original?: Target) => void
  place: (next: Target, original?: Target) => void; change: (fn: (list: Target[]) => Target[]) => void
}) {
  const label = roleName(role)
  const single = role === 'assistant'
  const judge = role === 'judge'
  const {show, setShow, box, onKeyDown} = useMenu<HTMLElement>()
  const [replacing,setReplacing] = useState<Target>()
  const trigger = useRef<HTMLElement>(null)
  function move(from: number, to: number) {
    change(list => reordered(list,from,to))
  }
  // Reloading role settings creates new objects even for an unchanged model.
  function isOpen(original?: Target) {
    return show && (original ? !!replacing && sameModel(replacing,original) : !replacing)
  }
  function pick(e: MouseEvent<HTMLElement>, original?: Target) {
    if (judge) return edit('model',original)
    trigger.current = e.currentTarget
    setReplacing(original)
    const open = !isOpen(original)
    if (open) checkUsedModels()
    setShow(open)
  }
  function choose(m: UsedModel, original?: Target) {
    setShow(false)
    trigger.current?.focus()
    const tier = original?.service_tier
    const tiers = models.find(other => sameModel(other,m))?.service_tiers
    place({provider:m.provider, model:m.model, effort:effortOf(m,original?.effort),
      service_tier:tier && tiers?.includes(tier) ? tier : undefined}, original)
  }
  function keys(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !show) return onKeyDown(e)
    e.preventDefault()
    setShow(false)
    trigger.current?.focus()
  }
  const menu = (original?: Target) => isOpen(original) &&
    <RoleMenu label={label+' 모델'} used={used || []} failure={usedFailure} providers={providers} taken={targets} original={original} choose={m => choose(m,original)}/>
  return <section className="s-group model-group" aria-labelledby={'role-'+role} ref={box} onKeyDown={keys}>
    <div className="s-head"><h2 id={'role-'+role}>{label}</h2>
      {single && !!targets.length && <small>새 대화의 기본값</small>}
      {!targets.length && emptyHint[role] && <small>{emptyHint[role]}</small>}
      {(!single || !targets.length) && (judge || used?.length !== 0 || usedFailure) && <div className="s-end"><IconButton name="plus" label={label+' 모델 추가'} aria-haspopup={judge ? undefined : 'menu'}
        aria-expanded={judge ? undefined : show && !replacing} onClick={e => pick(e)}/>{menu()}</div>}
    </div>
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={label+' 설정 다시 저장'} onClick={() => change(list => list)}/></div>}
    <div>{targets.map((t,i) => {
      const model = models.find(m => sameModel(m,t))
      const provider = providers.find(p => p.id === t.provider)
      const size = t.context_window || providerWindow(model)
      const problem = role === 'judge' && problems?.[t.provider+'/'+t.model] || skipped?.[t.provider+'/'+t.model]
      const prefix = label+' '+(i+1)+'번째 '
      function update(patch: Partial<Target>) {
        change(list => list.map(other => sameModel(other,t) ? {...other,...patch} : other))
      }
      return <Fragment key={JSON.stringify([t.provider,t.model])}><div className="s-row model-row" data-order-row>
        {single ? <span className="model-indent"/> : <>
          <OrderHandle label={prefix+'순서 변경'} index={i} count={targets.length} move={move}/><span className="model-order">{i+1}</span>
        </>}
        <button className="model-pick" title="모델 바꾸기" aria-haspopup={judge ? undefined : 'menu'} onClick={e => pick(e,t)}><b>{t.model}</b><span>{provider?.name || t.provider}</span></button>
        <div className="model-details"><button className="model-provider" aria-label={t.provider+' 모델 바꾸기'} onClick={e => pick(e,t)}>{provider?.name || t.provider}</button>
        {!provider?.judge_only && (!model?.efforts ? <EffortField name={prefix+'effort'} value={t.effort} save={effort => update({effort})}/> :
          model.efforts.length ? <InlineSelect name={prefix+'effort'} value={t.effort} options={model.efforts} save={effort => update({effort})}/> :
          <span className="model-fixed" aria-label={prefix+'effort 없음'}>—</span>)}
        {t.provider === 'codex' && !!model?.service_tiers?.length && <InlineSelect name={prefix+'서비스 등급'} value={t.service_tier === 'default' ? '' : t.service_tier || ''}
          options={['',...(model?.service_tiers || []).filter(v => v && v !== 'default')]} save={tier => update({service_tier:tier || undefined})}/>}
        <span className={'model-window'+(t.context_window ? ' is-set' : '')}
          title={'컨텍스트 '+(size ? size.toLocaleString()+' 토큰' : '모름')+(t.context_window ? ' (지정한 값)' : ' (provider 값)')}>{shortWindow(size)}</span>
        {(!provider?.judge_only || !!size) && <IconButton name="pencil" className="s-hide" label={t.model+' 컨텍스트 크기 지정'} onClick={() => edit('context',t)}/>}</div>
        {!single && <IconButton name="trash" className="s-hide" label={prefix+'지우기'} onClick={() => change(list => list.filter(other => !sameModel(other,t)))}/>}
        {menu(t)}
      </div>{problem && <p className="model-error">{problem}</p>}</Fragment>
    })}</div>
  </section>
}

export function ModelSettings({version, refresh, accounts}: {version: number; refresh: () => void; accounts?: AccountList}) {
  const {result,displayed,save,errors} = useRoleSettings(version,refresh)
  const catalog = useRead<Model[]>('/api/models',version)
  const used = useUsedModels(version)
  const models = catalog?.data || []
  const [editing,setEditing] = useState<Editing>()
  const close = () => setEditing(undefined)
  const providers = accounts?.providers || []
  const settings = result?.data
  // A model keeps the context size another role gave it.
  function place(role: Role, next: Target, original?: Target) {
    save(role,all => {
      const configured = Object.values(all).flat().find(t => sameModel(t,next) && t.context_window)?.context_window
      const target = {...original,...next,context_window:configured}
      return {...all,[role]:original ? all[role].map(t => sameModel(t,original) ? target : t) : [...all[role],target]}
    })
  }
  function replace(next: Target) {
    if (!editing) return
    place(editing.role,next,editing.original)
    close()
  }
  function setWindow(size?: number) {
    const original = editing?.original
    if (!editing || !original) return
    save(editing.role,all => {
      const next = {...all}
      for (const role of roles) next[role] = all[role].map(t => sameModel(t,original) ? {...t,context_window:size} : t)
      return next
    })
    close()
  }
  return <div className="model-settings">
    <UsedModels list={used} providers={providers} refresh={refresh}/>
    <div className="s-head roles-head"><h2>역할</h2></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {catalog?.error && <p className="banner err" role="alert">{catalog.error}</p>}
    {!settings || !displayed ? !result?.error && <p role="status">모델 설정을 읽는 중…</p> : <>
      <p className="s-note">역할마다 위에서부터 씁니다. 한도에 닿거나 거부되면 다음으로 넘어갑니다.</p>
      {roles.map(role => <ModelGroup key={role} role={role} targets={displayed[role]} providers={providers} models={models}
        used={used?.data?.models.filter(m => m.used)} usedFailure={used?.error} place={(next,original) => place(role,next,original)}
        problems={settings.judge_problems} skipped={settings.target_problems?.[role]} error={errors[role]} edit={(kind,original) => setEditing({kind,role,original})}
        change={fn => save(role,all => ({...all,[role]:fn(all[role])}))}/>)}
      <p className="s-note">다음 Task부터 적용 · 대화는 다음 턴부터 · 판정은 다음 호출부터</p>
      {editing?.kind === 'model' && <ModelPicker title={roleName(editing.role)+' 모델'} original={editing.original}
        providers={providers.filter(p => (!p.judge_only || editing.role === 'judge') && accounts?.accounts.some(a => a.provider === p.id && a.logged_in))}
        targets={displayed[editing.role]} models={catalog?.data} changed={refresh} close={close} commit={replace}/>}
      {editing?.kind === 'context' && editing.original && <ContextDialog target={editing.original}
        model={models.find(m => sameModel(m,editing.original!))} close={close} save={setWindow}/>}
    </>}
  </div>
}
