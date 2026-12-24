import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { FileRow } from './ChangedFile'
import { Counts } from './Changes'
import type { ChangedFile } from './comparison'
import { Loading } from './Loading'
import { Modal } from './Modal'
import { say } from './text'
import { useFileChanges } from './useFileChanges'
import { useRead } from './useRead'

/** Takes the files back to where they were before a turn, once the person has seen what that changes.
 * `files` is a project without Git, of which only what the edit tools wrote is kept. */
export function RestoreTurn({conversation, seq, files, refresh}: {conversation: string; seq: number; files?: boolean; refresh: () => void}) {
  const [open, setOpen] = useState(false), [busy, setBusy] = useState(false), [error, setError] = useState('')
  function close() { if (!busy) { setOpen(false); setError('') } }
  async function restore() {
    setBusy(true)
    setError('')
    try {
      await request(conversationEndpoint(conversation) + '/turns/' + seq + '/restore', {})
      setOpen(false)
      refresh()
    } catch (e) { setError(errorText(e)) } finally { setBusy(false) }
  }
  return <div><button className="turn-restore" onClick={() => setOpen(true)}>{say('이 턴 전으로 되돌리기')}</button>
    {open && <Modal title={say('이 턴 전으로 되돌리기')} width={760} close={close}>
      <p className="since-note">{files
        ? say('쓰기·편집 도구가 고친 파일을 턴 {t} 시작 전으로 되돌립니다. 그 뒤에 직접 고친 것도 함께 사라집니다. 이 대화의 실행은 멈춥니다. 셸이 바꾼 파일은 그대로 남습니다.', {t: seq})
        : say('저장소 파일과 Git 브랜치를 턴 {t} 시작 전으로 되돌립니다. 그 뒤에 직접 고친 것도 함께 사라집니다. 이 대화의 실행은 멈춥니다. 저장소 밖에서 바뀐 것은 그대로 남습니다.', {t: seq})}</p>
      <Since conversation={conversation} seq={seq}/>
      {error && <p role="alert">{error}</p>}
      <div className="modal-actions"><button className="btn" disabled={busy} onClick={close}>{say('취소')}</button>
        <button className="btn primary" disabled={busy} onClick={restore}>{busy ? say('되돌리는 중') : say('되돌리기')}</button></div>
    </Modal>}</div>
}

const none: ChangedFile[] = [], uncommented = new Set<string>()
/** What going back changes, from how the files are now. */
function Since({conversation, seq}: {conversation: string; seq: number}) {
  const range = 'since:' + seq, address = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range})
  const read = useRead<{files: ChangedFile[]}>(address, 0), files = read?.data?.files ?? none
  const [chosen, choose] = useState<string>(), open = chosen ?? files[0]?.path, known = useFileChanges(address, files, path => path === open)
  if (!read) return <Loading/>
  if (read.error) return <p role="alert">{read.error}</p>
  return <><p className="since-sum">{files.length ? <>{say('바뀔 파일 {n}개', {n: files.length})} <Counts of={files}/></> : say('바뀔 파일이 없습니다')}</p>
    {files.length > 0 && <div className="since changed">{files.map(file => <FileRow key={file.path} file={file} known={known[file.path]} open={file.path === open} toggle={() => choose(file.path === open ? '' : file.path)}
      conversation={conversation} range={range} address={address} two={false} commented={uncommented}/>)}</div>}</>
}
