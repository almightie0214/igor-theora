import { Icon } from './icons'
import { say } from './text'
import { voicePhases, type VoiceController } from './useVoice'

/** told: the bar says it at length, so here only a screen reader hears of it. */
export function VoiceStatus({voice, told}: {voice: VoiceController; told: boolean}) {
  const speaking = voice.phase === 'speaking'
  return <div className="voice-status voice-phase" role={speaking ? 'button' : 'status'} tabIndex={speaking ? 0 : undefined}
    aria-label={speaking ? say('눌러서 말 끊기') : undefined} onClick={() => {if (speaking) voice.stopSpeech()}}
    onKeyDown={e => {if (speaking && (e.key === 'Enter' || e.key === ' ')) {e.preventDefault(); voice.stopSpeech()}}}>
    <i className={'dot ' + (voice.phase === 'confirm' ? 'wait' : voice.active ? 'run' : '')}/>
    <Icon name={speaking ? 'volume' : voice.active ? 'mic' : 'micOff'}/><span className={told ? 'visually-hidden' : undefined}>{voicePhases[voice.phase]}</span>
  </div>
}

