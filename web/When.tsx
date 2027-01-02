import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { soon } from './detail'
import { IconButton } from './icons'
import type { Line } from './PointMenu'
import { say } from './text'
import './when.css'

const inHours = (n: number) => new Date(Date.now() + n * 36e5)
/** Nine in the morning, so many days from now. */
export function nine(days: number) {
  const at = new Date()
  at.setDate(at.getDate() + days)
  at.setHours(9, 0, 0, 0)
  return at
}
const inAnHour = (): [string, string] => [say('1시간 뒤'), inHours(1).toISOString()]
const tomorrow = (): [string, string] => [say('내일 아침 9시'), nine(1).toISOString()]

/** The times that are offered without a window. */
export const nearTimes = () => [inAnHour(), tomorrow()]

/** What the button that sends offers besides: at the end of the turn that is at work, or at a time. free: when the model answers
 * again, while its limits are used up. */
export function sendTimes({later, free, send, pick}: {later?: () => unknown; free?: string; send: (at: string) => unknown; pick: () => void}): Line[][] {
  return [later ? [{name: say('끝나면 전달'), icon: 'later', run: later}] : [],
    [...nearTimes(), ...free ? [[say('한도가 풀리면'), free]] : []].map(([name, at]): Line => ({name, icon: 'record', side: soon(at), run: () => send(at)})).concat({name: say('때 고르기…'), icon: 'alarm', run: pick})]
}

/** As the browser's own box for a time holds it. */
export const local = (at: Date) => new Date(at.getTime() - at.getTimezoneOffset() * 6e4).toISOString().slice(0, 16)

/** The one window that asks for a time to come. */
export function PickTime({title, at, pick, close}: {title: string; at?: string; pick: (at: string) => void; close: () => void}) {
  const [value, setValue] = useState(() => local(at && Date.parse(at) > Date.now() ? new Date(at) : nine(1))), monday = (8 - new Date().getDay()) % 7 || 7
  const take = (at: string) => { close(); pick(at) }, past = !(Date.parse(value) > Date.now())
  return <Dialog isOpen width="26.25rem" className="mdlg when-win" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2><IconButton name="close" label={say('닫기')} onClick={close}/></header>
    <div className="mb"><div className="quick">{[inAnHour(), [say('3시간 뒤'), inHours(3).toISOString()], tomorrow(), [say('월요일 아침 9시'), nine(monday).toISOString()]].map(([name, at], i) =>
      <button type="button" key={name} data-autofocus={!i || undefined} onClick={() => take(at)}>{name}<small>{soon(at)}</small></button>)}</div>
      <label className="s-field">{say('날짜와 시각')}<input type="datetime-local" min={local(new Date(Date.now() + 6e4))} value={value} aria-invalid={past} onChange={e => setValue(e.target.value)}
        onKeyDown={e => { if (e.key === 'Enter' && !past) take(new Date(value).toISOString()) }}/></label></div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={past} onClick={() => take(new Date(value).toISOString())}>{say('정하기')}</button></footer>
  </Dialog>
}
