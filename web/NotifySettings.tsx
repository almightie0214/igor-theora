import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { useDesktop } from './Desktop'
import { usePreferences } from './preferences'
import { chime, type NoticeKind } from './sound'
import { say } from './text'
import { toast } from './Toast'

function unsupported() {
  if (!('Notification' in window) || !('serviceWorker' in navigator) || !('PushManager' in window)) return say('이 브라우저는 시스템 알림을 지원하지 않습니다.')
  return Notification.permission === 'denied' ? say('알림 권한이 거부되었습니다.') : ''
}
const subscribed = async () => (await navigator.serviceWorker.getRegistration('/'))?.pushManager.getSubscription()

async function subscribe() {
  await navigator.serviceWorker.register('/sw.js')
  const registration = await navigator.serviceWorker.ready
  const {public_key} = await request<{public_key: string}>('/api/push/key')
  const key = atob(public_key.replace(/-/g, '+').replace(/_/g, '/'))
  const existing = await registration.pushManager.getSubscription()
  const subscription = existing ?? await registration.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: Uint8Array.from(key, letter => letter.charCodeAt(0))})
  try { await request('/api/push/subscribe', {endpoint: subscription.endpoint}) }
  catch (e) {
    if (!existing) await subscription.unsubscribe()
    throw e
  }
}

async function unsubscribe() {
  const subscription = await subscribed()
  if (!subscription) return
  await request('/api/push/unsubscribe', {endpoint: subscription.endpoint})
  try { await subscription.unsubscribe() }
  catch (e) {
    // The browser still has it, so the server must know it too.
    if (await subscribed()) await request('/api/push/subscribe', {endpoint: subscription.endpoint})
    throw e
  }
}

/** Turns the notices of this browser on and off. */
function ThisDevice() {
  const [enabled, setEnabled] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const unavailable = unsupported()
  useEffect(() => {
    if (!unavailable) subscribed().then(subscription => setEnabled(!!subscription), e => setError(errorText(e)))
  }, [unavailable])
  async function change(on: boolean) {
    setBusy(true); setError('')
    try {
      if (on) {
        const permission = await Notification.requestPermission()
        if (permission !== 'granted') {
          if (permission === 'default') setError(say('알림 권한을 허용하지 않았습니다.'))
          return
        }
        await subscribe()
      } else await unsubscribe()
      setEnabled(on)
    } catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  return <label className="s-row"><span>{say('이 기기로 받기')}</span>{(unavailable || error) && <small role="status">{unavailable || error}</small>}
    <input className="s-end" type="checkbox" checked={enabled && !unavailable} disabled={!!unavailable || busy} onChange={e => void change(e.target.checked)}/></label>
}

const kinds: [NoticeKind, string, string][] = [['ask', say('답을 기다릴 때'), say('허락, 질문')], ['done', say('끝났을 때'), say('답, 오류, Task 결과')]]
const ways = {notice: say('알림'), sound: say('소리')}

/** What tells the person that something waits while they look elsewhere. */
export function NotifySettings() {
  const {notify, notify_when, notify_words, error, save} = usePreferences()
  const [busy, setBusy] = useState(false)
  async function test() {
    setBusy(true)
    try { await request('/api/push/test', {}) }
    catch (e) { toast(errorText(e)) }
    finally { setBusy(false) }
  }
  function change(kind: NoticeKind, way: keyof typeof ways, on: boolean) {
    if (on && way === 'sound') chime(kind)
    void save({notify: {...notify, [kind]: {...notify[kind], [way]: on}}})
  }
  return <><section className="s-group"><div className="s-head"><h2>{say('알림')}</h2></div>
    {error && <p role="alert" className="banner err">{error}</p>}
    {/* The Windows app shows the notices itself. */}
    {!useDesktop() && <ThisDevice/>}
    <div className="s-row">{say('언제')}<div className="s-seg s-end" role="group" aria-label={say('언제')}>{([['back', say('창이 뒤에 있을 때만')], ['always', say('늘')]] as const).map(([value, name]) =>
      <button key={value} aria-pressed={notify_when === value} onClick={() => save({notify_when: value})}>{name}</button>)}</div></div>
    <label className="s-row"><span>{say('대화 이름과 내용 넣기')}</span><small>{say('끄면 종류만 보입니다')}</small>
      <input className="s-end" type="checkbox" checked={notify_words} onChange={e => save({notify_words: e.target.checked})}/></label>
    <div className="s-row">{say('시험 알림')}<button type="button" className="btn s-end" disabled={busy} onClick={() => void test()}>{say('보내기')}</button></div>
  </section>
  <section className="s-group"><table className="notify-kinds"><thead><tr><th/>{Object.values(ways).map(name => <th key={name} scope="col">{name}</th>)}</tr></thead>
    <tbody>{kinds.map(([kind, name, what]) => <tr key={kind}><th scope="row">{name}<small>{what}</small></th>{(['notice', 'sound'] as const).map(way =>
      <td key={way}><input type="checkbox" aria-label={name + ' · ' + ways[way]} checked={notify[kind][way]} onChange={e => change(kind, way, e.target.checked)}/></td>)}</tr>)}</tbody></table></section></>
}
