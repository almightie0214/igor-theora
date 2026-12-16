import { useState, type ButtonHTMLAttributes, type Ref } from 'react'
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton'

const shapes = {
  plus: <path d="M8 3v10M3 8h10"/>,
  term: <path d="M3 4.5l3.5 3.5L3 11.5M8 12h5"/>,
  graph: <><rect x="1.5" y="6" width="4" height="4" rx="1"/><rect x="10.5" y="2" width="4" height="4" rx="1"/><rect x="10.5" y="10" width="4" height="4" rx="1"/><path d="M5.5 8H8V4h2.5M8 8v4h2.5"/></>,
  folder: <path d="M1.5 4a1 1 0 0 1 1-1H6l1.5 2h6a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-11a1 1 0 0 1-1-1z"/>,
  file: <><path d="M9 2H4.5A1.5 1.5 0 0 0 3 3.5v9A1.5 1.5 0 0 0 4.5 14h7a1.5 1.5 0 0 0 1.5-1.5V6z"/><path d="M9 2v4h4"/></>,
  todo: <path d="M2.5 4.5l1.2 1.2L6 3.5M2.5 10.5l1.2 1.2L6 9.5M8.5 5h5M8.5 11h5"/>,
  pencil: <path d="m3 10 7.5-7.5 3 3L6 13l-3.5.5z"/>,
  grip: <path d="M5.5 4h.1m4.8 0h.1M5.5 8h.1m4.8 0h.1m-5 4h.1m4.8 0h.1" strokeWidth="2.5"/>,
  eye: <><path d="M1 8s2.5-4.5 7-4.5S15 8 15 8s-2.5 4.5-7 4.5S1 8 1 8Z"/><circle cx="8" cy="8" r="2"/></>,
  code: <path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5"/>,
  expand: <path d="M9.5 2.5h4v4M6.5 13.5h-4v-4M13.5 2.5L9 7M2.5 13.5L7 9"/>,
  dl: <path d="M8 2.5v8M4.5 7L8 10.5 11.5 7M3 13.5h10"/>,
  canvas: <><rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="7" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="11" width="5" height="3" rx="1"/></>,
  tocanvas: <><rect x="2" y="2" width="12" height="12" rx="1.5"/><path d="M8 5.5v5M5.5 8h5"/></>,
  maximize: <rect x="3" y="3" width="10" height="10" rx="1"/>,
  restore: <><path d="M5.5 5.5V3h8v8H11"/><rect x="2.5" y="5.5" width="8" height="8" rx=".5"/></>,
  minus: <path d="M3 8h10"/>,
  fit: <path d="M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10"/>,
  comment: <path d="M2.5 3.5h11v7h-6l-3 2.5v-2.5h-2z"/>,
  save: <><path d="M3 2.5h8l2.5 2.5v8.5H3z"/><path d="M5.5 2.5v3h4v-3M5 13.5V9h6v4.5"/></>,
  send: <path d="M8 13V3M4 7l4-4 4 4"/>,
  newc: <><path d="M13.5 8.5V12a1.5 1.5 0 0 1-1.5 1.5H4A1.5 1.5 0 0 1 2.5 12V4A1.5 1.5 0 0 1 4 2.5h3.5"/><path d="M11.5 2.5l2 2L8 10H6V8z"/></>,
  arrow: <path d="M3 8h10M9 4l4 4-4 4"/>,
  undo: <><path d="M5.5 4L2.5 7l3 3"/><path d="M2.5 7h7a4 4 0 0 1 0 8H7"/></>,
  clip: <path d="M6 9.5l4.5-4.5a1.5 1.5 0 0 1 2 2l-6 6a3 3 0 0 1-4-4l7-7"/>,
  stop: <><rect x="4" y="4" width="8" height="8" rx="1.5"/></>,
  play: <path d="M4.5 2.5L13 8l-8.5 5.5z"/>,
  chev: <><path d="M6 4l4 4-4 4"/></>,
  left: <path d="M10 4L6 8l4 4"/>,
  down: <><path d="M4 6l4 4 4-4"/></>,
  up: <path d="M4 10l4-4 4 4"/>,
  refresh: <><path d="M13 4v4H9"/><path d="M12.8 7a5 5 0 1 0-1 4.2"/></>,
  copy: <><rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M10.5 5.5V4A1.5 1.5 0 0 0 9 2.5H4A1.5 1.5 0 0 0 2.5 4v5A1.5 1.5 0 0 0 4 10.5h1.5"/></>,
  panel: <><rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M10 3v10"/></>,
  side: <><rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M6 3v10"/></>,
  close: <><path d="M4 4l8 8M12 4l-8 8"/></>,
  search: <><circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5L14 14"/></>,
  login: <><path d="M9.5 2.5H12a1.5 1.5 0 0 1 1.5 1.5v8a1.5 1.5 0 0 1-1.5 1.5H9.5"/><path d="M2.5 8h7M6.5 5l3 3-3 3"/></>,
  lock: <><rect x="3" y="7" width="10" height="7" rx="1.5"/><path d="M5 7V5a3 3 0 0 1 6 0v2"/></>,
  trash: <><path d="M2 4.5h12M6 4.5V3h4v1.5M4 4.5l.6 9h6.8l.6-9M7 7v4M9 7v4"/></>,
  gear: <><path d="M2.5 4.5h11M2.5 11.5h11"/><circle cx="5.5" cy="4.5" r="1.75" fill="currentColor"/><circle cx="10.5" cy="11.5" r="1.75" fill="currentColor"/></>,
  gauge: <><path d="M2.5 11a5.5 5.5 0 1 1 11 0"/><path d="M8 11l2.5-3"/></>,
  user: <><circle cx="8" cy="5.5" r="2.5"/><path d="M3 13.5c.6-2.4 2.6-3.5 5-3.5s4.4 1.1 5 3.5"/></>,
  cube: <><path d="M8 1.8l5.5 3v6.4L8 14.2l-5.5-3V4.8z"/><path d="M2.5 4.8L8 8l5.5-3.2M8 8v6.2"/></>,
  shield: <path d="M8 1.8l5 2v4c0 3-2.2 5.2-5 6.4-2.8-1.2-5-3.4-5-6.4v-4z"/>,
  plug: <><path d="M6 2v3M10 2v3M4.5 5h7v2.5a3.5 3.5 0 0 1-7 0z"/><path d="M8 11v3"/></>,
  book: <><path d="M3 3.5A1.5 1.5 0 0 1 4.5 2H13v10H4.5A1.5 1.5 0 0 0 3 13.5z"/><path d="M3 13.5A1.5 1.5 0 0 0 4.5 15H13v-3"/></>,
  chart: <><path d="M2.5 13.5h11"/><path d="M4.5 11V8M8 11V4M11.5 11V6.5"/></>,
  sliders: <><path d="M3 4.5h10M3 11.5h10"/><circle cx="6" cy="4.5" r="1.6"/><circle cx="10.5" cy="11.5" r="1.6"/></>,
  inbox: <><path d="M2.5 9.5l1.6-5.2a1.5 1.5 0 0 1 1.4-1.1h5a1.5 1.5 0 0 1 1.4 1.1l1.6 5.2V12a1.5 1.5 0 0 1-1.5 1.5H4A1.5 1.5 0 0 1 2.5 12z"/><path d="M2.5 9.5h3l1 1.5h3l1-1.5h3"/></>,
  back: <path d="M13 8H3M7 4L3 8l4 4"/>,
  log: <><rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="M5 6.5l2 1.5-2 1.5M8.5 10h3"/></>,
  context: <><path d="M8 2.5l5.5 2.75L8 8 2.5 5.25z"/><path d="M2.5 8L8 10.75 13.5 8"/><path d="M2.5 10.75L8 13.5l5.5-2.75"/></>,
  changes: <path d="M5 2.5v6M2 5.5h6M9 11.5h5"/>,
  progress: <><path d="M2 8h2.5L6 4l3 8 1.5-4H14"/></>,
  check: <path d="M3.5 8.5l3 3 6-7"/>,
  record: <><circle cx="8" cy="8" r="5.5"/><path d="M8 5v3l2 1.5"/></>,
  later: <path d="M4.5 2.5h7M4.5 13.5h7M5.5 2.5v1.5L8 8l2.5-4V2.5M5.5 13.5V12L8 8l2.5 4v1.5"/>,
}

export function Icon({name, className = ''}: {name: keyof typeof shapes; className?: string}) {
  return <svg className={'i ' + className} viewBox="0 0 16 16" aria-hidden="true">{shapes[name]}</svg>
}

type IconProps = Pick<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick' | 'aria-expanded' | 'aria-pressed' | 'className' | 'aria-controls'> & {
  disabled?: boolean
  title?: string
  ref?: Ref<HTMLButtonElement>
  name: keyof typeof shapes
  label: string
}

export function IconButton({name, label, title = label, disabled, className = '', ...props}: IconProps) {
  return <AstryxIconButton {...props} isDisabled={disabled} {...{title}} className={'ib ' + className} label={label}
    size="sm" variant="ghost" icon={<Icon name={name}/>} />
}

export function CopyButton({text, label}: {text: string; label: string}) {
  const [failed, setFailed] = useState(false)
  return <><IconButton name="copy" label={label} onClick={() => navigator.clipboard.writeText(text).then(() => setFailed(false), () => setFailed(true))}/>
    {failed && <span role="status" className="dim">클립보드에 복사할 수 없음</span>}</>
}
