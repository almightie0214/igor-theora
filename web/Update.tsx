import { send, useDesktop } from './Desktop'
import { Icon } from './icons'
import { ConfirmAction } from './Modal'
import { Setting } from './Setting'
import { say } from './text'

/** One thing that is cut when the console ends. */
interface Work { kind: 'task' | 'turn' | 'ask' | 'command' | 'shell'; title: string; line?: string }
/** What the Windows app knows of a newer release. It installs none until the person presses the button, and then the newest
 * there is, so nothing here names the one it knows.
 * unchecked is why it does not know the newest, and barred that the newest does not open the data here. */
export interface Update {
  own: string; latest?: string; newer?: boolean; barred?: boolean; hidden?: boolean
  step?: 'check' | 'load' | 'ask' | 'start'; percent: number; work?: Work[]; error?: string; unchecked?: string
}

const kinds: Record<Work['kind'], string> = {task: 'Task', turn: say('답하는 중'), ask: say('답을 기다리는 중'), command: say('백그라운드 명령'), shell: say('터미널')}

function Notes() {
  return <button type="button" className="s-text" onClick={() => send('open https://github.com/almightie0214/igor-theora/releases/latest')}>{say('바뀐 내용')}</button>
}

const newerText = ({barred}: Update) => barred ? say('새 버전은 지금 자료를 그대로 읽지 못해 여기서 업데이트할 수 없습니다. 바뀐 내용에서 옮기는 방법을 확인하세요.') : say('업데이트가 가능합니다')
/** What goes on now, empty while nothing does. */
function doing({step, percent}: Update) {
  if (step === 'load') return say('업데이트 받는 중 · {percent}%', {percent})
  if (step === 'start') return say('업데이트를 설치합니다. 앱이 꺼졌다가 잠시 뒤 다시 켜집니다.')
  return ''
}

export function UpdateBanner() {
  const update = useDesktop()?.update
  if (!update) return null
  const {latest, newer, barred, hidden, error} = update, now = doing(update)
  if (now) return <div className="banner" role="status"><span className="bt">{now}</span></div>
  if (hidden || !error && !newer) return null
  return <div className={error ? 'banner err' : 'banner'} role={error ? 'alert' : 'status'}>
    <span className="bt">{error || newerText(update)}</span>
    {latest && <Notes/>}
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
    <p>{say('멈춘 일은 새 버전에서 저절로 다시 시작하지 않습니다. 이어 가려면 대화와 Task에서 직접 다시 시작하세요.')}</p></>}/>
}

export function UpdateSetting() {
  const update = useDesktop()?.update
  if (!update) return <Setting of="update" note={say('소스에서 빌드한 앱은 업데이트를 확인하지 않습니다.')}>{null}</Setting>
  const {own, latest, newer, barred, step, unchecked} = update
  const known = newer ? newerText(update) : latest ? say('최신 버전입니다') : ''
  const note = doing(update) || (step === 'check' ? say('업데이트 확인 중…') : unchecked ? say('업데이트를 확인하지 못했습니다 · {why}', {why: unchecked}) : known)
  return <Setting of="update" note={[say('지금 버전 {version}', {version: own}), note].filter(Boolean).join(' · ')}>
    <span className="s-end">{newer && <Notes/>}
      <button type="button" className="s-text" disabled={!!step} onClick={() => send('update check')}><Icon name="refresh" className={step === 'check' ? 'spin' : ''}/>{say('확인')}</button>
      {newer && !barred && <button type="button" className="s-text primary" disabled={!!step && step !== 'check'} onClick={() => send('update load')}>{say('업데이트')}</button>}</span></Setting>
}
