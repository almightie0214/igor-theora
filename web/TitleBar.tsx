import { useLayoutEffect, useMemo, useRef, useState, type ComponentPropsWithRef, type MouseEvent as ReactMouseEvent, type ReactNode, type Ref } from 'react'
import { send, useDesktop } from './Desktop'
import { conversationState, taskState } from './Sidebar'
import { taskDot, type Conversation } from './conversation'
import type { Task } from './api'
import './titlebar.css'

// The SVG may start between device pixels when centered in the button.
// Move its coordinate origin so the drawing starts on a pixel boundary.
function alignIcon(svg: SVGSVGElement | null) {
  if (!svg) return
  const scale = window.devicePixelRatio
  const {left, top, width, height} = svg.getBoundingClientRect()
  const size = Math.round(Number(svg.dataset.size) * scale)
  const origin = (pos: number, length: number) => pos*scale - Math.round((pos + length/2)*scale - size/2)
  const box = [origin(left, width), origin(top, height), width*scale, height*scale].join(' ')
  if (svg.getAttribute('viewBox') !== box) svg.setAttribute('viewBox', box)
}

// Only the flexible caption and the three native buttons participate in hit testing.
function observeRegions(bar: HTMLElement, setScale: (scale: number) => void) {
  const targets = Array.from(bar.querySelectorAll<HTMLElement>('[data-region]'))
  let previous = ''
  let bounds: DOMRect[] = []
  let resolution: MediaQueryList
  let lastScale = 0
  function publish() {
    const scale = window.devicePixelRatio
    if (lastScale !== scale) {
      lastScale = scale
      resolution?.removeEventListener('change', publish)
      resolution = matchMedia('(resolution: ' + scale + 'dppx)')
      resolution.addEventListener('change', publish)
      setScale(scale)
    }
    bar.querySelectorAll('svg').forEach(alignIcon)
    bounds = targets.map(el => el.getBoundingClientRect())
    const regions = targets.map((el, i) => {
      const {left, top, right, bottom} = bounds[i]
      return {kind:el.dataset.region, left:Math.floor(left*scale), top:Math.floor(top*scale),
        right:Math.ceil(right*scale), bottom:Math.ceil(bottom*scale)}
    })
    const value = JSON.stringify({version:1, regions})
    if (value === previous) return
    send('wails:non-client-region:' + value)
    previous = value
  }
  // A modal makes the rest of the document inert. Its backdrop receives
  // the clicks Windows forwards to the three window controls.
  function modalClick(e: MouseEvent) {
    if (!(e.target instanceof HTMLDialogElement) || !e.target.matches(':modal')) return
    for (const [i, button] of targets.entries()) {
      if (!(button instanceof HTMLButtonElement)) continue
      const r = bounds[i]
      if (e.clientX >= r.left && e.clientX < r.right && e.clientY >= r.top && e.clientY < r.bottom) {
        e.stopPropagation()
        button.click()
        return
      }
    }
  }
  window.addEventListener('click', modalClick, true)
  const observer = new ResizeObserver(publish)
  for (const el of targets) observer.observe(el)
  window.addEventListener('resize', publish)
  window.addEventListener('theora-dpi', publish)
  publish()
  return () => {
    observer.disconnect()
    window.removeEventListener('click', modalClick, true)
    window.removeEventListener('resize', publish)
    window.removeEventListener('theora-dpi', publish)
    resolution.removeEventListener('change', publish)
    send('wails:non-client-region:{"version":1,"regions":[]}')
  }
}

interface Controls {
  sideVisible: boolean
  toggleSide: () => void
  find: () => void
  panelOpen: boolean
  togglePanel?: () => void
  panelButton: Ref<HTMLButtonElement>
  conversation?: Conversation
  task?: Task
}

function Current({task, conversation}: Controls) {
  const item = task ?? conversation
  if (!item?.title) return null
  const [dot, status] = 'display_status' in item ? [taskDot(item), taskState(item)] : conversationState(item)
  return <><strong>{item.title}</strong><span className="window-status"><i className={'dot ' + dot}/><span>{status}</span></span></>
}

// One SVG unit is one device pixel. Put straight strokes on half-integer
// centers so both edges land on pixel boundaries at every display scale.
function titleIcons(scale: number) {
  const px = (length: number) => Math.round(length * scale)
  const draw = (cssSize: number, shape: ReactNode) =>
    <svg ref={alignIcon} aria-hidden="true" width="16" height="16" data-size={cssSize}>{shape}</svg>

  const windowSize = 10
  const toolSize = 13
  const size = px(windowSize)
  const end = size - .5
  const mid = Math.floor(size / 2) + .5
  const shift = Math.max(2, px(2.25))
  const corner = Math.min(shift - 1, px(1))
  const inset = shift + .5
  const front = end - shift
  const panel = px(toolSize)
  const height = px(11)
  const top = Math.floor((panel - height) / 2) + .5
  const divider = Math.round((panel - 1) / 3) + .5
  const pane = (x: number) => draw(toolSize, <>
    <rect x=".5" y={top} width={panel-1} height={height-1} rx={px(1.5)}/>
    <path d={`M${x} ${top}v${height-1}`}/>
  </>)
  const y = Math.floor(panel / 2) + .5
  const head = px(4)
  const tip = px(1) + .5
  const arrow = (back: boolean) => draw(toolSize, <path transform={back ? `translate(${panel} 0) scale(-1 1)` : undefined}
    d={`M${tip} ${y}H${panel-tip} M${panel-tip-head} ${y-head}l${head} ${head} ${-head} ${head}`}/>)
  const handle = size/2 + (size-1)/2 * Math.SQRT1_2
  return {
    side: pane(divider), panel: pane(panel-divider),
    back: arrow(true), forward: arrow(false),
    search: draw(toolSize, <>
      <circle cx={size/2} cy={size/2} r={(size-1)/2}/>
      <path d={`M${handle} ${handle}L${panel-.5} ${panel-.5}`}/>
    </>),
    minimize: draw(windowSize, <path d={`M0 ${mid}H${size}`}/>),
    maximize: draw(windowSize, <rect x=".5" y=".5" width={size-1} height={size-1} rx={corner}/>),
    restore: draw(windowSize, <>
      <path d={`M${inset} ${inset}V${.5+corner}q0 ${-corner} ${corner} ${-corner}
        H${end-corner}q${corner} 0 ${corner} ${corner}
        V${front-corner}q0 ${corner} ${-corner} ${corner}H${front}`}/>
      <rect x=".5" y={inset} width={front-.5} height={front-.5} rx={corner}/>
    </>),
    close: draw(windowSize, <path d={`M.5 .5L${end} ${end} M.5 ${end}L${end} .5`}/>),
  }
}

function TitleButton({label, title = label, ...props}: ComponentPropsWithRef<'button'> & {label: string}) {
  return <button className="ib" aria-label={label} title={title} {...props}/>
}

// A caption click must not take focus from the editor or keep keyboard focus
// on a caption button, where the next key would make its outline reappear.
function keepContentFocus(e: ReactMouseEvent<HTMLButtonElement>) {
  if (e.button !== 0) return
  e.preventDefault()
  const focused = document.activeElement
  if (focused instanceof HTMLButtonElement && focused.matches('.titlebar [data-region]')) focused.blur()
}

function WindowButton({action, label, children}: {action: 'minimize' | 'maximize' | 'close'; label: string; children: ReactNode}) {
  return <button data-region={action} aria-label={label} title={label}
    onMouseDown={keepContentFocus} onClick={() => send(action)}>{children}</button>
}

export function TitleBar({controls}: {controls?: Controls}) {
  const app = useDesktop()
  const bar = useRef<HTMLElement>(null)
  const [scale, setScale] = useState(window.devicePixelRatio)
  const icons = useMemo(() => titleIcons(scale), [scale])
  useLayoutEffect(() => {
    if (bar.current) return observeRegions(bar.current, setScale)
  }, [])
  const restore = app?.maximised
  const maximizeLabel = restore ? '이전 크기로 복원' : '최대화'
  return <header className="titlebar" ref={bar} data-panel={controls?.togglePanel ? true : undefined}>
    {controls && <>
      <TitleButton label={controls.sideVisible ? '옆 막대 접기' : '옆 막대 열기'} aria-expanded={controls.sideVisible} onClick={controls.toggleSide}>{icons.side}</TitleButton>
      <TitleButton label="뒤로" disabled={!window.navigation?.canGoBack} onClick={() => history.back()}>{icons.back}</TitleButton>
      <TitleButton label="앞으로" disabled={!window.navigation?.canGoForward} onClick={() => history.forward()}>{icons.forward}</TitleButton>
    </>}
    <div data-region="caption">
      {app?.stopping ? <strong role="status">{app.stopping}</strong> : controls && <Current {...controls}/>}
    </div>
    {controls && <>
      <TitleButton label="찾기" title="찾기 (Ctrl+K)" onClick={controls.find}>{icons.search}</TitleButton>
      {controls.togglePanel && <TitleButton ref={controls.panelButton} label={controls.panelOpen ? '패널 닫기' : '패널 열기'}
        aria-expanded={controls.panelOpen} onClick={controls.togglePanel}>{icons.panel}</TitleButton>}
    </>}
    <WindowButton action="minimize" label="최소화">{icons.minimize}</WindowButton>
    <WindowButton action="maximize" label={maximizeLabel}>{restore ? icons.restore : icons.maximize}</WindowButton>
    <WindowButton action="close" label="창 닫기">{icons.close}</WindowButton>
  </header>
}
