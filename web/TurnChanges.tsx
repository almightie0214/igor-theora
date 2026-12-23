import { conversationEndpoint, panelPath } from './api'
import { totals } from './Changes'
import type { ChangedFile } from './comparison'
import { Icon } from './icons'
import { useRead } from './useRead'
import { say, sayWith } from './text'

export function TurnChanges({conversation, seq, version, navigate}: {
  conversation: string; seq: number; version: string; navigate: (path: string) => void
}) {
  const range = 'turn:' + seq
  const read = useRead<{files: ChangedFile[]}>(conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range}), version)
  const files = read?.data?.files
  const open = (path = '') => navigate(panelPath(conversation, 'changes', {range, path}))
  if (!files?.length && !read?.error) return null
  return <div className="turn-changes card">
    <button className="turn-summary" onClick={() => open()}>
      <Icon name="changes"/>{files?.length ? <>{sayWith('변경 {totals}', {totals: totals(files)})}</> : say('변경 보기')}<Icon name="chev"/>
    </button>
    {files?.slice(0,3).map(({path}) => <button className="turn-path" key={path} title={path} onClick={() => open(path)}>{path}</button>)}
    {read?.error && <small className="dim" title={read.error}>{say('요약을 읽지 못했습니다 · {error}', {error: read.error})}</small>}
  </div>
}
