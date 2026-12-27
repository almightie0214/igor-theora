import { useEffect, useState } from 'react'
import { send, useDesktop } from './Desktop'
import { SureButton } from './Modal'
import { wipeOwn } from './ownPages'
import { CheckSetting, Setting } from './Setting'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { UpdateSetting } from './Update'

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
  if (!app) return null
  return <section className="s-group"><div className="s-head"><h2>{say('앱')}</h2></div>
    <UpdateSetting/>
    <CheckSetting of="quit" note={app.quit ? say('모든 Task와 콘솔을 종료합니다. 예약도 다시 켤 때까지 돌지 않습니다.') : say('닫아도 콘솔과 Task는 계속 실행됩니다.')} on={app.quit} change={on => send(on ? 'quit-on' : 'quit-off')}/>
    <CheckSetting of="startup" on={app.startup} change={on => send(on ? 'startup-on' : 'startup-off')}/>
    {app.error && <p role="alert">{app.error}</p>}
    <Setting of="pages"><SureButton className="s-text s-end" label={say('지우기')} sure={say('정말 지우기')} run={() => void wipeOwn().then(() => toast(say('패널 브라우저 자료를 지웠습니다')), toastFailure)}/></Setting>
    <Setting of="browser"><button className="s-text s-end" onClick={() => send('browser')}>{say('열기')}</button></Setting>
    <Setting of="phone"><button className="s-text s-end" aria-expanded={phone} onClick={() => showPhone(!phone)}>{phone ? say('닫기') : say('QR 코드 보기')}</button></Setting>
    {phone && <PhoneLogin/>}
  </section>
}
