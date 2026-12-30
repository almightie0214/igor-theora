import { useLayoutEffect, useRef, type ComponentPropsWithRef, type HTMLAttributes, type MouseEvent as ReactMouseEvent, type ReactNode, type Ref } from 'react'
import { tip } from './actions'
import { send, useDesktop } from './Desktop'
import { Standing, type Attention } from './attention'
import './titlebar.css'

import { Icon } from './icons'
import { say } from './text'

// Only the flexible caption and the three native buttons participate in hit testing.
function observeRegions(bar: HTMLElement) {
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
    }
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
  return {publish, stop() {
    observer.disconnect()
    window.removeEventListener('click', modalClick, true)
    window.removeEventListener('resize', publish)
    window.removeEventListener('theora-dpi', publish)
    resolution.removeEventListener('change', publish)
    send('wails:non-client-region:{"version":1,"regions":[]}')
  }}
}

interface Controls {
  sideVisible: boolean
  toggleSide: () => void
  find: () => void
  panelOpen: boolean
  togglePanel?: () => void
  panelLabel: string
  /** Something in it, closed as it is, waits for the person. */
  panelNews: boolean
  panelButton: Ref<HTMLButtonElement>
  voiceBarOpen?: boolean
  toggleVoiceBar?: () => void
  voiceBarLabel?: string
  voiceBarNews?: boolean
  title?: string
  /** The box the title is being changed in, or the open tabs, which take its place. */
  rename?: ReactNode; tabs?: ReactNode
  /** Takes rows and tabs that are dragged to it. */
  drop?: HTMLAttributes<HTMLElement>
  standing?: Attention
  /** How many the button beside the search goes round. */
  waiting: number
  next: () => void
}

/** Goes to what waits for the person. It is there while something other than what is open does. */
export const NextButton = ({waiting, next}: Pick<Controls, 'waiting' | 'next'>) => waiting > 0 && <button type="button" className="btn nextb"
  aria-label={say('다음 확인할 대화로')} title={tip(say('다음 확인할 대화로'), 'next')} onClick={next}><Icon name="next"/><b>{waiting}</b></button>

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
  const regions = useRef<ReturnType<typeof observeRegions>>(undefined)
  useLayoutEffect(() => {
    regions.current = observeRegions(bar.current!)
    return regions.current.stop
  }, [])
  // What the tabs leave free can move and keep its size.
  useLayoutEffect(() => regions.current!.publish())
  const restore = app?.maximised
  const maximizeLabel = restore ? say('이전 크기로 복원') : say('최대화')
  return <header className={controls?.tabs ? 'titlebar tabbed' : 'titlebar'} ref={bar} {...controls?.drop} data-panel={controls?.togglePanel ? true : undefined}>
    {controls && <>
      <TitleButton label={controls.sideVisible ? say('옆 막대 접기') : say('옆 막대 열기')} title={tip(controls.sideVisible ? say('옆 막대 접기') : say('옆 막대 열기'), 'side')} aria-expanded={controls.sideVisible} onClick={controls.toggleSide}><Icon name={controls.sideVisible ? 'sideOn' : 'side'}/></TitleButton>
      <TitleButton label={say('뒤로')} disabled={!window.navigation?.canGoBack} onClick={() => history.back()}><Icon name="back"/></TitleButton>
      <TitleButton label={say('앞으로')} disabled={!window.navigation?.canGoForward} onClick={() => history.forward()}><Icon name="arrow"/></TitleButton>
    </>}
    {controls?.tabs || controls?.rename}
    <div data-region="caption">
      {app?.stopping ? <strong role="status">{app.stopping}</strong> : controls?.title && <>{!controls.rename && <strong>{controls.title}</strong>}<Standing at={controls.standing}/></>}
    </div>
    {controls && <>
      <NextButton {...controls}/>
      {controls.toggleVoiceBar && <TitleButton className={controls.voiceBarNews ? 'ib voice-toggle news' : 'ib voice-toggle'} label={controls.voiceBarLabel!}
        aria-expanded={controls.voiceBarOpen} onClick={controls.toggleVoiceBar}><Icon name="mic"/></TitleButton>}
      <TitleButton label={say('찾기')} title={tip(say('찾기'), 'find')} onClick={controls.find}><Icon name="search"/></TitleButton>
      {controls.togglePanel && <TitleButton ref={controls.panelButton} className={controls.panelNews ? 'ib news' : 'ib'} label={controls.panelLabel}
        title={tip(controls.panelLabel, 'panel')} aria-expanded={controls.panelOpen} onClick={controls.togglePanel}><Icon name={controls.panelOpen ? 'panelOn' : 'panel'}/></TitleButton>}
    </>}
    <WindowButton action="minimize" label={say('최소화')}><Icon name="minus"/></WindowButton>
    <WindowButton action="maximize" label={maximizeLabel}><Icon name={restore ? 'copy' : 'stop'}/></WindowButton>
    <WindowButton action="close" label={say('창 닫기')}><Icon name="close"/></WindowButton>
  </header>
}
