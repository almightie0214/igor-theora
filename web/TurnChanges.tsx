import { conversationEndpoint } from './api'
import { totals } from './Changes'
import { changesPath, type ChangedFile } from './comparison'
import { Icon } from './icons'
import { useRead } from './useRead'
import { say, sayWith } from './text'

export function TurnChanges({conversation, seq, version, navigate, back, pull}: {
  conversation: string; seq: number; version: string; navigate: (path: string) => void; /** Puts the files back as they were before the turn. */ back: () => void
  /** Brings what the worktree holds into the project's folder. */ pull?: () => void
}) {
  const range = 'turn:' + seq
  const read = useRead<{files: ChangedFile[]}>(conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range}), version)
  const files = read?.data?.files
  const open = (path = '') => navigate(changesPath(conversation, range, {path}))
  if (!files?.length && !read?.error) return null
  return <div className="turn-changes card">
    <button className="turn-summary" onClick={() => open()}>
      <Icon name="changes"/>{files?.length ? <>{sayWith('변경 {totals}', {totals: totals(files)})}</> : say('변경 보기')}<Icon name="chev"/>
    </button>
    {files?.slice(0,3).map(({path}) => <button className="turn-path" key={path} title={path} onClick={() => open(path)}>{path}</button>)}
    {!!files?.length && <span className="turn-acts"><button type="button" className="turn-back" onClick={back}><Icon name="undo"/>{say('이 턴 전으로 되돌리기')}</button>
      {pull && <button type="button" className="turn-back" title={say('프로젝트 폴더로 가져오기')} onClick={pull}><Icon name="arrow"/>{say('가져오기#사본')}</button>}</span>}
    {read?.error && <small className="dim" title={read.error}>{say('요약을 읽지 못했습니다 · {error}', {error: read.error})}</small>}
  </div>
}
