import { useState } from 'react'
import { conversationEndpoint, request } from './api'
import { bringBack } from './discard'
import { Changing, GoingBack } from './GoingBack'
import { say } from './text'
import { toast } from './Toast'

/** Takes the files back to where they were before a turn, once the person has seen what that changes.
 * `files` is a project without Git, of which only what the edit tools wrote is kept. */
export function RestoreTurn({conversation, seq, files, refresh}: {conversation: string; seq: number; files?: boolean; refresh: () => void}) {
  const [open, setOpen] = useState(false)
  async function restore() {
    const {undo} = await request<{undo: number}>(conversationEndpoint(conversation) + '/turns/' + seq + '/restore', {})
    toast(say('파일을 되돌렸습니다'), () => bringBack(conversation, {n: undo, turn: seq}))
    refresh()
  }
  return <div><button className="turn-restore" onClick={() => setOpen(true)}>{say('이 턴 전으로 되돌리기')}</button>
    {open && <GoingBack title={say('이 턴 전으로 되돌리기')} action={say('되돌리기')} close={() => setOpen(false)} run={restore}>
      <p>{files
        ? say('쓰기·편집 도구가 고친 파일을 턴 {t} 시작 전으로 되돌립니다. 이 대화의 실행은 멈춥니다. 셸이 바꾼 파일은 그대로 남습니다.', {t: seq})
        : say('저장소 파일과 Git 브랜치를 턴 {t} 시작 전으로 되돌립니다. 이 대화의 실행은 멈춥니다. 저장소 밖에서 바뀐 것은 그대로 남습니다.', {t: seq})} {say('지금 파일은 ‘되돌린 것’에 남습니다.')}</p>
      <Changing conversation={conversation} range={'since:' + seq}/>
    </GoingBack>}</div>
}
