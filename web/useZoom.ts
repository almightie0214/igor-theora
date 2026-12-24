import { useEffect } from 'react'
import { useActions } from './actions'
import { inApp, send } from './Desktop'

/** The window of the app has no browser around it that would take these keys and the wheel, so the page asks the app for the next size. */
export function useZoom() {
  const app = inApp()
  useActions({zoomIn: app && (() => send('zoom in')), zoomOut: app && (() => send('zoom out')), zoomReset: app && (() => send('zoom reset'))})
  useEffect(() => {
    if (!app) return
    let turned = 0
    // A touchpad sends many small turns for one notch of a wheel.
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey || e.defaultPrevented) return
      e.preventDefault()
      turned += e.deltaY
      if (Math.abs(turned) < 100) return
      send(turned < 0 ? 'zoom in' : 'zoom out')
      turned = 0
    }
    window.addEventListener('wheel', wheel, {passive: false})
    return () => window.removeEventListener('wheel', wheel)
  }, [app])
}
