import { Icon } from './icons'
import { say } from './text'
import type { VoiceController } from './useVoice'

/** Listening and wake-word standby belong to this mounted device, never shared settings. */
export function VoiceControls({voice, compact = false}: {voice: VoiceController; compact?: boolean}) {
  return <div className={'voice-controls' + (compact ? ' compact' : '')}>
    <button className={'btn voice-power ' + (voice.active ? 'on' : 'primary')} disabled={!voice.data} aria-pressed={voice.active} aria-label={voice.active ? say('음성 모드 종료') : say('음성 모드 시작')}
      onClick={() => {if (voice.active) voice.pause(); else void voice.start()}}>
      <Icon name={voice.active ? 'stop' : 'mic'}/><span className="voice-power-label">{voice.active ? say('음성 모드 종료') : say('음성 모드 시작')}</span>
    </button>
    <VoiceWakeSwitch voice={voice}/>

  </div>
}

export function VoiceWakeSwitch({voice}: {voice: VoiceController}) {
 return (
    <button type="button" className="voice-wake-switch" role="switch" aria-label={say('호출어 대기')} aria-checked={voice.waiting} disabled={!voice.data}
      onClick={() => {if (voice.waiting) voice.pause(); else if (voice.active) voice.standby(); else void voice.startStandby()}}>
      <span className="voice-switch-track" aria-hidden="true"><span className="voice-switch-thumb"/></span>
      <span className="voice-switch-label">{say('호출어 대기')}<small>“{voice.data?.wake_word || say('테오라')}”</small></span>
      <b aria-hidden="true">{voice.waiting ? 'ON' : 'OFF'}</b>
    </button>
 )
}
