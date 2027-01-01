import { useEffect, useState } from 'react'
import { useChecks } from './Checks'
import { send, useDesktop } from './Desktop'
import { usePreferences } from './preferences'
import type { Problems } from './Problems'
import { Report } from './Report'
import { CheckSetting, ChoiceSetting, InnerPage, Setting } from './Setting'
import { settingRows } from './settingRows'
import { say } from './text'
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

/** How the app starts, ends and is opened from elsewhere, and whether all it needs is well. */
export function AppSettings({inner, problems, go}: {inner: string; problems?: Problems; go: (address: string) => void}) {
  const app = useDesktop(), {awake, error, save} = usePreferences(), checks = useChecks(problems, go)
  const [phone, showPhone] = useState(false), [report, setReport] = useState(false)
  if (inner === 'checks') return <InnerPage title={settingRows.checks.name} back={() => go('/settings/app')} end={checks.again}>{checks.all}{checks.over}</InnerPage>
  return <>{error && <p role="alert" className="banner err">{error}</p>}
    <section className="s-group"><div className="s-head"><h2>{say('앱')}</h2></div>
      {app && <><UpdateSetting/>
        <CheckSetting of="startup" on={app.startup} change={on => send(on ? 'startup-on' : 'startup-off')}/>
        <CheckSetting of="quit" note={app.quit ? say('모든 Task와 콘솔을 종료합니다. 예약도 다시 켤 때까지 돌지 않습니다.') : say('닫아도 콘솔과 Task는 계속 실행됩니다.')} on={app.quit} change={on => send(on ? 'quit-on' : 'quit-off')}/>
        {app.error && <p role="alert">{app.error}</p>}</>}
      <ChoiceSetting of="awake" value={awake} choices={[['power', say('전원 연결 때만')], ['always', say('늘')], ['never', say('안 함')]]} choose={awake => void save({awake})}/>
    </section>
    {app && <section className="s-group"><div className="s-head"><h2>{say('다른 곳에서 열기')}</h2></div>
      <Setting of="phone" note={say('Tailscale로 이 PC에 연결합니다')}><button type="button" className="btn s-end" aria-expanded={phone} onClick={() => showPhone(!phone)}>{phone ? say('닫기') : say('QR 코드 보기')}</button></Setting>
      {phone && <PhoneLogin/>}
      <Setting of="browser"><button type="button" className="btn s-end" onClick={() => send('browser')}>{say('열기')}</button></Setting>
    </section>}
    <section className="s-group"><div className="s-head"><h2>{say('상태')}</h2><span className="s-end">{checks.again}</span></div>
      {checks.wrong}
      <Setting of="report" note={say('판 번호, 점검 결과, 마지막 오류. 어디로도 보내지 않습니다')}><button type="button" className="btn s-end" onClick={() => setReport(true)}>{say('진단 복사')}</button></Setting>
    </section>
    {checks.over}
    {report && <Report close={() => setReport(false)}/>}
  </>
}
