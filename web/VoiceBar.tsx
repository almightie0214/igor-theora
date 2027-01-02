import './voice.css'
import { VoiceControls } from './VoiceControls'
import { IconButton } from './icons'
import { innerPath } from './settingRows'
import { say } from './text'
import { VoiceStatus } from './VoiceStatus'
import { useViewWidth } from './useColumns'
import { voicePhases, type VoiceController } from './useVoice'

/**
 * A grid row above the current screen, shared by conversations, panels and the overview. On a phone it is one line, with a
 * second one only while there is something to tell.
 */
export function VoiceBar({voice, end, inert, navigate}: {voice: VoiceController; end: () => void; inert: boolean; navigate: (path: string) => void}) {
  const phone = useViewWidth() < 760, {error, phase} = voice, starting = phone && phase === 'starting'
  // What is read aloud stands right below on a phone.
  const snippet = starting ? voicePhases.starting : phone && phase === 'speaking' ? '' : voice.preview || voice.notice
  const heard = !voice.preview && phase === 'standby' && !!voice.heardText, missing = !!voice.data && !voice.data.configured
  return <section className="voice-bar" aria-label={say('음성 모드')} inert={inert}>
    <div className="voice-bar-main">
      <VoiceStatus voice={voice} told={starting}/><VoiceControls voice={voice} compact/>
      {(error || snippet || heard || missing) && <div className="voice-bar-notice">{error ? <span role="alert">{error}</span> : snippet && <span className="voice-bar-snippet" data-live={!!voice.preview || undefined} title={snippet} ref={el => {if (el) el.scrollLeft = voice.preview ? el.scrollWidth : 0}}>{snippet}</span>}
        {heard && <button className="btn voice-add-wake" disabled={voice.addingWake} onClick={() => void voice.addHeardWakeWord()}>{say('호출어에 추가')}</button>}
        {missing && <button className="btn" onClick={() => navigate(innerPath('speech'))}>{say('음성 엔진 설치')}</button>}
      </div>}
      <IconButton name="close" className="voice-end" label={say('끝내기')} onClick={end}/>
    </div>
  </section>
}
