import { Fragment, useCallback, useRef, useState, type ReactNode } from 'react'
import { Popover, type PopoverTriggerRenderProps } from '@astryxdesign/core/Popover'
import { errorText, request, type AccountList, type AccountProvider } from './api'
import { Icon, IconButton } from './icons'
import { InnerPage, OpenRow } from './Setting'
import { innerPath, settingRows } from './settingRows'
import { useRead } from './useRead'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'
import { connectionOf } from './connection'
import { byCompany, checkUsedModels, UsedModels, useUsedModels, waysTo, type UsedModel } from './UsedModels'
import { ModelList } from './ChatModel'
import { modelLabel, providerWindow, sameModel, shortWindow, type Model, type Target } from './models'
import './models.css'
import { Loading } from './Loading'
import { say } from './text'

// Who works on a Task, and who stands by a conversation.
const workers = ['orchestrator','implementer','reviewer'] as const, helpers = ['reader','assistant','judge'] as const
const roles = [...workers,...helpers]
type Role = typeof roles[number]
// alone: the person took out every model that would take a conversation over. While nobody chose any the list is empty too.
type Targets = Record<Role,Target[]> & {alone?: boolean}
// target_problems: per role, the targets a call skips for their effort, by provider/model.
// auto: what the roles that are empty use now.
type Settings = {roles: Targets; auto?: Partial<Record<Role,Target[]>>; judge_problems?: Record<string,string>; target_problems?: Partial<Record<Role,Record<string,string>>>}
type Editing = {role: Role; original: Target}
const endpoint = '/api/settings/roles'
/** The targets with the models that the person chose for a role. Of a conversation's fallback none is a choice as well. */
const chosen = (all: Targets, role: Role, list: Target[]): Targets => ({...all,[role]:list,...role === 'assistant' && {alone:!list.length}})
const abouts: Record<Role,string> = {
  orchestrator:say('Task를 나누고 이끕니다'), implementer:say('코드를 씁니다'), reviewer:say('결과를 검토합니다'),
  reader:say('웹과 외부 자료를 읽습니다'), assistant:say('고른 모델의 한도가 끝나면 이어받습니다'), judge:say('도구를 써도 되는지 판단합니다'),
}
const emptyHint: Partial<Record<Role,string>> = {
  assistant:say('선택한 대화 모델만 사용'), reader:say('없으면 웹 읽기 없음'), judge:say('자동 · 판정 전용 계정이나 빠른 모델'),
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
  return <Popover label={say('{label} 모델', {label})} alignment={original ? 'start' : 'end'} padding={0} hasCloseButton={false} className="pick-pop role-models" isOpen={open}
    onOpenChange={show => {if (show) checkUsedModels(); setOpen(show)}}
    content={open && (failure && !used?.length ? <p className="pick-none model-error" role="alert">{failure}</p> : used ? list() : <Loading/>)}>{children}</Popover>
}

/** What the line of a role says of its models: the first, and how many come after it. auto: those that fill it while it is empty. */
function short(role: Role, targets: Target[], auto: Target[] = []): string {
  if (!targets.length) return auto.length ? say('자동 · {models}', {models: short(role,auto)}) : emptyHint[role] ?? noTask
  const first = modelLabel(targets[0].model)
  return targets.length > 1 ? say('{name} 외 {n}개', {name: first, n: targets.length - 1}) : first
}
const noTask = say('없으면 Task를 돌릴 수 없음')

/** What fills a role that the person left empty, in the order it is tried. */
function AutoModels({targets, providers, go}: {targets: Target[]; providers: AccountProvider[]; go: (address: string) => void}) {
  return <><p className="s-note">{say('연결한 회사마다 모델 하나씩 저절로 채웠습니다. 새 버전이 나오면 따라갑니다.')}{' '}<button type="button" className="s-text" onClick={() => go('/settings/accounts#companies')}>{say('순서와 주력 모델 바꾸기')}</button></p>
    {targets.map((t,i) => <div className="s-row" key={t.provider+'/'+t.model}><span className="model-order">{i+1}</span><span className="s-name" title={t.model}>{modelLabel(t.model)}</span>
      <small className="s-end">{[providers.find(p => p.id === t.provider)?.name || t.provider,t.effort].filter(Boolean).join(' · ')}</small></div>)}</>
}

function ModelGroup({role, targets, auto, alone, go, providers, models, used, usedFailure, problems, skipped, error, resize, place, change, reset, again, back}: {
  /** What fills it while it is empty. */ auto: Target[]; /** The person took all of them out. */ alone: boolean; go: (address: string) => void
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
  const filled = !targets.length && auto.length > 0
  return <InnerPage title={label} note={targets.length || filled ? abouts[role] : emptyHint[role] ?? noTask} back={back} end={filled ? <button type="button" className="btn" onClick={() => change(() => auto)}>{say('직접 정하기')}</button> : <>
    {(targets.length > 0 || alone) && <button type="button" className="btn" onClick={reset}>{say('자동으로 되돌리기')}</button>}
    {(used?.length !== 0 || usedFailure) && <RolePick {...pick} choose={m => choose(m)}>
      {trigger => <button type="button" className="btn" aria-label={say('{label} 모델 추가', {label})} {...trigger}><Icon name="plus"/>{say('추가')}</button>}</RolePick>}</>}><section className="model-group" aria-label={label}>
    {role === 'assistant' && (filled || targets.length > 0) && <p className="s-note">{say('대화에서 고른 모델의 한도가 다 차거나 인증이 거부되면 아래 순서로 이어받습니다. 그러면 그 대화의 내용과 도구 기록도 이어받는 회사로 갑니다. 원하지 않는 회사는 직접 정해서 빼세요.')}</p>}
    {filled && <AutoModels targets={auto} providers={providers} go={go}/>}
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={say('{label} 설정 다시 저장', {label})} onClick={again}/></div>}
    <div>{targets.map((t,i) => {
      const model = models.find(m => sameModel(m,t))
      const provider = providers.find(p => p.id === t.provider)
      // Every account of the company tries the model, so the row tells of all that can answer it.
      const own = used?.find(m => sameModel(m,t)), ways = own ? waysTo([own],role === 'judge') : provider ? [connectionOf(provider)] : []
      const size = t.context_window || providerWindow(model)
      const problem = role === 'judge' && problems?.[t.provider+'/'+t.model] || skipped?.[t.provider+'/'+t.model]
      const prefix = say('{label} {n}번째', {label, n: i+1}) + ' '
      function update(patch: Partial<Target>) {
        change(list => list.map(other => sameModel(other,t) ? {...other,...patch} : other))
      }
      const tiers = model?.service_tiers?.filter(v => v && v !== 'default') ?? []
      const fast = t.service_tier === 'priority'
      const sizeLabel = say('{name} 컨텍스트 크기 지정', {name: modelLabel(t.model)})
      // Every row has the same cells, empty where a model takes no such setting, so the columns line up.
      return <Fragment key={JSON.stringify([t.provider,t.model])}><div className="s-row model-row" data-order-row>
        <OrderHandle label={prefix+say('순서 변경')} index={i} count={targets.length} move={move}/><span className="model-order">{i+1}</span>
        {(fast || tiers.includes('priority')) && tiers.every(v => v === 'priority') ? <IconButton name="fast" className={fast ? 'model-fast' : undefined} aria-pressed={fast}
          label={prefix+say('우선 처리')} title={fast ? say('우선 처리 · 누르면 기본') : say('기본 · 누르면 우선 처리')}
          onClick={() => update({service_tier:fast ? undefined : 'priority'})}/> : <span/>}
        <RolePick {...pick} original={t} choose={m => choose(m,t)}>{trigger => <button className="model-pick" title={(provider?.name || t.provider)+' · '+say('{name} 모델 바꾸기', {name: t.model})} {...trigger}>
          <b>{modelLabel(t.model)}</b><span>{[provider?.group_name || provider?.name || t.provider,...ways.length ? [ways.join(', ')] : []].join(' · ')}</span></button>}</RolePick>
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
  return <SettingsDialog title={say('{name} 컨텍스트 크기', {name: modelLabel(target.model)})} close={close} footer={<>
    <button className="s-text" onClick={() => save()}>{say('provider 값으로')}</button>
    <button className="s-text" onClick={close}>{say('취소')}</button>
    <button className="s-text primary" disabled={!valid} onClick={() => save(size)}>{say('저장')}</button>
  </>}>
    <p className="s-note">{listed ? say('provider가 알려 준 값은 {size}입니다.', {size: listed.toLocaleString()}) : say('provider가 알려 준 값은 없습니다.')} {say('지정하면 이 모델을 쓰는 모든 역할에 적용됩니다.')}</p>
    <label className="s-field">{say('토큰')}<input inputMode="numeric" data-autofocus placeholder={listed?.toString()} value={value} onChange={e => setValue(e.target.value)}/></label>
  </SettingsDialog>
}

export function ModelSettings({version, refresh, accounts, inner, go}: {version: number; refresh: () => void; accounts?: AccountList; inner: string; go: (address: string) => void}) {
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
      const configured = roles.flatMap(r => all[r]).find(t => sameModel(t,next) && t.context_window)?.context_window
      const target = {...original,...next,context_window:configured}
      return chosen(all,role,original ? all[role].map(t => sameModel(t,original) ? target : t) : [...all[role],target])
    })
  }
  function setWindow({role, original}: Editing, size?: number) {
    save(role,all => {
      const next = {...all}
      for (const role of roles) next[role] = all[role].map(t => sameModel(t,original) ? {...t,context_window:size} : t)
      return next
    })
    close()
  }
  /** Why a role does not go as it is written: a save that was turned down, or a model that is skipped. */
  const wrong = (role: Role) => errors[role] || displayed?.[role].map(t => role === 'judge' && settings?.judge_problems?.[t.provider+'/'+t.model] || settings?.target_problems?.[role]?.[t.provider+'/'+t.model]).find(Boolean)
  const alone = (role: Role) => role === 'assistant' && !!displayed?.alone, auto = (role: Role) => !alone(role) && settings?.auto?.[role] || []
  const line = (role: Role) => <OpenRow key={role} of={role} page={role} note={abouts[role]} end={short(role,displayed![role],auto(role))} bad={wrong(role)} open={() => go(innerPath(role))}/>
  const failures = <>{result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {catalog?.error && <p className="banner err" role="alert">{catalog.error}</p>}</>
  const loading = (!settings || !displayed) && !result?.error && <Loading label={say('모델 설정을 읽는 중…')}/>
  const role = roles.find(r => r === inner)
  if (role && settings && displayed) return <div className="model-settings">
    <ModelGroup key={role} role={role} targets={displayed[role]} auto={auto(role)} alone={alone(role)} go={go} providers={providers} models={models} back={() => go('/settings/models')}
      used={used?.data?.models.filter(m => m.used && (role === 'judge' ? m.transport !== 'cli' : !m.judge_only))} usedFailure={used?.error} place={(next,original) => place(role,next,original)}
      problems={settings.judge_problems} skipped={settings.target_problems?.[role]} error={Object.values(errors)[0]} resize={original => setEditing({role,original})}
      change={fn => save(role,all => chosen(all,role,fn(all[role])))} reset={() => save(role,all => ({...all,[role]:[],alone:role !== 'assistant' && all.alone}))} again={() => save(role,all => all)}/>
    {failures}
    {editing && <ContextDialog target={editing.original} model={models.find(m => sameModel(m,editing.original))} close={close} save={size => setWindow(editing,size)}/>}
  </div>
  return <div className="model-settings">
    <UsedModels list={used} providers={providers} refresh={refresh}/>
    {failures}{loading}
    {settings && displayed && <>
      <section className="s-group"><div className="s-head"><h2>{say('Task를 맡는 모델')}</h2></div>{workers.map(line)}</section>
      <section className="s-group"><div className="s-head"><h2>{say('대화를 돕는 모델')}</h2></div>{helpers.map(line)}</section>
    </>}
  </div>
}
