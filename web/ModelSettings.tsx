import { Fragment, useCallback, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { errorText, request, roleName, type AccountList, type AccountProvider } from './api'
import { IconButton } from './icons'
import { useMenu } from './menu'
import { useRead } from './useRead'
import { OrderHandle, reordered } from './SettingsControls'
import { byCompany, checkUsedModels, connections, UsedModels, useUsedModels, type UsedModel } from './UsedModels'
import { ContextDialog, ModelPicker, modelLabel, providerWindow, sameModel, shortWindow, type Model, type Target } from './ModelPicker'
import './models.css'
import { Loading } from './Loading'
import { say } from './text'

const roles = ['orchestrator','implementer','reviewer','reader','assistant','judge'] as const
type Role = typeof roles[number]
type Targets = Record<Role,Target[]>
// target_problems: per role, the targets a call skips for their effort, by provider/model.
type Settings = {roles: Targets; judge_problems?: Record<string,string>; target_problems?: Partial<Record<Role,Record<string,string>>>}
type Editing = {kind: 'model'|'context'; role: Role; original?: Target}
const endpoint = '/api/settings/roles'
const emptyHint: Partial<Record<Role,string>> = {
  assistant:say('선택한 대화 모델만 사용'), reader:say('없으면 웹 읽기 없음'), judge:say('없으면 목록 밖 접속과 \'자동\'의 MCP 호출을 거부'),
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
        const failed = e instanceof Error && 'role' in e && roles.find(r => r === e.role)
        setErrors({[failed || role]:errorText(e)})
      }
    })
  }
  return {result,displayed,save,errors}
}

function InlineSelect({name, value, options, save}: {name: string; value: string; options: string[]; save: (s: string) => void}) {
  return <select className="s-quiet" aria-label={name} value={value} onChange={e => save(e.target.value)}>
    {!options.includes(value) && <option value={value}>{value || say('고르기')}</option>}
    {options.map(v => <option key={v} value={v}>{v || say('기본')}</option>)}
  </select>
}

// A model whose list names no effort takes the one a person writes; an empty field keeps the last.
function EffortField({name, value, save, optional}: {name: string; value: string; save: (s: string) => void; optional:boolean}) {
  return <input key={value} className="s-quiet model-effort" aria-label={name} defaultValue={value} placeholder="effort" size={Math.max(value.length,6)}
    onKeyDown={e => {if (e.key === 'Enter') e.currentTarget.blur()}}
    onBlur={e => {
      const next = e.currentTarget.value.trim()
      if ((next || optional) && next !== value) save(next)
      else e.currentTarget.value = value
    }}/>
}

// Effort for a model picked from the menu: none for a model that takes none; the one it had if the
// new model takes it, or the list says nothing; else high as the role default.
function effortOf(m: UsedModel, had?: string) {
  if (!m.efforts) return m.transport === 'cli' || m.provider.startsWith('custom:') ? '' : had || 'high'
  if (!m.efforts.length || m.efforts.includes('') && !had) return ''
  if (had && m.efforts.includes(had)) return had
  return m.efforts.includes('high') ? 'high' : m.efforts.includes('medium') ? 'medium' : m.efforts[0]
}

/** Roles other than the judge pick from the used models, grouped by company: a model shows once, as every
 * account of its company tries it in the company's order, with how it connects beside it. */
function RoleMenu({label, used, failure, taken, original, choose}: {
  label: string; used: UsedModel[]; failure?: string; taken: Target[]; original?: Target; choose: (m: UsedModel) => void
}) {
  if (!used.length) return failure ? <div className="role-menu" role="menu" aria-label={label}><p role="alert" className="model-error">{failure}</p></div> : null
  const held = (m: UsedModel) => taken.some(t => sameModel(t,m) && !(original && sameModel(t,original)))
  return <div className="role-menu" role="menu" aria-label={label}>{byCompany(used, m => !!original && sameModel(original,m)).map(g => <Fragment key={g.id}>
    <h5>{g.name}</h5>
    {g.models.map(({model:m,same}) => <button key={m.model} role="menuitem" aria-current={!!original && same.some(s => sameModel(original,s)) || undefined}
      disabled={same.some(held)} onClick={() => choose(m)}>
      <span title={m.model}>{modelLabel(m.model,m.provider)}</span><small>{connections(same)}</small><small>{shortWindow(m.context_window)}</small></button>)}</Fragment>)}</div>
}

function ModelGroup({role, targets, providers, models, used, usedFailure, problems, skipped, error, edit, place, change}: {
  role: Role; targets: Target[]; providers: AccountProvider[]; models: Model[]; used?: UsedModel[]; usedFailure?: string
  problems?: Record<string,string>; skipped?: Record<string,string>; error?: string; edit: (kind: Editing['kind'], original?: Target) => void
  place: (next: Target, original?: Target) => void; change: (fn: (list: Target[]) => Target[]) => void
}) {
  const label = role === 'assistant' ? say('대화 대체') : roleName(role)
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
    <RoleMenu label={say('{label} 모델', {label})} used={used || []} failure={usedFailure} taken={targets} original={original} choose={m => choose(m,original)}/>
  return <section className="s-group model-group" aria-labelledby={'role-'+role} ref={box} onKeyDown={keys}>
    <div className="s-head"><h2 id={'role-'+role}>{label}</h2>
      {!targets.length && <small>{emptyHint[role] ?? say('없으면 Task를 돌릴 수 없음')}</small>}
      {(judge || used?.length !== 0 || usedFailure) && <div className="s-end"><IconButton name="plus" label={say('{label} 모델 추가', {label})} aria-haspopup={judge ? undefined : 'menu'}
        aria-expanded={judge ? undefined : show && !replacing} onClick={e => pick(e)}/>{menu()}</div>}
    </div>
    {role === 'assistant' && <p className="s-note">{say('대화에서 선택한 모델을 먼저 시도하고 한도 소진·인증 거부 시 아래 순서로 대화와 도구 기록을 넘깁니다.')}</p>}
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={say('{label} 설정 다시 저장', {label})} onClick={() => change(list => list)}/></div>}
    <div>{targets.map((t,i) => {
      const model = models.find(m => sameModel(m,t))
      const provider = providers.find(p => p.id === t.provider)
      const size = t.context_window || providerWindow(model)
      const problem = role === 'judge' && problems?.[t.provider+'/'+t.model] || skipped?.[t.provider+'/'+t.model]
      const prefix = say('{label} {n}번째', {label, n: i+1}) + ' '
      function update(patch: Partial<Target>) {
        change(list => list.map(other => sameModel(other,t) ? {...other,...patch} : other))
      }
      const tiers = model?.service_tiers?.filter(v => v && v !== 'default') ?? []
      const fast = t.service_tier === 'priority'
      const sizeLabel = say('{name} 컨텍스트 크기 지정', {name: modelLabel(t.model,t.provider)})
      // Every row has the same cells, empty where a model takes no such setting, so the columns line up.
      return <Fragment key={JSON.stringify([t.provider,t.model])}><div className="s-row model-row" data-order-row>
        <OrderHandle label={prefix+say('순서 변경')} index={i} count={targets.length} move={move}/><span className="model-order">{i+1}</span>
        {(fast || tiers.includes('priority')) && tiers.every(v => v === 'priority') ? <IconButton name="fast" className={fast ? 'model-fast' : undefined} aria-pressed={fast}
          label={prefix+say('우선 처리')} title={fast ? say('우선 처리 · 누르면 기본') : say('기본 · 누르면 우선 처리')}
          onClick={() => update({service_tier:fast ? undefined : 'priority'})}/> : <span/>}
        <button className="model-pick" title={(provider?.name || t.provider)+' · '+say('{name} 모델 바꾸기', {name: t.model})} aria-haspopup={judge ? undefined : 'menu'} onClick={e => pick(e,t)}>
          <b>{modelLabel(t.model,t.provider)}</b><span>{provider?.name || t.provider}{provider?.transport === 'cli' ? ' · CLI' : ' · API'}</span></button>
        <span className="model-effort-cell">{!provider?.judge_only && (!model?.efforts ? <EffortField optional={provider?.transport === 'cli' || t.provider.startsWith('custom:')} name={prefix+'effort'} value={t.effort} save={effort => update({effort})}/> :
          !!model.efforts.length && <InlineSelect name={prefix+'effort'} value={t.effort} options={model.efforts} save={effort => update({effort})}/>)}</span>
        {size ? <button className={'model-window'+(t.context_window ? ' is-set' : '')} aria-label={sizeLabel} onClick={() => edit('context',t)}
          title={(t.context_window ? say('컨텍스트 {size} 토큰 (지정한 값)', {size: size.toLocaleString()}) : say('컨텍스트 {size} 토큰 (provider 값)', {size: size.toLocaleString()}))+' · '+say('누르면 바꾸기')}>{shortWindow(size)}</button> :
          provider?.judge_only ? <span/> : <IconButton name="pencil" className="s-hide" label={sizeLabel} title={say('컨텍스트 크기 모름 · 누르면 지정')} onClick={() => edit('context',t)}/>}
        <IconButton name="trash" className="s-hide" label={prefix+say('지우기')} onClick={() => change(list => list.filter(other => !sameModel(other,t)))}/>
        {menu(t)}
      </div>{tiers.some(v => v !== 'priority') && <label className="s-note">{say('서비스 등급')}{' '}<InlineSelect name={prefix+say('서비스 등급')} value={t.service_tier === 'default' ? '' : t.service_tier || ''}
        options={['',...tiers]} save={tier => update({service_tier:tier || undefined})}/></label>}
      {problem && <p className="model-error">{problem}</p>}</Fragment>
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
  return <div className="model-settings" data-setting="roles">
    <UsedModels list={used} providers={providers} refresh={refresh}/>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {catalog?.error && <p className="banner err" role="alert">{catalog.error}</p>}
    {!settings || !displayed ? !result?.error && <Loading label={say('모델 설정을 읽는 중…')}/> : <>
      {roles.map(role => <ModelGroup key={role} role={role} targets={displayed[role]} providers={providers} models={models}
        used={used?.data?.models.filter(m => m.used)} usedFailure={used?.error} place={(next,original) => place(role,next,original)}
        problems={settings.judge_problems} skipped={settings.target_problems?.[role]} error={errors[role]} edit={(kind,original) => setEditing({kind,role,original})}
        change={fn => save(role,all => ({...all,[role]:fn(all[role])}))}/>)}
      {editing?.kind === 'model' && <ModelPicker title={say('{name} 모델', {name: roleName(editing.role)})} original={editing.original}
        providers={providers.filter(p => p.transport!=='cli' && (!p.judge_only || editing.role === 'judge') && accounts?.accounts.some(a => a.provider === p.id && a.logged_in))}
        targets={displayed[editing.role]} models={catalog?.data} changed={refresh} close={close} commit={replace}/>}
      {editing?.kind === 'context' && editing.original && <ContextDialog target={editing.original}
        model={models.find(m => sameModel(m,editing.original!))} close={close} save={setWindow}/>}
    </>}
  </div>
}
