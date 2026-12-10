import { Fragment, useCallback, useRef, useState } from 'react'
import { errorText, request, roleName, type AccountList, type AccountProvider } from './api'
import { IconButton } from './icons'
import { useRead } from './useRead'
import { OrderHandle, reordered } from './SettingsControls'
import { ChatModelSettings } from './ChatModelSettings'
import { ContextDialog, ModelPicker, providerWindow, sameModel, shortWindow, type Model, type Target } from './ModelPicker'
import './models.css'

const roles = ['orchestrator','implementer','reviewer','assistant','reader','judge'] as const
type Role = typeof roles[number]
type Targets = Record<Role,Target[]>
type Settings = {roles: Targets; cached_providers: string[]; judge_problems?: Record<string,string>}
type Editing = {kind: 'model'|'context'; role: Role; original?: Target}
const endpoint = '/api/settings/roles'
const emptyHint: Partial<Record<Role,string>> = {
  assistant:'없으면 대화를 쓸 수 없음', reader:'없으면 웹 읽기 없음', judge:"없으면 목록 밖 접속과 '모두 자동'의 MCP 호출을 거부",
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

function ModelGroup({role, targets, providers, models, problems, error, edit, change}: {
  role: Role; targets: Target[]; providers: AccountProvider[]; models: Model[]
  problems?: Record<string,string>; error?: string; edit: (kind: Editing['kind'], original?: Target) => void
  change: (fn: (list: Target[]) => Target[]) => void
}) {
  const label = roleName(role)
  const single = role === 'assistant'
  function move(from: number, to: number) {
    change(list => reordered(list,from,to))
  }
  return <section className="s-group model-group" aria-labelledby={'role-'+role}>
    <div className="s-head"><h2 id={'role-'+role}>{label}</h2>
      {single && !!targets.length && <small>새 대화의 기본값</small>}
      {!targets.length && emptyHint[role] && <small>{emptyHint[role]}</small>}
      {(!single || !targets.length) && <div className="s-end"><IconButton name="plus" label={label+' 모델 추가'} onClick={() => edit('model')}/></div>}
    </div>
    {error && <div className="banner err" role="alert"><span>{error}</span>
      <IconButton name="refresh" label={label+' 설정 다시 저장'} onClick={() => change(list => list)}/></div>}
    <div>{targets.map((t,i) => {
      const model = models.find(m => sameModel(m,t))
      const provider = providers.find(p => p.id === t.provider)
      const size = t.context_window || providerWindow(model)
      const problem = role === 'judge' && problems?.[t.provider+'/'+t.model]
      const prefix = label+' '+(i+1)+'번째 '
      function update(patch: Partial<Target>) {
        change(list => list.map(other => sameModel(other,t) ? {...other,...patch} : other))
      }
      return <Fragment key={JSON.stringify([t.provider,t.model])}><div className="s-row model-row" data-order-row>
        {single ? <span className="model-indent"/> : <>
          <OrderHandle label={prefix+'순서 변경'} index={i} count={targets.length} move={move}/><span className="model-order">{i+1}</span>
        </>}
        <button className="model-pick" title="모델 바꾸기" onClick={() => edit('model',t)}><b>{t.model}</b><span>{provider?.name || t.provider}</span></button>
        <div className="model-details"><button className="model-provider" aria-label={t.provider+' 모델 바꾸기'} onClick={() => edit('model',t)}>{provider?.name || t.provider}</button>
        {!provider?.judge_only && <InlineSelect name={prefix+'effort'} value={t.effort} options={model?.efforts} save={effort => update({effort})}/>}
        {t.provider === 'codex' && !!model?.service_tiers?.length && <InlineSelect name={prefix+'서비스 등급'} value={t.service_tier === 'default' ? '' : t.service_tier || ''}
          options={['',...(model?.service_tiers || []).filter(v => v && v !== 'default')]} save={tier => update({service_tier:tier || undefined})}/>}
        <span className={'model-window'+(t.context_window ? ' is-set' : '')}
          title={'컨텍스트 '+(size ? size.toLocaleString()+' 토큰' : '모름')+(t.context_window ? ' (지정한 값)' : ' (provider 값)')}>{shortWindow(size)}</span>
        {(!provider?.judge_only || !!size) && <IconButton name="pencil" className="s-hide" label={t.model+' 컨텍스트 크기 지정'} onClick={() => edit('context',t)}/>}</div>
        {!single && <IconButton name="trash" className="s-hide" label={prefix+'지우기'} onClick={() => change(list => list.filter(other => !sameModel(other,t)))}/>}
      </div>{problem && <p className="model-error">{problem}</p>}</Fragment>
    })}</div>
  </section>
}

export function ModelSettings({version, refresh, accounts}: {version: number; refresh: () => void; accounts?: AccountList}) {
  const {result,displayed,save,errors} = useRoleSettings(version,refresh)
  const catalog = useRead<Model[]>('/api/models',version)
  const models = catalog?.data || []
  const [editing,setEditing] = useState<Editing>()
  const close = () => setEditing(undefined)
  const providers = accounts?.providers || []
  const settings = result?.data
  function replace(next: Target) {
    if (!editing) return
    const {role,original} = editing
    save(role,all => {
      const configured = Object.values(all).flat().find(t => sameModel(t,next) && t.context_window)?.context_window
      const target = {...original,...next,context_window:configured}
      return {...all,[role]:original ? all[role].map(t => sameModel(t,original) ? target : t) : [...all[role],target]}
    })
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
    <div className="s-head"><h2>모델</h2></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {catalog?.error && <p className="banner err" role="alert">{catalog.error}</p>}
    {!settings || !displayed ? !result?.error && <p role="status">모델 설정을 읽는 중…</p> : <>
      <p className="s-note">위에서부터 씁니다. 한도에 닿거나 요청이 거부되면 다음으로 넘어갑니다.</p>
      {roles.map(role => <ModelGroup key={role} role={role} targets={displayed[role]} providers={providers} models={models}
        problems={settings.judge_problems} error={errors[role]} edit={(kind,original) => setEditing({kind,role,original})}
        change={fn => save(role,all => ({...all,[role]:fn(all[role])}))}/>)}
      <p className="s-note">다음 Task부터 적용 · 대화는 다음 턴부터 · 판정은 다음 호출부터</p>
      <ChatModelSettings version={version} providers={providers} refresh={refresh}/>
      {editing?.kind === 'model' && <ModelPicker title={roleName(editing.role)+' 모델'} original={editing.original}
        providers={providers.filter(p => (!p.judge_only || editing.role === 'judge') && accounts?.accounts.some(a => a.provider === p.id && a.logged_in))}
        targets={displayed[editing.role]} models={catalog?.data} cached={catalog?.error && !catalog.data ? [] : settings.cached_providers || []}
        changed={refresh} close={close} commit={replace}/>}
      {editing?.kind === 'context' && editing.original && <ContextDialog target={editing.original}
        model={models.find(m => sameModel(m,editing.original!))} close={close} save={setWindow}/>}
    </>}
  </div>
}
