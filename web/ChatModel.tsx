import { useMemo, useState } from 'react'
import { tip, useActions, useOffers } from './actions'
import { accountName, type AccountList } from './api'
import type { Conversation } from './conversation'
import { Icon, IconButton } from './icons'
import { hidden, useLook } from './look'
import { modelLabel, serverName, shortWindow, targetLabel } from './models'
import { Pick } from './Pick'
import { priceWords } from './Prices'
import { until, useNow, type QuotaWindow } from './Quota'
import { ChoiceList, SearchList, type Found } from './SearchList'
import { showTip } from './Tips'
import { byCompany, checkUsedModels, companyOf, groupLabel, useUsedModels, waysTo, type CompanyModel, type UsedModel } from './UsedModels'
import { say } from './text'

export interface Target {provider: string; model: string; effort: string; service_tier?: string; endpoint?: string; delegate?: boolean}

const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model
// A model keeps the effort it can take; otherwise medium, as the apps start. A model that names none takes none.
export const effortFor = (efforts: string[], wanted: string) => efforts.includes(wanted) ? wanted : efforts.includes('medium') ? 'medium' : efforts[0] ?? ''
/** Asks for a model with the effort that was in use, as far as it can take that. */
export const asTarget = (m: UsedModel, effort = 'medium'): Target => ({provider: m.provider, model: m.model, endpoint: m.endpoint, effort: effortFor(m.efforts ?? [], m.efforts?.includes('') ? '' : effort)})
// A conversation needs the model's context size, from its list or a role.
export const offered = (m: UsedModel) => m.used && !m.judge_only && (m.transport === 'cli' || !!m.context_window)

export const isHeld = (m: UsedModel) => m.transport !== 'cli' || m.isolation === 'theora-srt'
export const whyLoose = (m: UsedModel) => say('{model}의 프로그램 연결은 Theora를 거치지 않고 명령을 실행할 수 있어 읽기만 하게 막을 수 없습니다', {model: modelLabel(m.model)})
/** Why a model cannot answer while a conversation only reads. */
export const looseModel = (models: UsedModel[], target?: Target) => {
  const model = target && models.find(m => key(m) === key(target))
  return model && !isHeld(model) ? whyLoose(model) : ''
}

/** The model chosen for a new conversation while it is offered or, once that is an earlier version, the latest of its family. */
export function availableModel(models: UsedModel[] | undefined, target?: Target | null) {
  const was = target && models?.find(m => key(m) === key(target))
  if (!was) return undefined
  if (offered(was)) return was.endpoint === target.endpoint ? target : undefined
  const next = was.older && models!.find(m => offered(m) && !m.older && m.family === was.family && companyOf(m) === companyOf(was))
  return next ? {...asTarget(next, target.effort), delegate: target.delegate} : undefined
}

/** The same model where it can be picked now, for a target that a role names. */
export function offeredModel(models: UsedModel[], target?: Target) {
  const model = target && models.find(m => offered(m) && key(m) === key(target))
  return model && {...target, endpoint: model.endpoint}
}

/** The used models a conversation can pick. */
export function useChatModels(version: number) {
  const result = useUsedModels(version)
  const data = result?.data
  // A model whose efforts nobody knows yet offers the candidates; its first request measures them.
  const ordered = useMemo(() => data && {
    ...data, models:data.models.map(m => ({...m, efforts:m.efforts ?? (m.transport === 'cli' ? [] : m.provider.startsWith('custom:') ? ['', ...data.effort_candidates] : data.effort_candidates)}))
      .toSorted((a,b) => Number(offered(b)) - Number(offered(a))),
  },[data])
  return result && {...result, data:ordered}
}

export type ChatModels = ReturnType<typeof useChatModels>

/** What a conversation can use: its models by company, the last ones first, and what the model in use takes. reads: it only reads,
 * which not every model can be held to. `held` is one that can: the one in use, or else the one used last. */
export function chatModels(models: UsedModel[], chosen: Target | undefined, conversations: Conversation[], save: (t: Target) => void, reads = false) {
  const current = chosen && models.find(m => key(m) === key(chosen))
  const value = chosen?.endpoint && current?.endpoint !== chosen.endpoint ? undefined : chosen
  const listed = models.filter(m => offered(m) || m === current)
  if (value && !current) listed.push({...value, efforts:[value.effort], used:false})
  // Every account of a company tries a model any of its providers lists, so a company shows each model once.
  const groups = byCompany(listed, m => m === current)
  const known = current?.efforts ?? []
  const target = (m: UsedModel) => ({...asTarget(m, value?.effort), delegate: value?.delegate})
  const row = ({model, same}: CompanyModel, place = '', m = reads && same.find(isHeld) || model): Found => ({
    id: place + key(m), name: modelLabel(m.model), detail: place && serverName(m.provider), side: [m.price && priceWords(m.price), shortWindow(m.context_window)].filter(Boolean).join(' · '), on: !!value && key(m) === key(value),
    title: [key(m), waysTo(same).join(', '), m.transport === 'cli' && (isHeld(m) ? say('Theora 도구만 사용') : say('에이전트 자체 격리 · 제공자 보고가 없으면 사용량 확인 불가'))].filter(Boolean).join(' · '),
    off: reads && !isHeld(m) ? whyLoose(m) : undefined,
    run: () => save(target(m)),
  })
  const entries = groups.flatMap(g => g.models)
  const recent = [...value ? [value] : [], ...conversations.filter(c => !c.archived).sort((a, b) => b.active_at.localeCompare(a.active_at)).map(c => c.model)]
    .map(t => entries.find(e => e.same.some(m => key(m) === key(t)))).filter(e => e !== undefined)
  const held = value && current && isHeld(current) ? value : [...recent, ...entries].flatMap(e => e.same.filter(m => offered(m) && isHeld(m))).map(target)[0]
  return {
    value, held, groups: groups.map(g => ({...g, rows: g.models.map(e => row(e))})),
    recent: [...new Set(recent)].slice(0, 3).map(e => row(e, 'recent:')),
    efforts: !value ? [] : known.includes(value.effort) ? known : [...known, value.effort],
    fast: !!value && !!current?.service_tiers?.includes('priority'),
  }
}

const low = 20
interface Company { name: string; accounts: {id: string; name: string; windows: QuotaWindow[]}[] }
type Limits = Map<string, Company>
const percent = (w: QuotaWindow) => Math.round(Math.max(0, w.remaining_percent!))

/** Each company's accounts that report limits. An account's name matters only beside another. */
export function companyLimits(list?: AccountList) {
  const limits: Limits = new Map()
  for (const a of list?.accounts || []) {
    const windows = a.logged_in && !a.auth_error ? (a.windows || []).filter(w => w.remaining_percent !== null) : []
    const p = list!.providers.find(p => p.id === a.provider)
    if (!windows.length || !p) continue
    const company = limits.get(p.group) || {name: p.group_name || p.name, accounts: []}
    company.accounts.push({id: a.provider + '/' + a.account, name: accountName(a), windows})
    limits.set(p.group, company)
  }
  return limits
}

const groupOf = (list: AccountList, provider: string) => list.providers.find(p => p.id === provider)?.group

/** What is left of the limits of a company: its account with the most, or when the first of them answers again. Nothing where an
 * account without limits, such as a key, answers whatever the others have left. */
export function room(group?: string, list?: AccountList): {left?: number; until?: string} {
  const company = companyLimits(list).get(group ?? '')
  if (!company || list!.accounts.some(a => groupOf(list!, a.provider) === group && a.logged_in && !a.auth_error && !a.windows?.some(w => w.remaining_percent !== null))) return {}
  const left = Math.max(...company.accounts.map(a => Math.min(...a.windows.map(w => w.remaining_percent!))))
  if (left > 0) return {left: Math.round(left)}
  const back = company.accounts.map(a => a.windows.flatMap(w => w.remaining_percent! <= 0 && w.resets_at || []).sort().at(-1) ?? '')
  return {left: 0, until: back.filter(Boolean).sort()[0]}
}

/** When a model answers again whose accounts have all used up their limits. */
export const freeAgain = (target?: Target, list?: AccountList) => target && list && room(groupOf(list, target.provider), list).until

/** What is about to run out, the least first: one line a window. Empty when nothing is. */
function lowLimits(limits: Limits) {
  const lines = [...limits.values()].flatMap(c => c.accounts.flatMap(a => a.windows.map(w => ({left: percent(w), text: [c.name, c.accounts.length > 1 && hidden(a.name), w.label].filter(Boolean).join(' ')}))))
    .filter(l => l.left <= low).toSorted((a, b) => a.left - b.left)
  return lines.length ? [say('남은 한도'), ...lines.map(l => l.text + ' ' + l.left + '%')] : []
}

function CompanyLimits({company, now}: {company: Company; now: number}) {
  return <div className="limits">{company.accounts.map(a => <div className="limit-account" key={a.id}>{company.accounts.length > 1 && <span className="who priv">{a.name}</span>}
    <span className="limit-windows">{a.windows.map((w, i) => <span key={i} className={percent(w) <= low ? 'low' : ''}>{w.label}<i className="limit-bar"><i style={{width: percent(w) + '%'}}/></i><b>{percent(w)}%</b>{until(w.resets_at, now)}</span>)}</span></div>)}</div>
}

const noLimits: Limits = new Map()
/** The models by company, with what is left of each company's limits beside its name. */
export function ModelList({groups: companies, recent, head = say('최근'), limits = noLimits}: {groups: {id: string; name: string; host?: string; rows: Found[]}[]; /** These stand first, under their head. */ recent: Found[]; head?: string; limits?: Limits}) {
  const [query, setQuery] = useState('')
  const now = useNow()
  const needle = query.trim().toLowerCase()
  useLook()
  const groups = companies.map(g => {
    const name = groupLabel(g.name, g.host)
    return {...g, name, rows: g.rows.filter(r => (name + '\n' + r.name + '\n' + r.id).toLowerCase().includes(needle))}
  })
  const rows = [
    ...(needle ? [] : recent).map((r, i) => i ? r : {...r, head: <div className="pick-group">{head}</div>}),
    // The one in use is marked where it comes first.
    ...groups.flatMap(g => g.rows.map((r, i) => ({...r, on: r.on && (!!needle || !recent.length), head: !i && <><div className="pick-group">{g.name}</div>{limits.has(g.id) && <CompanyLimits company={limits.get(g.id)!} now={now}/>}</>}))),
  ]
  return <SearchList label={say('모델 찾기')} placeholder={say('모델 찾기')} query={query} setQuery={setQuery} rows={rows} none={say('맞는 모델이 없습니다.')}/>
}

/** The model that answers, what is about to run out, how hard the model thinks and whether it goes first. */
export function ChatModel({value: chosen, models, conversations, accounts, disabled, reads, compare, save, back, workModel}: {
  value?: Target; models: UsedModel[]; conversations: Conversation[]; accounts?: AccountList; disabled: boolean; reads: boolean; save: (t: Target) => void
  /** Offers to ask several models at once. */
  compare?: () => void
  /** The model work is handed to, from the roles setting; missing means no work model is set. */
  workModel?: {provider: string; model: string} | null
  /** Gives the focus back to the message box. */
  back: () => void
}) {
  const [open, setOpen] = useState<'' | 'model' | 'effort'>('')
  const {value, groups, recent, efforts, fast} = chatModels(models, chosen, conversations, save, reads)
  const limits = useMemo(() => companyLimits(accounts), [accounts])
  useLook()
  const warning = lowLimits(limits)
  const choose = (show: boolean) => {if (show) checkUsedModels(); setOpen(show ? 'model' : '')}
  // The list goes first, so the focus it gives back does not take the message box's.
  const closing = (r: Found): Found => ({...r, run: () => {setOpen(''); r.run(); back()}})
  const tunable = !!value && efforts.length > 1
  const hands = value?.delegate !== false
  const canHand = !!workModel?.model && workModel.model !== value?.model
  const workLabel = workModel ? modelLabel(workModel.model) : ''
  useActions({model: !disabled && (() => choose(true)), effort: !disabled && tunable && (() => setOpen('effort')), compare: !disabled && compare})
  useOffers(() => disabled ? [] : groups.flatMap(g => g.rows.map((r): Found => ({...r, id: 'model:' + r.id, icon: 'cube', name: say('모델: {name}', {name: r.name}), side: g.name, on: undefined}))))
  return <>
    <Pick label={say('대화 모델')} value={value ? targetLabel(value) : say('모델 고르기')} title={tip(say('모델 고르기'), 'model')} className="models" disabled={disabled} open={open === 'model'} setOpen={choose}>
      <ModelList groups={groups.map(g => ({...g, rows: g.rows.map(closing)}))} recent={recent.map(closing)} limits={limits}/>
      {value && <div className="pick-foot">
        {canHand && <button type="button" className="pick-row" aria-pressed={hands} aria-label={say('작업 맡김: {value}', {value: hands ? say('작업 모델에 맡김 · {model}', {model: workLabel}) : say('직접 작업')})}
          title={hands ? say('지금은 작업 모델 {model}이(가) 큰 일을 맡는다. 누르면 이 대화에서는 대화 모델이 도구로 직접 일한다.', {model: workLabel}) : say('지금은 대화 모델이 직접 일한다. 누르면 이 대화에서 큰 일을 작업 모델 {model}에 맡길 수 있다.', {model: workLabel})}
          onClick={() => {setOpen(''); save({...value, delegate: !hands}); back()}}>
          <Icon name={hands ? 'check' : 'cube'}/><span className="ell">{say('작업 모델에 맡김')}</span><small className="ell">{hands ? say('켜짐: {model}', {model: workLabel}) : say('꺼짐')}</small></button>}
        {!canHand && <small>{workModel ? say('대화 모델과 작업 모델이 같아 직접 작업합니다') : say('작업 모델이 설정되지 않아 직접 작업합니다')}</small>}
      </div>}
      {compare && <div className="pick-foot"><button type="button" className="pick-row" onClick={() => {setOpen(''); compare()}}><Icon name="cols"/><span className="ell">{say('여러 모델로 비교…')}</span></button></div>}</Pick>
    {!!warning.length && <button type="button" className="limdot" aria-label={warning.join(', ')} title={warning.join('\n')}
      onClick={e => showTip({at: e.currentTarget.getBoundingClientRect(), words: warning.join('\n')})}><i className="dot err"/></button>}
    {tunable && <Pick label={say('추론 수준')} value={value.effort || say('기본')} title={tip(say('추론 수준'), 'effort')} disabled={disabled} open={open === 'effort'} setOpen={show => setOpen(show ? 'effort' : '')}>
      <ChoiceList label={say('추론 수준')} rows={efforts.map(v => closing({id: v, name: v || say('기본'), on: v === value.effort, run: () => save({...value, effort: v})}))}/></Pick>}
    {fast && <IconButton name="fast" className="fast" label={say('우선 처리')} disabled={disabled} aria-pressed={value!.service_tier === 'priority'}
      onClick={() => save({...value!, service_tier: value!.service_tier === 'priority' ? undefined : 'priority'})}/>}
  </>
}
