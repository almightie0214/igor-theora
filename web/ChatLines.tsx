import { Fragment, useContext, useEffect, useState, type ReactNode } from 'react'
import { accountTitle, conversationEndpoint, errorText, request, type AccountList } from './api'
import type { Item, ToolCall } from './conversation'
import { useConnection } from './connection'
import { compact } from './detail'
import { Icon } from './icons'
import { modelLabel } from './models'
import { Leads } from './open'
import { undoFresh } from './rewind'
import { schedulesPath } from './schedule'
import { hideSecrets } from './Secret'
import { Body, gravest } from './Steps'
import { useRead } from './useRead'
import { say } from './text'
import { toastFailure } from './Toast'

/** What a compaction kept of the work so far, in the model's words. */
interface Memo {keep?: string[]; remaining: string[] | null; findings: string[] | null; blockers: string[] | null; decisions: string[] | null; discarded: string[] | null}

export function Kept({path}: {path: string}) {
  const read = useRead<Memo>(path, 0), memo = read?.data
  if (read?.error) return <div className="kept" role="alert">{read.error}</div>
  if (!memo) return null
  const parts = ([[say('꼭 남길 것'),memo.keep],[say('남은 일'),memo.remaining],[say('알아낸 것'),memo.findings],[say('막힌 것'),memo.blockers],[say('정한 것'),memo.decisions],[say('버린 길'),memo.discarded]] as const)
    .filter(([,list]) => list?.length)
  return <div className="kept">{parts.length ? parts.map(([name,list]) => <Fragment key={name}><h4>{name}</h4><ul>{list!.map((x,i) => <li key={i}>{x}</li>)}</ul></Fragment>) : say('따로 적어 둔 것이 없습니다')}</div>
}

/** From where on the assistant does not know what stands above. */
export function Fresh({item, conversation}: {item: Item; conversation: string}) {
  const [busy,setBusy] = useState(false)
  return <div className="anew"><span>{say('여기서부터 앞의 대화를 모르고 시작함')}</span>
    {item.rewound!.open && <button type="button" className="btn" disabled={busy} onClick={() => {setBusy(true); void undoFresh(conversation,item.id).catch(toastFailure).finally(() => setBusy(false))}}>{say('실행 취소')}</button>}</div>
}

/** Where older messages gave way to the notes about them, which a click opens. */
export function Packed({item, children}: {item: Item; children: ReactNode}) {
  const [open,setOpen] = useState(false)
  const {from,to} = item.compacted!
  return <><button type="button" className="packed" aria-expanded={open} onClick={() => setOpen(!open)}>
    {say('컨텍스트 압축')} · {compact(from)}{to !== undefined && ' → ' + compact(to)}</button>
    {open && children}</>
}

const reasons: Record<string,string> = {quota: say('한도'), auth: say('로그인 만료'), credit: say('잔액 부족'), access: say('사용 권한 없음'), model: say('이 모델을 쓸 수 없음'), setting: say('이 모델을 쓸 수 없음'), unavailable: say('연결 실패')}

/** Another account answers from here on. */
export function Switched({item, accounts}: {item: Item; accounts?: AccountList}) {
  const {from,to,kind,window} = item.switched!
  const connection = useConnection(), moved = connection(from.provider) !== connection(to.provider)
  const name = (at: typeof from) => <>{from.account === to.account ? modelLabel(at.model) : <span className="priv">{accountTitle(accounts,at)}</span>}{moved && <>{' '}<span className="dim">{connection(at.provider)}</span></>}</>
  const why = window ? say('{window} 한도', {window}) : kind && (reasons[kind] || say('요청 실패'))
  return <div className="flow"><Icon name="swap"/><span>{name(from)} → {name(to)}</span>{why && <span className="dim">{why}</span>}</div>
}

/** Tells over a conversation that a schedule began it. */
export function ScheduledBy({of: {name, held}}: {of: {name: string; held: boolean}}) {
  const {go} = useContext(Leads)
  return <button type="button" className="forked-off" onClick={() => go(schedulesPath, false)}><Icon name="record"/><span>{say('예약이 연 대화')} · <b className="priv">{name}</b>{held && ' · ' + say('읽기만 합니다')}</span></button>
}

/** What a turn that a schedule began did not do, for nobody was there to allow it. */
export const Refused = ({call}: {call: ToolCall}) => <div className="flow"><Icon name="shield"/><span>{say('읽기만 하는 차례라 하지 않음')}</span><code>{hideSecrets(call.target || call.name)}</code></div>

/** A call the judge blocked stays in sight however the work is folded, with the way to let it pass once. It opens, so a
 * person can read the whole of what they would let pass. */
export function Blocked({call, conversation, answer, refresh}: {call: ToolCall; conversation: string; answer?: {row: number; decision: string}; refresh: () => void}) {
  const [open,setOpen] = useState(false)
  const [busy,setBusy] = useState(false), [error,setError] = useState('')
  const risk = gravest(call.judge), passed = answer?.decision === 'allow_once'
  async function pass() {
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/steps/'+call.id+'/allow',{})
      refresh()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  // The button waits for the row its press adds. That one may already say that nobody used it, and then it can be pressed again.
  useEffect(() => setBusy(false), [answer?.row])
  return <><div className="flow"><Icon name="shield"/><span>{call.name === 'git_push' && call.judge ? say('올리지 않음 · 시킨 일이 아니라고 판정됨') : say('막음')}</span>
    <button type="button" className="what" aria-expanded={open} onClick={() => setOpen(!open)}><code>{hideSecrets(call.target)}</code></button>
    {!passed && <>{risk && <span className="hi">{risk.name} {risk.percent}%</span>}<button type="button" className="btn" disabled={busy} onClick={() => void pass()}>{say('이번만 허용')}</button></>}</div>
    {open && <div className="wkb"><Body call={call} steps={conversationEndpoint(conversation)+'/steps'}/></div>}
    {error && <div role="alert" className="input-error">{error}</div>}</>
}
