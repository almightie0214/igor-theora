import { useSyncExternalStore } from 'react'
import { request } from './api'
import { inApp, send, useDesktop } from './Desktop'
import { hasUnsavedDraft } from './draft'
import { toastFailure } from './Toast'

/** One thing that is cut when the console ends. */
interface Work { kind: 'task' | 'turn' | 'ask' | 'command' | 'shell'; title: string; line?: string }
/** What the Windows app knows of a newer release. It installs none until the person presses the button, and then the newest
 * there is, so nothing here names the one it knows.
 * unchecked is why it does not know the newest, and barred that the newest does not open the data here. */
export interface Update {
  own: string; latest?: string; newer?: boolean; barred?: boolean; hidden?: boolean
  step?: 'check' | 'load' | 'ask' | 'start'; percent: number; work?: Work[]; error?: string; unchecked?: string
}

/** What a screen outside the app's window knows, as the console passes it on. */
interface Away {
  update?: Update
  /** When the setup began to take the place of the app, until the app tells of itself again. */
  leftAt?: number
  /** The app is another release than the one this page is from. */
  outdated?: boolean
}
let away: Away = {}
let own = ''
const listeners = new Set<() => void>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }

/** Takes what the console tells of the app, null while it has none. */
export function hearUpdate(update: Update | null) {
  if (inApp()) return
  const waited = away.leftAt !== undefined
  if (!update) away = {...away, update: undefined}
  else {
    own ||= update.own
    const outdated = update.own !== own
    // Only who waited for the new release has the page go away under them, and never with words in it that are not kept.
    if (outdated && waited && !hasUnsavedDraft()) return location.reload()
    away = {update, outdated, leftAt: update.step === 'start' ? away.leftAt ?? Date.now() : undefined}
  }
  listeners.forEach(listener => listener())
}

const useAway = () => useSyncExternalStore(subscribe, () => away)
/** What is known of a newer release, in the app's window and outside it. */
export function useUpdate() {
  const app = useDesktop(), {update} = useAway()
  return inApp() ? app?.update : update
}
export const useLeaving = () => useAway().leftAt
export const useOutdated = () => !!useAway().outdated
/** Whether this screen has an app to ask. */
export const updates = () => inApp() || !!away.update

/** Asks the app for something about an update. */
export function askUpdate(what: 'check' | 'load' | 'start' | 'cancel' | 'hide') {
  if (inApp()) return send('update ' + what)
  if (away.update) request('/api/update', {ask: what}).catch(toastFailure)
}
