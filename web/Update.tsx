import { useEffect, useState } from 'react'
import { inApp } from './Desktop'
import { Icon } from './icons'
import { ConfirmAction } from './Modal'
import { openOutside } from './open'
import { Setting } from './Setting'
import { say } from './text'
import { askUpdate, useLeaving, useOutdated, useUpdate, type Update } from './updates'

const kinds: Record<NonNullable<Update['work']>[number]['kind'], string> = {task: 'Task', turn: say('답하는 중'), ask: say('답을 기다리는 중'), command: say('백그라운드 명령'), shell: say('터미널')}

function Notes() {
  return <button type="button" className="s-text" onClick={() => openOutside('https://github.com/almightie0214/igor-theora/releases/latest')}>{say('바뀐 내용')}</button>
}

const newerText = ({barred}: Update) => barred ? say('새 버전은 지금 자료를 그대로 읽지 못해 여기서 업데이트할 수 없습니다. 바뀐 내용에서 옮기는 방법을 확인하세요.') : say('업데이트가 가능합니다')
/** What goes on now, empty while nothing does. */
function doing({step, percent}: Update) {
  if (step === 'load') return say('업데이트 받는 중 · {percent}%', {percent})
  if (step === 'start') return inApp() ? say('업데이트를 설치합니다. 앱이 꺼졌다가 잠시 뒤 다시 켜집니다.') : say('업데이트를 설치합니다. 연결이 끊겼다가 다시 이어집니다.')
  return ''
}

const longAway = 5 * 60_000
/** Whether the app stays away longer than a setup takes. */
function useLate(leftAt?: number) {
  const [late, setLate] = useState(false)
  useEffect(() => {
    setLate(false)
    if (leftAt === undefined) return
    const timer = setTimeout(() => setLate(true), leftAt + longAway - Date.now())
    return () => clearTimeout(timer)
  }, [leftAt])
  return late
}

export function UpdateBanner() {
  const update = useUpdate(), outdated = useOutdated(), leftAt = useLeaving(), late = useLate(leftAt)
  if (outdated) return <div className="banner" role="status"><span className="bt">{say('Theora가 새 버전으로 바뀌었습니다')}</span>
    <button type="button" className="s-text" onClick={() => location.reload()}>{say('화면 새로 고침')}</button></div>
  if (late) return <div className="banner err" role="alert"><span className="bt">{say('업데이트를 시작하고 5분이 지났지만 PC의 앱이 다시 연결되지 않았습니다. PC를 확인하세요. 연결은 계속 시도합니다.')}</span></div>
  // The console is gone while the setup works, and with it what the app told.
  const now = leftAt !== undefined ? doing({own: '', step: 'start', percent: 0}) : update && doing(update)
  if (now) return <div className="banner" role="status"><span className="bt">{now}</span></div>
  if (!update) return null
  const {latest, newer, barred, hidden, error} = update
  if (hidden || !error && !newer) return null
  return <div className={error ? 'banner err' : 'banner'} role={error ? 'alert' : 'status'}>
    <span className="bt">{error || newerText(update)}</span>
    {latest && <Notes/>}
    {latest && !barred && <button type="button" className="s-text" onClick={() => askUpdate('load')}>{error ? say('다시 시도') : say('업데이트')}</button>}
    <button type="button" className="s-text" onClick={() => askUpdate('hide')}>{say('닫기')}</button></div>
}

/** Asks before anything at work is cut. It stands in one place of the page, whatever shows the banner. */
export function UpdateQuestion() {
  const update = useUpdate()
  if (update?.step !== 'ask') return null
  return <ConfirmAction action="stop" title={say('하던 일을 멈추고 업데이트할까요?')} label={say('멈추고 업데이트')} cancel={() => askUpdate('cancel')} confirm={() => askUpdate('start')} description={<>
    <p>{say('지금 이런 일을 하고 있습니다.')}</p>
    <ul className="goes">{update.work?.map(({kind, title, line}, i) => <li key={i}>{kinds[kind]} · <span className="priv">{title}</span>{line && <small className="priv">{line}</small>}</li>)}</ul>
    <p>{say('멈춘 일은 새 버전에서 저절로 다시 시작하지 않습니다. 이어 가려면 대화와 Task에서 직접 다시 시작하세요.')}</p></>}/>
}

export function UpdateSetting() {
  const update = useUpdate()
  if (!update) return inApp() ? <Setting of="update" note={say('소스에서 빌드한 앱은 업데이트를 확인하지 않습니다.')}>{null}</Setting> : null
  const {own, latest, newer, barred, step, unchecked} = update
  const known = newer ? newerText(update) : latest ? say('최신 버전입니다') : ''
  const note = doing(update) || (step === 'check' ? say('업데이트 확인 중…') : unchecked ? say('업데이트를 확인하지 못했습니다 · {why}', {why: unchecked}) : known)
  return <Setting of="update" note={[say('지금 버전 {version}', {version: own}), note].filter(Boolean).join(' · ')}>
    <span className="s-end">{newer && <Notes/>}
      <button type="button" className="s-text" disabled={!!step} onClick={() => askUpdate('check')}><Icon name="refresh" className={step === 'check' ? 'spin' : ''}/>{say('확인')}</button>
      {newer && !barred && <button type="button" className="s-text primary" disabled={!!step && step !== 'check'} onClick={() => askUpdate('load')}>{say('업데이트')}</button>}</span></Setting>
}
