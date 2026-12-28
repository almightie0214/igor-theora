import { useState } from 'react'
import { conversationEndpoint, conversationPath, request } from './api'
import { Dot, states, type Item } from './attention'
import { comparedWith, conversationCount, effortOf, folded, modelOf } from './compared'
import { changesPath } from './comparison'
import type { Item as Said } from './conversation'
import { compact } from './detail'
import { Icon } from './icons'
import { LoadingChat } from './Loading'
import { sameModel } from './models'
import { tokens, Took } from './Overview'
import { dollars, uncostly, type Worth } from './Prices'
import { PullWindow } from './Pull'
import { withSecrets } from './Secret'
import type { Around } from './Side'
import { Lines } from './Summary'
import { say } from './text'
import { toastFailure } from './Toast'
import { useRead } from './useRead'
import { useSeen } from './useSeen'
import { useUsedModels } from './UsedModels'
import { VisibleClock } from './VisibleClock'
import './compare.css'

const standing = ({at}: Item) => at.ask ? say('답을 기다림') : at.kind === 'error' ? say('오류') : at.state === 'work' ? states.work : say('끝남')
const idle = ({at}: Item) => at.state !== 'work' && !at.ask

/** What calls paid by the token cost each of them. A subscription costs nothing by the call. */
function useWorth(rows: Item[], version: number) {
  const models = useUsedModels(version)?.data?.models
  const priced = rows.some(({chat}) => models?.some(m => m.price && (sameModel(m, chat!.model) || chat!.answered?.some(a => sameModel(m, a)))))
  const since = rows.map(i => i.chat!.created_at).sort()[0]
  const read = useRead<{rows: {key: string; kind?: string; worth?: Worth}[]}>(priced ? '/api/usage?' + new URLSearchParams({by: 'owner', since, project: rows[0].repo}) : '', JSON.stringify(rows.map(({at}) => [at.state, at.since])))
  return (id: string) => read?.data?.rows.find(r => r.kind === 'conversation' && r.key === id)?.worth
}

/** The conversations that got the same words, beside each other: what each model changed, how long it took and what it said. */
export function Compare({first, around, shown, navigate, pair}: {
  /** The number they go by. */
  first: string; around: Around; /** The person sees it. */ shown: boolean; navigate: (path: string) => void
  /** Shows two of them side by side. Without room for that, as on a phone, there is none. */
  pair?: (one: string, other: string) => void
}) {
  const rows = folded(around.items).find(i => i.id === 'compare-' + first)?.members ?? []
  const [picked, setPicked] = useState<string[]>([]), [pulling, setPulling] = useState(''), [making, setMaking] = useState('')
  const words = useRead<Said>(rows.length ? conversationEndpoint(rows[0].id) + '/first-word' : '', 0)?.data
  const worthOf = useWorth(rows, around.version)
  useSeen(shown ? rows.map(i => i.id) : [], around.attention, around.seenError)
  if (!rows.length) return around.listed ? <div className="banner err" role="alert">{say('이 콘솔에 없는 주소입니다')}</div> : <LoadingChat/>
  const two = picked.filter(id => rows.some(i => i.id === id)), done = rows.filter(i => idle(i) && i.chat!.answer)
  const costs = rows.some(i => worthOf(i.id)?.usd)
  const cost = (id: string) => { const worth = worthOf(id); return !!worth?.usd && <span className="priv" title={uncostly(worth)}>{dollars(worth.usd)}</span> }
  const open = ({id}: Item) => navigate(conversationPath(id))
  const says = (i: Item) => <button type="button" className={'says' + (i.at.kind === 'permission' || i.at.kind === 'work' ? ' mono' : '')} onClick={() => open(i)}><span className="priv">{i.at.line || i.chat!.answer}</span></button>
  const changes = ({id, chat}: Item, className = 'link') => !!chat!.changed?.files && <button type="button" className={className} onClick={() => navigate(changesPath(id, chat!.worktree!.origin ? 'base:' + chat!.worktree!.origin : 'work'))}>
    {say('파일 {n}개', {n: chat!.changed.files})} <Lines changed={chat!.changed}/></button>
  const choose = (i: Item) => <button type="button" className="btn" disabled={!idle(i) || !i.chat!.changed?.files || !!making} onClick={() => void readying([i], () => setPulling(i.id))}>{making === i.id ? say('만드는 중…') : say('고르기')}</button>
  const facts = (i: Item, ...before: string[]) => <small>{[...before, <Took key="t" item={i}/>, tokens(i) > 0 && say('토큰 {n}', {n: compact(tokens(i))}), cost(i.id)].filter(Boolean).map((fact, n) => <span key={n}>{fact}</span>)}</small>
  /** Makes the folders that were cleared again before they are read. */
  async function readying(of: Item[], then: () => unknown) {
    try {
      for (const {id, chat} of of) if (chat!.worktree!.state === 'cleared') { setMaking(id); await request(conversationEndpoint(id) + '/make-worktree', {}) }
      await then()
    } catch (e) { toastFailure(e) }
    finally { setMaking('') }
  }
  /** Asks a new conversation what is better. The person sends the words. */
  async function judge() {
    const draft = await around.openNew(rows[0].repo)
    draft.add([say('대화 {n}개에서 같은 일을 했다. 폴더를 읽고 견줘 줘. 맞게 했는지, 빠뜨린 것, 나중에 고치기 쉬운 쪽을 짧게.', {n: done.length}),
      ...words?.text ? ['', say('시킨 말:'), words.text] : [], '', ...done.map(i => '- ' + modelOf(i.chat!) + ': ' + i.chat!.worktree!.folder)].join('\n'))
  }
  const chosen = rows.find(i => i.id === pulling)?.chat
  return <VisibleClock active={rows.some(i => i.at.state === 'work')}><div className="compare" tabIndex={-1}><div>
    <div className="top"><h2>{conversationCount(rows.length)}</h2>
      {pair && two.length === 2 && <button type="button" className="btn" onClick={() => pair(conversationPath(two[0]), conversationPath(two[1]))}><Icon name="cols"/>{say('나란히 보기')}</button>}
      {done.length > 1 && <button type="button" className="btn" disabled={!!making} onClick={() => void readying(done, judge)}>{say('견줘 달라고 하기')}</button>}</div>
    {words && <div className="told priv">{words.text ? withSecrets(words.text) : say('붙인 것 {n}개', {n: words.files?.length ?? 0})}</div>}
    {around.phone ? <div className="cards">{rows.map(i => <section key={i.id} data-place={conversationPath(i.id)}><div className="name">{i.at.state === 'seen' ? <i className="dot none"/> : <Dot at={i.at}/>}<b>{modelOf(i.chat!)}</b><span className="dim">{effortOf(i.chat!)}</span></div>
      {facts(i, standing(i))}{says(i)}<div className="acts">{changes(i, 'btn')}{choose(i)}</div></section>)}</div>
    : <table><thead><tr>{pair && <th/>}<th>{say('모델#열')}</th><th>{say('바뀐 것')}</th><th className="n">{say('걸린 시간')}</th><th className="n">{say('토큰#열')}</th>{costs && <th className="n">{say('값#돈')}</th>}<th className="last">{say('마지막 답')}</th><th/></tr></thead>
      <tbody>{rows.map(i => <tr key={i.id} data-place={conversationPath(i.id)}>
        {pair && <td><input type="checkbox" checked={two.includes(i.id)} aria-label={say('{name} 고르기', {name: modelOf(i.chat!)})} onChange={e => setPicked(e.target.checked ? [...two.slice(-1), i.id] : two.filter(id => id !== i.id))}/></td>}
        <td><div className="name">{i.at.state === 'seen' ? <i className="dot none"/> : <Dot at={i.at}/>}<button type="button" className="link" onClick={() => open(i)}>{modelOf(i.chat!)}</button><span className="dim">{effortOf(i.chat!)}</span></div>{facts(i)}</td>
        <td>{changes(i)}</td><td className="n"><Took item={i}/></td><td className="n">{tokens(i) > 0 && compact(tokens(i))}</td>{costs && <td className="n">{cost(i.id)}</td>}
        <td>{says(i)}</td><td className="act">{choose(i)}</td></tr>)}</tbody></table>}
    {chosen && <PullWindow of={chosen} others={comparedWith(around.conversations, chosen)} navigate={navigate} close={() => setPulling('')}/>}
  </div></div></VisibleClock>
}
