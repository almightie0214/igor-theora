import { useContext, useEffect, useRef, useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { conversationPath, errorText, request } from './api'
import './commit.css'
import type { AtWork, ProjectGit, Refusal } from './comparison'
import { base } from './files'
import { Icon } from './icons'
import { hidden } from './look'
import { Leads } from './open'
import { useFilesChanged } from './projectEvents'
import { Refused } from './Refused'
import { SearchList, type Found } from './SearchList'
import { oneLine } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

/** The branch a project is on, or the commit when it is on none. Pressed, it offers the others and a new one. With a name of
 * its own it is a button that only offers them. */
export function BranchPick({repo, branch: at, detached, name, className = ''}: {repo: string; branch: string; detached?: boolean; name?: string; className?: string}) {
  const [open, setOpen] = useState(false), label = say('브랜치 고르기'), branch = detached ? say('브랜치 아님 · {id}', {id: at}) : at
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop branches" content={open && <Branches repo={repo} label={label} close={() => setOpen(false)}/>}>
    {trigger => name ? <button type="button" className={className} {...trigger}>{name}</button> : <button type="button" className={'branch ' + className} aria-label={label + ': ' + branch} title={branch} {...trigger}><Icon name="branch"/><span className="ell">{branch}</span></button>}
  </Popover>
}

/** The branches by what is typed. One of a remote that is here too is reached by its name here. */
export function branchRows({branches, remotes}: ProjectGit, words: string, of: (name: string) => Pick<Found, 'run'> & Partial<Found>): Found[] {
  const others = remotes.filter(name => !branches.includes(name.slice(name.indexOf('/') + 1)))
  return [...branches, ...others].filter(name => name.toLowerCase().includes(words.toLowerCase())).slice(0, 200).map(name => ({id: name, name, icon: 'branch', side: others.includes(name) && say('원격'), ...of(name)}))
}

export function Branches({repo, label, close}: {repo: string; label: string; close: () => void}) {
  const [gone, setGone] = useState(0)
  const read = useRead<ProjectGit>('/api/projects/git?' + new URLSearchParams({repo}), gone + useFilesChanged(repo)), git = read?.data
  const [query, setQuery] = useState(''), [met, setMet] = useState<AtWork[]>(), [failed, setError] = useState(''), [going, setGoing] = useState(false), error = failed || read?.error
  const {go} = useContext(Leads)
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
  async function drop(name: string) {
    setError('')
    try {
      const {commit} = await request<{commit: string}>('/api/projects/branch/delete', {repo, name})
      toast(say('브랜치를 지웠습니다 · {name} ({id})', {name, id: commit.slice(0, 7)}))
      setGone(gone + 1)
    } catch (e) { setError(errorText(e)) }
  }
  const now = git?.branch ?? '', there = !!now && git!.remotes.includes('origin/' + now) && git!.origin
  if (busy.length) return <div className="at-work" role="status"><b>{say('지금은 브랜치를 바꾸지 않습니다')}</b><p>{say('같은 폴더에서 일하는 중입니다. 바꾸면 그 파일이 통째로 달라집니다.')}</p>
    <ul>{busy.map(({id, title}) => <li key={id}>{oneLine(title)}</li>)}</ul></div>
  const rows = git ? branchRows(git, words, name => {
    // Git lets only one folder be on a branch.
    const held = git.elsewhere?.find(e => e.branch === name)
    if (held?.id) return {tall: true, detail: say('{name}의 작업 사본에서 쓰는 중 · 그 대화로 가기', {name: hidden(oneLine(held.title))}), run: () => { close(); go(conversationPath(held.id), false) }}
    if (held) return {tall: true, detail: say('다른 작업 폴더에서 쓰는 중'), title: held.folder, side: hidden(base(held.folder)), off: say('다른 작업 폴더에서 쓰는 중') + ' · ' + held.folder, run: () => {}}
    const cleared = git.cleared?.some(c => c.branch === name), here = git.branches.includes(name)
    return {on: name === git.branch, detail: cleared && say('치운 작업 사본'), run: () => name === git.branch ? close() : void change(name),
      also: here && name !== git.branch && name !== git.base ? {icon: 'trash', name: say('브랜치 지우기') + ': ' + name, run: () => void drop(name)} : undefined}
  }) : []
  if (words && git && !git.branches.includes(words)) rows.push({id: 'new ', name: say('새 브랜치 {name}', {name: words}), icon: 'plus', run: () => void change(words, true)})
  return <>
    <SearchList label={label} placeholder={say('브랜치 찾기나 새 이름')} query={query} setQuery={value => { setError(''); setQuery(value) }} rows={rows} none={git ? undefined : error ? '' : say('불러오는 중…')}/>
    {error && <pre className="hook" role="alert">{error}</pre>}
    {there && <Receive repo={repo} place={there} branch={now} busy={setMet} close={close}/>}
  </>
}

/** Moves the branch in use forward to where it is at the remote. Why it could not is told in the same window, or in the corner
 * once that is closed. */
function Receive({repo, place, branch, busy, close}: {repo: string; place: string; branch: string; busy: (by: AtWork[]) => void; close: () => void}) {
  const [going, setGoing] = useState(false), [refused, setRefused] = useState<Refusal>(), here = useRef(true), otherwise = say('받지 못했습니다.')
  useEffect(() => { here.current = true; return () => { here.current = false } }, [])
  async function receive() {
    setGoing(true)
    try {
      const end = await request<{count: number; busy?: AtWork[]; refused?: Refusal}>('/api/projects/receive', {repo, place, branch})
      if (end.busy?.length) return busy(end.busy)
      if (end.refused) return here.current ? setRefused(end.refused) : toastFailure(say('원격에서 받지 못했습니다 · {name}', {name: hidden(branch)}))
      if (here.current) close()
      toast(end.count ? say('커밋 {n}개를 받았습니다', {n: end.count}) : say('받을 새 커밋이 없습니다'))
    } catch (e) { toastFailure(e) }
    finally { setGoing(false) }
  }
  if (refused) return <Refused of={refused} branch={branch} command="git fetch origin" otherwise={otherwise} close={close}/>
  return <div className="pick-foot"><button type="button" className="pick-row" disabled={going} onClick={() => void receive()}><Icon name="down"/><span className="ell">{going ? say('원격에서 받는 중…') : say('원격에서 받기')}</span><small className="priv">{hidden(place)}</small></button></div>
}
