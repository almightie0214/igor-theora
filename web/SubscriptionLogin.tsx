import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { dismissAccountLogin, errorText, request, type AccountLogin, type AccountProvider } from './api'
import { SettingsDialog } from './SettingsControls'
import { useRead } from './useRead'

export function SubscriptionLogin({provider,id,existing,version,close,refresh}: {
  provider?:AccountProvider; id:string; existing?:AccountLogin; version:number; close:()=>void; refresh:()=>void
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
    request<AccountLogin>('/api/accounts/login',{provider:id},start.signal).then(view => {
      if (start.signal.aborted) return
      owned.current = view
      setReady(view)
    }).catch(e => {if (!start.signal.aborted) setError(errorText(e))})
    return () => start.abort()
  },[initial,id])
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
  return <SettingsDialog title={(provider?.name || id)+' 로그인'} close={dismiss} footer={<>
    <button className="s-text" onClick={dismiss}>취소</button>
    {state?.url && !state.error && <a className="s-text primary" href={state.url} target="_blank" rel="noreferrer">로그인 페이지 열기</a>}
  </>}>
    <p className="s-note">Theora 콘솔이 돌고 있는 PC의 브라우저에서 로그인을 마치면 창이 닫히고 계정이 목록에 생깁니다.</p>
    {failure ? <p className="banner err" role="alert">{failure}</p> : <div className="account-state"><i className="dot warn"/>로그인을 기다리는 중 {state?.code && <code>{state.code}</code>}</div>}
  </SettingsDialog>
}
