import { GrantAccess } from './Sandbox'
import type { Target } from './ChatModel'
import { lazy, Suspense, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { conversationEndpoint, conversationPath, endReason, errorText, exceptionText, isRunning, isStopped, nothingToChange, panelPath, request, taskEndpoint, taskPath, type AccountList, type Task } from './api'
import { decisions, taskDot, type Answer, type Item, type NextWord, type Pending, type Spent, type ToolCall, type View } from './conversation'
import { ForkedOff, forkLines, forkOff, Forks } from './fork'
import { Blocked, Fresh, Kept, Packed, Refused, ScheduledBy, Switched } from './ChatLines'
import { useNow } from './Quota'
import { ago, dayLabel, failureName, stageNames, timeOf, type Detail } from './detail'
import { hideSecrets, oneLine, withSecrets } from './Secret'
import { Working } from './Working'
import { Sources, SpentLine } from './AnswerFoot'
import { act, keyOf, useActions, useOffers } from './actions'
import { CopyButton, Icon, IconButton } from './icons'
import { FileChips } from './FileChips'
import { ImageViewer } from './ImageViewer'
import { Link } from './Link'
import { seenAs } from './looking'
import { LiveMarkdown, Markdown, ReadAloud } from './Markdown'
import { toHtml } from './marks'
import { useOwnWords } from './OwnWords'
import { Leads } from './open'
import { openUnder, type Line } from './PointMenu'
import { canPull } from './Pull'
import { PlanLine } from './Plan'
import { QuestionLine } from './Question'
import { askBack, startFresh } from './rewind'
import { Rewound } from './Rewound'
import { VisualFigure, type Visual } from './Render'
import { Selected } from './Selected'
import { TaskCard } from './Stages'
import { deeds, pagesOf, Steps } from './Steps'
import { usePlace } from './usePlace'
import { useRead } from './useRead'
import { ChatFind, type Finding } from './ChatFind'
import { ChatOutline } from './ChatOutline'
import { NextWords } from './NextWords'
import { McpLogins } from './McpLogins'
import type { AddComment } from './Code'
import type { StreamPart } from './events'
import { usePreferences, workLevels } from './preferences'
import { copyLink } from './address'
import { copyAndSay, toast, toastFailure } from './Toast'
import { KeptLines } from './KeptLines'
import { TurnChanges } from './TurnChanges'
import { turnRows, type Turn } from './turns'
import { say } from './text'

const PickWord = lazy(() => import('./PickBack').then(m => ({default: m.PickWord}))), PickModel = lazy(() => import('./PickBack').then(m => ({default: m.PickModel})))

export function Withdraw({task,id,refresh}: {task: string; id: number; refresh: () => void}) {
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  return <><button disabled={busy} className="btn" onClick={async () => {
    setBusy(true); setError('')
    try {await request(taskEndpoint(task)+'/messages/'+id,undefined,undefined,'DELETE'); refresh()}
    catch (err) {setError(errorText(err)); setBusy(false)}
  }}><Icon name="undo"/>{say('거두기')}</button>{error && <span role="alert">{error}</span>}</>
}
function Tell({item,conversation,archived,changed,refresh}: {item:Item; conversation:string; archived:boolean; changed:string; refresh:()=>void}) {
  // Earlier pages stay in place while queued messages can still be delivered or withdrawn.
  const path = archived && !item.delivered_at && !item.withdrawn ? conversationEndpoint(conversation)+'?before='+(item.id+1)+'&limit=1&refresh=1' : ''
  const read = useRead<View>(path,changed)
  const tell = read?.data?.items.find(row => row.id === item.id) || item
  return <div className="tell"><Icon name="arrow"/><b>{tell.task}</b>{' '}{say('조율자에게 전함')}{' · '}<i className={'dot neu s6 '+(tell.delivered_at ? '' : 'ring')}/>
    {tell.withdrawn ? say('거둠') : tell.delivered_at ? say('{time} 전해짐', {time: timeOf(tell.delivered_at)}) : <>{say('아직 전해지지 않음 · 조율자 다음 요청 때 들어감')}{' '}<Withdraw task={tell.task!} id={tell.message_id!} refresh={refresh}/></>}
    {read?.error && <span role="alert">{read.error}</span>}</div>
}
function taskStatus(t: Task) {
  if (t.archived) return say('보관됨')
  if (isStopped(t)) return [exceptionText(t.exceptions), endReason(t.end_reason || t.display_status), t.stop_reason, say('회차 {n}', {n: t.round})].filter(Boolean).join(' · ')
  if (t.end_reason === 'passed') return [exceptionText(t.exceptions), t.unchanged ? nothingToChange : say('착륙 · 회차 {n}', {n: t.round})].filter(Boolean).join(' · ')
  if (!isRunning(t)) return say('대기')
  return [say('진행 중'),say('회차 {n}', {n: t.round}), stageNames[t.intervention_stage || ''] || t.intervention_stage].filter(Boolean).join(' · ')
}
function Notice({item,task,open}: {item: Item; task?: Task; open: (id:string) => void}) {
  const detail = useRead<Detail>(task && !task.archived ? taskEndpoint(task.id)+'?refresh=1' : '', task?.last_event_at || 0)
  const landing = task && item.text?.startsWith(task.id) && /^\S+ 착륙/.test(item.text) && detail?.data?.landing
  const failed = detail?.data?.rounds.findLast(r => r.verdict?.Checks?.some(c => c.failure_keys?.length))
  const keys = failed?.verdict?.Checks?.flatMap(c => c.failure_keys || [])
  const summary = task?.unchanged ? [task.id + ' ' + nothingToChange, exceptionText(task.exceptions)].filter(Boolean).join(' · ')
    : landing ? [say('{id} 착륙', {id: task!.id}), exceptionText(task?.exceptions), landing.base_branch+' '+landing.commit_hash.slice(0,7),landing.push_result,say('회차 {n}', {n: landing.round})].filter(Boolean).join(' · ') : item.text
  const grants = item.grants
  if (grants?.length) return <div className="notice source-text">{summary}
    {grants.map(g => <div key={g.ticket}><code>{g.path}</code><GrantAccess {...g}/></div>)}
  </div>
  const head = <><i className={'dot '+(landing ? 'ok' : task ? taskDot(task) : 'neu')}/> {summary} · {timeOf(item.recorded_at)}</>
  // The line already says the notice; it opens only when there is more to show.
  if (!landing && !keys?.length && !task) return <div className="notice">{head}</div>
  return <details className="notice"><summary>{head}</summary>
    {landing && <div>{item.text} · {landing.worktree_action}</div>}
    {!!keys?.length && <div>{say('마지막 검사에서 실패한 항목 · {list}', {list: Array.from(new Set(keys), failureName).join(' · ')})}</div>}
    {task && <button className="btn" onClick={() => open(task.id)}>{say('패널에서 보기')}</button>}</details>
}
export type CardContent = {id: string; title: string; body: ReactNode}
export type CardPanelProps = {setCard: (content?: CardContent) => void; openCard: (id: string) => void}

/** Opens a question on the side, about words if there are any. `barred` says why nothing can be asked. */
export interface Asking { ask: (quote?: string) => void; barred: string }
/** What a drawing in the chat can do: put what the person picks in it in the message box, open big in the panel, or go on the canvas. */
export interface VisualActions { pick: (v: Visual, text: string) => void; open: (v: Visual) => void; toCanvas: (v: Visual) => void }

function Elapsed({at}: {at: string}) {
  return <span>{ago(at, useNow())}</span>
}

/** Cuts a long message to about 12 lines, with a button for the rest. */
export function Folded({children}: {children: ReactNode}) {
  const [open,setOpen] = useState(false)
  const [long,setLong] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const resize = new ResizeObserver(() => {if (box.current) setLong(box.current.scrollHeight > 12*21+30)})
    resize.observe(box.current!.firstElementChild!)
    return () => resize.disconnect()
  },[])
  return <><div ref={box} className={long && !open ? 'words cut' : 'words'}>{children}</div>
    {long && <button type="button" className="more" onClick={() => setOpen(!open)}><Icon name={open ? 'up' : 'down'}/>{open ? say('접기') : say('더 보기')}</button>}</>
}

/** What else can be done with an answer. last is the newest answer, when this is an older one. again gets another in its place, and on goes on from it elsewhere. */
const AnswerMenu = ({text,last,address,starred,star,again,on,note}: {text: string; last?: string; address: string; starred: boolean; star: () => void; again: Line[]; on: Line[]; /** Why something of it cannot be done. */ note?: string}) =>
  <IconButton name="more" className="more-copies" label={say('답 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('답 메뉴'), [again, on, [
    // A phone has no room for one more button under an answer.
    ...matchMedia('(max-width: 759.98px)').matches ? [{name: starred ? say('별표 떼기') : say('별표'), icon: 'star', run: star} satisfies Line] : [],
    {name: say('서식 있는 글로 복사'), icon: 'copy', run: () => copyAndSay(text,toHtml(text))},
    ...last === undefined ? [] : [{name: say('마지막 답만 복사'), icon: 'copy', run: () => copyAndSay(last)} satisfies Line],
    {name: say('메시지 주소 복사'), icon: 'link', run: () => copyLink(address)}]], note)}/>

export function Chat({view,shown,news,finding,setFinding,accounts,tasks,current,open,visual,stream,commandOutput,refresh,anchor,jump,jumpTo,navigate,filesVersion,addComment,asking,take}: {
  /** Whether it is in sight, and whether something in it waits for the person. */
  shown: boolean; news: boolean
  addComment: AddComment; asking: Asking; take: (word: NextWord) => void; finding?: Finding; setFinding: (finding?: Finding) => void
  commandOutput: string
  visual?: VisualActions; view: View; accounts?: AccountList; tasks: Task[]; current: string; open: (id:string) => void; stream: StreamPart[]; refresh: () => void; anchor: string; jump: number
  jumpTo: (place: string) => void; navigate: (path: string) => void; filesVersion: string
}) {
  const {go} = useContext(Leads)
  const [older,setOlder] = useState<Item[]>([])
  const [end,setEnd] = useState(false)
  const [error,setError] = useState('')
  const chat = useRef<HTMLDivElement>(null)
  // A message is looked for in its own conversation: another beside it has the same numbers.
  const placeOf = (name: string) => chat.current!.querySelector<HTMLElement>('[data-at="' + name + '"]')
  const bottom = useRef(true)
  const scrolled = useRef({top: 0, height: 0})
  function toEnd() {
    const box = chat.current!
    box.scrollTop = box.scrollHeight
    scrolled.current = {top: box.scrollTop, height: box.scrollHeight}
  }
  const [away,setAway] = useState(false)
  const loading = useRef(false)
  const position = useRef<{id:number; top:number} | undefined>(undefined)
  const abort = useRef(new AbortController())
  useEffect(() => () => abort.current.abort(),[])
  const items = useMemo(() => [...older.filter(i => i.id < (view.items[0]?.id ?? Infinity)),...view.items], [older,view.items])
  const humans = useMemo(() => items.filter(it => it.kind === 'human' && it.seq != null), [items])
  const changed = useMemo(() => new Set(view.turns.map(t => t.seq)), [view.turns]), lastChanged = view.turns.at(-1)?.seq
  const asks = new Map<string,Pending>()
  const answerRows = new Map<string,number>(), answers = new Map<string,Answer>(), passes = new Map<number,{row: number; decision: string}>()
  for (const {id, data} of items) {
    if (data && 'tool' in data) asks.set(data.id,data)
    else if (data && 'decision' in data) {
      answerRows.set(data.id,id)
      answers.set(data.id,data)
      if (data.step) passes.set(data.step,{row: id, decision: data.decision})
    }
  }
  const {work,think,save} = usePreferences(), hideThoughts = think === 'hide'
  const rows = useMemo(() => turnRows(items,view.words,hideThoughts), [items,view.words,hideThoughts])
  // Ctrl+D turns this conversation from the way the person set to the other one, until it is pressed again.
  const [turned,setTurned] = useState(false)
  const allOpen = (work === 'open') !== turned
  // What the person opened or shut, by every row of the turn: its first one changes as earlier pages come.
  const [chosen,setChosen] = useState<Record<number,boolean>>({})
  const isOpen = (turn: Turn) => {
    const own = turn.rows.map(id => chosen[id]).filter(open => open !== undefined)
    return own.length ? own.includes(true) : allOpen
  }
  const setOpen = (turn: Turn, open: boolean) => setChosen(was => ({...was,...Object.fromEntries(turn.rows.map(id => [id,open]))}))
  const lastPage = useRef(view.items), lastRewind = useRef(view.rewind)
  useLayoutEffect(() => {
    const first = view.items[0]?.id
    if (lastRewind.current !== view.rewind) {
      // Some of what was read before may be gone, or back. The person goes on from the end.
      setOlder([]); setEnd(false)
      bottom.current = true
    } else if (first && lastPage.current !== view.items) {
      const shifted = lastPage.current.filter(it => it.id < first)
      // A disjoint snapshot follows a large replay. Its before cursor can recover the gap.
      if (shifted.length === lastPage.current.length) { setOlder([]); setEnd(false) }
      else if (shifted.length) setOlder(prev => [...prev,...shifted])
    }
    lastPage.current = view.items
    lastRewind.current = view.rewind
  },[view.items,view.rewind])
  const more = !end && (view.words.length > humans.length || older.length > 0 || view.items.length >= 50)
  async function previous(limit = 50) {
    if (!more || loading.current || !items.length) return
    loading.current = true
    try {
      const before = items[0].id
      const page = await request<View>(conversationEndpoint(view.id)+'?before='+before+(limit === 50 ? '' : '&limit='+limit),undefined,abort.current.signal)
      const top = rows.find(r => !r.line)?.item.id, node = top && placeOf('item-'+top)
      if (node) position.current = {id:top,top:node.getBoundingClientRect().top}
      setOlder(prev => [...page.items,...prev])
      setEnd(!page.items.length || page.items.length < limit && humans.length + page.items.filter(it => it.kind === 'human').length >= view.words.length)
      setError('')
    } catch (err) { if (!abort.current.signal.aborted) setError(errorText(err)) }
    finally { loading.current = false }
  }
  useLayoutEffect(() => {
    const box = chat.current, mark = position.current
    if (!box) return
    if (mark) {
      const node = placeOf('item-'+mark.id)
      if (node) box.scrollTop += node.getBoundingClientRect().top - mark.top
      position.current = undefined
    } else if (bottom.current) toEnd()
  },[view,stream,older])
  const held = usePlace(view.id, {chat, bottom, shown, first: items[0]?.id ?? 0, free: !anchor && !finding && !news, load: () => void previous(200),
    last: items.findLast(it => ['human','assistant','question','permission','plan'].includes(it.kind))?.id ?? 0})
  // A late change card or a resized composer can move the bottom without a scroll event.
  useLayoutEffect(() => {
    const box = chat.current!
    let height = 0
    const resize = new ResizeObserver(() => {
      // Shutting what was opened at the end brings the end back without a scroll event.
      if (box.scrollHeight < height && box.scrollHeight - box.clientHeight - box.scrollTop < 24) bottom.current = true
      height = box.scrollHeight
      if (bottom.current) toEnd()
      setAway(box.scrollHeight - box.clientHeight - box.scrollTop >= 120)
    })
    resize.observe(box)
    resize.observe(box.firstElementChild!)
    return () => resize.disconnect()
  }, [])
  const jumped = useRef('')
  const jumpKey = anchor + '/' + jump
  function follow() {
    jumped.current = jumpKey
    bottom.current = true
    toEnd()
    setAway(false)
  }
  const highlight = useRef<() => void>(() => {})
  useEffect(() => () => highlight.current(), [])
  // #word-<seq> is a human word; #item-<event> is another message; #call-<event> is a tool call, shown in its turn's opened tool list.
  // A new jump count moves to the same anchor again.
  useEffect(() => {
    const call = /^#call-(\d+)$/.exec(anchor)
    if (!call && !/^#(?:word|item)-\d+$/.test(anchor)) { jumped.current=''; return }
    if (jumped.current === jumpKey) return
    let id = anchor.slice(1)
    if (call) {
      const target = Number(call[1])
      const row = items[0]?.id <= target ? rows.findLast(r => !r.line && r.item.calls && r.item.id <= target) : undefined
      if (row && !isOpen(row.turn)) { setOpen(row.turn,true); return }
      id = row ? 'item-' + row.item.id : ''
    }
    const node = id && placeOf(id)
    if (node) {
      bottom.current=false; jumped.current=jumpKey
      highlight.current()
      node.scrollIntoView({block:'center', behavior:call || matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth'})
      node.classList.add('jump')
      const timer = setTimeout(() => node.classList.remove('jump'), 1200)
      highlight.current = () => {clearTimeout(timer); node.classList.remove('jump')}
    }
    else if (more && !error) void previous()
  },[anchor,jump,view,older,end,error,chosen])
  const latest = view.sent.at(-1) ?? items.findLast(it => it.kind === 'human' || it.kind === 'assistant')
  // What the assistant writes between the calls of one turn reads as one passage: one time and one copy, at its end.
  // Unfolded calls, a drawing or a blocked call in between split it.
  const passage = new Map<Item, Item[]>(), within = new Set<Item>()
  let run: Item[] = []
  // The turn that a schedule began, in which nobody was there to ask.
  const alone = view.scheduled ? view.words[0]?.seq : undefined
  const refused = (turn: {seq?: number} | undefined, c: ToolCall) => alone !== undefined && turn?.seq === alone && c.status === 'blocked'
  const closeRun = () => {
    if (run.length) passage.set(run.at(-1)!, run)
    for (const it of run.slice(0, -1)) within.add(it)
    run = []
  }
  // The end of a turn tells under its last answer what it took and where it read.
  const ends = new Map<Item, {spent: Spent; pages: string[]}>()
  let answer: Item | undefined, calls: ToolCall[] = []
  for (const {item: it,turn,line} of rows) {
    if (!line) {
      if (it.kind === 'human') answer = undefined
      else if (it.kind === 'assistant') answer = it
      calls.push(...it.calls ?? [])
      if (it.spent) {
        if (answer && !it.spent.stopped) ends.set(answer,{spent:it.spent,pages:pagesOf(calls)})
        answer = undefined; calls = []
      }
    }
    if (it.kind === 'assistant' && !line) run.push(it)
    else if (line || it.kind !== 'tools' && it.kind !== 'chapter' || isOpen(turn) || it.calls?.some(c => visual && c.visual || c.request || refused(turn, c))) closeRun()
  }
  closeRun()
  const textOf = (it?: Item) => it ? (passage.get(it) ?? [it]).map(part => part.text || '').join('\n\n') : ''
  const lastAnswer = items.findLast(it => it.kind === 'assistant')
  // What was starred here since the page read it.
  const [stars,setStars] = useState<Record<number,boolean>>({})
  const isStarred = (it: Item) => stars[it.id] ?? !!it.starred
  async function star(it: Item) {
    const starred = (passage.get(it) ?? [it]).filter(isStarred), on = !starred.length, events = on ? [it.id] : starred.map(part => part.id)
    const show = (on: boolean) => setStars(was => ({...was,...Object.fromEntries(events.map(id => [id,on]))}))
    show(on)
    try { await request(conversationEndpoint(view.id)+'/stars',{events,on},undefined,'PUT') }
    catch (err) { show(!on); toastFailure(err) }
  }
  useActions({copyAnswer: lastAnswer && (() => {const text = textOf(lastAnswer); void copyAndSay(text,toHtml(text))})})
  const starts = view.words.filter(w => w.starts), goBack = (seq: number, what?: 'files') => askBack(view.id,view.words.find(w => w.seq === seq)!,what).catch(toastFailure)
  const [picking,setPicking] = useState<'' | 'word' | 'model'>('')
  useActions({rewind: () => starts.length ? setPicking('word') : toast(say('되감을 말이 없습니다'))})
  const working = !view.pending && ['working','preparing','rewinding'].includes(view.status)
  const lastWord = starts.at(-1), answerAgain = (model?: Target) => askBack(view.id,lastWord!,'both',{model})
  // The last answer can also be to an earlier word, or to what a Task told. The word may stand on a page not read yet.
  const answered = items.slice(0,items.indexOf(lastAnswer!)).findLast(it => it.spent || starts.some(w => w.seq === it.seq))
  const again: Line[] = working || view.pending || !lastWord || (answered ? answered.seq !== lastWord.seq : items.some(it => it.seq === lastWord.seq)) ? [] : [
    {name: say('다시 받기'), icon: 'refresh', run: () => answerAgain()}, {name: say('다른 모델로 다시 받기'), icon: 'cube', side: <Icon name="chev"/>, run: () => setPicking('model')}]
  const knows = !working && !view.pending && items.findLast(it => it.kind === 'assistant' || it.kind === 'fresh')?.kind === 'assistant'
  // How to go on stands under the last answer until something is said after it.
  const next = !working && !view.pending && !view.sent.length && items.findLast(it => ['human','assistant','fresh','rewind'].includes(it.kind))?.next
  useActions({carry: knows && !!view.context && (() => void forkOff(view.id,undefined,go).catch(toastFailure)), fresh: knows && (() => void startFresh(view.id).catch(toastFailure))})
  function messageMeta(it: Item) {
    const starred = (passage.get(it) ?? [it]).some(isStarred)
    return <span className="message-meta">
      <time dateTime={it.recorded_at}>{timeOf(it.recorded_at)}{it === latest && <Elapsed at={it.recorded_at}/>}</time>
      {ends.has(it) && <SpentLine spent={ends.get(it)!.spent} model/>}
      {starts.some(w => w.seq === it.seq) && <IconButton name="pencil" className="penb" label={say('고쳐 다시 보내기')} onClick={() => void goBack(it.seq!)}/>}
      {it.id > 0 && <IconButton name="star" className="starb" label={starred ? say('별표 떼기') : say('별표')} aria-pressed={starred} onClick={() => void star(it)}/>}
      <CopyButton text={textOf(it)} label={it.kind === 'human' ? say('내 메시지 복사') : say('답변 복사')}/>
      {it.kind === 'assistant' && <AnswerMenu again={it === lastAnswer ? again : []} on={[...forkLines(view,it,textOf(it),go),{name: say('곁질문'), icon: 'ask', side: keyOf('question'), off: !!asking.barred, run: () => asking.ask()}]} note={asking.barred} text={textOf(it)} last={it === lastAnswer ? undefined : textOf(lastAnswer)} starred={starred} star={() => void star(it)}
        address={conversationPath(view.id)+'#item-'+it.id}/>}
    </span>
  }
  const ownWords = useOwnWords(place => {
    const it = items.find(it => 'word-'+it.seq === place)
    return it ? [...starts.some(w => w.seq === it.seq) ? [{name: say('고쳐 다시 보내기'), icon: 'pencil' as const, run: () => goBack(it.seq!)}] : [],
      {name: isStarred(it) ? say('별표 떼기') : say('별표'), icon: 'star', run: () => star(it)}, {name: say('복사'), icon: 'copy', run: () => copyAndSay(it.text ?? '')}] : []
  })
  function content(it: Item, turn?: Turn, sent = false) {
    const t = tasks.find(t => t.id === it.task)
    switch (it.kind) {
      case 'human': return <div className="msg me" data-at={'word-'+it.seq} {...ownWords}>{sent && <i className="dot neu s6 ring" title={say('전달 전')}/>}{messageMeta(it)}<div>{it.text && <Folded><Markdown text={it.text}/></Folded>}
        {!!it.images?.length && <ImageViewer images={it.images.map((url,i) => ({url,name:say('붙인 이미지 {n}', {n: i+1}),about:say('“{words}”에 붙인 이미지 {n}', {words: oneLine(it.text ?? '').slice(0,40), n: i+1})}))}/>}
        {!!it.files?.length && <FileChips files={it.files}/>}
        {it.looking && <div className="looked" title={say('보내면서 보고 있던 것')}><Icon name="eye"/><Link to={seenAs(it.looking)} className="flink">{it.looking}</Link></div>}
</div></div>
      case 'assistant': return within.has(it) ? <div className="msg within"><Markdown text={it.text || ''}/></div>
        : <div className="msg"><Markdown text={it.text || ''}/>{!!ends.get(it)?.pages.length && <Sources pages={ends.get(it)!.pages}/>}{messageMeta(it)}
          <Forks of={view.forks.filter(b => (passage.get(it) ?? [it]).some(part => part.id === b.answer))}/></div>
      case 'done': return it.spent!.stopped ? <div className="flow"><Icon name="stop"/><span>{say('사용자가 멈춤')}</span>
        <span className="message-meta"><SpentLine spent={it.spent!}/></span></div> : null
      case 'tools': {
        // A drawing shows whether or not its turn is open.
        const drawings = (it.calls || []).flatMap(c => c.visual ? [{id: c.id, title: c.visual}] : [])
        const changes = turn?.seq != null && changed.has(turn.seq) ? (path: string) => navigate(panelPath(view.id,'changes',{range: 'turn:' + turn.seq!, path})) : undefined
        return <>{turn && isOpen(turn) && <Steps calls={it.calls || []} place={{steps: conversationEndpoint(view.id)+'/steps', folder: view.folder, changes}}/>}
          {(it.calls || []).filter(c => c.request).map(c => <Blocked call={c} conversation={view.id} answer={passes.get(c.id)} refresh={refresh} key={c.id}/>)}
          {(it.calls || []).filter(c => refused(turn, c)).map(c => <Refused call={c} key={c.id}/>)}
          {visual && drawings.map(v => <div className="msg" key={v.id}><VisualFigure conversation={view.id} visual={v} pick={text => visual.pick(v,text)} big={() => visual.open(v)} toCanvas={() => visual.toCanvas(v)}/></div>)}</>
      }
      case 'task': return <TaskCard id={it.task!} task={t} open={piece => navigate(taskPath(it.task!, view.id) + '/piece/' + encodeURIComponent(piece))}><button className="tline" onClick={() => open(it.task!)} aria-current={current === it.task || undefined} title={t ? t.title+' · '+taskStatus(t) : it.task}>
        <i className={'dot '+(t ? taskDot(t) : 'ring neu')}/><b>{it.task}</b><span className="tt"><span>{t?.title}</span>{t && t.repo !== view.project && <span className="task-project"> · <span className="priv">{t.repo.split(/[\\/]/).pop()}</span></span>}</span>
        <span className="st">{t && taskStatus(t)}</span><time className="when">{timeOf(t?.ended_at || it.recorded_at)}</time><Icon name="panel"/></button></TaskCard>
      case 'tell': return <Tell item={it} conversation={view.id} archived={it.id < view.items[0].id} changed={t?.last_event_at || view.active_at} refresh={refresh}/>
      case 'notice': return <Notice item={it} task={tasks.find(t => it.text?.startsWith(t.id+' '))} open={open}/>
      case 'compact': return <Packed item={it}><Kept path={conversationEndpoint(view.id)+'/compactions/'+it.id}/></Packed>
      case 'switch': return <Switched item={it} accounts={accounts}/>
      case 'chapter': return <div className="chapter">{hideSecrets(it.text ?? '')}</div>
      case 'fresh': return <Fresh item={it} conversation={view.id}/>
      case 'rewind': return <Rewound item={it} conversation={view.id}/>
      case 'question': {
        const data = it.data
        if (!data) return null
        if ('decision' in data) return <QuestionLine questions={asks.get(data.id)?.questions} answer={data} at={it.recorded_at}/>
        // The card over the message box asks it; here it is told once it is answered.
        return answerRows.has(data.id) || view.pending?.id === data.id ? null : <QuestionLine questions={data.questions} at={it.recorded_at}/>
      }
      // What the person answered stands in the line of the plan.
      case 'plan': return it.data && 'tool' in it.data ? <PlanLine item={it} conversation={view.id} answer={answers.get(it.data.id)} go={navigate}/> : null
      case 'permission': {
        if (it.data && 'decision' in it.data) {
          const a: Answer = it.data, p = asks.get(a.id)
          return <div className="flow"><Icon name={['allow_once','conversation','rule'].includes(a.decision) ? 'check' : 'close'}/><span>{decisions[a.decision] || a.decision}</span>
            <code>{!p ? hideSecrets(it.text ?? '') : p.action === 'theora' ? p.name : hideSecrets(a.rule?.target ?? p.target)}</code>{a.reason && <span className="reason">{withSecrets(a.reason)}</span>}</div>
        }
        if (it.data && (answerRows.has(it.data.id) || view.pending?.id === it.data.id)) return null
        return <div className="flow"><Icon name="shield"/><code>{hideSecrets(it.text ?? '')}</code></div>
      }
      default: return <div>{it.text}</div>
    }
  }
  const todo = view.todos.find(t => t.status === 'doing') || view.todos.find(t => t.status === 'todo')
  const drawn = rows.flatMap(({item: it,turn,line},i) => {
    const day = (!i || dayLabel(it.recorded_at) !== dayLabel(rows[i-1].item.recorded_at)) && <div className="dayl">{dayLabel(it.recorded_at)}</div>
    if (line && work === 'answer' && !isOpen(turn)) return []
    if (line) return [<div key={'turn-'+(turn.seq ?? '')} data-at={'turn-'+(turn.seq ?? '')}>{day}
      <button type="button" className="toolsum" aria-expanded={isOpen(turn)} onClick={() => setOpen(turn,!isOpen(turn))}><Icon name="chev" className="chev"/><span>{deeds(turn.calls)}</span></button></div>]
    const row = <div key={it.id} data-at={'item-'+it.id}>{day}{content(it,turn)}</div>
    const last = !rows[i+1] || rows[i+1].turn !== turn
    if (!last) return [row]
    const kept = <KeptLines key={'kept-'+(turn.seq ?? '')} calls={turn.calls} go={navigate}/>
    if (turn.seq == null || !changed.has(turn.seq)) return [row, kept]
    return [row, kept, <TurnChanges key={'changes-'+turn.seq} conversation={view.id} seq={turn.seq} version={filesVersion} navigate={navigate}
      back={() => void goBack(turn.seq!,'files')} pull={turn.seq === lastChanged && canPull(view) ? () => act('pull') : undefined}/>]
  })
  /** Opens or shuts work all over the page while the place being read stays. */
  const redraw = (change: () => void) => {
    const box = chat.current!, top = box.getBoundingClientRect().top, atEnd = bottom.current
    const mark = [...box.querySelectorAll('.msg,.flow,.packed')].find(node => node.getBoundingClientRect().bottom > top + 4)
    const was = mark?.getBoundingClientRect().top
    flushSync(change)
    if (atEnd) toEnd()
    else if (mark) box.scrollTop += mark.getBoundingClientRect().top - was!
  }
  useActions({allSteps: rows.some(r => r.line) && (() => {
    redraw(() => {setTurned(!turned); setChosen({})})
    toast(allOpen ? say('작업 과정을 접었습니다') : say('작업 과정을 모두 펼쳤습니다'))
  })})
  useActions({findHere: () => {
    const picked = getSelection()!.toString().trim()
    setFinding({chat: view.id, query: picked && !picked.includes('\n') && picked.length < 200 ? picked : finding?.query ?? '', n: (finding?.n ?? 0) + 1})
  }})
  useOffers(() => workLevels.map(([id,name]) => ({id: 'work:'+id, icon: 'rows', name: say('작업 과정: {name}', {name}),
    run: () => redraw(() => {setTurned(false); setChosen({}); void save({work: id})})})))
  /** Shuts the turn being read and shows the line it was opened with. */
  const fold = (seq: number) => {
    const turn = rows.find(r => r.line && r.turn.seq === seq)?.turn
    return turn && isOpen(turn) ? () => {
      flushSync(() => setOpen(turn,false))
      const box = chat.current!, node = placeOf('turn-'+seq)!
      box.scrollTop += node.getBoundingClientRect().top - box.getBoundingClientRect().top - 44
    } : undefined
  }
  const picked = (run: () => Promise<unknown>) => { setPicking(''); void run().catch(toastFailure) }
  return <>
    {picking && <Suspense fallback={null}>{picking === 'word' ? <PickWord words={starts} close={() => setPicking('')} pick={w => picked(() => askBack(view.id,w))}/>
      : <PickModel current={view.model} accounts={accounts} close={() => setPicking('')} pick={model => picked(() => answerAgain(model))}/>}</Suspense>}
    {view.origin && <ForkedOff origin={view.origin}/>}
    {view.scheduled && <ScheduledBy of={view.scheduled}/>}
    <div className="chat-stage">
      <div className="chat" ref={chat} tabIndex={-1} onScroll={({currentTarget:box}) => {
        const distance = box.scrollHeight - box.clientHeight - box.scrollTop
        // Only a move up by the person leaves the end. What is drawn late, such as a diagram, moves the end too: a page that
        // gets shorter pulls the place up with it and can be longer again before this event comes.
        // The browser itself moves the place it was given by less than a pixel, to fit a scaled screen.
        const redrawn = box.scrollHeight !== scrolled.current.height
        // The end also comes to a place that is held, when what was read above it turns out shorter.
        if (distance < 24 && !held.current) bottom.current = true
        else if (!redrawn && box.scrollTop < scrolled.current.top - 1) bottom.current = false
        if (distance < 24 || redrawn) scrolled.current = {top: box.scrollTop, height: box.scrollHeight}
        setAway(distance >= 120)
        if (box.scrollTop < 48) void previous()
      }}>
        {/* What opens under the pointer grows down from there, so the page does not follow its end. */}
        <div onClickCapture={e => {if ((e.target as Element).closest('.toolsum,.wk,.hid,.packed')) bottom.current = false}}>{error && <button className="btn" onClick={() => void previous()}>{say('{error} · 다시 읽기', {error})}</button>}
          {drawn}
          {next && <NextWords words={next} take={take}/>}
          {view.sent.map(it => <div key={'sent-'+it.seq}>{content(it,undefined,true)}</div>)}
          {/* Each message the agent writes between tool calls is its own paragraph, with when it began. */}
          {stream.map((p,i) => <div className="msg" key={i}><LiveMarkdown text={p.text}/><ReadAloud text={p.text} ended={p.ended !== undefined}/><span className="message-meta">
            <time dateTime={p.at}>{timeOf(p.at)}</time><CopyButton text={p.text} label={say('답변 복사')}/></span></div>)}
          {working && <Working view={view} last={commandOutput} navigate={navigate}/>}
          <McpLogins servers={view.logins} go={navigate}/>
        </div>
      </div>
      {!!view.words.length && <ChatOutline chat={chat} words={view.words} loaded={humans.length} changed={changed} jump={jumpTo} fold={fold}/>}
      <Selected chat={chat} add={(quote,text='') => addComment({path:'',line:0,range:'',quote,text})} ask={asking.ask}/>
      {finding && <ChatFind key={finding.n} chat={chat} finding={finding} first={items[0]?.id ?? 0} more={more} load={() => void previous(200)} close={() => {
        setFinding()
        if (!matchMedia('(pointer: coarse)').matches) act('box')
      }} reveal={range => {
        const box = chat.current!, place = range.getBoundingClientRect(), {top,bottom: end,height} = box.getBoundingClientRect()
        // Earlier items just came in, and the place that was read is not held for this one.
        const moved = position.current
        position.current = undefined
        if (!moved && place.top >= top+60 && place.bottom <= end-30) return
        bottom.current = false
        box.scrollTop += place.top-top-height/3
      }}/>}
      {away && <button className="chat-bottom" aria-label={say('맨 아래로')} title={say('맨 아래로')} onClick={follow}>
        <Icon name="down"/>{(working || stream.length > 0) && <i className="dot run"/>}
      </button>}
    </div>
    {todo && <div className="ccol todo-strip"><div><button onClick={() => navigate(panelPath(view.id,'todos'))}>
      <Icon name="todo"/><span>{hideSecrets(todo.body)}</span>
      {/* A reply that ended with items left says so rather than looking still at work. */}
      <small>{view.status === 'idle' || view.status === 'error' ? say('응답 끝남 · 미완료 {n}개', {n: view.todos.filter(t => t.status !== 'done').length})
        : say('완료 {done}/전체 {n}', {done: view.todos.filter(t => t.status === 'done').length, n: view.todos.length})}</small><Icon name="chev"/>
    </button></div></div>}
  </>
}
