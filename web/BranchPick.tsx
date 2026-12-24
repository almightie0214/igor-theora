import { useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { errorText, request } from './api'
import './commit.css'
import type { AtWork, ProjectGit } from './comparison'
import { Icon } from './icons'
import { SearchList, type Found } from './SearchList'
import { oneLine } from './Secret'
import { say } from './text'
import { toast } from './Toast'
import { useRead } from './useRead'

/** The branch a project is on, or the commit when it is on none. Pressed, it offers the others and a new one. */
export function BranchPick({repo, branch: at, detached, className = ''}: {repo: string; branch: string; detached?: boolean; className?: string}) {
  const [open, setOpen] = useState(false), label = say('브랜치 고르기'), branch = detached ? say('브랜치 아님 · {id}', {id: at}) : at
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop branches" content={open && <Branches repo={repo} label={label} close={() => setOpen(false)}/>}>
    {trigger => <button type="button" className={'branch ' + className} aria-label={label + ': ' + branch} title={branch} {...trigger}><Icon name="branch"/><span className="ell">{branch}</span></button>}
  </Popover>
}

function Branches({repo, label, close}: {repo: string; label: string; close: () => void}) {
  const read = useRead<ProjectGit>('/api/projects/git?' + new URLSearchParams({repo}), 0), git = read?.data
  const [query, setQuery] = useState(''), [met, setMet] = useState<AtWork[]>(), [failed, setError] = useState(''), [going, setGoing] = useState(false), error = failed || read?.error
  const busy = met ?? git?.busy ?? [], words = query.trim()
  async function change(name: string, create = false) {
    if (going) return
    setGoing(true)
    setError('')
    try {
      const {busy} = await request<{busy: AtWork[] | null}>('/api/projects/branch', {repo, name, create})
      if (busy?.length) return setMet(busy)
      close()
      toast(create ? say('새 브랜치를 만들었습니다 · {name}', {name}) : say('브랜치를 바꿨습니다 · {name}', {name}))
    } catch (e) { setError(errorText(e)) }
    finally { setGoing(false) }
  }
  if (busy.length) return <div className="at-work" role="status"><b>{say('지금은 브랜치를 바꾸지 않습니다')}</b><p>{say('같은 폴더에서 일하는 중입니다. 바꾸면 그 파일이 통째로 달라집니다.')}</p>
    <ul>{busy.map(({id, title}) => <li key={id}>{oneLine(title)}</li>)}</ul></div>
  const {branches = [], remotes = [], branch = ''} = git ?? {}
  // One of a remote that is here too is reached by its name here.
  const others = remotes.filter(name => !branches.includes(name.slice(name.indexOf('/') + 1)))
  const rows: Found[] = [...branches, ...others].filter(name => name.toLowerCase().includes(words.toLowerCase())).slice(0, 200).map(name => ({
    id: name, name, icon: 'branch', on: name === branch, side: others.includes(name) && say('원격'), run: () => name === branch ? close() : void change(name)}))
  if (words && git && !branches.includes(words)) rows.push({id: 'new ', name: say('새 브랜치 {name}', {name: words}), icon: 'plus', run: () => void change(words, true)})
  return <>
    <SearchList label={label} placeholder={say('브랜치 찾기나 새 이름')} query={query} setQuery={value => { setError(''); setQuery(value) }} rows={rows} none={git ? undefined : error ? '' : say('불러오는 중…')}/>
    {error && <pre className="hook" role="alert">{error}</pre>}
  </>
}
