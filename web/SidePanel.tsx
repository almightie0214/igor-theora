import { lazy, memo, Suspense, useMemo, type ReactNode, type Ref } from 'react'
import { tip } from './actions'
import { AgentPanel } from './Agents'
import { panelPath, type Task } from './api'
import { Canvas } from './Canvas'
import { ConversationChanges } from './Changes'
import type { CardContent, VisualActions } from './Chat'
import type { PanelComment } from './Code'
import type { View } from './conversation'
import type { Detail } from './detail'
import { FileView } from './FileView'
import { IconButton } from './icons'
import { Loading } from './Loading'
import { Panel } from './Panel'
import { VisualView, type Visual } from './Render'
import type { Route } from './route'
import type { Around } from './Side'
import { say } from './text'
import { Todos } from './Todos'
import { conversationViews, fileChoice, PanelQuick, taskChoice, viewChoice, visualChoice, ViewPicker, type PanelChoice } from './ViewPicker'

// The terminal brings xterm, so it loads when it first shows.
const TerminalView = lazy(() => import('./Terminal').then(m => ({default: m.TerminalView})))
// While the panel slides shut it keeps showing what it showed when it was last open.
const Keep = memo(({children}: {open: boolean; children: ReactNode}) => children, (_, next) => !next.open)

interface SidePanelProps {
  around: Around; route: Route; view?: View; tasks: Task[]; files: string[]; visuals: Visual[]
  /** The Task the panel shows, or why it could not be read. */
  detail?: Detail; detailError?: string
  open: boolean; card?: CardContent; cardClose: Ref<HTMLButtonElement>; under: boolean
  chatVersion: number; agentsVersion: number; terminalsVersion: number; filesVersion: string
  commented: Set<string>; addComment: (c: PanelComment) => void
  navigate: (path: string) => void; choose: (key: string) => void; openFile: (path: string, line?: number) => void; toggle: () => void
  toChat: (call?: number) => void; jumpToWord: (seq: number) => void; toCanvas: VisualActions['toCanvas']
  archive: () => Promise<void>; refresh: () => void
}

/** What the panel shows of a conversation or a Task: one of its views, and over it the card that waits for an answer. */
export function SidePanel({around, route, view, tasks, files, visuals, detail, detailError, open, card, cardClose, under, chatVersion, agentsVersion, terminalsVersion, filesVersion,
  commented, addComment, navigate, choose, openFile, toggle, toChat, jumpToWord, toCanvas, archive, refresh}: SidePanelProps) {
  const {desktop, phone} = around, conv = route.conversation
  const views = useMemo(() => conversationViews(conv, view), [conv, view])
  const choices = [views, tasks.map(taskChoice), [...files.map(fileChoice), ...visuals.map(visualChoice)]].filter(group => group.length)
  const widening = around.big ? say('패널 되돌리기') : say('패널 넓히기')
  const tools = (ref?: Ref<HTMLButtonElement>) => <>{!phone && <IconButton name={around.big ? 'min' : 'max'} label={widening} title={tip(widening, 'bigPanel')} aria-pressed={around.big} onClick={around.widen}/>}
    {!desktop && <IconButton ref={ref} name="close" label={say('패널 닫기')} title={tip(say('패널 닫기'), 'panel')} onClick={toggle}/>}</>
  const quick = conv && !card && <PanelQuick views={views} current={route.id ? '' : route.view || 'todos'} choose={choose}/>
  const picker = (current: PanelChoice) => <ViewPicker current={current} groups={choices} choose={choose}/>
  const head = (current: PanelChoice, extra?: ReactNode) => <><header className="phead">{picker(current)}{extra}{tools()}</header>{quick}</>
  const shown = () => {
    switch (route.view) {
      case 'terminal': return <>{head(viewChoice('terminal'))}
        <Suspense><TerminalView key={conv} conversation={conv} version={chatVersion + '/' + terminalsVersion} phone={phone} choice={{shell: route.shell, job: route.job}}
          choose={({shell, job}) => navigate(panelPath(conv, 'terminal', {shell, job}))} openFile={openFile} canReveal={view?.can_reveal}/></Suspense></>
      case 'agents': return <>{head(viewChoice('agents'))}
        {view && <AgentPanel view={view} version={chatVersion + '/' + agentsVersion} compact={phone} chat={toChat} go={navigate}/>}</>
      // The canvas is read again whenever its board changes, here or in another tab.
      case 'canvas': return <Canvas key={conv} conversation={conv} version={view?.canvas.rev ?? 0} frame={route.frame} add={addComment}
        head={extra => head(viewChoice('canvas'), extra)}/>
      case 'visual': return <VisualView key={route.visual} conversation={conv} id={route.visual}
        head={(title, extra) => head(visualChoice({id: route.visual, title}), extra)} toCanvas={toCanvas}/>
      case 'file': return <FileView key={route.file} conversation={conv} path={route.file} line={route.line} version={filesVersion} commented={commented} add={addComment}
        canReveal={view?.can_reveal} head={extra => head(fileChoice(route.file), extra)}/>
      case 'changes': return <>{head(viewChoice('changes'))}
        <ConversationChanges conversation={conv} turns={view?.turns || []} turn={route.turn} file={route.file} hit={{line: route.line, deleted: route.old}} version={filesVersion}
          choose={turn => navigate(panelPath(conv, 'changes', {turn: turn === 'all' ? '' : turn}))} openFile={openFile} commented={commented} add={addComment}/></>
    }
    if (route.view === 'todos' || !route.id) return <>{head(viewChoice('todos'))}
      <Todos key={view?.id} id={view?.id || ''} items={view?.todos || []} refresh={refresh} jump={jumpToWord}/></>
    if (detail) return <Panel accounts={around.accounts?.accounts || []} key={route.id} quick={quick} picker={picker(taskChoice(detail.summary))} detail={detail} route={route} version={around.detailVersion}
      navigate={navigate} archive={archive} tools={tools()} connectionError={around.connectionError} refresh={refresh}/>
    return <><header className="phead"><span className="panel-load" role="status">{detailError}</span>{tools()}</header>{quick}{!detailError && <Loading label={say('Task를 읽는 중…')}/>}</>
  }
  return <Keep open={open}>
    {card && <><header className="phead"><b className="card-title">{card.title}</b>{tools(cardClose)}</header>
      {conv && <PanelQuick views={views} current="" choose={choose}/>}
      <div className="pbody" key={card.id}>{card.body}</div></>}
    {/* The view stays mounted under the card so its state survives. */}
    {under && <div className="route-panel" hidden={!!card}>{shown()}</div>}
  </Keep>
}
