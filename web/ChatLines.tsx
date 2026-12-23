import { Fragment, useState } from 'react'
import { accountTitle, conversationEndpoint, type AccountList } from './api'
import type { Item } from './conversation'
import { compact } from './detail'
import { Icon } from './icons'
import { modelLabel } from './ModelPicker'
import { useRead } from './useRead'
import { say } from './text'

/** What a compaction kept of the work so far, in the model's words. */
interface Memo {remaining: string[] | null; findings: string[] | null; blockers: string[] | null; decisions: string[] | null; discarded: string[] | null}

function Kept({path}: {path: string}) {
  const read = useRead<Memo>(path, 0), memo = read?.data
  if (read?.error) return <div className="kept" role="alert">{read.error}</div>
  if (!memo) return null
  const parts = ([[say('남은 일'),memo.remaining],[say('알아낸 것'),memo.findings],[say('막힌 것'),memo.blockers],[say('정한 것'),memo.decisions],[say('버린 길'),memo.discarded]] as const)
    .filter(([,list]) => list?.length)
  return <div className="kept">{parts.length ? parts.map(([name,list]) => <Fragment key={name}><h4>{name}</h4><ul>{list!.map((x,i) => <li key={i}>{x}</li>)}</ul></Fragment>) : say('따로 적어 둔 것이 없습니다')}</div>
}

/** Where older messages gave way to the notes about them, which a click opens. */
export function Packed({item, conversation}: {item: Item; conversation: string}) {
  const [open,setOpen] = useState(false)
  const {from,to} = item.compacted!
  return <><button type="button" className="packed" aria-expanded={open} onClick={() => setOpen(!open)}>
    {say('컨텍스트 압축')} · {compact(from)}{to !== undefined && ' → ' + compact(to)}</button>
    {open && <Kept path={conversationEndpoint(conversation)+'/compactions/'+item.id}/>}</>
}

const reasons: Record<string,string> = {quota: say('한도'), auth: say('로그인 만료'), credit: say('잔액 부족'), access: say('사용 권한 없음'), model: say('이 모델을 쓸 수 없음'), setting: say('이 모델을 쓸 수 없음'), unavailable: say('연결 실패')}

/** Another account answers from here on. */
export function Switched({item, accounts}: {item: Item; accounts?: AccountList}) {
  const {from,to,kind,window} = item.switched!
  const name = from.account === to.account ? (at: typeof from) => modelLabel(at.model,at.provider) : (at: typeof from) => accountTitle(accounts,at)
  const why = window ? say('{window} 한도', {window}) : kind && (reasons[kind] || say('요청 실패'))
  return <div className="flow"><Icon name="swap"/><span>{name(from)} → {name(to)}</span>{why && <span className="dim">{why}</span>}</div>
}
