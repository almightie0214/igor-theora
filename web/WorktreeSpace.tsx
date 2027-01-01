import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { conversationEndpoint, conversationPath, projectName, request, type Project } from './api'
import { ago, byteSize } from './detail'
import type { Big } from './Space'
import { say } from './text'
import { toastFailure } from './Toast'
import './worktree.css'

/** The folders that conversations have for themselves, to open or clear. The conversation stays. */
export function Worktrees({items, projects, go, close}: {items: Big[]; projects: Project[]; go: (address: string) => void; close: (changed: boolean) => void}) {
  const [gone, setGone] = useState<string[]>([]), [busy, setBusy] = useState(''), title = say('대화의 작업 사본')
  async function clear(id: string) {
    setBusy(id)
    try { await request(conversationEndpoint(id) + '/clear-worktree', {}); setGone(now => [...now, id]) }
    catch (e) { toastFailure(e) }
    finally { setBusy('') }
  }
  return <Dialog isOpen width="40rem" className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close(!!gone.length) }}>
    <header><h2>{title}</h2></header>
    <div className="mb"><p className="dim">{say('치우면 폴더만 지웁니다. 대화와 커밋은 남고, 커밋하지 않은 변경은 떠 두었다가 다시 만들 때 돌려놓습니다. node_modules처럼 Git이 무시하는 폴더는 떠 두지 않습니다.')}</p>
      <ul className="s-list worktrees">{items.filter(i => !gone.includes(i.id)).map(({id, title, repo, size, worktree: w}) => <li key={id}>
        <span><span className="priv">{title || id}</span><small><span className="priv">{projectName(projects, repo)}</span>{[ago(w!.at), w!.files && say('커밋 안 한 파일 {n}개', {n: w!.files}), w!.commits && say('합치지 않은 커밋 {n}개', {n: w!.commits})].filter(Boolean).map(part => ' · ' + part)}</small></span><span>{byteSize(size)}</span>
        <button type="button" className="btn" onClick={() => go(conversationPath(id))}>{say('열기')}</button>
        <span title={w!.stays}><button type="button" className="btn" disabled={!!busy || !!w!.stays} onClick={() => void clear(id)}>{busy === id ? say('치우는 중…') : say('치우기')}</button></span></li>)}</ul></div>
    <footer><button type="button" className="btn" onClick={() => close(!!gone.length)}>{say('닫기')}</button></footer>
  </Dialog>
}
