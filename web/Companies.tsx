import { useEffect, useRef, useState, type ReactNode } from 'react'
import { autoPath, errorText, request, type Account, type AccountList, type Auto } from './api'
import { ownName, type CustomEndpoint } from './CustomProviders'
import { modelLabel } from './models'
import { OrderHandle, reordered } from './SettingsControls'
import { innerPath } from './settingRows'
import type { UsedModelList } from './UsedModels'
import { useRead } from './useRead'
import { say } from './text'

/** A company with its accounts. It has no name of its own where the person wrote down an address. */
export interface Company { group: string; name: string; rows: Account[]; /** It only judges. */ judge: boolean }
type Main = {provider: string; model: string}

/** What Theora picks by itself, shown as the person leaves it while it is saved, one change after another. */
export function useAuto(version: number, refresh: () => void, fail: (why: string) => void) {
  const read = useRead<Auto>(autoPath, version)
  const [draft, setDraft] = useState<Auto>()
  const queue = useRef(Promise.resolve()), pending = useRef(0)
  useEffect(() => { if (!pending.current) setDraft(undefined) }, [read])
  function save(change: {order: string[]} | {group: string; main: Main} | {pass: boolean}, next: Auto) {
    setDraft(next)
    pending.current++
    queue.current = queue.current.then(async () => {
      try { await request(autoPath, change, undefined, 'PUT'); fail('') }
      catch (e) { fail(errorText(e)); setDraft(undefined) }
      finally { if (--pending.current === 0) refresh() }
    })
  }
  return {auto: draft ?? read?.data, error: read?.error, save}
}

/** The companies that have an account or an address: those that answer in the order they are tried, then the others. */
export function companiesOf(list: AccountList, auto: Auto, endpoints: CustomEndpoint[]) {
  const shown = [...new Set(list.providers.map(p => p.group))].map((group): Company => {
    const members = list.providers.filter(p => p.group === group), of = (a: Account) => members.find(p => p.id === a.provider), rows = list.accounts.filter(of)
    return {group, name: ownName(members[0].group_name), rows, judge: rows.length > 0 && rows.every(a => of(a)!.judge_only)}
  }).filter(c => c.rows.length || endpoints.some(e => e.id === c.group))
  const rank = ({group, judge}: Company) => { const at = auto.companies.findIndex(c => c.group === group); return at >= 0 ? at : auto.companies.length + Number(judge) }
  return shown.toSorted((a, b) => rank(a) - rank(b))
}

const key = (m: Main) => m.provider + '/' + m.model

/** One list: a company with its main model on the left, its accounts on the right. */
export function Companies({shown, auto, models, save, rows}: {shown: Company[]; auto: Auto; models?: UsedModelList; save: ReturnType<typeof useAuto>['save']; rows: (company: Company) => ReactNode}) {
  const tried = auto.companies.length, movable = tried > 1
  /** Why a company that could answer has no model yet. */
  function missing({group}: Company) {
    const own = models?.models.filter(m => (m.group || m.provider) === group) ?? [], problem = Object.entries(models?.problems ?? {}).find(([id]) => id === group || shown.find(c => c.group === group)!.rows.some(a => a.provider === id))
    return problem ? <span role="alert">{problem[1]}</span> : own.length ? say('크기를 아는 모델이 없음') : say('모델 목록을 읽는 중…')
  }
  function row(company: Company, i: number) {
    const {group, name, judge} = company, own = auto.companies[i]?.group === group ? auto.companies[i] : undefined
    return <div className="company" role="group" aria-label={name} data-order-row={own && movable || undefined} key={group}>
      {own && movable ? <OrderHandle label={say('{name} 순서 변경', {name})} index={i} count={tried} move={(from, to) => {
        const companies = reordered(auto.companies, from, to)
        save({order: companies.map(c => c.group)}, {...auto, companies})
      }}/> : <span className="s-grip-space"/>}
      <div className="company-who"><b>{name}</b>
        {judge ? <small>{say('판정 전용')}</small> : own?.main ? <select className="s-quiet" aria-label={say('{name} 주력 모델', {name})} title={say('새 대화와 비어 있는 역할을 이 모델로 채웁니다')} value={key(own.main)} onChange={e => {
          const main = own.models.find(m => key(m) === e.target.value)!
          save({group, main}, {...auto, companies: auto.companies.map(c => c.group === group ? {...c, main} : c)})
        }}>{own.models.map(m => <option key={key(m)} value={key(m)}>{modelLabel(m.model, m.provider)}</option>)}</select> : own && <small>{missing(company)}</small>}</div>
      <div className="company-accounts">{rows(company)}</div>
    </div>
  }
  return <>
    <div className="company-head" aria-hidden="true"><span>{say('회사와 주력 모델')}</span><span>{say('계정')}</span><span>{say('남은 한도와 초기화')}</span></div>
    <div>{shown.slice(0, tried).map(row)}</div>
    <div>{shown.slice(tried).map((company, i) => row(company, tried + i))}</div></>
}

/** Before the first conversation: that all is there, or what should be mended first. */
export function Ready({auto, shown, start, go}: {auto: Auto; shown: Company[]; start: () => void; go: (address: string) => void}) {
  const own = auto.companies.find(c => c.main), checks = useRead<{name: string; problem?: string}[]>(own ? '/api/checks' : '', 0)
  const wrong = checks?.data?.filter(c => c.problem && ['sandbox', 'git'].includes(c.name)) ?? []
  if (!own || !checks) return null
  return <div className="ready"><div><b>{wrong.length ? say('대화하기 전에 고칠 것이 있습니다') : say('준비가 끝났습니다')}</b>
    {wrong.map(c => <small key={c.name} role="alert">{(c.name === 'git' ? 'Git' : say('샌드박스')) + ': ' + c.problem}</small>)}
    {!wrong.length && <small>{say('첫 대화의 모델은 {company} {model}입니다. 계정은 언제든 더할 수 있습니다.', {company: shown.find(c => c.group === own.group)?.name ?? own.group, model: modelLabel(own.main!.model, own.main!.provider)})}</small>}</div>
    {wrong.length > 0 && <button type="button" className="btn" onClick={() => go(innerPath('checks'))}>{say('점검 결과')}</button>}
    <button type="button" className={wrong.length ? 'btn' : 'btn primary'} onClick={start}>{say('첫 대화 시작')}</button></div>
}
