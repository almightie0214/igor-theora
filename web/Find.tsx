import { useMemo } from 'react'
import { CommandPalette, CommandPaletteInput } from '@astryxdesign/core/CommandPalette'
import { createStaticSource } from '@astryxdesign/core/Typeahead'
import type { Conversation } from './conversation'
import { conversationPath, isStopped, panelPath, taskPath, type Task } from './api'
import { sections } from './route'
import { usePreferences } from './preferences'
import type { PanelChoice } from './ViewPicker'
import { say } from './text'

export default function Find({tasks, conversations, current, close, navigate, conv, views, sideVisible, toggleSide, panelOpen, togglePanel}: {
  conv: string; views: PanelChoice[]; sideVisible: boolean; toggleSide: () => void
  panelOpen: boolean; togglePanel?: () => void
  conversations: Conversation[]; tasks: Task[]; current: string; close: () => void; navigate: (path: string) => void
}) {
  const {save} = usePreferences()
  const stopped = tasks.filter(isStopped)
  const next = stopped[(stopped.findIndex(t => t.id === current) + 1) % stopped.length]
  const canToggle = !!togglePanel
  const source = useMemo(() => createStaticSource([
    {id: '/', label: say('새 대화'), kind: say('화면')},
    ...conversations.map(c => ({id:conversationPath(c.id),label:c.title || c.id,kind:c.archived ? say('대화 · 보관됨') : say('대화')})),
    {id: '/inbox', label: say('받은편지함'), kind: say('화면')},
    ...(next ? [{id: 'next', label: say('다음 멈춘 Task로'), kind: say('동작')}] : []),
    ...tasks.map(t => ({id: taskPath(t.id,t.origin_conversation), label: t.id + ' ' + t.title, kind: t.archived ? say('Task · 보관됨') : 'Task'})),
    ...views.map(v => ({id: panelPath(conv, v.key), label: say('{name} 열기', {name: v.name}), kind: say('패널')})),
    {id: 'side', label: sideVisible ? say('옆 막대 접기') : say('옆 막대 열기'), kind: say('동작')},
    ...(canToggle ? [{id: 'panel', label: panelOpen ? say('패널 닫기') : say('패널 열기'), kind: say('동작')}] : []),
    {id: 'system', label: say('테마: 시스템'), kind: say('동작')},
    {id: 'light', label: say('테마: 밝게'), kind: say('동작')},
    {id: 'dark', label: say('테마: 어둡게'), kind: say('동작')},
    ...Object.entries(sections).map(([id, name]) => ({id: '/settings/' + id, label: say('설정 · {name}', {name}), kind: say('설정')})),
  ]), [tasks, conversations, next, conv, views, sideVisible, panelOpen, canToggle])
  function run(id: string) {
    close()
    if (id === 'side') toggleSide()
    else if (id === 'panel') togglePanel?.()
    else if (id === 'system' || id === 'light' || id === 'dark') void save({theme: id})
    else navigate(id === 'next' && next ? taskPath(next.id,next.origin_conversation) : id)
  }
  return <CommandPalette isOpen label={say('찾기')} value="" searchSource={source}
    onOpenChange={open => { if (!open) close() }}
    onValueChange={run}
    input={<CommandPaletteInput label={say('찾기')} placeholder={say('대화, Task, 패널, 동작, 설정 찾기')} />}
    renderItem={item => <span className="find-item"><span>{item.label}</span><span className="dim">{item.kind}</span></span>} emptySearchText={say('맞는 것이 없습니다')} />
}
