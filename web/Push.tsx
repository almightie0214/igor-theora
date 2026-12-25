import { useContext, useState, type ReactNode } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { request } from './api'
import { BranchPick } from './BranchPick'
import './commit.css'
import type { Outgoing } from './comparison'
import { IconButton } from './icons'
import { hidden } from './look'
import { Leads } from './open'
import { oneLine, withSecrets } from './Secret'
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
  const read = useRead<{push?: Outgoing}>('/api/projects/push?' + new URLSearchParams({repo}), push.commit), commits = read?.data?.push?.commits ?? [], more = push.count - commits.length
  return <div className="outgoing"><p className="path priv">{pushPlace(push)}</p>
    {read?.error ? <p role="alert">{read.error}</p> : <ul>{commits.map(({id, title}) => <li key={id}><code>{id}</code><span className="ell priv">{oneLine(title)}</span></li>)}
      {read?.data && more > 0 && <li className="dim">{say('외 {n}개', {n: more})}</li>}</ul>}
    <button type="button" className="btn primary full" onClick={send}>{pushName(push)}</button></div>
}

/** Why the last push did not go through, with what helps. */
export function Unsent({repo, push}: {repo: string; push: Outgoing}) {
  const {files} = useContext(Leads), {why, said} = push.unsent!, host = push.place.split('/')[0]
  const forget = () => void stopPush(repo)
  const [words, way]: [string, ReactNode?] = why === 'taken' ? [say('원격에 같은 이름의 브랜치가 이미 있습니다. 다른 PC에서 올린 것일 수 있습니다.'), <BranchPick repo={repo} branch={push.branch} name={say('다른 브랜치로…')} className="btn"/>]
    : why === 'login' ? [say('이 PC의 Git이 {host}에 로그인되어 있지 않습니다. 터미널에서 한 번 올려 로그인하세요.', {host: hidden(host)}),
      files && <button type="button" className="btn" onClick={() => { forget(); files.shells.put('git push origin ' + push.branch) }}>{say('터미널에 넣기')}</button>]
    : why === 'hook' ? [say('pre-push 훅이 막았습니다.')] : why === 'refused' ? [say('원격이 받지 않았습니다.')] : [say('올리지 못했습니다.')]
  return <div className="unsent" role="status"><span>{words}</span><IconButton name="close" label={say('닫기')} onClick={forget}/>
    {said && <pre className="priv">{withSecrets(said)}</pre>}{way && <div className="ways">{way}</div>}</div>
}
