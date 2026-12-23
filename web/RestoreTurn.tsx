import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { Modal } from './Modal'
import { say } from './text'

export function RestoreTurn({conversation,seq,files,refresh}: {conversation:string; seq:number; files?:boolean; refresh:()=>void}) {
  const [open,setOpen] = useState(false)
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  function close() { if (!busy) {setOpen(false); setError('')} }
  async function restore() {
    setBusy(true); setError('')
    try {
      await request(conversationEndpoint(conversation)+'/turns/'+seq+'/restore',{})
      setOpen(false); refresh()
    } catch (err) {setError(errorText(err))}
    finally {setBusy(false)}
  }
  return <div><button className="turn-restore" onClick={()=>setOpen(true)}>{say('이 턴 전으로 되돌리기')}</button>
    {open && <Modal title={say('이 턴 전으로 되돌리기')} close={close}>
      <p>{files
        ? say('이 대화의 실행을 멈추고 이번 턴에 쓰기·편집 도구가 고친 파일을 되돌립니다. 셸이 바꾼 파일은 별도로 되돌려야 합니다.')
        : say('이 대화의 실행을 멈추고 저장소 파일과 Git 브랜치를 이 턴 시작 전 상태로 되돌립니다. 저장소 밖 변경은 별도로 되돌려야 합니다.')}</p>
      {error && <p role="alert">{error}</p>}
      <div className="modal-actions"><button className="btn" disabled={busy} onClick={close}>{say('취소')}</button>
        <button className="btn" disabled={busy} onClick={restore}>{busy ? say('되돌리는 중') : say('되돌리기')}</button></div>
    </Modal>}</div>
}

