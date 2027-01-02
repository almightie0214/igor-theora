import { useEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import type { Installed } from './SkillSettings'
import { say } from './text'
import { toastFailure } from './Toast'

/** What a source has in it. The server keeps it under the id until it is installed or dropped. */
interface Look {
  id: string; kind: Installed['kind']; name: string; description?: string; skills?: string[]; rules?: string[]; start_hooks?: string[]
  unused?: string[]; skipped?: string[]; /** One installed already has the name. */ taken?: string; error?: string
}
const readyWords: Record<string, [name: string, about: string]> = {
  debug: [say('디버그'), say('증상을 다시 일으키고, 원인을 좁히고, 고치기 전에 원인을 말합니다')],
  'wrap-up': [say('작업 정리'), say('이 대화에서 바꾼 것, 정한 것, 남은 일을 문서로 씁니다')],
}
const drop = (look: Look, leaving = false) => request('/api/skills/look/' + look.id, undefined, undefined, 'DELETE', leaving)

function Seen({look: {kind, name, description, skills, rules, start_hooks, unused, skipped, taken, error}}: {look: Look}) {
  const rows: [string, string[] | undefined][] = [[say('스킬'), kind === 'plugin' ? skills : undefined], [say('규칙'), rules], [say('Theora가 쓰지 않는 것'), unused], [say('복사하지 않는 링크'), skipped]]
  return <div role="status" className="skill-look"><h3>{name} <small>{kind === 'plugin' ? say('플러그인') : say('스킬')}</small></h3>
    {description && <p>{description}</p>}
    {!!start_hooks?.length && <div className="runs"><span>{say('새 대화를 열 때 실행')}</span>{start_hooks.map(line => <code key={line}>{line}</code>)}</div>}
    {rows.map(([label, list]) => !!list?.length && <div key={label}><span>{label}</span><span>{list.join(', ')}</span></div>)}
    {error && <pre className="errt"><span className="e">{error}</span></pre>}
    {taken && <pre className="errt"><span className="e">{say('이미 설치됨 · {name}', {name: taken})}</span></pre>}</div>
}

/** Shows what a folder or Git address has before anything of it is installed, and offers those that come with Theora. */
export function SkillAdd({ready, have, added, close, done}: {ready: string[]; /** The skills that are installed. */ have: string[]; /** One that comes with Theora went in. */ added: () => void; close: () => void; done: (r: Installed) => void}) {
  const [source, setSource] = useState(''), [path, setPath] = useState(''), [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const [look, setLook] = useState<Look>(), reading = useRef<AbortController>(undefined)
  useEffect(() => () => reading.current?.abort(), [])
  // What was looked at goes once the window closes or another source is written.
  useEffect(() => {
    if (!look) return
    const leave = () => void drop(look, true)
    window.addEventListener('pagehide', leave)
    return () => { window.removeEventListener('pagehide', leave); drop(look).catch(toastFailure) }
  }, [look])
  async function run(work: () => Promise<void>) {
    setBusy(true); setErr('')
    try { await work() }
    catch (e) { if (!reading.current?.signal.aborted) setErr(errorText(e)) }
    finally { setBusy(false) }
  }
  function change(set: (value: string) => void, value: string) {
    reading.current?.abort()
    set(value); setLook(undefined); setErr('')
  }
  const read = () => run(async () => {
    const abort = reading.current = new AbortController()
    setLook(await request<Look>('/api/skills/look', {source, path}, abort.signal))
  })
  const install = () => run(async () => done(await request<Installed>('/api/skills', {look: look!.id})))
  const label = say('스킬·플러그인 추가')
  return <Dialog isOpen width="32.5rem" className="mdlg" aria-label={label} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{label}</h2></header>
    <div className="mb">
      <label className="s-field">{say('폴더 경로 또는 Git 주소')}<input className="mono-in" value={source} spellCheck={false} autoComplete="off"
        placeholder="C:\skills\pdf · https://github.com/owner/repo" onChange={e => change(setSource, e.target.value)} onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing && source.trim() && !busy && !look) void read() }}/></label>
      <label className="s-field">{say('하위 폴더 (선택)')}<input className="mono-in" value={path} spellCheck={false} autoComplete="off"
        placeholder="skills/pdf" onChange={e => change(setPath, e.target.value)}/></label>
      {err && <pre className="errt"><span className="e">{err}</span></pre>}
      {look ? <Seen look={look}/> : busy ? <p className="dim" role="status">{say('받아서 읽는 중')}</p> : <div className="skill-look"><h3>{say('준비된 스킬')}</h3>
        {ready.map(name => { const [title, about] = readyWords[name] ?? [name, '']; return <div key={name}><span>{title} <code>/{name}</code><small>{about}</small></span>
          {have.includes(name) ? <span>{say('이미 있음')}</span> : <button type="button" className="btn" onClick={() => run(async () => { await request('/api/skills', {ready: name}); added() })}>{say('추가')}</button>}</div> })}</div>}
    </div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      {look ? <button type="button" className="btn primary" disabled={busy || !!look.taken} onClick={install}>{busy ? say('설치 중') : say('설치')}</button>
        : <button type="button" className="btn primary" disabled={busy || !source.trim()} onClick={read}>{say('살펴보기')}</button>}</footer>
  </Dialog>
}
