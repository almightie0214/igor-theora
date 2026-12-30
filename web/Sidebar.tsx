import { Fragment, useContext, useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { conversationPath, projectName, request, taskPath, type Account, type AccountProvider, type Project } from './api'
import { byState, listed as latest, shows, states, type Attentions, type Item } from './attention'
import { act, keyOf, tip, useActions } from './actions'
import { comparePath, folded, membersOf } from './compared'
import { startOf, type Unsent } from './draft'
import { Icon, IconButton } from './icons'
import { setLook, useLook } from './look'
import { usePreferences } from './preferences'
import { PickBar } from './PickBar'
import { ProjectTaskActions } from './ProjectTaskActions'
import type { Problems } from './Problems'
import { QuotaMenu } from './QuotaMenu'
import { LabelMark } from './RowMenu'
import { Rows } from './rows'
import { sections, type Section } from './sections'
import { ComparedRow, ConversationRow, ModelRow, TaskRow, UnsentRow } from './SideRow'
import './sidebar.css'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useDragging, useFileDrop } from './useDragging'
import { useStored } from './useStored'
import { ViewMenu } from './ViewMenu'

interface Props {
  /** Those of the project, and those of every project. */
  items: Item[]; all: Item[]
  live: Attentions; conversation: string; /** The number of those that are being compared. */ compare: string; now: boolean; archive: boolean
  /** Rows are picked here, not in the overview over the screen. */
  picks: boolean
  /** How many of the latest are listed. */
  listing: number; more: () => void
  project: string; projects: Project[]
  accounts: Account[]; providers: AccountProvider[]; problems?: Problems; current: string; unread: number
  /** Opens a new conversation, in the project if one is given. */
  start: (repo?: string) => void
  /** The new conversations not sent yet, and the number of the one on the screen: 0 is an empty box, -1 none of them. */
  unsent: Unsent[]; written: number
  /** Puts files dropped on a conversation in its message box, or with an empty id in one for a new conversation. */
  attach: (id: string, files: File[]) => void
  navigate: (path: string) => void; collapse?: () => void; find?: () => void
}

export function Sidebar(props: Props) {
  const {live, project, current, conversation, compare, written, navigate} = props
  // Those that got the same words are one row.
  const items = useMemo(() => folded(props.items), [props.items]), all = useMemo(() => folded(props.all), [props.all])
  const [folds, setFolds] = useState<Record<string, boolean>>({})
  const [filter, setFilter] = useState<'' | 'wait' | 'work'>('')
  const {group} = usePreferences()
  // What was put off is out of the way until the person looks for it.
  const [closed, setClosed] = useStored<Record<string, boolean>>('theora.side.folded', {later: true})
  // While the pointer is over the list its rows keep the places of the states it had then: a row must not move away under a click.
  const [held, setHeld] = useState<Attentions>()
  const place = (i: Item) => held?.[i.id] ?? i.at
  /** Whether it, or one of those it stands for, is on the screen. */
  const isAt = (i: Item) => i.members ? i.id === 'compare-' + compare || i.members.some(m => m.id === conversation) : i.id === conversation
  const pathOf = (i: Item) => i.members ? comparePath(i.chat!.worktree!.compared!) : conversationPath(i.id)
  const passing = items.filter(i => !filter || place(i).state === filter).sort((a, b) => byState(place(a), place(b)))
  const recent = new Set(latest(items, props.listing))
  const shown = passing.filter(i => filter || recent.has(i) || place(i).state !== 'seen' || i.at.until || i.at.goes || isAt(i) || i.id === current)
  const chats = shown.filter(i => i.chat), loose = shown.filter(i => i.task)
  const later: Section = {key: 'later', name: say('나중에'), items: chats.filter(i => i.at.until)}
  const parts = sections(chats.filter(i => !i.at.until), group, props.projects, place)
  const {put} = useContext(Rows)
  const whole = (key: string) => sections(all.filter(i => i.chat).sort((a, b) => byState(place(a), place(b))), group, props.projects, place).find(p => p.key === key)!.items.map(i => i.id)
  // What moves one row moves all that it stands for.
  const every = (ids: string[]) => ids.flatMap(id => membersOf(all.find(i => i.id === id)!).map(m => m.id))
  const drag = useDragging(parts, whole, (ids, to) => void put(every(ids), {...to, order: to.order && every(to.order)}).catch(toastFailure), () => setHeld(undefined))
  const files = useFileDrop(props.attach)
  const [removed, setRemoved] = useState<number[]>([])
  const unsent = filter ? [] : props.unsent.filter(u => (!project || u.project === project) && !removed.includes(u.id))
  // The words go for good once the way back has passed.
  function remove({id, task}: Unsent) {
    const back = () => setRemoved(ids => ids.filter(other => other !== id))
    setRemoved(ids => [...ids, id])
    if (written === id) props.start()
    toast(say('쓰다 만 글을 지웠습니다'), back, () => request('/api/drafts', {input: {id}}, undefined, 'PUT')
      .then(() => { if (task) startOf(0, task).load() }, e => { back(); toastFailure(e) }))
  }
  const listed = [...parts, later].flatMap(p => closed[p.key] ? [] : p.items)
  function step(by: number) {
    const at = listed.findIndex(isAt)
    navigate(pathOf(listed[((at < 0 && by < 0 ? 0 : at) + by + listed.length) % listed.length]))
  }
  useActions({prevChat: listed.length > 0 && (() => step(-1)), nextChat: listed.length > 0 && (() => step(1))})
  // One row is selected: the page the main area shows. A Task opened inside its conversation sits in the panel, so the conversation's row stands for both.
  const page = shown.some(i => membersOf(i).some(m => m.id === conversation)) ? '' : current
  const idWidth = items.reduce((width, i) => Math.max(width, ...[...i.kids, ...i.task ? [i.task] : []].map(t => t.id.length)), 3)
  const taskRow = (t: Item['kids'][number], id: string) => <TaskRow key={t.id} task={t} at={shows(live, t)} current={t.id === page} sub open={() => navigate(taskPath(t.id, id))}/>
  function row(item: Item) {
    const {id, title, kids, members} = item, open = folds[id] ?? isAt(item)
    if (members) return <Fragment key={id}>
      <ComparedRow item={item} path={pathOf(item)} current={id === 'compare-' + compare} mark={drag.mark(id)} navigate={navigate}><button className="fold" aria-expanded={open} aria-label={open ? say('{name} 대화 접기', {name: title}) : say('{name} 대화 펴기', {name: title})}
        onClick={() => setFolds({...folds, [id]: !open})}><Icon name={open ? 'down' : 'chev'}/></button></ComparedRow>
      {open && members.flatMap(m => [<ModelRow key={m.id} item={m} current={m.id === conversation} navigate={navigate}/>, ...m.kids.map(t => taskRow(t, m.id))])}
    </Fragment>
    return <Fragment key={id}>
      <ConversationRow item={item} chat={item.chat!} project={projectName(props.projects, item.chat!.playground ? '' : item.repo)} current={conversation === id} mark={drag.mark(id) + (files.over === id ? ' over' : '')} navigate={navigate}>
        {kids.length > 0 && <button className="fold" aria-expanded={open} aria-label={open ? say('{name} Task 접기', {name: title}) : say('{name} Task 펴기', {name: title})}
          onClick={() => setFolds({...folds, [id]: !open})}><Icon name={open ? 'down' : 'chev'}/></button>}
      </ConversationRow>
      {open && kids.map(t => taskRow(t, id))}
    </Fragment>
  }
  const section = ({key, name, items, repo, label}: Pick<Section, 'key' | 'name' | 'repo' | 'label'> & {items: unknown[]}, rows: ReactNode) => items.length > 0 && <section key={key} data-part={key} className={drag.takes(key) ? 'takes' : undefined}>
    <div className="shead section"><button type="button" className="sfold" aria-expanded={!closed[key]} onClick={() => setClosed({...closed, [key]: !closed[key]})}>
      <span>{label && <LabelMark id={label}/>}<span className={repo || label ? 'priv' : undefined}>{name}</span></span>{closed[key] && <span className="n">{items.length}</span>}<Icon name={closed[key] ? 'chev' : 'down'}/></button>
      {(repo !== undefined || key === 'all') && <IconButton name="plus" label={repo !== undefined ? say('{name}에서 새 대화', {name}) : say('새 대화')} onClick={() => props.start(repo ?? '')}/>}</div>
    {!closed[key] && rows}</section>
  const hiding = useLook().hide
  return <nav className="side" aria-label={say('옆 막대')} {...files.handlers}>
    <div className="proj">{props.collapse && <IconButton name="sideOn" label={say('옆 막대 접기')} title={tip(say('옆 막대 접기'), 'side')} onClick={props.collapse} />}
      <button type="button" className="projbtn" aria-haspopup="dialog" title={tip(say('프로젝트 고르기'), 'project')} onClick={() => act('project')}>
        <Icon name="folder"/><span className={project ? 'priv' : undefined}>{project ? projectName(props.projects, project) : say('모든 프로젝트')}</span></button>
      {project && <ProjectTaskActions key={project} tasks={items.flatMap(i => i.task ?? i.kids).filter(t => t.repo === project)}/>}
      <ViewMenu/>
    </div>
    <button className={'srow big ' + (written === 0 ? 'cur' : '') + (files.over === '' ? ' over' : '')} data-files="" onClick={() => props.start()}><Icon name="newc"/><span className="t">{say('새 대화')}</span></button>
    {props.find && <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">{say('찾기')}</span><kbd className="kbd">{keyOf('find', ' ')}</kbd></button>}
    <button className={'srow ' + (props.now ? 'cur' : '')} aria-current={props.now ? 'page' : undefined} onClick={() => act('now')}><Icon name="canvas"/><span className="t">{say('현황')}</span><kbd className="kbd">{keyOf('now', ' ')}</kbd>{props.unread > 0 && <span className="cnt">{props.unread}</span>}</button>
    <div className="chat-filters" role="group" aria-label={say('대화 거르기')}>
      {(['', 'wait', 'work'] as const).map(key => <button key={key} className={'fchip' + (filter === key ? ' cur' : '')} aria-pressed={filter === key} onClick={() => setFilter(key)}>
        {key && <i className={'dot s6 ' + (key === 'wait' ? 'wait' : 'run')}/>}{key ? states[key] : say('전체')}</button>)}
    </div>
    <div className={'task-scroll' + (drag.held ? ' moving' : '')} {...drag.handlers} style={{'--task-id-width': idWidth + 'ch'} as CSSProperties}
      onPointerEnter={e => { if (e.pointerType === 'mouse') setHeld(Object.fromEntries(items.map(i => [i.id, i.at]))) }} onPointerLeave={() => { if (!drag.held) setHeld(undefined) }}>
      {section({key: 'unsent', name: say('쓰다 만 글'), items: unsent}, unsent.map(u => <UnsentRow key={u.id} words={u} project={projectName(props.projects, u.project)} current={written === u.id} remove={() => remove(u)} navigate={navigate}/>))}
      {parts.map(p => section(p, p.items.map(row)))}
      {section({key: 'tasks', name: 'Task', items: loose}, loose.map(i => <TaskRow key={i.id} task={i.task!} at={i.at} current={i.id === page} open={() => navigate(taskPath(i.id))}/>))}
      {section(later, later.items.map(row))}
      {!filter && shown.length < items.length && items.length > props.listing && <button className="srow older" onClick={props.more}>{say('이전 대화 더 보기')}</button>}
      {!filter && <button className={'srow older' + (props.archive ? ' cur' : '')} aria-current={props.archive ? 'page' : undefined} onClick={() => navigate('/archive')}>{say('보관함')}</button>}
      {!chats.length && !loose.length && filter && <p className="dim" role="status">{say('조건에 맞는 대화가 없습니다')}</p>}
    </div>
    <div className="sfoot">{props.picks ? <PickBar/> : <><QuotaMenu accounts={props.accounts} providers={props.providers} problems={props.problems} navigate={navigate}/>
      {hiding && <IconButton name="eyeOff" label={say('가리기 끄기')} onClick={() => setLook({hide: false})}/>}</>}</div>
  </nav>
}
