import { useState } from 'react'
import { request } from './api'
import { readPreference, savePreference } from './layout'
import { modelLabel, targetLabel } from './models'
import { rolesPath, type Newer } from './roles'
import { say } from './text'
import { toastFailure } from './Toast'

/** The later versions that the person closed the news of, one a line. */
const closedKey = 'theora.newerModels.closed'

/** Has every list take the later version of a model. */
export const renew = ({provider, model}: Newer) => request(rolesPath + '/newer', {provider, model})
export const renewal = (n: Newer) => targetLabel(n) + ' → ' + modelLabel(n.to)

/** Tells of the versions that came after the models of the roles, which stay until the person takes the later ones. */
export function NewModels({newer}: {newer?: Newer[]}) {
  const [closed, setClosed] = useState(() => (readPreference(closedKey) || '').split('\n')), [busy, setBusy] = useState(false)
  const fresh = newer?.filter(n => !closed.includes(n.to)) ?? []
  if (!fresh.length) return null
  async function take() {
    setBusy(true)
    try { for (const n of fresh) await renew(n) } catch (e) { toastFailure(e) } finally { setBusy(false) }
  }
  function close() {
    const now = newer!.map(n => n.to)
    setClosed(now)
    savePreference(closedKey, now.join('\n'))
  }
  return <div className="banner" role="status"><span className="bt">{say('새 버전의 모델이 나왔습니다: {models}', {models: fresh.map(renewal).join(', ')})}</span>
    <button type="button" className="s-text" disabled={busy} onClick={() => void take()}>{say('새 버전으로 바꾸기')}</button>
    <button type="button" className="s-text" onClick={close}>{say('닫기')}</button></div>
}
