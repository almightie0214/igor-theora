import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { usePreferences, type VoiceSettings as Settings } from './preferences'
import { say } from './text'

const linux = `git clone https://github.com/ggml-org/whisper.cpp.git
cd whisper.cpp
cmake -B build
cmake --build build --config Release -j
sh models/download-ggml-model.sh large-v3-turbo
curl -L https://huggingface.co/ggml-org/whisper-vad/resolve/main/ggml-silero-v5.1.2.bin -o models/ggml-silero-v5.1.2.bin
./build/bin/whisper-server -m models/ggml-large-v3-turbo.bin --host 127.0.0.1 --port 8080 --convert --vad --vad-speech-pad-ms 200 --vad-model models/ggml-silero-v5.1.2.bin --inference-path /v1/audio/transcriptions`
const windows = `git clone https://github.com/ggml-org/whisper.cpp.git
cd whisper.cpp
cmake -B build
cmake --build build --config Release
Invoke-WebRequest https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin -OutFile models/ggml-large-v3-turbo.bin
Invoke-WebRequest https://huggingface.co/ggml-org/whisper-vad/resolve/main/ggml-silero-v5.1.2.bin -OutFile models/ggml-silero-v5.1.2.bin
.\\build\\bin\\Release\\whisper-server.exe -m models/ggml-large-v3-turbo.bin --host 127.0.0.1 --port 8080 --convert --vad --vad-speech-pad-ms 200 --vad-model models/ggml-silero-v5.1.2.bin --inference-path /v1/audio/transcriptions`

export function VoiceSettings() {
  const {voice, save, error} = usePreferences()
  const [draft, setDraft] = useState<Settings>(voice ?? {}), [busy, setBusy] = useState(false), [result, setResult] = useState('')
  useEffect(() => setDraft(voice ?? {}), [voice])
  const change = (next: Partial<Settings>) => setDraft(d => ({...d, ...next}))
  async function test() {
    setBusy(true); setResult('')
    try { await request('/api/voice/test', {url: draft.url ?? '', model: draft.model ?? '', language: draft.language ?? ''}); setResult(say('연결되었습니다')) }
    catch (e) { setResult(errorText(e)) }
    finally { setBusy(false) }
  }
  return <section className="s-group" data-setting="voice" id="voice">
    <div className="s-head"><h2>{say('음성 서버')}</h2></div>
    <p>{say('녹음은 이 PC의 음성 서버에서 글로 바꿉니다. 글은 현재 대화로 보냅니다.')}</p>
    <details><summary>{say('로컬 음성 서버 설치 안내')}</summary>
      <p>{say('Git, CMake, C++ 빌드 도구와 FFmpeg를 먼저 설치하세요. Windows는 Visual Studio의 C++ 빌드 도구를 사용합니다. FFmpeg는 PATH에서 실행되어야 합니다.')}</p>
      <p>{say('다국어 모델 large-v3-turbo를 내려받아 실행합니다. 모델을 받을 저장 공간과 실행할 메모리가 필요합니다.')}</p>
      <h3>Windows PowerShell</h3><pre><code>{windows}</code></pre>
      <h3>Linux</h3><pre><code>{linux}</code></pre>
      <p>{say('OpenAI 호환 /v1/audio/transcriptions 서버도 사용할 수 있습니다. HTTP 주소는 이 PC만 허용하며 원격 서버는 HTTPS가 필요합니다.')}</p>
      <a href="https://github.com/ggml-org/whisper.cpp/tree/master/examples/server" target="_blank" rel="noreferrer">{say('whisper.cpp 서버 문서')}</a>
    </details>
    <form onSubmit={e => {e.preventDefault(); void save({voice: draft})}}>
      <div className="s-field"><label>{say('음성 서버 주소')}<input type="url" value={draft.url ?? ''} placeholder="http://127.0.0.1:8080" onChange={e => change({url: e.target.value})}/></label></div>
      <div className="s-field"><label>{say('음성 인식 모델')}<input value={draft.model ?? ''} placeholder="whisper-1" onChange={e => change({model: e.target.value})}/></label></div>
      <div className="s-field"><label>{say('음성 인식 언어 코드')}<input value={draft.language ?? ''} placeholder={say('비워 두면 화면 언어 사용')} maxLength={16} onChange={e => change({language: e.target.value})}/></label></div>
      <div className="s-field"><label>{say('무음 대기 시간 (밀리초)')}<input type="number" min={500} max={5000} step={100} value={draft.silence_ms || 1400} onChange={e => change({silence_ms: Number(e.target.value)})}/></label></div>
      <div className="s-field"><label>{say('호출어')}<input value={draft.wake_word ?? ''} placeholder={say('테오라')} onChange={e => change({wake_word: e.target.value})}/></label><small>{say('비워 두면 테오라, 여러 호출어는 쉼표로 구분하세요.')} {say('익숙한 한국어 단어를 호출어로 쓰거나 Silero VAD를 켜면 인식에 도움이 됩니다.')}</small></div>
      <label><input type="checkbox" checked={draft.speak_reply ?? true} onChange={e => change({speak_reply: e.target.checked})}/>{say('음성으로 답 읽어 주기')}</label>
      <label><input type="checkbox" checked={draft.announce_alert ?? false} onChange={e => change({announce_alert: e.target.checked})}/>{say('새 확인 요청을 음성으로 알리기')}</label>
      <div className="s-field"><button className="btn primary" type="submit">{say('저장')}</button> <button className="btn" type="button" disabled={busy} onClick={() => void test()}>{say('연결 시험')}</button></div>
      {result && <p role="status">{result}</p>}{error && <p role="alert">{error}</p>}
    </form>
  </section>
}
