import { Fragment, lazy, Suspense, useContext, useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { keyFor, tip } from './actions'
import { conversationEndpoint, conversationPath, errorText, projectName, request, taskPath, type AccountList, type Project } from './api'
import { byLatest, byWait, Dot, shows, states, type Attentions, type Item } from './attention'
import { Answered, useAnswers } from './Answered'
import { answersOf, comparePath, conversationCount, membersOf, modelOf } from './compared'
import { useChatError } from './ChatError'
import type { Target } from './ChatModel'
import type { View } from './conversation'
import { Clock, compact, duration } from './detail'
import { send as tellApp } from './Desktop'
import { draftOf, hasWords, useDraft } from './draft'
import { DraftArea } from './DraftArea'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { targetLabel } from './models'
import './overview.css'
import { Permission } from './Permission'
import { PlanCard } from './Plan'
import { PickBar, Tick } from './PickBar'
import { usePreferences } from './preferences'
import { QuestionCard } from './Question'
import { canSettle, Rename, RowButton, Rows, useRow } from './rows'
import { schedulesPath } from './schedule'
import { withSecrets } from './Secret'
import { say } from './text'
import { useRead } from './useRead'
import { Lines } from './Summary'
import { useViewWidth } from './useColumns'
import { useStored } from './useStored'
import { VisibleClock } from './VisibleClock'

const Projects = lazy(() => import('./Projects'))

const columns = {title: say('이름#열'), project: say('프로젝트#열'), model: say('모델#열'), time: say('걸린 시간'), tokens: say('토큰#열')}
type Column = keyof typeof columns
/** The most time and tokens come first, and names from the start of the alphabet. */
const starts = (column: Column) => column === 'time' || column === 'tokens' ? -1 : 1
const count = (column: Column) => starts(column) < 0 ? 'amount' : undefined

/** How long it worked: every turn that ended, and the one at work. */
const took = ({at, chat, task}: Item, now: number) => ((chat ?? task)?.elapsed_ms ?? 0) + (at.state === 'work' && (task || at.kind === 'work') ? Math.max(0, now - Date.parse(at.since!)) : 0)
export const tokens = ({chat, task}: Item) => { const usage = (chat ?? task)?.usage; return usage ? usage.new_input + usage.output : 0 }
const code = ({kind}: Item['at']) => kind === 'permission' || kind === 'work' ? ' mono' : ''
const path = ({id, chat, task, members}: Item) => members ? comparePath(chat!.worktree!.compared!) : chat ? conversationPath(id) : taskPath(id, task!.origin_conversation)

export function Took({item}: {item: Item}) {
  const ms = took(item, useContext(Clock))
  return ms >= 1000 ? duration(ms) : null
}

/** Says one more thing to a conversation without opening it. */
function Reply({conversation, sent}: {conversation: string; sent: () => void}) {
  const draft = draftOf(conversation)
  const {words, arriving, sending, error: unsaved} = useDraft(draft)
  const {send: key} = usePreferences()
  const [error, setError] = useState('')
  const attached = words.files.length + arriving.length + words.comments.length
  async function send() {
    if (sending || arriving.length || !hasWords(words)) return
    setError('')
    try {
      await draft.send(({text, files, comments}) => request(conversationEndpoint(conversation) + '/messages', {text, files, ...comments.length ? {comments} : {}, later: false}))
      sent()
    } catch (e) { setError(errorText(e)) }
  }
  function type(e: ReactKeyboardEvent) {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || matchMedia('(pointer: coarse)').matches) return
    if (key === 'enter' ? e.shiftKey : !e.ctrlKey && !e.metaKey) return
    e.preventDefault()
    void send()
  }
  return <><div className="reply">
    <DraftArea rows={1} value={words.text} readOnly={sending} placeholder={say('이어서 말하기')} aria-label={say('이어서 말하기')} onChange={e => draft.type(e.target.value)} onBlur={draft.save} onKeyDown={type}/>
    {attached > 0 && <span className="dim">{say('붙인 것 {n}개', {n: attached})}</span>}
    <IconButton name="send" className="send" label={say('보내기')} title={tip(say('보내기'), 'send', keyFor('send', key))} disabled={arriving.length > 0} onClick={() => void send()}/></div>
    {(error || unsaved) && <div role="alert">{error || unsaved}</div>}</>
}

interface Around { accounts?: AccountList; version: number; navigate: (path: string, how?: {card: string}) => void; refresh: () => void }

/** What stands under an open row: the card to answer, the whole answer, the error, or what is being done. */
function OpenedChat({item: {id, at}, answered, sent, close, link, ...around}: Around & {item: Item; answered: () => void; sent: () => void; close: () => void; link: ReactNode}) {
  const read = useRead<View>(conversationEndpoint(id), JSON.stringify([at.state, at.since, at.ask]), undefined, true)
  const view = read?.data
  if (!view) return <div className="iopen">{read?.error ? <div role="alert">{read.error}</div> : <Loading/>}<div className="oacts">{link}</div></div>
  const last = view.items.findLast(it => it.kind === 'assistant' && it.text)?.text, asked = view.items.findLast(it => it.kind === 'human')?.text
  if (view.pending) {
    const card = {p: view.pending, conversation: id, refresh: answered, back: () => {}, folded: false, fold: close, setCard: () => {},
      openCard: (card: string) => around.navigate(conversationPath(id), {card: conversationPath(id) + '#' + card})}
    return <div className="iopen">{last && <div className="said">{withSecrets(last)}</div>}
      {view.pending.kind === 'question' ? <QuestionCard key={view.pending.id} {...card}/> : view.pending.kind === 'plan' ? <PlanCard key={view.pending.id} {...card} view={view} navigate={around.navigate}/> : <Permission key={view.pending.id} {...card} view={view}/>}
      <div className="oacts">{link}</div></div>
  }
  const reply = <Reply conversation={id} sent={sent}/>
  if (view.status === 'error') return <Stopped {...around} view={view} reply={reply} link={link}/>
  return <div className="iopen">
    {at.state === 'work' ? <>{asked && <div className="said">{withSecrets(asked)}</div>}<div className={'doing' + code(at)}>{at.line}</div></> : last && <div className="told"><Markdown text={last}/></div>}
    {reply}<div className="oacts">{link}</div></div>
}

function Stopped({view, reply, link, ...around}: Around & {view: View; reply: ReactNode; link: ReactNode}) {
  const {text, button, dialog} = useChatError({view, ...around})
  return <div className="iopen"><div>{text}</div>{reply}<div className="oacts">{button}{link}</div>{dialog}</div>
}

/** Starts work without leaving the overview. */
function NewWork({repo, projects, chosen, write, refresh}: {repo: string; projects: Project[]; chosen: (repo: string) => void; write: (text: string) => Promise<void>; refresh: () => void}) {
  const [text, setText] = useStored('theora.now.words', '')
  const [choosing, setChoosing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const box = useRef<HTMLInputElement>(null)
  async function start() {
    if (busy || !text.trim()) return
    setBusy(true); setError('')
    try {
      const {model} = await request<{model: Target | null}>('/api/conversations/defaults')
      // The first conversation of all: its screen is where a model is picked.
      if (!model) await write(text)
      else await request('/api/conversations', {project: repo, model, text, files: []})
      setText('')
      refresh()
    } catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  const back = () => { setChoosing(false); requestAnimationFrame(() => box.current?.focus()) }
  return <><form className="newwork" onSubmit={e => { e.preventDefault(); void start() }}>
    <button type="button" className="pickb" aria-haspopup="dialog" onClick={() => setChoosing(true)}><Icon name="folder"/><span className={repo && 'priv'}>{repo ? projectName(projects, repo) : say('플레이그라운드')}</span></button>
    <input ref={box} value={text} readOnly={busy} placeholder={say('새 일 시작하기')} aria-label={say('새 일 시작하기')} autoComplete="off" onChange={e => setText(e.target.value)}/>
    <IconButton name="send" className="send" label={say('시작')} onClick={() => void start()}/></form>
    {error && <span role="alert">{error}</span>}
    {choosing && <Suspense fallback={null}><Projects projects={projects} chosen={repo} none={{name: say('플레이그라운드'), detail: say('프로젝트 없이 이 대화만의 빈 폴더에서 시작'), icon: 'cube'}}
      pick={value => { chosen(value); back() }} close={back}/></Suspense>}</>
}

interface RowProps {item: Item; open: boolean; press: () => void; children: ReactNode}

/** What a row of the table and a card of the board do alike. */
function useEntry({item, open, press}: RowProps) {
  const {picks} = useContext(Rows), picked = picks.rows.some(i => i.id === item.id)
  return {className: 'nr' + (open ? ' open' : '') + (picked ? ' picked' : ''), 'data-now': item.id, 'data-place': item.chat || item.task ? path(item) : undefined, tabIndex: 0, 'aria-expanded': open, 'aria-selected': picks.picking ? picked : undefined, 'aria-keyshortcuts': item.chat && 'F2',
    onClick: (e: MouseEvent) => { if (!picks.press(item.id, 'now', e)) press() },
    onMouseDown: (e: MouseEvent) => { if (e.shiftKey) e.preventDefault() }, ...useRow(item.id, 'now', !!item.chat)}
}

const Row = (props: RowProps) => <tr {...useEntry(props)}>{props.children}<td className="ra"><RowButton id={props.item.id} place="now"/></td></tr>

const Card = ({under, ...props}: RowProps & {under: ReactNode}) => <div className="bcard"><div role="treeitem" {...useEntry(props)}>{props.children}</div>{under}<RowButton id={props.item.id} place="now"/></div>

/** Every conversation and Task by its state, where the person answers without opening them.
 * It lies over the screen it was opened from, which stays as it was. */
export function Overview({items, live, open, setOpen, projects, repo, selectRepo, write, settle, archive, inert, schedules, children, ...around}: Around & {
  /** Those that got the same words are one of them. */
  items: Item[]; live: Attentions; projects: Project[]
  /** The row that is open. What it only tells counts as seen from then on. */
  open: string; setOpen: (id: string) => void
  /** Where new work starts, unless another project is picked here. */
  repo: string; selectRepo: (repo: string) => void
  /** Puts the words in the box of a new conversation, on its own screen. */
  write: (text: string) => Promise<void>
  /** Marks all of these as seen, and archives those that are conversations. */
  settle: (rows: Item[]) => void; archive: (rows: Item[]) => void
  inert: boolean; /** What runs by itself, which stands here instead of the rows while it is asked for. */ schedules: ReactNode; children: ReactNode
}) {
  const {renaming, picks} = useContext(Rows), named = useAnswers()
  const main = useRef<HTMLElement>(null)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => main.current?.focus(), [])
  // An error of the app is gone once it was read.
  useEffect(() => open.startsWith('app-') ? () => tellApp('seen-error ' + open.slice(4)) : undefined, [open])
  const [[by, way], setSort] = useStored<[Column | '', number]>('theora.now.sort', ['', 1])
  const [folded, setFolded] = useStored<Item['at']['state'][]>('theora.now.folded', [])
  const [view, setView] = useStored<'table' | 'board'>('theora.now.view', 'table')
  const phone = useViewWidth() < 760, board = !phone && view === 'board'
  const {navigate} = around
  // An open row stays where it was opened until it is closed: looking settles it, and its work may end meanwhile.
  const [kept, setKept] = useState<Item['at']>()
  const every = items.flatMap(membersOf)
  /** Whether it is open, or stands for one that is. */
  const holds = (i: Item) => i.id === open || !!i.members?.some(m => m.id === open)
  const place = (i: Item) => holds(i) && kept || i.at
  // A Task at work has a row of its own: under its conversation, or alone when that one is in another group.
  const running = (i: Item) => i.kids.map((t): Item => ({id: t.id, title: t.title, repo: t.repo, task: t, kids: [], at: shows(live, t)})).filter(t => t.at.state === 'work')
  const value = (i: Item, column: Column) => column === 'title' ? i.title : column === 'project' ? project(i) : column === 'model' ? model(i) : i.members ? 0 : column === 'time' ? took(i, Date.now()) : tokens(i)
  const project = ({chat, repo}: Item) => chat?.playground ? say('플레이그라운드') : repo && projectName(projects, repo)
  const model = ({chat, task, members}: Item) => members ? conversationCount(members.length) : chat ? modelOf(chat) : task?.model ? targetLabel({provider: task.provider, model: task.model}) : ''
  const answers = ({chat, task, members}: Item) => members ? [] : chat ? answersOf(chat) : task?.model ? [{provider: task.provider ?? '', model: task.model, effort: ''}] : []
  function compare(a: Item, b: Item) {
    const [x, y] = [value(a, by as Column), value(b, by as Column)]
    return way * (typeof x === 'number' ? x - (y as number) : x.localeCompare(y as string))
  }
  const groups = (['wait', 'work', 'seen'] as const).map(state => {
    const rows = items.filter(i => place(i).state === state).sort((a, b) => (state === 'wait' ? byWait : byLatest)(place(a), place(b)))
    if (state === 'work') rows.push(...items.filter(i => place(i).state !== 'work').flatMap(running))
    if (by && !board) rows.sort(compare)
    return {state, rows: rows.flatMap(item => [{item, under: false}, ...item.members && holds(item) ? item.members.map(item => ({item, under: true})) : [], ...state === 'work' && item.chat ? running(item).map(item => ({item, under: true})) : []])}
  }).filter(g => board || g.rows.length)
  const rowsNow = () => [...box.current!.querySelectorAll<HTMLElement>('.nr')]
  function show(id: string) {
    const at = rowsNow().findIndex(row => row.dataset.now === (id || open))
    flushSync(() => { const row = items.find(i => membersOf(i).some(m => m.id === id) || i.id === id); setOpen(id); setKept(row && place(row)) })
    const rows = rowsNow(), row = id ? rows.find(row => row.dataset.now === id) : rows[Math.min(Math.max(at, 0), rows.length - 1)]
    if (id) row?.nextElementSibling?.scrollIntoView({block: 'nearest'})
    row?.focus()
  }
  const close = () => show('')
  // An answered card makes way for the next one.
  const answered = () => show(every.filter(i => i.at.ask && i.id !== open).sort((a, b) => byWait(a.at, b.at))[0]?.id ?? '')
  const press = useRef((_: KeyboardEvent) => {})
  press.current = e => {
    if (schedules || e.defaultPrevented || e.isComposing || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey || document.querySelector('dialog[open]')) return
    if (e.key === 'Escape') {
      if (open) { e.preventDefault(); close() }
      return
    }
    const rows = rowsNow(), at = rows.indexOf(e.target as HTMLElement)
    if (at < 0 && e.target !== document.body && e.target !== main.current) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      rows[at < 0 ? 0 : Math.max(0, Math.min(rows.length - 1, at + (e.key === 'ArrowDown' ? 1 : -1)))]?.focus()
    } else if (at >= 0 && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault()
      // On an open card Enter only ever answers.
      if (!e.repeat && !(rows[at].dataset.now === open && every.find(i => i.id === open)?.at.ask)) rows[at].click()
    }
  }
  useEffect(() => {
    const key = (e: KeyboardEvent) => press.current(e)
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [])
  function go(e: MouseEvent, item: Item) {
    e.preventDefault()
    e.stopPropagation()
    if (!picks.press(item.id, 'now', e)) navigate(path(item))
  }
  function opened(item: Item) {
    if (!item.chat && !item.task) return <div className="iopen"><div>{item.at.line}</div></div>
    const link = <a href={path(item)} onClick={e => go(e, item)}>{item.chat ? say('대화 열기 →') : say('{task} 보기 →', {task: item.id})}</a>
    return item.chat ? <OpenedChat {...around} item={item} answered={answered} sent={close} close={close} link={link}/> : <div className="iopen"><div>{item.at.line}</div><div className="oacts">{link}</div></div>
  }
  const sortBy = (column: Column) => setSort(by !== column ? [column, starts(column)] : way === starts(column) ? [column, -way] : ['', 1])
  const width = Object.keys(columns).length + 2
  const shown = (state: Item['at']['state'], rows: {item: Item; under: boolean}[]) => rows.filter(({item, under}) => item.at.state === state && !(under && item.chat)).length || ''
  function sweep(state: Item['at']['state'], rows: {item: Item; under: boolean}[]) {
    const all = rows.filter(r => !r.under).flatMap(({item}) => membersOf(item)), looked = all.filter(canSettle), idle = all.filter(i => i.chat && i.at.state === 'seen')
    if (state === 'wait' && looked.length) return <button type="button" className="btn" onClick={() => settle(looked)}>{say('모두 확인함으로')}</button>
    if (state === 'seen' && idle.length) return <button type="button" className="btn" onClick={() => archive(idle)}>{say('모두 보관')}</button>
  }
  const name = (item: Item) => <div>{picks.picking && every.includes(item) && !item.id.startsWith('app-') && <Tick id={item.id}/>}<Dot at={item.at}/>{renaming?.id === item.id && renaming.place === 'now' ? <Rename id={item.id} title={item.title} place="now"/> : item.chat || item.task
    ? <button type="button" className="nmb" tabIndex={-1} onClick={e => go(e, item)}>{item.task && <><span className="task-id">{item.id}</span> </>}{item.chat && !item.members && !items.includes(item) ? <span>{model(item)}</span> : <span className="priv">{item.title}</span>}</button> : <span className="nmb priv">{item.title}</span>}</div>
  const toggle = (item: Item) => () => show(item.id === open || item.members && holds(item) ? '' : item.id)
  return <main className="main overview" tabIndex={-1} ref={main} inert={inert} aria-label={say('현황')}>
    {children}
    <div className="nowbar">{picks.picking && !inert ? <PickBar/> : <NewWork {...{repo, projects}} chosen={selectRepo} write={write} refresh={around.refresh}/>}
      <div className="s-seg views" role="group" aria-label={say('보기 방식')}>{(phone ? ['table'] as const : ['table', 'board'] as const).map(v => <IconButton key={v} name={v} label={v === 'table' ? say('표#보기') : say('보드')} aria-pressed={!schedules && (phone || v === view)}
        onClick={() => { if (!phone) setView(v); if (schedules) navigate('/now') }}/>)}<IconButton name="record" label={say('예약')} aria-pressed={!!schedules} onClick={() => navigate(schedulesPath)}/></div></div>
    <div className="nowbody" ref={box}>{schedules || <VisibleClock active={items.some(i => i.at.state === 'work')}>
      {board ? <div className="nowboard">{groups.map(({state, rows}) => <section key={state}><div className="shead section"><span>{states[state]} <span className="n">{shown(state, rows)}</span></span>{sweep(state, rows)}</div>
        <div role="tree" aria-label={states[state]}>{rows.map(({item}) => <Card key={item.id} item={item} open={holds(item)} press={toggle(item)} under={item.id === open && !item.members && opened(item)}>
          {name(item)}{(item.members || item.id !== open) && item.at.line && <p className={code(item.at)}><span className="priv">{item.at.line}</span></p>}
          <small><span className="priv">{project(item)}</span>{item.members ? ' · ' + model(item) : item.chat?.changed?.files ? <>{' · '}<Lines changed={item.chat.changed}/></> : null}</small></Card>)}</div></section>)}</div>
      : groups.length ? <div className="ntable"><table><thead><tr>{(Object.entries(columns) as [Column, string][]).map(([column, name]) =>
        <th key={column} className={count(column)} aria-sort={by !== column ? 'none' : way > 0 ? 'ascending' : 'descending'}><button type="button" onClick={() => sortBy(column)}>{name}{by === column && <Icon name={way > 0 ? 'up' : 'down'}/>}</button></th>)}<th colSpan={2}/></tr></thead>
        {groups.map(({state, rows}) => {
          const shut = folded.includes(state)
          return <tbody key={state}><tr className="grp"><th colSpan={width} scope="rowgroup"><div><button type="button" className="sfold" aria-expanded={!shut} onClick={() => setFolded(shut ? folded.filter(s => s !== state) : [...folded, state])}>
            {states[state]}<span className="n">{shown(state, rows)}</span><Icon name={shut ? 'chev' : 'down'}/></button>{sweep(state, rows)}</div></th></tr>
            {!shut && rows.map(({item, under}) => <Fragment key={item.id}>
              <Row item={item} open={holds(item)} press={toggle(item)}>
                <td className={'nm' + (under ? ' under' : '')}>{name(item)}</td>
                <td className="c"><span className="priv">{project(item)}</span></td><td className="c by" title={answers(item).length > 1 ? named(answers(item)).map(a => a.name + ' ' + a.how).join('\n') : undefined}>{item.members ? model(item) : <Answered by={answers(item)}/>}</td><td className="c amount">{!item.members && <Took item={item}/>}</td><td className="c amount">{!item.members && tokens(item) > 0 && compact(tokens(item))}</td>
                <td className={'says' + code(item.at)}><span className="priv">{item.at.line}</span></td></Row>
              {item.id === open && !item.members && <tr className="unfolded"><td colSpan={width}>{opened(item)}</td></tr>}
            </Fragment>)}</tbody>
        })}</table></div> : <p className="dim nonow">{say('조건에 맞는 대화가 없습니다')}</p>}
    </VisibleClock>}</div>
  </main>
}
