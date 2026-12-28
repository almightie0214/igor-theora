import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request, type Project } from './api'
import { Branch, useBranches } from './Branch'
import { send, useDesktop } from './Desktop'
import { FolderPick } from './FolderPick'
import { Icon, IconButton } from './icons'
import { usePreferences } from './preferences'
import { SearchList, type Found } from './SearchList'
import { say } from './text'

/** Finds a project by its name or path, opens a folder that is not one yet, or takes the row that stands for none. */
export default function Projects({projects, chosen, none, pick, close}: {
  projects: Project[]; chosen: string; none: {name: string; detail?: string; icon: Found['icon']}; pick: (repo: string) => void; close: () => void
}) {
  const app = useDesktop()
  const {favorites, save} = usePreferences()
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const [browsing, setBrowsing] = useState(false)
  const branches = useBranches(projects.map(p => p.repo))
  const asked = useRef<AbortController>(undefined)
  useEffect(() => () => asked.current?.abort(), [])
  /** Picks the project that a folder belongs to: one inside a repository is no project of its own. A path that was typed is
   * looked up first. Only the last one counts, and none once the window has closed. */
  async function pickFolder(path: string, typed = false) {
    asked.current?.abort()
    const {signal} = asked.current = new AbortController()
    setError('')
    try {
      if (typed) path = (await request<{path: string}>('/api/folders?path=' + encodeURIComponent(path), undefined, signal)).path
      const {project} = await request<{project: string}>('/api/projects/branch?repo=' + encodeURIComponent(path), undefined, signal)
      if (!signal.aborted) pick(project)
    } catch (e) { if (!signal.aborted) setError(errorText(e)) }
  }
  // The folder the person picks in the system's dialog arrives as an event of the window.
  useLayoutEffect(() => {
    const receive = (event: Event) => {
      const reply = (event as CustomEvent<{path: string; error?: string}>).detail
      if (reply.error) setError(reply.error)
      else if (reply.path) void pickFolder(reply.path)
    }
    window.addEventListener('theora-folder', receive)
    return () => window.removeEventListener('theora-folder', receive)
  }, [pick])
  // Explorer copies a path in quotes.
  const typed = query.trim().replace(/^"(.*)"$/, '$1'), words = typed.toLowerCase()
  function browse() {
    setError('')
    if (app) send('pick-folder ' + chosen)
    else setBrowsing(true)
  }
  function row({repo, name}: Project): Found {
    const {branch, error} = branches[repo] || {}, liked = favorites.includes(repo)
    return {id: repo, priv: true, icon: 'folder', name, on: repo === chosen, title: error, tall: true, run: () => pick(repo),
      detail: <>{repo}{branch ? <> · <Branch name={branch}/></> : error && ' · ' + error}</>,
      side: <span onClick={e => e.stopPropagation()}><IconButton name="star" label={liked ? say('{name} 즐겨찾기 빼기', {name}) : say('{name} 즐겨찾기', {name})} title={liked ? say('즐겨찾기 빼기') : say('즐겨찾기')}
        aria-pressed={liked} onClick={() => void save({favorites: liked ? favorites.filter(f => f !== repo) : [...favorites, repo]})}/></span>}
  }
  const liked = (p: Project) => Number(favorites.includes(p.repo))
  const rows: Found[] = [
    ...projects.filter(p => (p.name + '\n' + p.repo).toLowerCase().includes(words)).toSorted((a, b) => liked(b) - liked(a)).map(row),
    {id: 'browse', icon: 'plus', name: say('다른 폴더 열기…'), head: <hr/>, run: browse},
  ]
  if (!words) rows.unshift({id: '', ...none, detail: <span className="plain">{none.detail}</span>, tall: !!none.detail, on: !chosen, run: () => pick('')})
  // A path that is no project yet can be opened as it stands.
  else if (/^([a-z]:)?[\\/]/.test(words) && !projects.some(p => p.repo.toLowerCase() === words)) rows.unshift({id: 'path', icon: 'folder', name: say('{path} 열기', {path: typed}), run: () => void pickFolder(typed, true)})
  return <Dialog isOpen className="find-win" aria-label={say('프로젝트 고르기')} onOpenChange={open => {if (!open) close()}}>
    {browsing ? <><header className="search-line"><button type="button" className="ib" autoFocus aria-label={say('뒤로')} title={say('뒤로')} onClick={() => setBrowsing(false)}><Icon name="back"/></button><b>{say('다른 폴더 열기')}</b></header>
      <FolderPick repo={chosen || projects[0]?.repo || ''} pick={path => void pickFolder(path)}/></> :
      <SearchList label={say('프로젝트 찾기')} placeholder={say('프로젝트 이름이나 경로')} query={query} setQuery={value => {setError(''); setQuery(value)}} rows={rows}/>}
    {error && <p className="input-error" role="alert">{error}</p>}
  </Dialog>
}
