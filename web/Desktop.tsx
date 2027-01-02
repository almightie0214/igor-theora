import { useSyncExternalStore } from 'react'
import { say } from './text'
import type { Update } from './updates'

export interface Desktop {
  maximised?: boolean
  stopping?: string
  portNotice?: string
  connectionError: string
  quit: boolean
  startup: boolean
  errors?: {id:number; text:string; recorded_at:string}[] | null
  helper: string
  helperError?: string
  error?: string
  repairing: string
  /** The key that opens a new conversation from any program, empty when it is off, and why it does not work. */
  hotkey: string
  voiceHotkey?: string
  voiceHotkeyError?: string
  hotkeyError?: string
  /** Missing for an app from source. */
  update?: Update
}

declare global {
  interface Window {
    theoraDesktop?: Desktop
    chrome?: {webview?: {postMessage(message: string): void}}
  }
}

function subscribe(update: () => void) {
  window.addEventListener('theora-desktop', update)
  return () => window.removeEventListener('theora-desktop', update)
}

export function useDesktop() {
  return useSyncExternalStore(subscribe, () => window.theoraDesktop)
}

// Only the main window's login carries this name in the fragment. It stays with that window across reloads, never in
// shared storage or in links from it.
const consoleWindow = 'theora-console'
if (window === window.top && window.chrome?.webview && location.hash === '#' + consoleWindow) {
  window.name = consoleWindow
  history.replaceState(history.state, '', location.pathname + location.search)
}
/** The page is the console in the window of the Windows app, also before the app has told of itself. */
export const inApp = () => !!window.theoraDesktop || window === window.top && window.name === consoleWindow && !!window.chrome?.webview

export function send(message: string) {
  window.chrome?.webview?.postMessage(message)
}

export function DesktopStatus() {
  const app = useDesktop()
  return <>
    {app?.connectionError && <div className="banner err" role="alert"><span>{app.connectionError}</span></div>}
    {app?.portNotice && <div className="banner" role="status"><span className="bt">{app.portNotice}</span>
      <button className="s-text" onClick={() => send('dismiss-port')}>{say('확인')}</button></div>}
  </>
}
