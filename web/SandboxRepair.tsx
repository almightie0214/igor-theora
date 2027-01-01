import { send, useDesktop } from './Desktop'
import { SettingsDialog } from './SettingsControls'
import { say } from './text'

/** What the Windows app can do for the sandbox: register it again, or let it read what the person installed in their profile. */
export type Repair = 'register' | 'profile'

export function SandboxRepair({kind, close}: {kind: Repair; close: () => void}) {
  const app = useDesktop(), register = kind === 'register', barred = register ? app?.helperError : undefined
  return <SettingsDialog title={register ? say('샌드박스 다시 등록') : say('프로필 읽기 허용')} close={close}
    footer={<><button className="s-text" onClick={close}>{say('취소')}</button>
      <button className="s-text primary" disabled={!!app?.repairing || !!barred} onClick={() => { send(kind); close() }}>{register ? say('등록#샌드박스') : say('허용')}</button></>}>
    {register ? <>
      <p>{say('등록이 없거나 srt 버전이 바뀌면 셸과 Task 실행이 막힐 수 있습니다. 명령을 별도 계정에서 실행하도록 전용 계정과 그룹, 암호화한 비밀번호, 그 계정의 네트워크 필터를 다시 등록합니다. PC 전체 설정이라 관리자 승인이 필요합니다.')}</p>
      {barred ? <p role="alert">{barred}</p> : <><p>{say('승인 창에서 실행 경로를 확인하세요. 서명하지 않은 버전은 ‘알 수 없는 게시자’로 표시됩니다.')}</p><code>{app?.helper}</code></>}
    </> : <p>{say('프로필에 설치한 명령을 읽지 못하면 읽기 권한을 줄 수 있습니다. 쓰기와 자격 증명 저장소는 제외하지만 패키지 저장소 토큰이 든 설정 파일은 읽힐 수 있습니다. 관리자 승인 없이 진행하며 처음에는 몇 분 걸립니다.')}</p>}
  </SettingsDialog>
}
