import { Fragment, useCallback, useRef, useState, type ReactNode } from 'react'
import { Popover, type PopoverTriggerRenderProps } from '@astryxdesign/core/Popover'
import { errorText, request, roleName, type AccountList, type AccountProvider } from './api'
import { Icon, IconButton } from './icons'
import { InnerPage, LineName, OpenRow } from './Setting'
import { innerPath, settingRows } from './settingRows'
import { useRead } from './useRead'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'
import { connectionOf } from './connection'
import { byCompany, checkUsedModels, UsedModels, useUsedModels, waysTo, type UsedModel } from './UsedModels'
import { ModelList } from './ChatModel'
import { modelLabel, providerWindow, sameModel, serverName, shortWindow, targetLabel, type Model, type Target } from './models'
import { renew, renewal } from './NewModels'
import { roles, rolesPath, type Newer, type Role, type RoleSettings, type Targets } from './roles'
import './models.css'
import { Loading } from './Loading'
import { toastFailure } from './Toast'
import { say } from './text'

type Editing = {role: Role; original: Target}
const abouts: Record<Role,string> = {
  orchestrator:say('일을 나누고 결과를 확인합니다. 대화하던 모델이 막히면 이어받습니다'), implementer:say('파일을 만들고 고칩니다'), reviewer:say('Task의 결과를 따로 검토합니다'),
  reader:say('웹과 외부 자료를 읽습니다'), judge:say('명령이나 도구를 써도 되는지 판단하고, 대화 제목과 커밋 글을 씁니다'),
}
/** What is left undone while the list of a role is empty. */
const undone: Record<Role,string> = {
  orchestrator:say('없으면 Task를 돌리지 못하고, 막힌 대화를 이어받지 않습니다'), implementer:say('없으면 Task를 돌리지 못하고, 대화 모델이 큰 일도 직접 합니다'), reviewer:say('없으면 Task를 돌리지 못합니다'),
  reader:say('없으면 웹과 외부 자료를 읽지 못합니다'), judge:say('없으면 판단이 필요한 일은 막거나 사람에게 묻습니다'),
}
const notes: Partial<Record<Role,string>> = {
  orchestrator:say('대화에서 고른 모델의 한도가 다 차거나 인증이 거부되면 이 순서대로 이어받습니다. 그러면 그 대화의 내용과 도구 기록도 이어받는 회사로 갑니다. 여기에 없는 회사로는 이어가지 않습니다.'),
  implementer:say('대화에서도 여러 파일을 고치고 시험하는 큰 일은 이 모델이 하고, 대화 모델은 지시하고 확인합니다. 첫 모델이 대화 모델과 같으면 맡기지 않습니다. 대화 모델보다 싼 모델을 두면 사용량이 줄 수 있고, 값이 비슷하거나 더 비싸면 늘 수 있습니다.'),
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
    const settings = await request<RoleSettings>(path,undefined,signal)
    if (!signal?.aborted && revision === submitted.current) {
      current.current = undefined
      setDraft(undefined)
    }
    return settings
  },[])
  const result = useRead(rolesPath,version,read)
  const kept = result?.data?.roles, displayed = draft ?? kept
  function send(role: Role, next: Targets, changed: Partial<Record<Role,Target[] | null>>) {
    current.current = next
    setDraft(next)
    const revision = ++submitted.current
    queue.current = queue.current.then(async () => {
      try {
        await request(rolesPath,{roles:changed},undefined,'PUT')
        saved.current = revision
        setErrors({})
        refresh()
      } catch (e) {
        const failed = e instanceof Error && 'role' in e && roles.find(r => r === e.role)
        setErrors({[failed || role]:errorText(e)})
      }
    })
  }
  // Only the lists that are not as the server has them go, for it may write the others meanwhile.
  function save(role: Role, edit: (targets: Targets) => Targets) {
    if (!kept || !displayed) return
    const next = edit(current.current ?? displayed)
    send(role,next,Object.fromEntries(roles.filter(r => r === role || next[r] !== kept[r]).map(r => [r,next[r]])))
  }
  /** Leaves the list of a role to Theora, which writes it anew. */
  function reset(role: Role) {
    if (displayed) send(role,{...current.current ?? displayed,[role]:[]},{[role]:null})
  }
  return {result,displayed,save,reset,errors}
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

// Effort for a model picked from the list: none for a model that takes none; the one it had if the
// new model takes it, or the list says nothing; else the default of the role.
function effortOf(m: UsedModel, usual: string, had?: string) {
  if (m.judge_only) return ''
  if (!m.efforts) return m.transport === 'cli' || m.provider.startsWith('custom:') ? '' : had || usual
  if (!m.efforts.length || m.efforts.includes('') && !had) return ''
  return [had, usual, 'medium'].find(e => e && m.efforts!.includes(e)) ?? m.efforts[0]
}

/** Opens the used models a role can take over its button, grouped by company: a model shows once, as every
 * account of its company tries it in the company's order, with how it connects beside it. */
function RolePick({role, label, used, failure, targets, original, choose, children}: {
  role: Role; label: string; used?: UsedModel[]; failure?: string; targets: Target[]; original?: Target; choose: (m: UsedModel) => void
  children: (trigger: PopoverTriggerRenderProps) => ReactNode
}) {
  const [open,setOpen] = useState(false)
  const held = (m: UsedModel) => targets.some(t => sameModel(t,m) && !(original && sameModel(t,original)))
  const list = () => <ModelList recent={[]} groups={byCompany(used!, m => !!original && sameModel(original,m)).map(g => ({...g, rows:g.models.map(({model:m,same}) => ({
    id:m.provider+'/'+m.model, name:modelLabel(m.model), title:m.model, on:!!original && same.some(s => sameModel(original,s)),
    side:[waysTo(same,role === 'judge').join(', '), shortWindow(m.context_window)].filter(Boolean).join(' · '),
    off:same.some(held) ? say('이미 이 역할에 있는 모델입니다') : undefined,
    run:() => {setOpen(false); choose(m)},
  }))}))}/>
  return <Popover label={label} alignment={original ? 'start' : 'end'} padding={0} hasCloseButton={false} className="pick-pop role-models" isOpen={open}
    onOpenChange={show => {if (show) checkUsedModels(); setOpen(show)}}
    content={open && (failure && !used?.length ? <p className="pick-none model-error" role="alert">{failure}</p> : used ? list() : <Loading/>)}>{children}</Popover>
}

/** What the line of a role says of its models: the first, and how many come after it. */
function short(targets: Target[]): string {
  if (!targets.length) return say('비어 있음')
  const first = targetLabel(targets[0])
  return targets.length > 1 ? say('{name} 외 {n}개', {name: first, n: targets.length - 1}) : first
}

function ModelGroup({role, targets, auto, go, providers, models, used, usedFailure, problems, skipped, error, resize, place, change, reset, again, back}: {
  /** It is still as Theora wrote it. */ auto: boolean; go: (address: string) => void
  /** Leaves the role to Theora. */ reset: () => void; /** Saves what could not be saved. */ again: () => void
  back: () => void; role: Role; targets: Target[]; providers: AccountProvider[]; models: Model[]; used?: UsedModel[]; usedFailure?: string
  problems?: Record<string,string>; skipped?: Record<string,string>; error?: string; resize: (original: Target) => void
  place: (next: Target, original?: Target) => void; change: (fn: (list: Target[]) => Target[]) => void
}) {
  const label = settingRows[role].name
  function move(from: number, to: number) {
    change(list => reordered(list,from,to))
  }
  function choose(m: UsedModel, original?: Target) {
    const tier = original?.service_tier
    const tiers = models.find(other => sameModel(other,m))?.service_tiers
    place({provider:m.provider, model:m.model, effort:effortOf(m,role === 'judge' ? 'low' : 'high',original?.effort),
      service_tier:tier && tiers?.includes(tier) ? tier : undefined}, original)
  }
  const pick = {role, label, used, failure:usedFailure, targets}
  const mute = role === 'judge' && targets.length > 0 && targets.every(t => providers.find(p => p.id === t.provider)?.judge_only)
  return <InnerPage title={label} note={targets.length ? abouts[role] : undone[role]} back={back} end={<>
    {!auto && <button type="button" className="btn" onClick={reset}>{say('자동 설정으로 채우기')}</button>}
    {(used?.length !== 0 || usedFailure) && <RolePick {...pick} choose={m => choose(m)}>
      {trigger => <button type="button" className="btn" aria-label={say('{label} 추가', {label})} {...trigger}><Icon name="plus"/>{say('추가')}</button>}</RolePick>}</>}><section className="model-group" aria-label={label}>
    {notes[role] && <p className="s-note">{notes[role]}</p>}
    {mute && <p className="s-note" role="status">{say('판단만 하는 모델뿐이라 대화 제목, 커밋 글, 허락 카드의 쉬운 설명을 쓰지 못합니다. 글을 쓸 수 있는 모델을 더하세요.')}</p>}
    {auto && targets.length > 0 && <p className="s-note">{say('자동 설정이 회사마다 모델 하나씩 적은 목록입니다. 회사를 더 연결하면 이어서 적고, 직접 고치면 더는 바꾸지 않습니다.')}{' '}<button type="button" className="s-text" onClick={() => go('/settings/accounts#companies')}>{say('회사 순서 바꾸기')}</button></p>}
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={say('{label} 설정 다시 저장', {label})} onClick={again}/></div>}
    <div>{targets.map((t,i) => {
      const model = models.find(m => sameModel(m,t))
      const provider = providers.find(p => p.id === t.provider)
      // Every account of the company tries the model, so the row tells of all that can answer it.
      const own = used?.find(m => sameModel(m,t)), ways = own ? waysTo([own],role === 'judge') : provider ? [connectionOf(provider)] : []
      const company = serverName(t.provider) ? '' : provider?.group_name || provider?.name || t.provider
      const size = t.context_window || providerWindow(model)
      const problem = role === 'judge' && problems?.[t.provider+'/'+t.model] || skipped?.[t.provider+'/'+t.model]
      const prefix = say('{label} {n}번째', {label, n: i+1}) + ' '
      function update(patch: Partial<Target>) {
        change(list => list.map(other => sameModel(other,t) ? {...other,...patch} : other))
      }
      const tiers = model?.service_tiers?.filter(v => v && v !== 'default') ?? []
      const fast = t.service_tier === 'priority'
      const sizeLabel = say('{name} 컨텍스트 크기 지정', {name: targetLabel(t)})
      // Every row has the same cells, empty where a model takes no such setting, so the columns line up.
      return <Fragment key={JSON.stringify([t.provider,t.model])}><div className="s-row model-row" data-order-row>
        <OrderHandle label={prefix+say('순서 변경')} index={i} count={targets.length} move={move}/><span className="model-order">{i+1}</span>
        {(fast || tiers.includes('priority')) && tiers.every(v => v === 'priority') ? <IconButton name="fast" className={fast ? 'model-fast' : undefined} aria-pressed={fast}
          label={prefix+say('우선 처리')} title={fast ? say('우선 처리 · 누르면 기본') : say('기본 · 누르면 우선 처리')}
          onClick={() => update({service_tier:fast ? undefined : 'priority'})}/> : <span/>}
        <RolePick {...pick} original={t} choose={m => choose(m,t)}>{trigger => <button className="model-pick" title={(provider?.name || t.provider)+' · '+say('{name} 모델 바꾸기', {name: t.model})} {...trigger}>
          <b>{targetLabel(t)}</b><span>{[company, ways.join(', ')].filter(Boolean).join(' · ')}</span></button>}</RolePick>
        <span className="model-effort-cell">{!provider?.judge_only && (!model?.efforts ? <EffortField optional={provider?.transport === 'cli' || t.provider.startsWith('custom:')} name={prefix+'effort'} value={t.effort} save={effort => update({effort})}/> :
          !!model.efforts.length && <InlineSelect name={prefix+'effort'} value={t.effort} options={model.efforts} save={effort => update({effort})}/>)}</span>
        {size ? <button className={'model-window'+(t.context_window ? ' is-set' : '')} aria-label={sizeLabel} onClick={() => resize(t)}
          title={(t.context_window ? say('컨텍스트 {size} 토큰 (지정한 값)', {size: size.toLocaleString()}) : say('컨텍스트 {size} 토큰 (provider 값)', {size: size.toLocaleString()}))+' · '+say('누르면 바꾸기')}>{shortWindow(size)}</button> :
          provider?.judge_only ? <span/> : <IconButton name="pencil" className="s-hide" label={sizeLabel} title={say('컨텍스트 크기 모름 · 누르면 지정')} onClick={() => resize(t)}/>}
        <IconButton name="trash" className="s-hide" label={prefix+say('지우기')} onClick={() => change(list => list.filter(other => !sameModel(other,t)))}/>
      </div>{tiers.some(v => v !== 'priority') && <label className="s-note">{say('서비스 등급')}{' '}<InlineSelect name={prefix+say('서비스 등급')} value={t.service_tier === 'default' ? '' : t.service_tier || ''}
        options={['',...tiers]} save={tier => update({service_tier:tier || undefined})}/></label>}
      {problem && <p className="model-error">{problem}</p>}</Fragment>
    })}</div>
  </section></InnerPage>
}

function ContextDialog({target, model, close, save}: {
  target: Target; model?: Model; close: () => void; save: (n?: number) => void
}) {
  const [value,setValue] = useState(target.context_window?.toString() || '')
  const listed = providerWindow(model)
  const digits = value.replace(/[,\s_]/g,'')
  const size = Number(digits)
  const valid = /^\d+$/.test(digits) && Number.isSafeInteger(size) && size > 0
  return <SettingsDialog title={say('{name} 컨텍스트 크기', {name: targetLabel(target)})} close={close} footer={<>
    <button className="s-text" onClick={() => save()}>{say('provider 값으로')}</button>
    <button className="s-text" onClick={close}>{say('취소')}</button>
    <button className="s-text primary" disabled={!valid} onClick={() => save(size)}>{say('저장')}</button>
  </>}>
    <p className="s-note">{listed ? say('provider가 알려 준 값은 {size}입니다.', {size: listed.toLocaleString()}) : say('provider가 알려 준 값은 없습니다.')} {say('지정하면 이 모델을 쓰는 모든 역할에 적용됩니다.')}</p>
    <label className="s-field">{say('토큰')}<input inputMode="numeric" data-autofocus placeholder={listed?.toString()} value={value} onChange={e => setValue(e.target.value)}/></label>
  </SettingsDialog>
}

export function ModelSettings({version, refresh, accounts, inner, go}: {version: number; refresh: () => void; accounts?: AccountList; inner: string; go: (address: string) => void}) {
  const {result,displayed,save,reset,errors} = useRoleSettings(version,refresh)
  const catalog = useRead<Model[]>('/api/models',version)
  const used = useUsedModels(version)
  const models = catalog?.data || []
  const [editing,setEditing] = useState<Editing>(), [renewing,setRenewing] = useState(false)
  const close = () => setEditing(undefined)
  const providers = accounts?.providers || []
  const settings = result?.data
  async function take(n: Newer) {
    setRenewing(true)
    try {await renew(n); refresh()} catch (e) {toastFailure(e)} finally {setRenewing(false)}
  }
  // A model keeps the context size another role gave it.
  function place(role: Role, next: Target, original?: Target) {
    save(role,all => {
      const configured = roles.flatMap(r => all[r]).find(t => sameModel(t,next) && t.context_window)?.context_window
      const target = {...original,...next,context_window:configured}
      return {...all,[role]:original ? all[role].map(t => sameModel(t,original) ? target : t) : [...all[role],target]}
    })
  }
  function setWindow({role, original}: Editing, size?: number) {
    save(role,all => {
      const next = {...all}
      for (const role of roles) if (all[role].some(t => sameModel(t,original))) next[role] = all[role].map(t => sameModel(t,original) ? {...t,context_window:size} : t)
      return next
    })
    close()
  }
  /** Why a role does not go as it is written: a save that was turned down, or a model that is skipped. */
  const wrong = (role: Role) => errors[role] || displayed?.[role].map(t => role === 'judge' && settings?.judge_problems?.[t.provider+'/'+t.model] || settings?.target_problems?.[role]?.[t.provider+'/'+t.model]).find(Boolean)
  const line = (role: Role) => <OpenRow key={role} of={role} page={role} note={displayed![role].length ? abouts[role] : undone[role]} end={short(displayed![role])} bad={wrong(role)} open={() => go(innerPath(role))}/>
  const failures = <>{result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {catalog?.error && <p className="banner err" role="alert">{catalog.error}</p>}
    {settings?.unsettled && <p className="banner err" role="alert">{settings.unsettled}</p>}</>
  const loading = (!settings || !displayed) && !result?.error && <Loading label={say('모델 설정을 읽는 중…')}/>
  const role = roles.find(r => r === inner)
  if (role && settings && displayed) return <div className="model-settings">
    <ModelGroup key={role} role={role} targets={displayed[role]} auto={!!settings.auto?.includes(role) && displayed === settings.roles} go={go} providers={providers} models={models} back={() => go('/settings/models')}
      used={used?.data?.models.filter(m => m.used && (role === 'judge' ? m.transport !== 'cli' : !m.judge_only))} usedFailure={used?.error} place={(next,original) => place(role,next,original)}
      problems={settings.judge_problems} skipped={settings.target_problems?.[role]} error={Object.values(errors)[0]} resize={original => setEditing({role,original})}
      change={fn => save(role,all => ({...all,[role]:fn(all[role])}))} reset={() => reset(role)} again={() => save(role,all => all)}/>
    {failures}
    {editing && <ContextDialog target={editing.original} model={models.find(m => sameModel(m,editing.original))} close={close} save={size => setWindow(editing,size)}/>}
  </div>
  return <div className="model-settings">
    {!!settings?.newer?.length && <section className="s-group" aria-label={say('새 버전의 모델')}><div className="s-head"><h2>{say('새 버전의 모델')}</h2><small>{say('바꾸기 전까지는 지금 버전을 계속 씁니다')}</small></div>
      {settings.newer.map(n => <div className="s-row" key={n.provider+'/'+n.model}><LineName name={renewal(n)} note={n.roles.map(r => roleName(r)).join(' · ')}/>
        <button type="button" className="btn s-end" aria-label={say('{model} 새 버전으로 바꾸기', {model: targetLabel(n)})} disabled={renewing} onClick={() => void take(n)}>{say('새 버전으로 바꾸기')}</button></div>)}</section>}
    <UsedModels list={used} providers={providers} refresh={refresh}/>
    {failures}{loading}
    {settings && displayed && <section className="s-group"><div className="s-head"><h2>{say('역할마다 쓰는 모델')}</h2><small>{say('목록에 있는 모델만 순서대로 씁니다')}</small></div>{roles.map(line)}</section>}
  </div>
}
