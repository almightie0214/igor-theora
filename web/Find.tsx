import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { act, actionName, actions, available, keyOf, Keys, offered } from './actions'
import { conversationPath, projectName, taskPath, type Project, type Task } from './api'
import type { Conversation } from './conversation'
import { useNow } from './Quota'
import { relative } from './detail'
import { usePreferences } from './preferences'
import { sections } from './route'
import { SearchList, type Found } from './SearchList'
import { say } from './text'
import { useFiles } from './useFiles'

export type FindKind = 'all' | 'chats' | 'tasks' | 'files' | 'actions'

const has = (words: string, query: string) => words.toLowerCase().includes(query)

export default function Find({start, tasks, conversations, projects, repo, openFile, close, navigate}: {
  start: FindKind; conversations: Conversation[]; tasks: Task[]; projects: Project[]
  /** The open conversation's folder. Without a conversation there is no panel to open a file in. */
  repo: string; openFile: (path: string) => void; close: () => void; navigate: (path: string) => void
}) {
  const {save} = usePreferences()
  const now = useNow()
  const [kind, setKind] = useState(start)
  const [typed, setTyped] = useState('')
  // The window stays when another find key is pressed over it.
  const [from, setFrom] = useState(start)
  if (from !== start) {setFrom(start); setKind(start); setTyped('')}
  const query = typed.trim().toLowerCase()
  const wanted = (k: FindKind) => kind === k || kind === 'all'
  const files = useFiles(repo && wanted('files') && (query || kind === 'files') ? repo : '', query)
  // What is found under all kinds together shows the first few of each.
  const few = <T,>(list: T[]) => kind === 'all' ? list.slice(0, 4) : list
  const rows: Found[] = []
  if (wanted('chats')) rows.push(...few(conversations.filter(c => has(c.title || c.id, query) && (query || !c.archived))).map((c): Found => ({
    id: c.id, icon: 'comment', name: c.title || c.id, detail: projectName(projects, c.playground ? '' : c.repo),
    side: c.archived ? say('보관됨') : relative(c.active_at, now), run: () => navigate(conversationPath(c.id))})))
  if (query && kind === 'all' || kind === 'tasks') rows.push(...few(tasks.filter(t => has(t.id + ' ' + t.title, query))).map((t): Found => ({
    id: t.id, icon: 'later', name: t.id + ' ' + t.title, detail: projectName(projects, t.repo),
    side: t.archived ? say('보관됨') : relative(t.ended_at || t.last_event_at || t.registered_at, now), run: () => navigate(taskPath(t.id, t.origin_conversation))})))
  rows.push(...few((files?.data?.files || []).filter(f => !f.dir)).map((f): Found => ({
    id: 'file:' + f.path, icon: 'file', name: f.path.split('/').pop()!, detail: f.path, run: () => openFile(f.path)})))
  if (wanted('actions')) {
    rows.push(...available().filter(id => id !== 'find').map((id): Found => ({
      id: 'act:' + id, icon: actions[id].icon || 'arrow', name: actionName(actions[id]), side: actions[id].key && <Keys of={actions[id].key!}/>, run: () => act(id)})).filter(r => has(r.name, query)))
    // Every value of a setting would bury the acts themselves, so these come by name.
    if (query) rows.push(...[
      ...Object.entries(sections).map(([id, name]): Found => ({id: 'set:' + id, icon: 'gear', name: say('설정 · {name}', {name}), run: () => navigate('/settings/' + id)})),
      ...([['system', say('시스템')], ['light', say('라이트')], ['dark', say('다크')]] as const).map(([theme, name]): Found =>
        ({id: 'theme:' + theme, icon: 'eye', name: say('화면 모드: {name}', {name}), run: () => void save({theme})})),
      ...offered(),
    ].filter(r => has(r.name, query)))
  }
  const kinds: [FindKind, string][] = [['all', say('전체')], ['chats', say('대화')], ...tasks.length ? [['tasks', 'Task'] as [FindKind, string]] : [],
    ...repo ? [['files', say('파일#여럿')] as [FindKind, string]] : [], ['actions', say('동작')]]
  function type(value: string) {
    const command = value.startsWith('>')
    if (command) setKind('actions')
    setTyped(command ? value.slice(1) : value)
  }
  // The window goes first, so what is chosen can take the focus.
  return <Dialog isOpen className="find-win" aria-label={say('찾기')} onOpenChange={open => {if (!open) close()}}>
    <SearchList label={say('찾기')} placeholder={say('대화, 파일, 동작 찾기')} query={typed} setQuery={type} rows={rows.map(r => ({...r, run: () => {close(); requestAnimationFrame(r.run)}}))}>
      <div className="find-kinds" role="group" aria-label={say('찾을 것')} onMouseDown={e => e.preventDefault()}>
        {kinds.map(([id, name]) => <button key={id} aria-pressed={id === kind} onClick={() => setKind(id)}>{name}</button>)}
        <span className="gap"/><button onClick={() => act('project')}>{say('프로젝트')} <kbd>{keyOf('project')}</kbd></button></div>
    </SearchList>
    {files?.error && <p className="pick-none" role="alert">{files.error}</p>}
  </Dialog>
}
