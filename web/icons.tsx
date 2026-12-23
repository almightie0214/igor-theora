import { useState, type ButtonHTMLAttributes, type Ref } from 'react'
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton'

import {
  Plus, Terminal, Network, Folder, File, Pin, PinOff, Folders, ListChecks, Pencil, GripVertical,
  Eye, EyeOff, Code, Expand, Download, LayoutDashboard, SquarePlus, Minus, Scan,
  MessageSquare, Save, ArrowUp, SquarePen, ArrowRight, Undo2, Paperclip, Square,
  Play, ChevronRight, ChevronLeft, ChevronDown, ChevronUp, RefreshCw, Copy, PanelRight,
  PanelLeft, X, Search, LogIn, Lock, Trash2, Settings,
  User, Box, Shield, Plug, Book, ChartColumn, SlidersHorizontal, Inbox,
  ArrowLeft, SquareTerminal, Layers, Diff, Activity, Check, Clock, Hourglass, Zap, CircleAlert, CircleQuestionMark,
  ArchiveRestore, Maximize2, Minimize2,
} from 'lucide-react'
import { say } from './text'

const shapes = {
  plus: Plus, term: Terminal, graph: Network, folder: Folder, file: File, pin: Pin, unpin: PinOff, folders: Folders,
  todo: ListChecks, pencil: Pencil, grip: GripVertical, eye: Eye, eyeOff: EyeOff, code: Code,
  expand: Expand, dl: Download, canvas: LayoutDashboard, tocanvas: SquarePlus, minus: Minus,
  fit: Scan, comment: MessageSquare, save: Save, send: ArrowUp, newc: SquarePen,
  arrow: ArrowRight, undo: Undo2, clip: Paperclip, stop: Square, play: Play,
  chev: ChevronRight, left: ChevronLeft, down: ChevronDown, up: ChevronUp, refresh: RefreshCw,
  copy: Copy, panel: PanelRight, side: PanelLeft, close: X, search: Search,
  login: LogIn, lock: Lock, trash: Trash2, gear: Settings,
  user: User, cube: Box, shield: Shield, plug: Plug, book: Book,
  chart: ChartColumn, sliders: SlidersHorizontal, inbox: Inbox, back: ArrowLeft, log: SquareTerminal,
  context: Layers, changes: Diff, progress: Activity, check: Check, record: Clock,
  later: Hourglass, fast: Zap, alert: CircleAlert, help: CircleQuestionMark,
  stash: ArchiveRestore, max: Maximize2, min: Minimize2,
}
export type Shape = keyof typeof shapes

export function Icon({name, className = ''}: {name: Shape; className?: string}) {
  const Drawing = shapes[name]
  return <Drawing className={'i ' + className} size={16} strokeWidth={1.5} aria-hidden="true"/>
}

type IconProps = Pick<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick' | 'aria-expanded' | 'aria-pressed' | 'className' | 'aria-controls'> & {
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

export function CopyButton({text, label}: {text: string; label: string}) {
  const [failed, setFailed] = useState(false)
  async function copy() {
    try { await navigator.clipboard.writeText(text); setFailed(false) }
    catch { setFailed(true) }
  }
  return <><IconButton name="copy" label={label} disabled={!text} onClick={copy}/>
    {failed && <span role="status" className="dim">{say('클립보드에 복사할 수 없음')}</span>}</>
}
