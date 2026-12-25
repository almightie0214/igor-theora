import { useEffect, useRef, useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { request } from './api'
import { BranchPick } from './BranchPick'
import './commit.css'
import type { Outgoing } from './comparison'
import { IconButton } from './icons'
import { hidden } from './look'
import { useGitLine } from './projectEvents'
import { Refused, Titles, type Elsewhere } from './Refused'
import { hideSecrets } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

const sentOff = (name: string) => toast(say('올렸습니다 · {name}', {name}))

/** Sends the commits that the screen shows, and tells whether they went. Why they did not is told where they are shown, and only
 * that they did not once the person has left there. */
export function useSend(repo: string, done = sentOff) {
  const [sending, setSending] = useState(false), here = useRef(true)
  useEffect(() => { here.current = true; return () => { here.current = false } }, [])
  return {sending, send: async ({place, branch, commit}: Outgoing) => {
    setSending(true)
    try {
      const {sent, stopped} = await request<{sent?: boolean; stopped?: boolean}>('/api/projects/push', {repo, place, branch, commit}), name = hidden(branch)
      if (sent) { done(name); return true }
      if (stopped) toast(say('올리기를 멈췄습니다'))
      else if (!here.current) toastFailure(say('올리지 못했습니다 · {name}', {name}))
    } catch (e) { toastFailure(e) }
    finally { setSending(false) }
    return false
  }}
}
/** Ends a push, or takes away why the last one did not go through. */
export const stopPush = (repo: string) => request('/api/projects/push/stop', {repo}).catch(toastFailure)

export const pushName = ({count, new: fresh}: Outgoing) => fresh ? say('새 브랜치로 올리기({n}개)', {n: count}) : say('올리기({n}개)', {n: count})
export const pushPlace = ({place, branch}: Outgoing) => hidden(place + ' · ' + branch)

/** Beside changes that are not committed: how many commits only this computer has. Pressed, it shows them and sends them. */
export function PushMore({repo, push, send}: {repo: string; push: Outgoing; send: () => void}) {
  const [open, setOpen] = useState(false), label = say('올릴 커밋 {n}개', {n: push.count})
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop push-pop" content={open && <Commits repo={repo} push={push} send={() => { setOpen(false); send() }}/>}>
    {trigger => <button type="button" className="branch up" aria-label={label} title={label} {...trigger}>↑{push.count}</button>}
  </Popover>
}

function Commits({repo, push, send}: {repo: string; push: Outgoing; send: () => void}) {
  const read = useRead<{push?: Outgoing}>('/api/projects/push?' + new URLSearchParams({repo}), push.commit), commits = read?.data?.push?.commits
  return <div className="outgoing"><p className="path priv">{pushPlace(push)}</p>
    {read?.error ? <p role="alert">{read.error}</p> : commits && <Titles of={commits} count={push.count}/>}
    <button type="button" className="btn primary full" onClick={send}>{pushName(push)}</button></div>
}

/** A push under way: the last line of Git and its hooks, and the way to end it. */
export const Sending = ({repo, line}: {repo: string; line?: string}) => <><span className="dim said" role="status">{hideSecrets(line || say('올리는 중…'))}</span><IconButton name="stop" label={say('올리기 멈추기')} onClick={() => void stopPush(repo)}/></>

/** In the window of a worktree, once something of it came into the project's folder: sends the branch there. */
export function PushProject({repo, version, close}: {repo: string; version: number; close: () => void}) {
  const read = useRead<{push?: Outgoing; running?: string; pushing?: boolean}>('/api/projects/push?' + new URLSearchParams({repo}), version), now = read?.data, push = now?.push
  const {sending, send} = useSend(repo), line = useGitLine(repo, now?.running)
  if (sending || now?.pushing) return <div className="crow"><Sending repo={repo} line={line}/></div>
  if (read?.error) return <p role="alert">{read.error}</p>
  return push ? <>{push.unsent && <Unsent repo={repo} push={push} project={{repo, close}}/>}
    <div className="crow"><span className="gap"/><button type="button" className="btn" title={pushPlace(push)} onClick={() => void send(push)}>{say('{name} 올리기({n}개)', {name: hidden(push.branch), n: push.count})}</button></div></> : null
}

/** Why the last push did not go through. */
export function Unsent({repo, push, project}: {repo: string; push: Outgoing; project?: Elsewhere}) {
  const {branch, unsent} = push, forget = () => void stopPush(repo)
  return <Refused of={unsent!} branch={branch} command={'git push origin ' + branch} otherwise={say('올리지 못했습니다.')} project={project} close={forget} dismiss={forget}>
    {unsent!.why === 'taken' && !project && <BranchPick repo={repo} branch={branch} name={say('다른 브랜치로…')} className="btn"/>}</Refused>
}
