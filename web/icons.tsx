import { useEffect, useState, type ButtonHTMLAttributes, type ComponentProps, type Ref } from 'react'
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton'

import {
	Mic, MicOff, Volume2, VolumeX, Pause,
  Plus, Terminal, Network, Folder, File, FileDown, Pin, PinOff, Folders, ListChecks, ListPlus, Pencil, GripVertical,
  Eye, EyeOff, Code, SquareDashedMousePointer, Expand, Download, LayoutDashboard, SquarePlus, Minus, Scan,
  MessageSquare, Save, ArrowUp, SquarePen, ArrowRight, Undo2, History, Paperclip, Square,
  Play, ChevronRight, ChevronLeft, ChevronDown, ChevronUp, RefreshCw, Copy, PanelRight,
  PanelLeft, X, Search, LogIn, Lock, Trash2, Settings,
  User, Box, Shield, Plug, Puzzle, Book, ChartColumn, SlidersHorizontal, Inbox,
  ArrowLeft, MessageCircleQuestionMark, SquareTerminal, Layers, Diff, Activity, Check, Clock, Hourglass, Zap, CircleAlert, CircleQuestionMark,
  Brain, Globe, FileText, FilePenLine, ChevronsDownUp, ChevronsUpDown, GitCommitHorizontal, ArrowRightLeft, ListTree,
  ArchiveRestore, SquareKanban, Maximize2, Minimize2, WrapText, Quote, Ellipsis, Image, Link, Table, ChartLine, ChartPie, ZoomIn, ZoomOut, Star, GitBranch, GitPullRequest, Archive, StepForward, Bell, Mail, ExternalLink, AlarmClock, Tag, Columns2, Rows2, ScanLine, Music, Film, FolderOpen, Locate, ClipboardPaste, Sparkle, MousePointerClick, ClipboardList, Monitor,
} from 'lucide-react'
import { say } from './text'

// A panel in view has its side of the drawing filled.
const PanelRightOn = (props: ComponentProps<typeof PanelRight>) => <PanelRight {...props}><path fill="currentColor" stroke="none" d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4z"/></PanelRight>
const PanelLeftOn = (props: ComponentProps<typeof PanelLeft>) => <PanelLeft {...props}><path fill="currentColor" stroke="none" d="M9 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h4z"/></PanelLeft>

const shapes = {
	mic: Mic, micOff: MicOff, volume: Volume2, volumeOff: VolumeX, pause: Pause,
  plus: Plus, term: Terminal, graph: Network, folder: Folder, file: File, pin: Pin, unpin: PinOff, folders: Folders,
  todo: ListChecks, pencil: Pencil, grip: GripVertical, eye: Eye, eyeOff: EyeOff, code: Code, pick: SquareDashedMousePointer,
  expand: Expand, dl: Download, canvas: LayoutDashboard, tocanvas: SquarePlus, minus: Minus,
  fit: Scan, comment: MessageSquare, save: Save, export: FileDown, send: ArrowUp, newc: SquarePen,
  arrow: ArrowRight, undo: Undo2, rewind: History, clip: Paperclip, stop: Square, play: Play,
  chev: ChevronRight, left: ChevronLeft, down: ChevronDown, up: ChevronUp, refresh: RefreshCw,
  copy: Copy, panel: PanelRight, panelOn: PanelRightOn, side: PanelLeft, sideOn: PanelLeftOn, close: X, search: Search,
  login: LogIn, lock: Lock, trash: Trash2, gear: Settings,
  user: User, cube: Box, shield: Shield, plug: Plug, book: Book, puzzle: Puzzle,
  chart: ChartColumn, sliders: SlidersHorizontal, inbox: Inbox, back: ArrowLeft, log: SquareTerminal,
  context: Layers, changes: Diff, progress: Activity, check: Check, record: Clock,
  later: Hourglass, keep: ListPlus, fast: Zap, alert: CircleAlert, help: CircleQuestionMark,
  ask: MessageCircleQuestionMark, stash: ArchiveRestore, max: Maximize2, min: Minimize2,
  wrap: WrapText, quote: Quote, more: Ellipsis, image: Image, link: Link, table: Table, board: SquareKanban, line: ChartLine, pie: ChartPie, zoomin: ZoomIn, zoomout: ZoomOut,
  think: Brain, globe: Globe, fread: FileText, fedit: FilePenLine, fold: ChevronsDownUp, unfold: ChevronsUpDown, commit: GitCommitHorizontal, rows: ListTree, swap: ArrowRightLeft,
  star: Star, branch: GitBranch, pr: GitPullRequest, archive: Archive, next: StepForward, bell: Bell, unread: Mail, ext: ExternalLink, alarm: AlarmClock, tag: Tag, cols: Columns2, under: Rows2, music: Music, film: Film, openf: FolderOpen, locate: Locate, focus: ScanLine, paste: ClipboardPaste, write: Sparkle, point: MousePointerClick, plan: ClipboardList, screen: Monitor,
}
export type Shape = keyof typeof shapes

export function Icon({name, className = ''}: {name: Shape; className?: string}) {
  const Drawing = shapes[name]
  return <Drawing className={'i ' + className} size={16} strokeWidth={1.5} aria-hidden="true"/>
}

type IconProps = Pick<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick' | 'aria-expanded' | 'aria-pressed' | 'className' | 'aria-controls' | 'onContextMenu' | 'onPointerDown' | 'onPointerMove' | 'onPointerUp' | 'onPointerCancel'> & {
  disabled?: boolean
  title?: string
  ref?: Ref<HTMLButtonElement>
  name: Shape
  label: string
}

export function IconButton({name, label, title = label, disabled, className = '', ...props}: IconProps) {
  return <AstryxIconButton {...props} isDisabled={disabled} {...{title}} className={'ib ' + className} label={label}
    size="sm" variant="ghost" icon={<Icon name={name}/>} />
}

/** Copies words, with their look for programs that take it. */
export const copyWords = (text: string, html?: string) => html && typeof ClipboardItem !== 'undefined'
  ? navigator.clipboard.write([new ClipboardItem({'text/plain': new Blob([text], {type: 'text/plain'}), 'text/html': new Blob([html], {type: 'text/html'})})])
  : navigator.clipboard.writeText(text)

/** Copies words that are still being read. Safari takes them only when the write begins with the press. */
export async function copyLater(words: Promise<string>) {
  if (typeof ClipboardItem === 'undefined') return navigator.clipboard.writeText(await words)
  try { await navigator.clipboard.write([new ClipboardItem({'text/plain': words.then(text => new Blob([text], {type: 'text/plain'}))})]) }
  catch (e) { await words; throw e }
}

/** Runs a copy and says for a moment that it is done, or that it failed. */
export function useCopy() {
  const [state, setState] = useState<'done' | 'failed'>()
  useEffect(() => {
    if (state !== 'done') return
    const timer = setTimeout(() => setState(undefined), 1200)
    return () => clearTimeout(timer)
  }, [state])
  return {
    done: state === 'done',
    failure: state === 'failed' && <span role="status" className="dim">{say('클립보드에 복사할 수 없음')}</span>,
    async copy(work: () => Promise<void>) {
      try { await work(); setState('done') }
      catch { setState('failed') }
    },
  }
}

/** Copies the text, or what copy takes, and is a check mark for a moment. */
export function CopyButton({label, ...what}: {label: string} & ({text: string; html?: () => string} | {copy: () => Promise<void>})) {
  const {done, failure, copy} = useCopy()
  return <><IconButton name={done ? 'check' : 'copy'} className={done ? 'done' : ''} label={label} disabled={'text' in what && !what.text}
    onClick={() => void copy(async () => 'copy' in what ? what.copy() : copyWords(what.text, what.html?.()))}/>{failure}</>
}
