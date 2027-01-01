import './voice.css'
import { VoiceControls } from './VoiceControls'
import { IconButton } from './icons'
import { innerPath } from './settingRows'
import { say } from './text'
import { VoiceStatus } from './VoiceStatus'
import type { VoiceController } from './useVoice'

/** A grid row above the current screen, shared by conversations, panels and the overview. */
export function VoiceBar({voice, end, inert, navigate}: {voice: VoiceController; end: () => void; inert: boolean; navigate: (path: string) => void}) {
  const snippet = voice.notice, error = voice.error
  return <section className="voice-bar" aria-label={say('음성 모드')} inert={inert}>
    <div className="voice-bar-main">
      <VoiceStatus voice={voice}/><VoiceControls voice={voice} compact/>
      <div className="voice-bar-notice">{error ? <span role="alert">{error}</span> : snippet && <span className="voice-bar-snippet" title={snippet}>{snippet}</span>}
        {voice.phase === 'standby' && voice.heardText && <button className="btn voice-add-wake" disabled={voice.addingWake} onClick={() => void voice.addHeardWakeWord()}>{say('호출어에 추가')}</button>}
        {voice.data && !voice.data.configured && <button className="btn" onClick={() => navigate(innerPath('speech'))}>{say('음성 엔진 설치')}</button>}
      </div>
      <IconButton name="close" className="voice-end" label={say('끝내기')} onClick={end}/>
    </div>
  </section>
}
