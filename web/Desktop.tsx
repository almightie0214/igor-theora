import { useEffect, useState, useSyncExternalStore } from 'react'

interface Desktop {
  maximised?: boolean
  stopping?: string
  connectionError: string
  quit: boolean
  startup: boolean
  lines: {level:'info'|'error'|'port'; text:string}[] | null
  helper: string
  helperError?: string
  error?: string
  registration: string
  busy: boolean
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

export function send(message: string) {
  window.chrome?.webview?.postMessage(message)
}

export function DesktopStatus() {
  const app = useDesktop()
  const notice = app?.lines?.findLast(line => line.level === 'port')?.text
  const [dismissed, dismiss] = useState('')
  return <>
    {app?.connectionError && <div className="banner err" role="alert"><span>{app.connectionError}</span></div>}
    {notice && notice !== dismissed && <div className="banner" role="status"><span className="bt">{notice}</span>
      <button className="s-text" onClick={() => dismiss(notice)}>확인</button></div>}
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
  if (!reply) return <p role="status">Tailscale 연결 확인 중…</p>
  if (reply.error) return <p role="alert">{reply.error}</p>
  return <><p className="s-note">이 코드를 찍으면 이 PC에서 명령을 실행할 수 있습니다. 다른 사람에게 보여 주지 마세요.</p>
    <img src={reply.image} alt="폰에서 Theora에 로그인하는 QR 코드" width="320" style={{maxWidth:'100%'}}/></>
}

export function DesktopSettings() {
  const app = useDesktop()
  const [phone, showPhone] = useState(false)
  const active = !!app
  useEffect(() => { if (active) send('sandbox-status') }, [active])
  if (!app) return null
  return <>
    <section className="s-group"><h3>Windows 앱</h3>
      <label className="s-row"><input type="checkbox" checked={app.quit} onChange={e => send(e.target.checked ? 'quit-on' : 'quit-off')}/>창을 닫으면 끝내기</label>
      <p className="s-note">{app.quit ? '이 홈의 모든 Task를 멈추고 콘솔을 종료합니다.' : '창을 닫아도 콘솔과 Task는 계속 실행됩니다. 알림 영역에서 다시 열 수 있습니다.'}</p>
      <label className="s-row"><input type="checkbox" checked={app.startup} onChange={e => send(e.target.checked ? 'startup-on' : 'startup-off')}/>Windows 로그인 때 자동으로 켜기</label>
      {app.error && <p role="alert">{app.error}</p>}
      <div className="s-row"><button className="s-text" onClick={() => send('browser')}>브라우저로 열기</button>
        <button className="s-text" aria-expanded={phone} onClick={() => showPhone(!phone)}>{phone ? 'QR 코드 닫기' : '폰 접속 QR 코드'}</button></div>
      {phone && <PhoneLogin/>}
      <details><summary>콘솔 안내와 오류</summary>{app.lines?.map((line,i) => <p className="s-note" key={i}>{line.level === 'error' && '오류 · '}{line.text}</p>)}</details>
    </section>
    <section className="s-group desktop-repair"><h3>Windows 샌드박스</h3>
      {app.registration && <p role="alert">{app.registration}</p>}
      <p className="s-note">등록이 없거나 srt 판이 바뀌면 셸과 Task 실행이 막힐 수 있습니다. 명령을 별도 계정에서 실행하도록 전용 계정과 그룹, 암호화한 비밀번호, 그 계정의 네트워크 필터를 다시 등록합니다. PC 전체 설정이라 관리자 승인이 필요합니다.</p>
      {app.helperError ? <p role="alert">{app.helperError}</p> : <>
        <p className="s-note">승인 창에서 실행 경로를 확인하세요. 서명하지 않은 판은 ‘알 수 없는 게시자’로 표시됩니다.<br/>{app.helper}</p>
        <button className="s-text" disabled={app.busy} onClick={() => send('register')}>샌드박스 다시 등록</button>
      </>}
      <p className="s-note">프로필에 설치한 명령을 읽지 못하면 읽기 권한을 줄 수 있습니다. 쓰기와 자격 증명 저장소는 제외하지만 패키지 저장소 토큰이 든 설정 파일은 읽힐 수 있습니다. 관리자 승인 없이 진행하며 처음에는 몇 분 걸립니다.</p>
      <button className="s-text" disabled={app.busy} onClick={() => send('profile')}>프로필 읽기 허용</button>
      {app.busy && <p role="status">샌드박스 설정을 적용하는 중…</p>}
    </section>
  </>
}
