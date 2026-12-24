import { useEffect, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import type { AccountList } from './api'
import { companyLimits, effortFor, isHeld, offered, whyLoose, type Target } from './ChatModel'
import { modelCount } from './compared'
import { living, type Conversation } from './conversation'
import { soon } from './detail'
import { IconButton } from './icons'
import { modelLabel } from './ModelPicker'
import { priceWords } from './Prices'
import type { QuotaWindow } from './Quota'
import { say } from './text'
import { byCompany, checkUsedModels, type UsedModel } from './UsedModels'
import './compare.css'

const most = 4
const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model
const target = (m: UsedModel, effort: string): Target => ({provider: m.provider, model: m.model, endpoint: m.endpoint, effort: effortFor(m.efforts ?? [], m.efforts?.includes('') ? '' : effort)})

/** What is left of the limits of a company: its account with the most, or when the first of them answers again. */
function room(company?: {accounts: {windows: QuotaWindow[]}[]}): {left?: number; until?: string} {
  if (!company) return {}
  const left = Math.max(...company.accounts.map(a => Math.min(...a.windows.map(w => w.remaining_percent!))))
  if (left > 0) return {left: Math.round(left)}
  const back = company.accounts.map(a => a.windows.flatMap(w => w.remaining_percent! <= 0 && w.resets_at || []).sort().at(-1) ?? '')
  return {left: 0, until: back.filter(Boolean).sort()[0]}
}

/** Picks two to four models that all get the same words, and how hard each of them thinks. */
export function CompareModels({models, accounts, conversations, value, chosen, reads, set, close}: {
  models: UsedModel[]; accounts?: AccountList; conversations: Conversation[]
  /** The model of the message box, which comes first. */
  value?: Target; chosen?: Target[]; reads: boolean
  /** Compares these, or with null none. */
  set: (models: Target[] | null) => void; close: () => void
}) {
  const title = say('여러 모델로 비교'), limits = companyLimits(accounts)
  useEffect(checkUsedModels, [])
  const groups = byCompany(models.filter(offered), m => !!value && key(m) === key(value))
  // An account without limits, such as a key, answers whatever the others have left.
  const open = new Set(accounts?.accounts.filter(a => a.logged_in && !a.auth_error && !a.windows?.some(w => w.remaining_percent !== null)).map(a => accounts.providers.find(p => p.id === a.provider)?.group))
  const rows = groups.flatMap(g => g.models.map(({model, same}) => {
    const m = reads && same.find(isHeld) || model, {left, until} = open.has(g.id) ? {} : room(limits.get(g.id))
    return {m, company: g.id, same, off: reads && !isHeld(m) ? whyLoose(m) : left === 0 ? until ? say('{at}에 풀림', {at: soon(until)}) : say('남은 한도 {n}%', {n: 0}) : '',
      side: m.price ? priceWords(m.price) : left === undefined ? '' : say('남은 한도 {n}%', {n: left})}
  }))
  const [picked, setPicked] = useState<Target[]>(() => {
    if (chosen) return chosen
    const first = rows.find(r => value && r.same.some(m => key(m) === key(value))), others = rows.filter(r => r !== first && !r.off).sort((a, b) => Number(a.company === first?.company) - Number(b.company === first?.company))
    // The one used last of another company says the most beside it.
    const used = conversations.flatMap(c => others.find(r => r.company !== first?.company && r.same.some(m => living(c) && key(m) === key(living(c)!.model))) ?? [])[0]
    const second = used ?? others[0]
    return [...value && first && !first.off ? [value] : [], ...second ? [target(second.m, value?.effort ?? 'medium')] : []]
  })
  const at = (same: UsedModel[]) => picked.findIndex(t => same.some(m => key(m) === key(t))), full = picked.length >= most
  return <Dialog isOpen width={520} className="mdlg compare-win" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2><IconButton name="close" label={say('닫기')} onClick={close}/></header>
    <div className="mb"><div className="models">{rows.map(({m, same, off, side}) => {
      const n = at(same), name = modelLabel(m.model, m.provider), efforts = n < 0 ? [] : [...new Set([...m.efforts ?? [], picked[n].effort])]
      const shut = n < 0 && (!!off || full)
      return <div key={key(m)} className={shut ? 'off' : undefined}>
        <label title={key(m)}><input type="checkbox" checked={n >= 0} disabled={shut} onChange={() => setPicked(n < 0 ? [...picked, target(m, value?.effort ?? 'medium')] : picked.toSpliced(n, 1))}/><span>{name}</span></label>
        {efforts.length > 1 && <select className="s-quiet" aria-label={say('{name} 추론 수준', {name})} value={picked[n].effort} onChange={e => setPicked(picked.with(n, {...picked[n], effort: e.target.value}))}>
          {efforts.map(e => <option key={e} value={e}>{e || say('기본')}</option>)}</select>}
        <small>{off || side}</small></div>
    })}</div>
      <p>{picked.length < 2 ? say('둘에서 넷까지 고르세요.') : say('같은 말을 {n}개 모델에 보냅니다. 토큰도 그만큼 씁니다.', {n: picked.length})}</p></div>
    <footer>{chosen && <button type="button" className="btn first" onClick={() => { set(null); close() }}>{say('비교하지 않기')}</button>}
      <button type="button" className="btn" onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={picked.length < 2} onClick={() => { set(picked); close() }}>{say('정하기')}</button></footer>
  </Dialog>
}

/** Stands in the message box for the models that are to be compared. */
export const Comparing = ({models, open, disabled}: {models: Target[]; open: () => void; disabled: boolean}) => <button type="button" className="pickb models" aria-haspopup="dialog" disabled={disabled}
  title={models.map(t => [modelLabel(t.model, t.provider), t.effort].filter(Boolean).join(' ')).join('\n')} onClick={open}>{modelCount(models.length)}</button>
