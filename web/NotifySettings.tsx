import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { say } from './text'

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

/** What tells the person that something waits while they look elsewhere. */
export function NotifySettings() {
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
  return <section className="s-group"><div className="s-head"><h2>{say('알림')}</h2></div>
    <label className="s-row"><span>{say('이 기기로 받기')}</span>{(unavailable || error) && <small role="status">{unavailable || error}</small>}
      <input className="s-end" type="checkbox" checked={enabled && !unavailable} disabled={!!unavailable || busy} onChange={e => void change(e.target.checked)}/></label>
  </section>
}
