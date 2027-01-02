import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { useDesktop } from './Desktop'
import { usePreferences, type VoiceSettings } from './preferences'
import { CheckSetting, ChoiceSetting, FieldSetting, OpenRow, PickSetting, Setting } from './Setting'
import { innerPath } from './settingRows'
import { chime, type NoticeKind } from './sound'
import { SpeakerSetting } from './SpeakerSetting'
import { ownServer, SpeechSettings, spoken } from './SpeechSettings'
import { say } from './text'
import { toast } from './Toast'
import { useVoiceEngine } from './voiceEngine'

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
  return <CheckSetting of="push" note={(unavailable || error) && <span role="status">{unavailable || error}</span>} on={enabled && !unavailable} disabled={!!unavailable || busy} change={on => void change(on)}/>
}

const kinds: [NoticeKind, string, string][] = [['ask', say('답을 기다릴 때'), say('허락, 질문')], ['done', say('끝났을 때'), say('답, 오류, Task 결과')]]
const hours = Array.from({length: 24}, (_, hour) => String(hour).padStart(2, '0') + ':00')
const ways = {notice: say('알림'), sound: say('소리')}

/** What tells the person that something waits while they look elsewhere, and how they speak to the console and hear it. */
export function AlertSettings({inner, go}: {inner: string; go: (address: string) => void}) {
  const {notify, notify_when, notify_words, daily, voice: saved, error, save} = usePreferences(), voice = saved ?? {}
  const control = useVoiceEngine(saved), {engine} = control
  const [busy, setBusy] = useState(false)
  const keep = (change: VoiceSettings) => void save({voice: {...voice, ...change}})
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
  // The Windows app shows the notices itself.
  const browser = !useDesktop()
  if (inner === 'speech') return <SpeechSettings voice={voice} control={control} failure={error} keep={keep} back={() => go('/settings/alerts')}/>
  return <>{error && <p role="alert" className="banner err">{error}</p>}
    <section className="s-group"><div className="s-head"><h2>{say('알림')}</h2></div>
      {browser && <ThisDevice/>}
      <table className="notify-kinds" data-setting="notifyKinds"><thead><tr><th/>{Object.values(ways).map(name => <th key={name} scope="col">{name}</th>)}</tr></thead>
        <tbody>{kinds.map(([kind, name, what]) => <tr key={kind}><th scope="row">{name}<small>{what}</small></th>{(['notice', 'sound'] as const).map(way =>
          <td key={way}><input type="checkbox" aria-label={name + ' · ' + ways[way]} checked={notify[kind][way]} onChange={e => change(kind, way, e.target.checked)}/></td>)}</tr>)}</tbody></table>
      <ChoiceSetting of="notifyWhen" value={notify_when} choices={[['back', say('창이 뒤에 있을 때만')], ['always', say('늘')]]} choose={notify_when => void save({notify_when})}/>
      <CheckSetting of="notifyWords" note={say('끄면 종류만 보입니다')} on={notify_words} change={notify_words => void save({notify_words})}/>
      <PickSetting of="daily" note={say('확인할 것과 끝난 일의 수를 하루 한 번 알립니다')} value={daily} choose={daily => void save({daily})}
        choices={[['', say('안 함')], ...[...new Set([...hours, ...daily ? [daily] : []])].toSorted().map((at): [string, string] => [at, at])]}/>
      <Setting of="notifyTest"><button type="button" className="btn s-end" disabled={busy} onClick={() => void test()}>{say('보내기')}</button></Setting>
    </section>
    <section className="s-group"><div className="s-head"><h2>{say('음성')}</h2></div>
      <OpenRow of="speech" page="speech" note={say('이 PC의 엔진이나 외부 서버')} end={ownServer(voice) ? say('외부 서버') : engine && (engine.installing ? say('음성 엔진 설치 중') : engine.installed ? 'TinyASR' : engine.previous ? say('TinyASR로 바꾸기') : say('아직 설치하지 않았습니다'))} bad={!ownServer(voice) && (control.error || engine?.error || engine?.last_error)} open={() => go(innerPath('speech'))}/>
      <PickSetting of="voiceLanguage" value={voice.language ?? ''} choices={spoken(voice)} choose={language => keep({language})}/>
      <FieldSetting of="wake" note={say('여러 개면 쉼표로 나눕니다')} value={voice.wake_word ?? ''} placeholder={say('테오라')} maxLength={80} keep={wake_word => keep({wake_word})}/>
      <FieldSetting of="silence" value={String((voice.silence_ms || usualSilence) / 1000)} number={{min: .5, max: 5, step: .1}} unit={say('초')}
        keep={seconds => keep({silence_ms: Math.round(Math.min(5, Math.max(.5, Number(seconds) || usualSilence / 1000)) * 1000)})}/>
      <CheckSetting of="speakReply" on={voice.speak_reply ?? true} change={speak_reply => keep({speak_reply})}/>
      <SpeakerSetting voice={saved} keep={keep}/>
      <CheckSetting of="announce" on={voice.announce_alert ?? false} change={announce_alert => keep({announce_alert})}/>
    </section>
  </>
}
/** How long a silence ends what the person says, in milliseconds, until they choose another. */
const usualSilence = 1400
