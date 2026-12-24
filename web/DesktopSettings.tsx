import { useEffect, useState } from 'react'
import { Keys, pressed, useHeldKeys } from './actions'
import { send, useDesktop, type Desktop } from './Desktop'
import { IconButton } from './icons'
import { CheckSetting, Setting } from './Setting'
import { settingRows } from './settingRows'
import { SettingsDialog } from './SettingsControls'
import { say } from './text'

// One key more than a letter would take it from every other program, as Ctrl+C.
const reachable = /^(?:Ctrl\+Alt\+Shift|Ctrl\+Alt|Ctrl\+Shift|Alt\+Shift)\+(?:[A-Z\d]|F[1-9]|F1[0-2])$/

function Hotkey({hotkey, hotkeyError}: Desktop) {
  const [taking, setTaking] = useState(false), [refused, setRefused] = useState(false)
  useHeldKeys(taking ? e => {
    if (/^(?:Control|Alt|Shift|Meta)$/.test(e.key)) return
    setTaking(false)
    if (e.key === 'Escape') return
    const key = pressed(e), fits = reachable.test(key)
    setRefused(!fits)
    if (fits) send('hotkey ' + key)
  } : undefined)
  const problem = refused ? say('Ctrl, Alt, Shift 가운데 둘 이상과 글자, 숫자, F1~F12 가운데 하나를 함께 누르세요') : hotkeyError
  return <><Setting of="hotkey"><span className="s-end hotkey">
    <button type="button" className="s-text" aria-label={settingRows.hotkey.name} aria-pressed={taking} onClick={() => setTaking(true)} onBlur={() => setTaking(false)}>
      {taking ? say('누를 키를 누르세요') : hotkey ? <Keys of={hotkey}/> : say('안 함#키')}</button>
    {hotkey && !taking && <IconButton name="close" label={say('끄기')} onClick={() => {setRefused(false); send('hotkey off')}}/>}</span></Setting>
    {problem && !taking && <p role="alert">{problem}</p>}</>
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
    <section className="s-group"><div className="s-head"><h2>{say('앱')}</h2></div>
      <CheckSetting of="quit" note={app.quit ? say('모든 Task와 콘솔을 종료합니다.') : say('닫아도 콘솔과 Task는 계속 실행됩니다.')} on={app.quit} change={on => send(on ? 'quit-on' : 'quit-off')}/>
      <CheckSetting of="startup" on={app.startup} change={on => send(on ? 'startup-on' : 'startup-off')}/>
      <Hotkey {...app}/>
      {app.error && <p role="alert">{app.error}</p>}
      <Setting of="browser"><button className="s-text s-end" onClick={() => send('browser')}>{say('열기')}</button></Setting>
      <Setting of="phone"><button className="s-text s-end" aria-expanded={phone} onClick={() => showPhone(!phone)}>{phone ? say('닫기') : say('QR 코드 보기')}</button></Setting>
      {phone && <PhoneLogin/>}
    </section>
    <section className="s-group desktop-repair"><div className="s-head"><h2>{say('Windows 샌드박스')}</h2></div>
      <Setting of="register">
        {app.repairing === 'register' ? <small role="status">{say('등록 중…')}</small> : (app.helperError || app.registration) && <small role="alert">{app.helperError || app.registration}</small>}
        <button className="s-text s-end" disabled={!!app.repairing || !!app.helperError} onClick={() => setRepair('register')}>{say('등록')}</button></Setting>
      <Setting of="profile">{app.repairing === 'profile' && <small role="status">{say('허용 중…')}</small>}<button className="s-text s-end" disabled={!!app.repairing} onClick={() => setRepair('profile')}>{say('허용')}</button></Setting>
      {repair && <SettingsDialog title={settingRows[repair].name} close={close}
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
