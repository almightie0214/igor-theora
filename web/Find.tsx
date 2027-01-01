import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { act, actionName, actions, available, keyNow, keyOf, Keys, offered } from './actions'
import { conversationEndpoint, conversationPath, projectName, taskPath, type Project, type Task } from './api'
import type { Attentions } from './attention'
import { unmarked } from './ChatOutline'
import { living, type Conversation } from './conversation'
import { useNow } from './Quota'
import { ago, relative } from './detail'
import { Icon } from './icons'
import { readLink } from './address'
import { useTextScale } from './look'
import { usePreferences } from './preferences'
import { sections } from './route'
import { findSettings, placeOf, settingPath, settingRows } from './settingRows'
import { SearchList, type Found } from './SearchList'
import { say } from './text'
import { useViewWidth } from './useColumns'
import { useFiles } from './useFiles'
import { useRead } from './useRead'
import { useSettled } from './useSettled'

export type FindKind = 'all' | 'chats' | 'tasks' | 'files' | 'stars' | 'actions'

/** A part of a message: the words that were found and what stands around them, or how it starts. */
interface Excerpt { conversation: string; event: number; role: 'human' | 'assistant'; at: string; before: string; hit?: string; after?: string }
interface Excerpts { found: Excerpt[]; error?: string }
const Words = ({of: {before, hit, after = ''}}: {of: Excerpt}) => <>{unmarked(before)}{hit && <mark>{hit}</mark>}{unmarked(after)}</>

const has = (words: string, query: string) => words.toLowerCase().includes(query)

// What chats are narrowed by and in which order they come stays until the page is loaded again.
let narrowed = {waiting: false, archived: false, here: false, made: false}

/** What the marked row leads to: the messages around the one that was found, or the last answer. */
function Peek({chat, event, query}: {chat: Conversation; event?: number; query: string}) {
  const now = useNow()
  const read = useRead<Excerpt[]>(conversationEndpoint(chat.id) + '/around?' + new URLSearchParams(event ? {event: String(event), q: query} : {}), 0)
  return <div className="find-peek"><b className="priv">{chat.title || chat.id}</b>
    {read?.error && <p role="alert">{read.error}</p>}
    {read?.data?.map(x => <div key={x.event} className={x.role === 'human' ? 'mine priv' : 'priv'}><Words of={x}/></div>)}
    <div className="dim"><Icon name="record"/>{ago(living(chat)?.active_at || chat.opened_at, now)}</div></div>
}

export default function Find({start, tasks, every, conversations, live, projects, here, repo, openFile, openAt, close, navigate}: {
  start: FindKind; conversations: Conversation[]; tasks: Task[]; projects: Project[]; live: Attentions
  /** The Tasks of all projects, for a pasted address. */
  every: Task[]
  /** The project on the screen, empty without one. */
  here: string
  /** The open conversation's folder. Without a conversation there is no panel to open a file in. */
  repo: string; openFile: (path: string) => void; close: () => void; navigate: (path: string) => void
  openAt: (id: string, event: number, query?: string) => void
}) {
  const {save} = usePreferences()
  const now = useNow(), wide = useViewWidth() >= 900 * useTextScale()
  const [kind, setKind] = useState(start)
  const [typed, setTyped] = useState('')
  const [marked, setMarked] = useState<string>()
  const [narrow, setNarrow] = useState(narrowed)
  narrowed = narrow
  // The window stays when another find key is pressed over it.
  const [from, setFrom] = useState(start)
  if (from !== start) {setFrom(start); setKind(start); setTyped('')}
  const link = readLink(typed), query = link ? '' : typed.trim().toLowerCase(), settled = useSettled(query)
  const wanted = (k: FindKind) => kind === k || kind === 'all'
  const files = useFiles(repo && wanted('files') && (query || kind === 'files') ? repo : '', query)
  // What is found under all kinds together shows the first few of each.
  const few = <T,>(list: T[]) => kind === 'all' ? list.slice(0, 4) : list
  const by = kind === 'chats' ? narrow : {waiting: false, archived: false, here: false, made: false}
  const homeOf = (c: Conversation) => living(c)?.playground ? '' : c.project
  const inside = wanted('chats') && query.length > 1
  const texts = useRead<Excerpts>(inside && settled === query ? '/api/find?' + new URLSearchParams({q: query, limit: kind === 'all' ? '3' : '30', ...by.here && {project: here},
    ...by.waiting && {waiting: '1'}, ...by.archived && {archived: '1'}, ...by.made && {made: '1'}}) : '', 0)
  const stars = useRead<Excerpts>(kind === 'stars' ? '/api/stars?' + new URLSearchParams({q: settled}) : '', 0)
  const searching = inside && !texts || kind === 'stars' && !stars
  const chatOf = (id: string) => conversations.find(c => c.id === id)
  const rows: (Found & {chat?: string; event?: number})[] = []
  if (wanted('chats')) {
    const chats = conversations.filter(c => has(c.title || c.id, query) && (by.archived ? c.archived : query || !c.archived)
      && (!by.waiting || live[c.id]?.state === 'wait') && (!by.here || homeOf(c) === here))
    if (by.made) chats.sort((a, b) => b.created_at.localeCompare(a.created_at))
    rows.push(...few(chats).map(c => ({
      id: c.id, chat: c.id, priv: true, icon: c.archived ? 'archive' as const : 'comment' as const, name: c.title || c.id, detail: projectName(projects, homeOf(c)),
      side: c.archived ? say('보관됨') : relative(c.active_at, now), place: conversationPath(c.id), run: () => navigate(conversationPath(c.id))})))
  }
  const said = (x: Excerpt, head?: boolean) => ({
    id: 'said:' + x.event, chat: x.conversation, event: x.event, tall: true, priv: true, name: chatOf(x.conversation)?.title || x.conversation, detail: <Words of={x}/>, side: relative(x.at, now),
    head: head && <div className="pick-group">{say('내용')}</div>})
  if (inside) rows.push(...(texts?.data?.found ?? []).map((x, i) => ({...said(x, !i), icon: x.role === 'human' ? 'user' as const : 'comment' as const, run: () => openAt(x.conversation, x.event, query)})))
  if (kind === 'stars') rows.push(...(stars?.data?.found ?? []).filter(x => !settled || x.hit || has(chatOf(x.conversation)?.title ?? '', settled)).map(x => ({...said(x), icon: 'star' as const, run: () => openAt(x.conversation, x.event)})))
  if (query && kind === 'all' || kind === 'tasks') rows.push(...few(tasks.filter(t => has(t.id + ' ' + t.title, query))).map((t): Found => ({
    id: t.id, priv: true, icon: 'later', name: t.id + ' ' + t.title, detail: projectName(projects, t.repo),
    side: t.archived ? say('보관됨') : relative(t.ended_at || t.last_event_at || t.registered_at, now), place: taskPath(t.id, t.origin_conversation), run: () => navigate(taskPath(t.id, t.origin_conversation))})))
  rows.push(...few((files?.data?.files || []).filter(f => !f.dir)).map((f): Found => ({
    id: 'file:' + f.path, icon: 'file', name: f.path.split('/').pop()!, detail: f.path, run: () => openFile(f.path)})))
  if (wanted('actions')) {
    rows.push(...available().filter(id => id !== 'find').map((id): Found => ({
      id: 'act:' + id, icon: actions[id].icon || 'arrow', name: actionName(actions[id]), side: keyNow(id) && <Keys of={keyNow(id)!}/>, run: () => act(id)})).filter(r => has(r.name, query)))
    // Every value of a setting would bury the acts themselves, so these come by name.
    if (query) rows.push(...[
      ...Object.entries(sections).map(([id, name]): Found => ({id: 'set:' + id, icon: 'gear', name: say('설정 · {name}', {name}), run: () => navigate('/settings/' + id)})),
      ...([['system', say('시스템')], ['light', say('라이트')], ['dark', say('다크')]] as const).map(([theme, name]): Found =>
        ({id: 'theme:' + theme, icon: 'eye', name: say('화면 모드: {name}', {name}), run: () => void save({theme})})),
      ...offered(),
    ].filter(r => has(r.name, query)), ...findSettings(query).rows.filter(id => id !== 'keys').slice(0, 8).map((id): Found =>
      ({id: 'line:' + id, icon: 'gear', name: settingRows[id].name, detail: say('설정 · {name}', {name: placeOf(id)}), run: () => navigate(settingPath(id))})))
  }
  // A pasted address leads to one place.
  const linked = link && (link.conversation ? conversations.find(c => c.id === link.conversation) : every.find(t => t.id === link.id))
  if (link) rows.splice(0, rows.length, ...linked ? [{id: linked.id, priv: true, chat: link.conversation, icon: 'link' as const, name: link.conversation ? linked.title || linked.id : linked.id + ' ' + linked.title,
    detail: projectName(projects, 'playground' in linked && linked.playground ? '' : 'project' in linked ? linked.project : linked.repo), side: linked.archived && say('보관됨'), place: link.path, run: () => navigate(link.path)}] : [])
  const kinds: [FindKind, string][] = [['all', say('전체')], ['chats', say('대화')], ...tasks.length ? [['tasks', 'Task'] as [FindKind, string]] : [],
    ...repo ? [['files', say('파일#여럿')] as [FindKind, string]] : [], ['stars', say('별표#여럿')], ['actions', say('동작')]]
  function type(value: string) {
    const command = value.startsWith('>')
    if (command) setKind('actions')
    setTyped(command ? value.slice(1) : value)
  }
  const row = rows.find(r => r.id === marked), chat = wide && row?.chat ? chatOf(row.chat) : undefined
  const errors = [files?.error, texts?.error, texts?.data?.error, stars?.error, stars?.data?.error].filter(error => error)
  const toggle = (name: 'waiting' | 'archived' | 'here', label: string) => <button aria-pressed={narrow[name]} onClick={() => setNarrow(n => ({...n, [name]: !n[name]}))}>{label}</button>
  // The window goes first, so what is chosen can take the focus.
  return <Dialog isOpen className="find-win" aria-label={say('찾기')} onOpenChange={open => {if (!open) close()}}>
    <div className="find-body"><div className="find-main">
      <SearchList label={say('찾기')} placeholder={say('대화, 파일, 동작 찾기')} query={typed} setQuery={type} onMark={setMarked} rows={rows.map(r => ({...r, run: () => {close(); requestAnimationFrame(r.run)}}))}
        none={link ? say('이 콘솔에 없는 주소입니다') : searching ? say('찾는 중…') : undefined}>
        <div className="find-kinds" role="group" aria-label={say('찾을 것')} onMouseDown={e => e.preventDefault()}>
          {kinds.map(([id, name]) => <button key={id} aria-pressed={id === kind} onClick={() => setKind(id)}>{name}</button>)}
          <span className="gap"/><button onClick={() => act('project')}>{say('프로젝트')} <kbd>{keyOf('project')}</kbd></button></div>
        {kind === 'chats' && <div className="find-kinds find-filters" role="group" aria-label={say('거르기와 순서')} onMouseDown={e => e.preventDefault()}>
          {toggle('waiting', say('확인 필요'))}{toggle('archived', say('보관한 것'))}{toggle('here', say('이 프로젝트'))}
          <span className="gap"/>{[false, true].map(made => <button key={String(made)} aria-pressed={narrow.made === made} onClick={() => setNarrow(n => ({...n, made}))}>{made ? say('만든 순') : say('마지막 답 순')}</button>)}</div>}
      </SearchList>
      {errors.length > 0 && <p className="pick-none" role="alert">{errors.join('\n')}</p>}
    </div>
    {chat && <Peek key={row!.id} chat={chat} event={row!.event} query={settled}/>}</div>
  </Dialog>
}
