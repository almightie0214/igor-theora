import { useLayoutEffect, useRef, type Ref } from 'react'
import { send, useDesktop } from './Desktop'
import { Icon, IconButton } from './icons'
import { conversationState, taskState } from './Sidebar'
import { taskDot, type Conversation } from './conversation'
import type { Task } from './api'
import './titlebar.css'

// Only the flexible caption and the three native buttons participate in hit testing.
function observeRegions(bar: HTMLElement) {
  const targets = Array.from(bar.querySelectorAll<HTMLElement>('[data-region]'))
  let previous = ''
  let bounds: DOMRect[] = []
  function publish() {
    const scale = window.devicePixelRatio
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
  let resolution: MediaQueryList
  function trackScale() {
    resolution = matchMedia('(resolution: ' + window.devicePixelRatio + 'dppx)')
    resolution.addEventListener('change', trackScale, {once:true})
    publish()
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
  trackScale()
  return () => {
    observer.disconnect()
    window.removeEventListener('click', modalClick, true)
    window.removeEventListener('resize', publish)
    resolution.removeEventListener('change', trackScale)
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

export function TitleBar({controls}: {controls?: Controls}) {
  const app = useDesktop()
  const bar = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    if (bar.current) return observeRegions(bar.current)
  }, [!!app])
  if (!app) return null
  const restore = app.maximised
  const maximizeLabel = restore ? '이전 크기로 복원' : '최대화'
  return <header className="titlebar" ref={bar} data-panel={controls?.togglePanel ? true : undefined}>
    {controls && <>
      <IconButton name="side" label={controls.sideVisible ? '옆 막대 접기' : '옆 막대 열기'} aria-expanded={controls.sideVisible} onClick={controls.toggleSide}/>
      <IconButton name="back" label="뒤로" disabled={!window.navigation?.canGoBack} onClick={() => history.back()}/>
      <IconButton name="arrow" label="앞으로" disabled={!window.navigation?.canGoForward} onClick={() => history.forward()}/>
    </>}
    <div data-region="caption" role="status">
      {app.stopping ? <strong>{app.stopping}</strong> : controls && <Current {...controls}/>}
    </div>
    {controls && <>
      <IconButton name="search" label="찾기" title="찾기 (Ctrl+K)" onClick={controls.find}/>
      {controls.togglePanel && <IconButton name="panel" ref={controls.panelButton} label={controls.panelOpen ? '패널 닫기' : '패널 열기'}
        aria-expanded={controls.panelOpen} onClick={controls.togglePanel}/>}
    </>}
    <button data-region="minimize" aria-label="최소화" title="최소화" onClick={() => send('minimize')}><Icon name="minus"/></button>
    <button data-region="maximize" aria-label={maximizeLabel} title={maximizeLabel}
      onClick={() => send('maximize')}><Icon name={restore ? 'restore' : 'maximize'}/></button>
    <button data-region="close" aria-label="창 닫기" title="창 닫기" onClick={() => send('close')}><Icon name="close"/></button>
  </header>
}
