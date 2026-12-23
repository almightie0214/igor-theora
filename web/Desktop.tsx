import { useEffect, useState, useSyncExternalStore } from 'react'
import { SettingsDialog } from './SettingsControls'
import { say } from './text'

interface Desktop {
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
  registration: string
  repairing: string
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

function PhoneLogin() {
  const [reply, setReply] = useState<{image?:string;error?:string}>()
  useEffect(() => {
    const receive = (event: Event) => setReply((event as CustomEvent).detail)
    window.addEventListener('theora-phone', receive)
    send('phone')
    return () => window.removeEventListener('theora-phone', receive)
  }, [])
  if (!reply) return <p role="status">{say('Tailscale 연결 확인 중…')}</p>
  if (reply.error) return <p role="alert">{reply.error}</p>
  return <><p className="s-note">{say('이 코드를 찍으면 이 PC에서 명령을 실행할 수 있습니다. 다른 사람에게 보여 주지 마세요.')}</p>
    <img src={reply.image} alt={say('폰에서 Theora에 로그인하는 QR 코드')} width="320" style={{maxWidth:'100%'}}/></>
}

export function DesktopSettings() {
  const app = useDesktop()
  const [phone, showPhone] = useState(false)
  const [repair, setRepair] = useState<'register'|'profile'>()
  const close = () => setRepair(undefined)
  const active = !!app
  useEffect(() => { if (active) send('sandbox-status') }, [active])
  if (!app) return null
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('Windows 앱')}</h2></div>
      <label className="s-row"><span>{say('창을 닫으면 끝내기')}</span><small>{app.quit ? say('모든 Task와 콘솔을 종료합니다.') : say('닫아도 콘솔과 Task는 계속 실행됩니다.')}</small>
        <input className="s-end" type="checkbox" checked={app.quit} onChange={e => send(e.target.checked ? 'quit-on' : 'quit-off')}/></label>
      <label className="s-row">{say('Windows 로그인 때 자동으로 켜기')}<input className="s-end" type="checkbox" checked={app.startup} onChange={e => send(e.target.checked ? 'startup-on' : 'startup-off')}/></label>
      {app.error && <p role="alert">{app.error}</p>}
      <div className="s-row">{say('브라우저로 열기')}<button className="s-text s-end" onClick={() => send('browser')}>{say('열기')}</button></div>
      <div className="s-row">{say('폰 접속 QR 코드')}<button className="s-text s-end" aria-expanded={phone} onClick={() => showPhone(!phone)}>{phone ? say('닫기') : say('보기')}</button></div>
      {phone && <PhoneLogin/>}
    </section>
    <section className="s-group desktop-repair"><div className="s-head"><h2>{say('Windows 샌드박스')}</h2></div>
      <div className="s-row">{say('샌드박스 다시 등록')}
        {app.repairing === 'register' ? <small role="status">{say('등록 중…')}</small> : (app.helperError || app.registration) && <small role="alert">{app.helperError || app.registration}</small>}
        <button className="s-text s-end" disabled={!!app.repairing || !!app.helperError} onClick={() => setRepair('register')}>{say('등록')}</button></div>
      <div className="s-row">{say('프로필 읽기 허용')}{app.repairing === 'profile' && <small role="status">{say('허용 중…')}</small>}<button className="s-text s-end" disabled={!!app.repairing} onClick={() => setRepair('profile')}>{say('허용')}</button></div>
      {repair && <SettingsDialog title={repair === 'register' ? say('샌드박스 다시 등록') : say('프로필 읽기 허용')} close={close}
        footer={<><button className="s-text" onClick={close}>{say('취소')}</button>
          <button className="s-text primary" disabled={!!app.repairing || repair === 'register' && !!app.helperError} onClick={() => {send(repair); close()}}>{repair === 'register' ? say('등록') : say('허용')}</button></>}>
        {repair === 'register' ? <>
          <p>{say('등록이 없거나 srt 판이 바뀌면 셸과 Task 실행이 막힐 수 있습니다. 명령을 별도 계정에서 실행하도록 전용 계정과 그룹, 암호화한 비밀번호, 그 계정의 네트워크 필터를 다시 등록합니다. PC 전체 설정이라 관리자 승인이 필요합니다.')}</p>
          <p>{say('승인 창에서 실행 경로를 확인하세요. 서명하지 않은 판은 ‘알 수 없는 게시자’로 표시됩니다.')}</p><code>{app.helper}</code>
        </> : <p>{say('프로필에 설치한 명령을 읽지 못하면 읽기 권한을 줄 수 있습니다. 쓰기와 자격 증명 저장소는 제외하지만 패키지 저장소 토큰이 든 설정 파일은 읽힐 수 있습니다. 관리자 승인 없이 진행하며 처음에는 몇 분 걸립니다.')}</p>}
      </SettingsDialog>}
    </section>
  </>
}
