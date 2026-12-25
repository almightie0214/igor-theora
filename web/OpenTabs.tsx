import { useLayoutEffect, useRef, useState, type DragEvent, type MouseEvent, type ReactNode, type Ref } from 'react'
import { act, actions, keyOf as keyName, tip, type ActionId } from './actions'
import { conversationPath, type Task } from './api'
import { Dot, type Attentions } from './attention'
import { living, taskDot, type Conversation } from './conversation'
import { base, fileShape } from './files'
import { Icon, IconButton } from './icons'
import { useHere } from './useHere'
import { useLongPress } from './menu'
import { SureButton } from './Modal'
import { NameBox } from './NameBox'
import { hidden } from './look'
import { linesForFile } from './open'
import { ownPage, useOwnTitles } from './ownPages'
import { shortOf } from './pages'
import { openMenu, type Line } from './PointMenu'
import { isShared, readScreen } from './route'
import { oneLine } from './Secret'
import { say } from './text'
import { hideTip } from './Tips'
import { focusPanel, type Stance, type usePanel } from './usePanel'
import './opentabs.css'

type Panel = ReturnType<typeof usePanel>
export interface Known { side: string; stances: Record<string, Stance>; conversations: Conversation[]; tasks: Task[]; attention: Attentions }
interface Look { name: string; title: string; mark: ReactNode; count?: number }

/** How something in the panel is told from the rest. */
function lookOf(item: string, items: string[], {side, stances, conversations, tasks, attention}: Known): Look {
  if (isShared(item)) {
    const view = item.split('?')[0] as ActionId, {icon} = actions[view], pull = view === 'pr' ? stances[side]?.pull : undefined, name = pull ? actions[view].name + ' #' + pull : pull === 0 ? say('PR 만들기') : actions[view].name
    return {name, title: tip(name, view), mark: <Icon name={icon!}/>,
      count: view === 'changes' ? living(conversations.find(c => conversationPath(c.id) === side))?.changed?.files : view === 'todos' ? stances[side]?.todo : undefined}
  }
  const at = readScreen(item), {shells, sides, pages} = stances[at.side] ?? {}
  // Of two that stand beside each other, one can be of the conversation that is not in use.
  const of = at.side !== side && conversations.find(c => c.id === at.conversation)?.title
  const look = (name: string, title: string, mark: ReactNode): Look => ({name, title: of ? title + '\n' + oneLine(of) : title, mark})
  if (at.id) {
    const task = tasks.find(t => t.id === at.id)
    return look(at.id, at.id + ' ' + oneLine(task?.title ?? ''), task ? <i className={'dot ' + taskDot(task)}/> : <Icon name="cube"/>)
  }
  if (at.view === 'file' && !at.file) return look(actions.files.name, tip(actions.files.name, 'files'), <Icon name="folders"/>)
  if (at.view === 'file') {
    const name = base(at.file), twin = items.some(other => { const {view, file} = readScreen(other); return view === 'file' && file !== at.file && base(file) === name })
    return look(twin ? name + ' · ' + (at.file.split(/[\\/]/).at(-2) || '.') : name, at.file + (at.line ? ':' + at.line : ''), <Icon name={fileShape(at.file)}/>)
  }
  if (at.view === 'side') {
    const name = oneLine(sides?.find(({id}) => id === at.chat)?.title ?? '') || say('곁질문'), shows = attention[at.chat]
    return look(name, say('곁질문') + (at.chat ? ' · ' + name : ''), shows && shows.state !== 'seen' ? <Dot at={shows}/> : <Icon name="ask"/>)
  }
  if (at.view === 'web') {
    const page = pages?.find(p => p.id === at.page), own = at.own ? ownPage(at.own) : undefined, address = shortOf(own?.url || page?.address || at.url), name = oneLine((own ?? page)?.title ?? '') || address || actions.browser.name
    return look(hidden(name), hidden(address ? name + '\n' + address : tip(name, 'browser')), page?.wants ? <Dot at={{state: 'wait'}}/> : <Icon name="globe"/>)
  }
  if (at.view === 'plan') return look(say('계획'), say('계획'), <Icon name="plan"/>)
  if (at.view === 'visual') return look(at.name || say('시각화'), at.name || say('시각화'), <Icon name="expand"/>)
  if (at.job) {
    const job = shells?.jobs.find(j => j.n === at.job), name = job ? oneLine(job.command) : say('명령')
    return look(name, name, <i className={'dot s6 ' + (!job || !job.ended_at ? 'run pulse' : job.exit_code || job.stopped ? 'err' : 'ok')}/>)
  }
  const shell = shells?.shells.find(s => s.n === at.shell), name = shell?.name ?? say('터미널')
  return look(name, shell?.end || shell?.running ? name + ' · ' + (shell.end || shell.running) : name, shell?.running ? <i className="dot s6 run pulse"/> : shell?.end ? <i className="dot s6 ring neu"/> : <Icon name="term"/>)
}

/** What is open in the panel, in one row over what stands in front. */
export function OpenTabs({panel, known, phone, big, widen, hide}: {
  panel: Panel; known: Known; phone: boolean; big: boolean; widen: () => void
  /** The button that closes the panel, which the app has in its own bar. */
  hide?: Ref<HTMLButtonElement> | false
}) {
  const {items, at, card, offers} = panel, here = useHere(true), box = useRef<HTMLDivElement>(null)
  const [held, setHeld] = useState<string>()
  useOwnTitles()
  // The number of the one that what is dragged would stand before, which can be one past the last.
  const [spot, setSpot] = useState<number>()
  const looks = items.map(item => lookOf(item, items, known))
  useLayoutEffect(() => {
    const resize = new ResizeObserver(() => box.current!.querySelector('.otab.on')?.scrollIntoView({block: 'nearest', inline: 'nearest'}))
    resize.observe(box.current!)
    return () => resize.disconnect()
  }, [at, card?.key, looks.map(look => look.name).join()])
  function menu(tab: HTMLElement, x: number, y: number) {
    const i = Number(tab.dataset.item), item = items[i]
    if (!item) return
    const {conversation, side, view, file} = readScreen(isShared(item) ? '/' : item), others = items.filter(other => other !== item && !panel.sureOf(other))
    const lines: Line[][] = [[{name: say('닫기'), icon: 'close', side: keyName('closeTab'), run: () => panel.tryClose(item)},
      ...others.length ? [{name: say('다른 패널 탭 닫기'), run: () => panel.close(...others)}] : []]]
    if (!phone && (items.length > 1 || panel.low)) lines[0].push({name: say('아래에 함께 보기'), icon: 'under', run: () => panel.lower(item, true)})
    if (view === 'file' && file) lines.push(linesForFile(conversation, file, known.stances[side]?.here ? here : undefined))
    if (view === 'terminal') lines.push([...panel.shellOf(item) ? [{name: say('이름 바꾸기'), icon: 'pencil', side: keyName('renameTerminal'), run: () => panel.shells.rename(item)} satisfies Line] : [], {name: say('터미널에서 찾기'), icon: 'search', side: keyName('findOutput'), run: () => {
      if (item !== at || card) panel.turn({open: true, at: item})
      requestAnimationFrame(() => act('findOutput'))
    }}])
    openMenu(looks[i].name, {x, y}, lines)
  }
  const press = useLongPress<HTMLDivElement>(menu)
  /** A finger that rested on it opened its menu: letting go does nothing more. */
  const pick = (item: string) => { if (press.suppressClick.current) press.suppressClick.current = false; else panel.turn({open: true, at: item}) }
  function over(e: DragEvent) {
    if (!held) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'move'
    const tab = (e.target as Element).closest<HTMLElement>('.otab[data-item]'), {left = 0, width = 0} = tab?.getBoundingClientRect() ?? {}
    setSpot(tab ? Number(tab.dataset.item) + Number(e.clientX > left + width / 2) : items.length)
  }
  function drop(e: DragEvent) {
    if (!held || spot === undefined) return
    e.preventDefault()
    panel.order(held, items[spot])
    setHeld(undefined)
    setSpot(undefined)
  }
  const [below, setBelow] = useState(false), fits = !phone && !!held && (items.length > 1 || !!panel.low)
  const close = (name: string, sure: string, run: () => void) => <SureButton className="x" name={say('닫기') + ' · ' + name} label={<Icon name="close"/>} sure={sure} run={run}/>
  const middle = (item: string) => ({onMouseDown: (e: MouseEvent) => { if (e.button === 1) e.preventDefault() }, onAuxClick: (e: MouseEvent) => { if (e.button === 1) panel.tryClose(item) }})
  const wider = big ? say('패널 되돌리기') : say('패널 넓히기')
  return <><header className="openrow">
    <div className="otabs" role="tablist" aria-label={say('패널에 연 것')} ref={box} onWheel={e => { box.current!.scrollLeft += e.deltaY || e.deltaX }}
      onDragOver={over} onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(undefined) }} onDrop={drop}>
      {card && <div className="otab on" role="presentation"><button type="button" className="oname" role="tab" aria-selected title={card.title}><Icon name="fread"/><span className="ell">{card.title}</span></button>
        {close(card.title, '', panel.closeFront)}</div>}
      {items.map((item, i) => {
        const {name, title, mark, count} = looks[i], on = item === at && !card, shell = panel.shellOf(item)
        return <div key={item} role="presentation" data-item={i} draggable={!phone && panel.naming !== item}
          className={['otab', on && 'on', held === item && 'drag', shell && 'shell', held && (spot === i ? 'before' : spot === items.length && i === spot - 1 && 'after')].filter(Boolean).join(' ')}
          onContextMenu={press.contextMenu} onPointerDown={press.start} onPointerMove={press.move} onPointerUp={press.cancel} onPointerCancel={press.cancel} {...middle(item)}
          onDragStart={e => {
            hideTip()
            e.dataTransfer.effectAllowed = 'move'
            e.dataTransfer.setData('text/plain', title)
            // Changing the tab while the browser takes its picture would end the drag.
            setTimeout(() => setHeld(item))
          }} onDragEnd={() => { setHeld(undefined); setSpot(undefined) }}>
          {panel.naming === item ? <TabName panel={panel} name={name}/>
            : <button type="button" className="oname" role="tab" aria-selected={on} aria-haspopup="menu" title={title} onClick={() => pick(item)}>{mark}<span className="ell">{name}</span>{!!count && <span className="badge">{count}</span>}</button>}
          {close(name, panel.sureOf(item), () => void panel.close(item))}
        </div>
      })}
      {offers && <IconButton name="plus" className="newtab" label={say('새 패널 탭')} title={tip(say('새 패널 탭'), 'newItem')} aria-pressed={!at && !card} onClick={() => act('newItem')}/>}
    </div>
    <span className="gap"/>
    {!phone && <IconButton name={big ? 'min' : 'max'} label={wider} title={tip(wider, 'bigPanel')} aria-pressed={big} onClick={widen}/>}
    {hide !== false && <IconButton ref={hide} name="close" label={say('패널 닫기')} title={tip(say('패널 닫기'), 'panel')} onClick={() => act('panel')}/>}
  </header>
    {fits && <div className={below ? 'underzone over' : 'underzone'} onDragOver={e => { e.preventDefault(); e.dataTransfer.dropEffect = 'move'; setBelow(true) }} onDragLeave={() => setBelow(false)}
      onDrop={e => { e.preventDefault(); panel.lower(held, true); setHeld(undefined); setBelow(false) }}><span>{say('아래에 함께 보기')}</span></div>}
  </>
}

/** Gives a shell a name. An empty one brings the first back. */
const TabName = ({panel: {naming, name: save, shells}, name}: {panel: Panel; name: string}) =>
  <NameBox name={name} label={say('터미널 이름')} save={next => save(naming, next)} done={back => { shells.rename(''); if (back) focusPanel(naming) }}/>

/** The head of what stands under the one in front. */
export function UnderHead({panel, known}: {panel: Panel; known: Known}) {
  useOwnTitles()
  const {low} = panel, {name, title, mark, count} = lookOf(low, [low, ...panel.items], known)
  return <header className="underhead">{mark}{panel.naming === low ? <TabName panel={panel} name={name}/> : <b title={title}>{name}</b>}{!!count && <span className="badge">{count}</span>}<span className="gap"/>
    <IconButton name="up" label={say('위로')} onClick={() => panel.lower(low, false)}/>
    <SureButton className="x" name={say('닫기') + ' · ' + name} label={<Icon name="close"/>} sure={panel.sureOf(low)} run={() => void panel.close(low)}/>
  </header>
}
