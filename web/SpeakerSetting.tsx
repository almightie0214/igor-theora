import { useEffect, useRef, useState } from 'react'
import { ConfirmAction } from './Modal'
import type { VoiceSettings } from './preferences'
import { Setting } from './Setting'
import { settingRows } from './settingRows'
import { deviceVoice, useSpeaker, type Speaker } from './speaker'
import { language, say } from './text'
import { VoiceSpeech } from './voiceSpeech'

const megabytes = (bytes: number) => Math.round(bytes / 1e6)
const terms = 'https://huggingface.co/Supertone/supertonic-3/blob/main/LICENSE'

/** Whose voice reads the answers: its download, the choice and how it sounds. */
export function SpeakerSetting({voice, keep}: {voice: VoiceSettings | undefined; keep: (change: VoiceSettings) => void}) {
  const {speaker, busy, error, run} = useSpeaker(voice)
  const [remove, setRemove] = useState(false), [silent, setSilent] = useState('')
  if (!speaker) return error ? <p role="alert">{error}</p> : null
  const failure = silent || error || speaker.error || speaker.last_error
  return <><Setting of="speaker" note={failure && !speaker.installing ? <span role="alert">{failure}</span> : about(speaker)}>
    <span className="s-end">{!speaker.supported ? null
      : speaker.installing ? <><progress aria-label={say('목소리 내려받는 중')} max={speaker.total_bytes || undefined} value={speaker.downloaded_bytes}/>
        <button type="button" className="btn" disabled={busy} onClick={() => void run('cancel')}>{say('취소')}</button></>
      : !speaker.installed ? <button type="button" className="btn primary" disabled={busy} onClick={() => void run('install')}>{say('내려받기')}</button>
      : <><select className="s-pick" aria-label={settingRows.speaker.name} value={speaker.voice} onChange={e => keep({speaker: e.target.value})}>
          {speaker.voices.map(name => <option key={name} value={name}>{name + ' · ' + (name.startsWith('F') ? say('여성') : say('남성'))}</option>)}
          <option value={deviceVoice}>{say('기기 음성')}</option></select>
        <Try voice={speaker.voice} tell={setSilent}/>
        {speaker.voice === deviceVoice && <button type="button" className="btn danger" disabled={busy} onClick={() => setRemove(true)}>{say('지우기')}</button>}</>}</span></Setting>
    {remove && <ConfirmAction title={say('내려받은 목소리 삭제')} description={say('내려받은 목소리 {size} MB를 이 PC에서 삭제합니다.', {size: megabytes(speaker.disk_bytes)})} action="delete" label={say('지우기')} close={() => setRemove(false)} confirm={() => void run('delete')}/>}
  </>
}

function about(speaker: Speaker) {
  if (!speaker.supported) return say('이 운영체제에서는 기기 음성으로 읽습니다')
  if (speaker.installing) return say('목소리 내려받는 중') + ' · ' + megabytes(speaker.downloaded_bytes) + ' / ' + megabytes(speaker.total_bytes) + ' MB'
  if (speaker.installed && speaker.voice === deviceVoice) return say('내려받은 목소리 {size} MB가 남아 있습니다', {size: megabytes(speaker.disk_bytes)})
  return <>{speaker.installed ? 'Supertonic 3' : say('지금은 기기 음성으로 읽습니다 · 약 {size} MB', {size: megabytes(speaker.size_bytes)})}{' · '}
    <a href={terms} target="_blank" rel="noreferrer">{say('사용 조건')}</a></>
}

/** Lets the chosen voice say a sentence, and tells what kept it from that. */
function Try({voice, tell}: {voice: string; tell: (why: string) => void}) {
  const speech = useRef<VoiceSpeech>(undefined), [speaking, setSpeaking] = useState(false)
  useEffect(() => () => speech.current?.close(), [])
  useEffect(() => {speech.current?.cancel(); tell('')}, [voice, tell])
  async function press() {
    const mine = speech.current ??= new VoiceSpeech()
    if (speaking) return mine.cancel()
    setSpeaking(true); tell('')
    mine.unlock()
    const own = voice !== deviceVoice
    const failed = await mine.speak(say('안녕하세요. 이 목소리로 답을 읽어 드립니다.'), language, {own, voice: own ? voice : undefined, instead: tell})
    if (failed) tell(failed)
    setSpeaking(false)
  }
  return <button type="button" className="btn" onClick={() => void press()}>{speaking ? say('멈추기') : say('들어 보기')}</button>
}
