import { useContext, useState } from 'react'
import { conversationEndpoint, request } from './api'
import type { Outgoing } from './comparison'
import type { View } from './conversation'
import { Icon, IconButton } from './icons'
import { dropPreference, readPreference, savePreference } from './layout'
import { hidden } from './look'
import { gitHubPath } from './McpLogins'
import { Leads } from './open'
import { useFilesChanged, useGitLine } from './projectEvents'
import { refusal, type Known } from './PullLine'
import type { Failed, PullState } from './pulls'
import { Sending, Unsent, useSend } from './Push'
import { withSecrets } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

/** What the person wrote for one that is not made yet. It stays when the screen goes. */
interface Draft { base?: string; title?: string; body?: string; draft?: boolean }

/** Where the branch of a conversation has no pull request: makes one, or says why none can be made here. */
export function NewPull({view, known}: {view: View; known: Known}) {
  const {go} = useContext(Leads), {new: start, off} = known
  if (!start) return <div className="instead"><Icon name="pr"/><b>{say('이 브랜치의 PR이 없습니다')}</b></div>
  if (off) return <div className="instead"><Icon name="pr"/><b>{say('GitHub를 연결하면 여기서 만들 수 있습니다')}</b><button type="button" className="btn" onClick={() => go(gitHubPath(off), false)}>{say('연결하기')}</button></div>
  return <Form key={known.branch} view={view} known={known} start={start}/>
}

function Form({view, known: {repository = '', branch = '', write}, start}: {view: View; known: Known; start: NonNullable<PullState['new']>}) {
  const repo = view.folder, key = 'theora.pr.' + repo + '.' + branch
  const [draft, setDraft] = useState<Draft>(() => JSON.parse(readPreference(key) ?? '{}')), {title = start.title ?? '', body = ''} = draft
  const [doing, setDoing] = useState<'' | 'write' | 'make'>(''), [refused, setRefused] = useState<Failed>()
  const {data} = useRead<{push?: Outgoing; running?: string; pushing?: boolean}>('/api/projects/push?' + new URLSearchParams({repo}), useFilesChanged(repo)) ?? {}, push = data?.push
  const {sending, send} = useSend(repo, () => {}), line = useGitLine(repo, data?.running), pushing = sending || !!data?.pushing, busy = pushing || !!doing
  const base = start.bases.find(name => name === draft.base) ?? start.base ?? '', ready = !busy && !!data && !!base && !!title.trim()
  function put(next: Draft) {
    setDraft(next)
    if (Object.values(next).some(Boolean)) savePreference(key, JSON.stringify(next)); else dropPreference(key)
  }
  async function fill() {
    const was = draft
    setDoing('write')
    try {
      put({...was, ...await request<{title: string; body: string}>(conversationEndpoint(view.id) + '/pull-request/words', {base})})
      if (was.title?.trim() || was.body?.trim()) toast(say('제목과 본문을 새로 썼습니다'), () => put(was))
    } catch (e) { toastFailure(e) }
    finally { setDoing('') }
  }
  async function make() {
    setDoing('make')
    setRefused(undefined)
    try {
      if (push && !await send(push)) return
      const {refused, pull} = await write('', {branch, base, title: title.trim(), body, draft: !!draft.draft})
      // It may be there though GitHub would not say so.
      if (pull && (!refused || pull.title === title.trim())) {
        dropPreference(key)
        toast(say('PR #{n}을 만들었습니다', {n: pull.number}))
      } else if (refused) {
        setRefused(refused)
        toastFailure(push ? say('올렸지만 PR은 만들지 못했습니다. 쓴 글은 그대로 있습니다') : say('PR을 만들지 못했습니다'))
      }
    } catch (e) { toastFailure(e) }
    finally { setDoing('') }
  }
  return <><div className="pbody"><div className="prv make">
    <label>{say('합칠 브랜치')}<select value={base} disabled={busy} onChange={e => put({...draft, base: e.target.value})}>{!base && <option value="" disabled>{say('고르기')}</option>}{start.bases.map(name => <option key={name} value={name}>{hidden(name)}</option>)}</select></label>
    <label>{say('제목')}<input type="text" className="priv" autoComplete="off" value={title} readOnly={busy} onChange={e => put({...draft, title: e.target.value})}/></label>
    <div className="body"><label htmlFor="pr-body">{say('본문')}</label><IconButton name="write" label={say('제목과 본문 써 주기')} className={doing === 'write' ? 'pulse' : ''} aria-busy={doing === 'write'} disabled={busy || !base} onClick={() => void fill()}/>
      <textarea id="pr-body" className="priv" value={body} readOnly={busy} onChange={e => put({...draft, body: e.target.value})}/></div>
    <label className="as-draft"><input type="checkbox" checked={!!draft.draft} disabled={busy} onChange={e => put({...draft, draft: e.target.checked})}/>{say('초안으로 만들기')}</label>
    {push?.unsent && !busy && <Unsent repo={repo} push={push}/>}
    {refused && !busy && <pre className="hook" role="alert">{withSecrets([refusal(refused, repository), refused.said].filter(Boolean).join('\n'))}</pre>}
  </div></div>
  <div className="pr-do"><span className="ell priv" title={hidden(repository + ' · ' + branch + ' → ' + base)}><code>{repository}</code> · {branch} → {base}</span>{pushing && <Sending repo={repo} line={line}/>}
    <button type="button" className="btn primary" disabled={!ready} onClick={() => void make()}>{pushing ? say('올리는 중') : push ? say('올리고 PR 만들기') : say('PR 만들기')}</button></div></>
}
