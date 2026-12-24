import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ChangeEvent, type KeyboardEvent, type SyntheticEvent } from 'react'
import { act, actionName, actions, available, keyNow, Keys, type ActionId } from './actions'
import { rangeName, type ProjectGit } from './comparison'
import type { Conversation, View } from './conversation'
import { Icon, type Shape } from './icons'
import type { SkillList } from './SkillSettings'
import { useRead } from './useRead'
import { useFiles } from './useFiles'
import { say } from './text'
import type { Skills } from './WordBox'

interface Option {
  icon: Shape; label: string; detail?: string; insert?: string; action?: ActionId; /** Another conversation, whose name is not for others who look at the screen. */ priv?: true
}
interface Props {
  text: string; setText: (value: string) => void; repo: string; conversations: Conversation[]
  view?: View
  /** A command for the shell names nothing of this. */
  command: boolean
}

/** What of the Git of a project can be named in a message. */
function inGit({branch, branches, commits, work}: ProjectGit, matches: (value: string) => boolean, needle: string): Option[] {
  const most = needle ? 6 : 3
  return [...matches(rangeName('work')) ? [{icon: 'changes' as const, label: rangeName('work'), detail: say('파일 {n}개', {n: work})}] : [],
    ...commits.filter(c => matches(c.title) || c.id.startsWith(needle)).slice(0, most).map(({id, title}): Option => ({icon: 'commit', label: title || id, detail: id, insert: say('커밋 {id}', {id}) + (title && '(' + title + ')')})),
    ...branches.filter(matches).slice(0, most).map((name): Option => ({icon: 'branch', label: name, detail: name === branch ? say('지금 브랜치') : say('브랜치'), insert: say('브랜치') + ' ' + name}))]
}

// What does something to the conversation comes right after the skills. The rest keep the order of the list of keys.
const first: ActionId[] = ['rewind', 'question', 'plan', 'carry', 'fresh', 'learn', 'skill']

export function useComposerMenu({text, setText, repo, conversations, view, command}: Props) {
  const id = useId()
  const field = useRef<HTMLTextAreaElement>(null)
  const chosen = useRef<{caret: number; action?: ActionId}>(undefined)
  const [end, setEnd] = useState(-1)
  const [selected, setSelected] = useState('')
  const match = end < 0 || command ? null : /(?:^|\s)(@\S*)$|(?:^|\n)(\/\S*)$/.exec(text.slice(0, end))
  const token = match?.[1] || match?.[2] || ''
  const query = token.slice(1)
  const reference = token.startsWith('@')
  // Lines may follow the name of a file: @web/Side.tsx:12-40.
  const [, name, lines = ''] = /^(.*?)(:[\d-]*)?$/.exec(query)!
  const files = useFiles(reference ? repo : '', name)
  const skills = useRead<SkillList>(/(^|\s)\//.test(text) ? '/api/skills' : '', 0)
  const named = useMemo<Skills>(() => new Map([
    ...skills?.data?.skills.filter(s => s.on && !s.error) || [],
    ...skills?.data?.plugins.flatMap(p => p.on ? p.skills?.map(s => ({...s, name:p.name + ':' + s.name})) || [] : []) || [],
  ].map(s => [s.name, s.description || ''])), [skills?.data])
  const git = useRead<ProjectGit>(reference && repo ? '/api/projects/git?' + new URLSearchParams({repo}) : '', 0)?.data
  const options: Option[] = []
  const needle = query.toLowerCase()
  const matches = (value: string) => value.toLowerCase().includes(needle)
  if (reference) {
    for (const file of files?.data?.files || []) options.push({icon: file.dir ? 'folder' : 'file', label: '@' + file.path + (file.dir ? '' : lines), detail: file.dir ? say('폴더') : say('파일')})
    let recent = 0
    for (const c of conversations) {
      if (c.archived || c.id === view?.id || !matches(c.title || c.id) && !matches(c.id)) continue
      options.push({icon:'comment', priv:true, label:'@' + (c.title || c.id), detail:say('대화#하나'), insert:'@'+say('대화#하나')+':'+c.id+'('+c.title+')'})
      if (++recent === 10) break
    }
    if (view && matches(say('터미널'))) options.push({icon:'term', label:say('@터미널')})
    if (git?.branch) options.push(...inGit(git, matches, needle))
  } else if (token) {
    for (const [name, about] of named) {
      if (matches(name) || matches(about)) options.push({icon:'book', label:'/' + name, detail:about})
    }
    // The person is in the message box already, and moves to another screen from outside it.
    const can = available()
    for (const id of [...first.filter(id => can.includes(id)), ...can.filter(id => !first.includes(id))]) {
      const action = actions[id], name = actionName(action)
      if (action.group !== 'move' && id !== 'box' && matches(name.replaceAll(' ', ''))) options.push({icon:action.icon || 'arrow', label:name, action:id})
    }
  }
  const key = (o: Option) => o.icon + ':' + (o.insert || o.label)
  const index = Math.max(0, options.findIndex(o => key(o) === selected))
  const active = options[index] && id + '-' + index
  useLayoutEffect(() => { if (active) document.getElementById(active)?.scrollIntoView({block:'nearest'}) }, [active, token])
  useLayoutEffect(() => {
    if (!chosen.current) return
    field.current?.focus()
    field.current?.setSelectionRange(chosen.current.caret, chosen.current.caret)
  }, [text])
  // Last, as it can take the focus somewhere else, and as the message box offers its own acts anew in each layout effect.
  useEffect(() => {
    const action = chosen.current?.action
    chosen.current = undefined
    if (action) act(action)
  }, [text])
  function track(e: SyntheticEvent<HTMLTextAreaElement>) {
    const input = e.currentTarget
    setEnd(input.selectionStart === input.selectionEnd ? input.selectionStart : -1)
    setSelected('')
  }
  function choose(option: Option) {
    const prefix = text.slice(0, end - token.length) + (option.action ? '' : (option.insert || option.label) + ' ')
    chosen.current = {caret: prefix.length, action: option.action}
    setEnd(-1)
    setText(prefix + text.slice(end))
  }
  function handleKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (!token || e.shiftKey || !['Escape','ArrowUp','ArrowDown','Enter','Tab'].includes(e.key)) return false
    if (!options.length && e.key !== 'Escape' && e.key !== 'Enter') return false
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'Escape') setEnd(-1)
    else if (options.length) {
      if (e.key === 'Enter' || e.key === 'Tab') choose(options[index])
      else setSelected(key(options[(index + (e.key === 'ArrowUp' ? -1 : 1) + options.length) % options.length]))
    }
    return true
  }
  const error = reference ? files?.error : skills?.error || skills?.data?.error
  const loading = reference ? !!repo && !files : !skills
  const list = token && <div className="composer-menu card" onMouseDown={e => e.preventDefault()}>
    <div role="listbox" id={id} aria-label={reference ? say('문맥 참조') : say('스킬 및 명령')}>
      {options.map((o,i) => <div role="option" key={key(o)} id={id + '-' + i} aria-selected={index === i} title={o.detail ? o.label + ' · ' + o.detail : o.label}
        onClick={() => choose(o)}><Icon name={o.icon}/><span className={o.priv && 'priv'}>{o.label}</span>{o.detail && <span className="dim">{o.detail}</span>}{o.action && keyNow(o.action) && <Keys of={keyNow(o.action)!}/>}</div>)}
    </div>
    {error ? <p role="alert">{error}</p> : loading ? <p role="status">{say('불러오는 중…')}</p> : !options.length && <p role="status">{say('맞는 항목이 없습니다')}</p>}
  </div>
  return {list, handleKey, skills: named, input: {
    ref: field, 'aria-controls': token ? id : undefined, 'aria-activedescendant': active, 'aria-autocomplete': 'list' as const,
    // React can report the same selection after a menu keydown. Only actual cursor moves restart completion.
    onSelect(e: SyntheticEvent<HTMLTextAreaElement>) {
      if (e.currentTarget.selectionStart !== end || e.currentTarget.selectionEnd !== end) track(e)
    },
    onBlur: () => setEnd(-1), onChange(e: ChangeEvent<HTMLTextAreaElement>) {setText(e.target.value); track(e)},
  }}
}
