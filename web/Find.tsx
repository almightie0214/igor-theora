import { useMemo } from 'react'
import { CommandPalette, CommandPaletteInput } from '@astryxdesign/core/CommandPalette'
import { createStaticSource } from '@astryxdesign/core/Typeahead'
import type { Conversation } from './conversation'
import { conversationPath, isStopped, panelPath, taskPath, type Task } from './api'
import { sections } from './route'
import type { Mode } from './theme'
import type { PanelChoice } from './ViewPicker'

export default function Find({tasks, conversations, current, close, navigate, conv, views, sideVisible, toggleSide, panelOpen, togglePanel, changeTheme}: {
  conv: string; views: PanelChoice[]; sideVisible: boolean; toggleSide: () => void
  panelOpen: boolean; togglePanel?: () => void; changeTheme: (mode: Mode) => void
  conversations: Conversation[]; tasks: Task[]; current: string; close: () => void; navigate: (path: string) => void
}) {
  const stopped = tasks.filter(isStopped)
  const next = stopped[(stopped.findIndex(t => t.id === current) + 1) % stopped.length]
  const canToggle = !!togglePanel
  const source = useMemo(() => createStaticSource([
    {id: '/', label: '새 대화', kind: '화면'},
    ...conversations.map(c => ({id:conversationPath(c.id),label:c.title || c.id,kind:c.archived ? '대화 · 보관됨' : '대화'})),
    {id: '/inbox', label: '받은편지함', kind: '화면'},
    ...(next ? [{id: 'next', label: '다음 멈춘 Task로', kind: '동작'}] : []),
    ...tasks.map(t => ({id: taskPath(t.id,t.origin_conversation), label: t.id + ' ' + t.title, kind: t.archived ? 'Task · 보관됨' : 'Task'})),
    ...views.map(v => ({id: panelPath(conv, v.key), label: v.name + ' 열기', kind: '패널'})),
    {id: 'side', label: sideVisible ? '옆 막대 접기' : '옆 막대 열기', kind: '동작'},
    ...(canToggle ? [{id: 'panel', label: panelOpen ? '패널 닫기' : '패널 열기', kind: '동작'}] : []),
    {id: 'system', label: '테마: 시스템', kind: '동작'},
    {id: 'light', label: '테마: 밝게', kind: '동작'},
    {id: 'dark', label: '테마: 어둡게', kind: '동작'},
    ...Object.entries(sections).map(([id, name]) => ({id: '/settings/' + id, label: '설정 · ' + name, kind: '설정'})),
  ]), [tasks, conversations, next, conv, views, sideVisible, panelOpen, canToggle])
  function run(id: string) {
    close()
    if (id === 'side') toggleSide()
    else if (id === 'panel') togglePanel?.()
    else if (id === 'system' || id === 'light' || id === 'dark') changeTheme(id)
    else navigate(id === 'next' && next ? taskPath(next.id,next.origin_conversation) : id)
  }
  return <CommandPalette isOpen label="찾기" value="" searchSource={source}
    onOpenChange={open => { if (!open) close() }}
    onValueChange={run}
    input={<CommandPaletteInput label="찾기" placeholder="대화, Task, 패널, 동작, 설정 찾기" />}
    renderItem={item => <span className="find-item"><span>{item.label}</span><span className="dim">{item.kind}</span></span>} emptySearchText="맞는 것이 없습니다" />
}
