import { send, useDesktop } from './Desktop'
import { Icon } from './icons'
import { ConfirmAction } from './Modal'
import { Setting } from './Setting'
import { say } from './text'

/** One thing that is cut when the console ends. */
interface Work { kind: 'task' | 'turn' | 'ask' | 'command' | 'shell'; title: string; line?: string }
/** What the Windows app knows of a newer release. It installs none until the person presses the button.
 * unchecked is why it does not know the newest, and barred that the newest does not open the data here. */
export interface Update {
  own: string; latest?: string; newer?: boolean; barred?: boolean; hidden?: boolean
  step?: 'check' | 'load' | 'ask' | 'start'; percent: number; work?: Work[]; error?: string; unchecked?: string
}

const kinds: Record<Work['kind'], string> = {task: 'Task', turn: say('답하는 중'), ask: say('답을 기다리는 중'), command: say('백그라운드 명령'), shell: say('터미널')}

function Notes({version}: {version: string}) {
  return <button type="button" className="s-text" onClick={() => send('open https://github.com/almightie0214/igor-theora/releases/tag/v' + version)}>{say('바뀐 내용')}</button>
}

const barredText = (version: string) => say('새 판({version})은 지금 자료를 그대로 읽지 못해 여기서 업데이트할 수 없습니다. 바뀐 내용에서 옮기는 방법을 확인하세요.', {version})
/** What goes on now, empty while nothing does. */
function doing({step, latest = '', percent}: Update) {
  if (step === 'load') return say('새 판 {version} 받는 중 · {percent}%', {version: latest, percent})
  if (step === 'start') return say('새 판을 설치합니다. 앱이 꺼졌다가 잠시 뒤 새 판으로 다시 켜집니다.')
  return ''
}

export function UpdateBanner() {
  const update = useDesktop()?.update
  if (!update) return null
  const {latest, newer, barred, hidden, error} = update, now = doing(update)
  if (now) return <div className="banner" role="status"><span className="bt">{now}</span></div>
  if (hidden || !error && !newer) return null
  return <div className={error ? 'banner err' : 'banner'} role={error ? 'alert' : 'status'}>
    <span className="bt">{error || (barred ? barredText(latest!) : say('새 판이 나왔습니다 · {version}', {version: latest!}))}</span>
    {latest && <Notes version={latest}/>}
    {latest && !barred && <button type="button" className="s-text" onClick={() => send('update load')}>{error ? say('다시 시도') : say('업데이트')}</button>}
    <button type="button" className="s-text" onClick={() => send('update hide')}>{say('닫기')}</button></div>
}

/** Asks before anything at work is cut. It stands in one place of the page, whatever shows the banner. */
export function UpdateQuestion() {
  const update = useDesktop()?.update
  if (update?.step !== 'ask') return null
  return <ConfirmAction action="stop" title={say('하던 일을 멈추고 업데이트할까요?')} label={say('멈추고 업데이트')} close={() => send('update cancel')} confirm={() => send('update start')} description={<>
    <p>{say('지금 이런 일을 하고 있습니다.')}</p>
    <ul className="goes">{update.work?.map(({kind, title, line}, i) => <li key={i}>{kinds[kind]} · <span className="priv">{title}</span>{line && <small className="priv">{line}</small>}</li>)}</ul>
    <p>{say('멈춘 일은 새 판에서 저절로 다시 시작하지 않습니다. 이어 가려면 대화와 Task에서 직접 다시 시작하세요.')}</p></>}/>
}

export function UpdateSetting() {
  const update = useDesktop()?.update
  if (!update) return <Setting of="update" note={say('소스에서 빌드한 앱은 새 판을 확인하지 않습니다.')}>{null}</Setting>
  const {own, latest, newer, barred, step, unchecked} = update
  const known = newer ? barred ? barredText(latest!) : say('새 판이 나왔습니다 · {version}', {version: latest!}) : latest ? say('최신 판입니다') : ''
  const note = doing(update) || (step === 'check' ? say('새 판 확인 중…') : unchecked ? say('새 판을 확인하지 못했습니다 · {why}', {why: unchecked}) : known)
  return <Setting of="update" note={[say('지금 판 {version}', {version: own}), note].filter(Boolean).join(' · ')}>
    <span className="s-end">{newer && <Notes version={latest!}/>}
      <button type="button" className="s-text" disabled={!!step} onClick={() => send('update check')}><Icon name="refresh" className={step === 'check' ? 'spin' : ''}/>{say('확인')}</button>
      {newer && !barred && <button type="button" className="s-text primary" disabled={!!step} onClick={() => send('update load')}>{say('업데이트')}</button>}</span></Setting>
}
