import { useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { request } from './api'
import { BranchPick } from './BranchPick'
import './commit.css'
import type { Outgoing } from './comparison'
import { hidden } from './look'
import { Refused, Titles } from './Refused'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

/** Sends the commits that the screen shows, and tells when they went. Why they did not is told where they are shown. */
export async function sendPush(repo: string, {branch, commit}: Outgoing) {
  try {
    const {sent, stopped} = await request<{sent?: boolean; stopped?: boolean}>('/api/projects/push', {repo, branch, commit})
    if (sent) toast(say('올렸습니다 · {name}', {name: hidden(branch)}))
    else if (stopped) toast(say('올리기를 멈췄습니다'))
  } catch (e) { toastFailure(e) }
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

/** Why the last push did not go through. */
export function Unsent({repo, push}: {repo: string; push: Outgoing}) {
  const {branch, unsent} = push, forget = () => void stopPush(repo)
  return <Refused of={unsent!} branch={branch} command={'git push origin ' + branch} otherwise={say('올리지 못했습니다.')} close={forget} dismiss={forget}>
    {unsent!.why === 'taken' && <BranchPick repo={repo} branch={branch} name={say('다른 브랜치로…')} className="btn"/>}</Refused>
}
