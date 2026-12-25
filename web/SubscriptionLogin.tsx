import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { dismissAccountLogin, errorText, request, type AccountLogin, type AccountProvider } from './api'
import { Link } from './Link'
import { SettingsDialog } from './SettingsControls'
import { useRead } from './useRead'
import { say } from './text'

export function SubscriptionLogin({provider,id,device,existing,version,close,refresh}: {
  provider?:AccountProvider; id:string; device:boolean; existing?:AccountLogin; version:number; close:()=>void; refresh:()=>void
}) {
  const [initial] = useState(existing?.provider === id && !existing.error ? existing : undefined)
  const [ready,setReady] = useState(initial)
  const [error,setError] = useState('')
  const owned = useRef(initial)
  const controller = useRef<AbortController>(undefined)
  const snapshot = useRead<{login?:AccountLogin}>(ready ? '/api/accounts' : '',version)
  useEffect(() => {
    if (initial) return
    const start = new AbortController()
    controller.current = start
    request<AccountLogin>('/api/accounts/login',{provider:id,device},start.signal).then(view => {
      if (start.signal.aborted) return
      owned.current = view
      setReady(view)
    }).catch(e => {if (!start.signal.aborted) setError(errorText(e))})
    return () => start.abort()
  },[initial,id,device])
  useLayoutEffect(() => {
    if (!snapshot?.data) return
    const login = snapshot.data.login
    owned.current = login?.provider === id ? login : undefined
    if (!owned.current) close()
  },[snapshot,id,close])
  useEffect(() => () => {
    const login = owned.current
    if (login) void dismissAccountLogin(login.error ? id : undefined).then(refresh,refresh)
  },[])
  async function dismiss() {
    controller.current?.abort()
    const login = owned.current
    if (login) {
      owned.current = undefined
      try {await dismissAccountLogin(login.error ? id : undefined)}
      catch (e) {owned.current = login; setError(errorText(e)); return}
      owned.current = undefined
      refresh()
    }
    close()
  }
  const state = snapshot?.data?.login ?? ready
  const failure = error || state?.error || snapshot?.error
  return <SettingsDialog title={say('{name} 로그인', {name: provider?.name || id})} close={dismiss} footer={<>
    <button className="s-text" onClick={dismiss}>{say('취소')}</button>
    {state?.url && !state.error && <Link className="s-text primary" to={{kind: 'web', address: state.url}}>{say('로그인 페이지 열기')}</Link>}
  </>}>
    <p className="s-note">{state?.code ? say('로그인 페이지에서 아래 기기 코드를 입력하세요. 코드를 다른 사람과 공유하지 마세요.') : say('Theora 콘솔이 실행 중인 컴퓨터의 브라우저에서 로그인을 마치세요.')}</p>
    {failure ? <p className="banner err" role="alert">{failure}</p> : <div className="account-state"><i className="dot warn"/>{say('로그인을 기다리는 중')}{' '}{state?.code && <code>{state.code}</code>}</div>}
  </SettingsDialog>
}
