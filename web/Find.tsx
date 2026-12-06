import { useMemo } from 'react'
import { CommandPalette, CommandPaletteInput } from '@astryxdesign/core/CommandPalette'
import { createStaticSource } from '@astryxdesign/core/Typeahead'
import { isStopped, taskPath, type Task } from './api'

export default function Find({tasks, current, close, navigate}: {
  tasks: Task[]; current: string; close: () => void; navigate: (path: string) => void
}) {
  const stopped = tasks.filter(isStopped)
  const next = stopped[(stopped.findIndex(t => t.id === current) + 1) % stopped.length]
  const source = useMemo(() => createStaticSource([
    {id: '/inbox', label: '받은편지함'},
    ...(next ? [{id: 'next', label: '다음 멈춘 Task로'}] : []),
    ...tasks.map(t => ({id: taskPath(t.id), label: t.id + ' ' + t.title})),
  ]), [tasks, next])
  return <CommandPalette isOpen label="찾기" value="" searchSource={source}
    onOpenChange={open => { if (!open) close() }}
    onValueChange={id => { close(); navigate(id === 'next' && next ? taskPath(next.id) : id) }}
    input={<CommandPaletteInput label="찾기" placeholder="Task 번호·제목, 화면, 동작 찾기" />}
    renderItem={item => <span>{item.label}</span>} emptySearchText="맞는 것이 없습니다" />
}
