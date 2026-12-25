import { useRef, useState, type FormEvent } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { Modal } from './Modal'
import type { Files } from './open'
import { say } from './text'
import { toast } from './Toast'

const endings: Record<string, string> = {typescript: 'ts', javascript: 'js', python: 'py', bash: 'sh', shell: 'sh', zsh: 'sh', console: 'sh', powershell: 'ps1', pwsh: 'ps1', golang: 'go', rust: 'rs', markdown: 'md', yml: 'yaml', csharp: 'cs', kotlin: 'kt', ruby: 'rb', text: 'txt'}

/** Asks where in the project words become a new file. One that is there already stays as it is. */
export function SaveFile({text, lang = '', name = 'new.' + (endings[lang] ?? (/^[a-z0-9]{1,8}$/.test(lang) ? lang : 'txt')), files, close}: {text: string; lang?: string; /** The path it offers. */ name?: string; files: Files; close: () => void}) {
  const box = useRef<HTMLInputElement>(null)
  const [error, setError] = useState(''), [busy, setBusy] = useState(false)
  async function save(e: FormEvent) {
    e.preventDefault()
    const path = box.current!.value.trim()
    if (!path || busy) return
    setBusy(true)
    try {
      await request(conversationEndpoint(files.conversation) + '/file', {path, text: text.endsWith('\n') ? text : text + '\n'})
      close()
      toast(say('저장했습니다') + ' · ' + path)
      files.open(path)
    } catch (e) { setError(errorText(e)); setBusy(false); box.current?.focus() }
  }
  return <Modal title={say('새 파일로 저장')} close={close}>
    <form className="savef" onSubmit={e => void save(e)}>
      <input ref={box} className="mono" aria-label={say('프로젝트 안의 경로')} data-autofocus autoFocus autoComplete="off" spellCheck={false}
        defaultValue={name} onFocus={e => e.target.setSelectionRange(e.target.value.lastIndexOf('/') + 1, e.target.value.lastIndexOf('.'))} onChange={() => setError('')}/>
      <button className="btn" disabled={busy}>{say('저장')}</button>
      <p role="alert">{error}</p>
    </form>
  </Modal>
}
