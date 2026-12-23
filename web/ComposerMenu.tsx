import { useEffect, useId, useLayoutEffect, useRef, useState, type ChangeEvent, type KeyboardEvent, type SyntheticEvent } from 'react'
import { panelPath } from './api'
import type { Conversation, View } from './conversation'
import { Icon } from './icons'
import type { SkillList } from './SkillSettings'
import { useRead } from './useRead'
import type { PanelChoice } from './ViewPicker'
import { say } from './text'

interface Option {
  icon: Parameters<typeof Icon>[0]['name']; label: string; detail?: string; insert?: string; panel?: string
}
interface Props {
  text: string; setText: (value: string) => void; repo: string; conversations: Conversation[]
  view?: View; views: PanelChoice[]; navigate: (path: string) => void
}

// Clear the read path immediately on a keystroke so useRead aborts the old request before the debounce.
function useFiles(path: string) {
  const [ready, setReady] = useState('')
  useEffect(() => {
    setReady('')
    if (!path) return
    const timer = setTimeout(() => setReady(path), 120)
    return () => clearTimeout(timer)
  }, [path])
  return useRead<{files: {path: string; dir?: boolean}[]}>(ready === path ? path : '', 0)
}

export function useComposerMenu({text, setText, repo, conversations, view, views, navigate}: Props) {
  const id = useId()
  const field = useRef<HTMLTextAreaElement>(null)
  const caret = useRef<number | null>(null)
  const [end, setEnd] = useState(-1)
  const [selected, setSelected] = useState('')
  const match = end < 0 ? null : /(?:^|\s)(@\S*)$|(?:^|\n)(\/\S*)$/.exec(text.slice(0, end))
  const token = match?.[1] || match?.[2] || ''
  const query = token.slice(1)
  const reference = token.startsWith('@')
  const path = reference && repo ? '/api/projects/files?repo=' + encodeURIComponent(repo) + '&q=' + encodeURIComponent(query) : ''
  const files = useFiles(path)
  const skills = useRead<SkillList>(token.startsWith('/') ? '/api/skills' : '', 0)
  const options: Option[] = []
  const needle = query.toLowerCase()
  const matches = (value: string) => value.toLowerCase().includes(needle)
  if (reference) {
    for (const file of files?.data?.files || []) options.push({icon: file.dir ? 'folder' : 'file', label: '@' + file.path, detail: file.dir ? say('폴더') : say('파일')})
    let recent = 0
    for (const c of conversations) {
      if (c.archived || c.id === view?.id || !matches(c.title || c.id) && !matches(c.id)) continue
      options.push({icon:'comment', label:'@' + (c.title || c.id), detail:say('대화'), insert:'@'+say('대화')+':'+c.id+'('+c.title+')'})
      if (++recent === 10) break
    }
    if (view && matches(say('터미널'))) options.push({icon:'term', label:say('@터미널')})
  } else if (token) {
    const data = skills?.data
    const standalone = data?.skills.filter(s => s.on && !s.error) || []
    const bundled = data?.plugins.flatMap(p => p.on ? p.skills?.map(s => ({...s, name:p.name + ':' + s.name})) || [] : []) || []
    for (const skill of [...standalone, ...bundled]) {
      if (matches(skill.name) || matches(skill.description || '')) options.push({icon:'book', label:'/' + skill.name, detail:skill.description})
    }
    if (view) for (const v of views) {
      const name = v.name.replaceAll(' ', '')
      if (matches(name)) options.push({icon:'panel', label:'/' + name, detail:say('패널 열기'), panel:v.key})
    }
  }
  const key = (o: Option) => o.icon + ':' + (o.insert || o.label)
  const index = Math.max(0, options.findIndex(o => key(o) === selected))
  const active = options[index] && id + '-' + index
  useLayoutEffect(() => { if (active) document.getElementById(active)?.scrollIntoView({block:'nearest'}) }, [active, token])
  useLayoutEffect(() => {
    if (caret.current === null) return
    field.current?.focus()
    field.current?.setSelectionRange(caret.current, caret.current)
    caret.current = null
  }, [text])
  function track(e: SyntheticEvent<HTMLTextAreaElement>) {
    const input = e.currentTarget
    setEnd(input.selectionStart === input.selectionEnd ? input.selectionStart : -1)
    setSelected('')
  }
  function choose(option: Option) {
    const prefix = text.slice(0, end - token.length) + (option.panel ? '' : (option.insert || option.label) + ' ')
    caret.current = prefix.length
    setEnd(-1)
    setText(prefix + text.slice(end))
    if (option.panel && view) navigate(panelPath(view.id, option.panel))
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
  const loading = reference ? !!path && !files : !skills
  const list = token && <div className="composer-menu card" onMouseDown={e => e.preventDefault()}>
    <div role="listbox" id={id} aria-label={reference ? say('문맥 참조') : say('스킬 및 명령')}>
      {options.map((o,i) => <div role="option" key={key(o)} id={id + '-' + i} aria-selected={index === i} title={o.detail ? o.label + ' · ' + o.detail : o.label}
        onClick={() => choose(o)}><Icon name={o.icon}/><span>{o.label}</span>{o.detail && <span className="dim">{o.detail}</span>}</div>)}
    </div>
    {error ? <p role="alert">{error}</p> : loading ? <p role="status">{say('불러오는 중…')}</p> : !options.length && <p role="status">{say('맞는 항목이 없습니다')}</p>}
  </div>
  return {list, handleKey, input: {
    ref: field, 'aria-controls': token ? id : undefined, 'aria-activedescendant': active, 'aria-autocomplete': 'list' as const,
    // React can report the same selection after a menu keydown. Only actual cursor moves restart completion.
    onSelect(e: SyntheticEvent<HTMLTextAreaElement>) {
      if (e.currentTarget.selectionStart !== end || e.currentTarget.selectionEnd !== end) track(e)
    },
    onBlur: () => setEnd(-1), onChange(e: ChangeEvent<HTMLTextAreaElement>) {setText(e.target.value); track(e)},
  }}
}
