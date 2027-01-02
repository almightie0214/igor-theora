import { lazy, Suspense, useRef } from 'react'
import { AgentPanel } from './Agents'
import { conversationEndpoint, panelPath, type Task } from './api'
import { Canvas } from './Canvas'
import { changesPath } from './comparison'
import { ConversationChanges } from './ConversationChanges'
import type { Asking, CardContent, VisualActions } from './Chat'
import type { ChatModels } from './ChatModel'
import type { PanelComment } from './Code'
import { living, type View } from './conversation'
import type { Detail } from './detail'
import { FileView } from './FileView'
import { GitHub } from './GitHub'
import { Loading } from './Loading'
import { NewTab } from './NewTab'
import { OwnPage } from './OwnPage'
import type { Pages } from './pages'
import { PageView } from './PageView'
import { Panel } from './Panel'
import { PlanView } from './Plan'
import type { Line } from './PointMenu'
import { PullRequest } from './PullRequest'
import { VisualView } from './Render'
import { keyOf, type Screen } from './route'
import type { Around } from './Side'
import { SideQuestion } from './SideQuestion'
import { Cleared } from './Worktree'
import { Selected } from './Selected'
import { say } from './text'
import { Times } from './Times'
import { Todos } from './Todos'
import { useScrolled } from './useScrolled'
import type { Shells } from './useShells'

// The terminal brings xterm, so it loads when it first shows.
const TerminalView = lazy(() => import('./Terminal').then(m => ({default: m.TerminalView})))
interface SidePanelProps {
  around: Around; view?: View; tasks: Task[]
  /** What stands in front, or none on the page that lists what can be opened. */
  front?: Screen
  /** This is the one under it. */
  low?: boolean
  /** The Task that stands in front, or why it could not be read. */
  detail?: Detail; detailError?: string
  card?: CardContent; shells?: Shells; pages?: Pages
  chatVersion: number; agentsVersion: number; filesVersion: string; reviewVersion: number
  commented: Set<string>; addComment: (c: PanelComment, ask?: string) => void; mention: (words: string) => void; attach: (file: File) => void
  navigate: (path: string) => void; openFile: (path: string, line?: number) => void; shellLines: (open: (kind: string) => void) => Line[]
  swap: (item: string, path: string, line?: number, chosen?: boolean) => void
  /** Puts something else in the place of what is open. */ put: (item: string, to: string) => void
  toChat: (call?: number) => void; jumpToWord: (seq: number) => void; visual: VisualActions
  archive: () => Promise<void>; archiveChat: () => Promise<void>; refresh: () => void; asking: Asking; models: ChatModels
}

/** What stands in front in the panel, and over it the card that waits for an answer. */
export function SidePanel({around, view, tasks, front, low = false, detail, detailError, card, shells, pages, chatVersion, agentsVersion, filesVersion, reviewVersion,
  commented, addComment, mention, attach, navigate, openFile, shellLines, swap, put, toChat, jumpToWord, visual, archive, archiveChat, refresh, asking, models}: SidePanelProps) {
  const {phone} = around, conv = view?.id ?? '', box = useRef<HTMLDivElement>(null)
  useScrolled(box, front?.path ?? '')
  const shown = () => {
    if (!front) return view && <NewTab view={view} changed={living(around.conversations.find(c => c.id === conv))?.changed} live={around.attention} asking={asking} tasks={tasks} shells={shells} pages={pages} navigate={navigate} openFile={openFile} shellLines={shellLines}/>
    if (view?.worktree?.state === 'cleared' && (front.view === 'file' || front.view === 'changes' || front.view === 'pr')) return <div className="pbody"><Cleared id={view.id}/></div>
    switch (front.view) {
      case 'terminal': return <Suspense><TerminalView conversation={front.conversation} run={front.run} shell={front.shell} job={front.job} shells={shells} phone={phone} item={front.path} add={(quote, text = '', ask) => addComment({path: '', line: 0, range: '', quote, text}, ask)}/></Suspense>
      case 'agents': return view && <AgentPanel view={view} version={chatVersion + '/' + agentsVersion} compact={phone} chat={toChat} go={navigate}/>
      // The canvas is read again whenever its board changes, here or in another tab.
      case 'canvas': return <Canvas conversation={front.conversation} version={view?.canvas.rev ?? 0} frame={front.frame} put={front.put} add={addComment}/>
      case 'visual': return <VisualView conversation={front.conversation} id={front.visual} pick={visual.pick} toCanvas={visual.toCanvas}/>
      case 'plan': return <PlanView conversation={front.conversation} event={front.plan} commented={commented} add={addComment}
        choose={id => navigate(panelPath(front.conversation, 'plan', {id}))}/>
      case 'file': return <FileView view={view} conversation={front.conversation} path={front.file} line={front.line} to={front.to} low={low} version={filesVersion} commented={commented} add={addComment} mention={mention}
        swap={(path, line, chosen) => swap(front.path, path, line, chosen)}
        changes={() => navigate(changesPath(front.conversation, 'work', {path: front.file}))}/>
      case 'changes': return <ConversationChanges view={view} conversation={front.conversation} range={front.range} file={front.file} hit={{line: front.line, to: front.to, deleted: front.old}} version={filesVersion} reviewVersion={reviewVersion} accounts={around.accounts} phone={phone} big={around.big}
        choose={range => navigate(changesPath(front.conversation, range))} openFile={openFile} commented={commented} add={addComment} mention={mention}/>
      case 'web': return front.own ? <OwnPage conversation={front.conversation} id={front.own} address={front.url} phone={phone} shown={around.visible && !around.now && !around.zen && !card} low={low} navigate={navigate} attach={attach}/>
        : view && <PageView view={view} id={front.page} address={front.url} item={front.path} pages={pages} phone={phone} visible={around.visible && !card} low={low} put={put} navigate={navigate} add={addComment} attach={attach}/>
      case 'pr': return view && <PullRequest view={view} archive={archiveChat}/>
      case 'github': return view && around.visible && !around.now && !around.zen && !card && <GitHub key={view.folder} view={view}/>
      case 'time': return <div className="pbody"><Times address={conversationEndpoint(front.conversation) + '/spans'} version={view?.status ?? ''}/></div>
      case 'side': return view && <SideQuestion home={view} id={front.chat} around={around} models={models} add={addComment}/>
      case 'todos': return <Todos id={front.conversation} items={view?.todos || []} refresh={refresh} jump={jumpToWord}/>
    }
    if (detail) return <Panel accounts={around.accounts?.accounts || []} detail={detail} route={front} version={around.detailVersion}
      navigate={navigate} archive={archive} connectionError={around.connectionError} refresh={refresh}/>
    return detailError ? <div className="pbody"><div role="alert" className="interp">{detailError}</div></div> : <Loading label={say('Task를 읽는 중…')}/>
  }
  return <>
    {card && <div className="panel-view" tabIndex={-1}><div className="pbody" key={card.id}>{card.body}</div></div>}
    {/* What it covers stays mounted, so its state survives. The tree beside a file stays from one file to the next. */}
    <div className="panel-view" tabIndex={-1} hidden={!!card} data-view={front?.view} data-item={front && keyOf(front.path)} key={front && [front.conversation, front.view, front.view === 'file' ? '' : keyOf(front.path)].join()} ref={box}>{shown()}
      {(front?.view === 'file' || front?.view === 'changes' || front?.view === 'plan') && <Selected chat={box} add={(quote, text = '') => addComment({path: '', line: 0, range: '', quote, text, ...front.plan && {plan: front.plan}})} ask={asking.ask}/>}</div>
  </>
}
