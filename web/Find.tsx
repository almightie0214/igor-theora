import { useMemo } from 'react'
import { CommandPalette, CommandPaletteInput } from '@astryxdesign/core/CommandPalette'
import { createStaticSource } from '@astryxdesign/core/Typeahead'
import type { Conversation } from './conversation'
import { conversationPath, isStopped, taskPath, type Task } from './api'

export default function Find({tasks, conversations, current, close, navigate}: {
  conversations: Conversation[]; tasks: Task[]; current: string; close: () => void; navigate: (path: string) => void
}) {
  const stopped = tasks.filter(isStopped)
  const next = stopped[(stopped.findIndex(t => t.id === current) + 1) % stopped.length]
  const source = useMemo(() => createStaticSource([
    {id: '/', label: '새 대화', kind: '화면'},
    ...conversations.map(c => ({id:conversationPath(c.id),label:c.title || c.id,kind:c.archived ? '대화 · 보관됨' : '대화'})),
    {id: '/inbox', label: '받은편지함', kind: '화면'},
    ...(next ? [{id: 'next', label: '다음 멈춘 Task로', kind: '동작'}] : []),
    ...tasks.map(t => ({id: taskPath(t.id,t.origin_conversation), label: t.id + ' ' + t.title, kind: t.archived ? 'Task · 보관됨' : 'Task'})),
  ]), [tasks, conversations, next])
  return <CommandPalette isOpen label="찾기" value="" searchSource={source}
    onOpenChange={open => { if (!open) close() }}
    onValueChange={id => { close(); navigate(id === 'next' && next ? taskPath(next.id,next.origin_conversation) : id) }}
    input={<CommandPaletteInput label="찾기" placeholder="대화 제목, Task 번호·제목, 화면, 동작 찾기" />}
    renderItem={item => <span className="find-item"><span>{item.label}</span><span className="dim">{item.kind}</span></span>} emptySearchText="맞는 것이 없습니다" />
}
