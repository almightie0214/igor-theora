import { useContext, useRef, useState } from 'react'
import { act } from './actions'
import { conversationEndpoint, panelPath, request } from './api'
import { BranchPick } from './BranchPick'
import type { NextCommit } from './comparison'
import { Icon, IconButton } from './icons'
import { dropPreference, readPreference, savePreference } from './layout'
import { Leads } from './open'
import { openUnder } from './PointMenu'
import { useGitLine } from './projectEvents'
import { usePullRequest } from './pulls'
import { PushMore, pushName, pushPlace, Sending, Unsent, useSend } from './Push'
import { hideSecrets, withSecrets } from './Secret'
import { say } from './text'
import { toast, toastFailure, toastNext } from './Toast'

/** GET /api/conversations/{id}/commit: the one before, without an id when there is none. */
interface LastCommit { id: string; message: string; pushed: boolean }
/** What is not committed yet: the words, and the commit whose place it takes. Both stay when the screen goes. */
interface Draft { message: string; amended?: LastCommit }

/** Commits what is staged, or without any of it all, as the person's own Git would, and sends what is committed. Words that
 * nobody has read are never committed. */
export function Commit({conversation, repo, next, pull}: {conversation: string; repo: string; next: NextCommit; /** Whether what the worktree holds can be brought into the project's folder now, unset where there is none. */ pull?: boolean}) {
  const key = 'theora.commit.' + repo, base = conversationEndpoint(conversation) + '/commit'
  const [{message, amended}, setDraft] = useState<Draft>(() => JSON.parse(readPreference(key) ?? '{"message":""}'))
  const [doing, setDoing] = useState<'' | 'write' | 'commit'>(''), pr = usePullRequest(repo), {go} = useContext(Leads), box = useRef<HTMLTextAreaElement>(null)
  const makePull = () => go(panelPath(conversation, 'pr'), false)
  const {sending, send} = useSend(repo, name => { const told = say('올렸습니다 · {name}', {name}); if (pr.new && !pr.off) toastNext(told, say('PR 만들기'), makePull); else toast(told) })
  const line = useGitLine(repo, next.running), pushing = sending || next.pushing, running = doing === 'commit' || line !== undefined, busy = running || !!doing || sending, {push} = next
  const count = next.staged || next.files, ready = !busy && (count > 0 || !!amended)
  // Without anything staged it takes all, and never without saying so. The last commit may get a new message only.
  const label = amended ? !count ? say('직전 커밋 메시지 고치기') : next.staged ? say('직전 커밋에 덧붙이기({n}개)', {n: count}) : say('직전 커밋에 모두 덧붙이기({n}개)', {n: count})
    : next.staged ? say('커밋({n}개)', {n: count}) : say('모두 커밋({n}개)', {n: count})
  function put(next: Draft) {
    setDraft(next)
    if (next.message || next.amended) savePreference(key, JSON.stringify(next)); else dropPreference(key)
  }
  const type = (words: string) => put({message: words, amended})
  async function write() {
    const was = message
    setDoing('write')
    try {
      const {text} = await request<{text: string}>(base + '/message', {amend: !!amended})
      type(text)
      if (was.trim()) toast(say('커밋 메시지를 새로 썼습니다'), () => type(was))
      box.current?.focus()
    } catch (e) { toastFailure(e) }
    finally { setDoing('') }
  }
  async function commit() {
    if (!ready) return
    if (!message.trim()) return write()
    setDoing('commit')
    try {
      const end = await request<{id?: string; title?: string; stopped?: boolean}>(base, {message, sum: next.sum, amend: amended?.id})
      if (end.id) {
        put({message: ''})
        toast(say('커밋했습니다 · {id} {title}', {id: end.id, title: end.title ?? ''}))
      } else if (end.stopped) toast(say('커밋을 멈췄습니다'))
    } catch (e) { toastFailure(e) }
    finally { setDoing('') }
  }
  const stop = () => request(base + '/stop', {}).catch(toastFailure)
  async function others(pressed: Element) {
    const last = await request<LastCommit>(base), off = !last.id ? say('아직 커밋이 없습니다') : last.pushed ? say('직전 커밋이 원격에 이미 있어 고칠 수 없습니다') : ''
    openUnder(pressed, say('다르게 커밋'), [[{name: say('직전 커밋에 덧붙이기'), icon: 'commit', chosen: !!amended, off: !!off && !amended, run: () =>
      put(amended ? {message: message === amended.message ? '' : message} : {message: message.trim() ? message : last.message, amended: last})}]], off || undefined)
  }
  const branch = <BranchPick repo={repo} branch={next.branch} detached={next.detached}/>
  const bring = pull !== undefined && <button type="button" className="btn" disabled={!pull} title={say('프로젝트 폴더로 가져오기')} onClick={() => act('pull')}>{say('가져오기#사본')}</button>
  const other = <button type="button" className="btn" aria-disabled={busy} aria-label={say('다르게 커밋')} title={say('다르게 커밋')} aria-haspopup="menu" onClick={e => { if (!busy) void others(e.currentTarget).catch(toastFailure) }}><Icon name="down"/></button>
  if (pushing) return <section className="commit" aria-label={say('커밋')}><div className="crow">{branch}<span className="gap"/><Sending repo={repo} line={line}/></div></section>
  const unsent = push?.unsent && <Unsent repo={repo} push={push}/>
  // Nothing is left to commit, and no words of the person wait for it.
  if (!next.files && !next.staged && !running && !next.failed && !message && !amended) return <section className="commit" aria-label={say('커밋')}>{unsent}<div className="crow wrap">{branch}<span className="gap"/>{bring}<div className="nbtn">
    {push ? <button type="button" className="btn" title={pushPlace(push)} disabled={busy} onClick={() => void send(push)}>{pushName(push)}</button>
      : pr.new && <button type="button" className="btn" onClick={makePull}>{say('PR 만들기')}</button>}{other}</div></div></section>
  return <section className="commit" aria-label={say('커밋')}>{unsent}
    <div className="crow">{branch}{push && !running && <PushMore repo={repo} push={push} send={() => { if (!busy) void send(push) }}/>}<span className="gap"/>
      {running ? <><span className="dim said" role="status">{hideSecrets(line || say('커밋하는 중…'))}</span><IconButton name="stop" label={say('커밋 멈추기')} onClick={() => void stop()}/></>
        : next.staged > 0 && <span className="dim">{say('스테이지에 파일 {n}개', {n: next.staged})}</span>}</div>
    {next.failed && !running && <pre className="hook" role="alert">{withSecrets(next.failed)}</pre>}
    <div className="cmsg"><textarea ref={box} rows={2} value={message} readOnly={busy} placeholder={say('커밋 메시지')} aria-label={say('커밋 메시지')} spellCheck={false} onChange={e => type(e.target.value)} onKeyDown={e => {
      if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); void commit() }
      else if (e.key === 'Escape') { e.preventDefault(); act('box') }
    }}/><IconButton name="write" label={say('메시지 써 주기')} className={doing === 'write' ? 'pulse' : ''} aria-busy={doing === 'write'} disabled={busy || !count && !amended} onClick={() => void write()}/></div>
    <div className="crow">{bring}<span className="gap"/><div className="nbtn">
      <button type="button" className="btn" aria-disabled={!ready} title={say('커밋 · {keys}', {keys: 'Ctrl+Enter'})} onClick={() => void commit()}>{label}</button>
      {other}</div></div>
  </section>
}
