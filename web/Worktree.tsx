import { useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { act, available } from './actions'
import { conversationEndpoint, request } from './api'
import { Branches } from './BranchPick'
import { Counts } from './Changes'
import './commit.css'
import './worktree.css'
import type { ChangedFile, ProjectGit } from './comparison'
import type { View } from './conversation'
import { Icon } from './icons'
import { openHere } from './open'
import { MenuLine } from './PointMenu'
import { PullAgain } from './Pull'
import { narrow } from './tabs'
import { say } from './text'
import { copyAndSay, toastFailure } from './Toast'
import { useHere } from './useHere'
import { useRead } from './useRead'

/** The checkout that a conversation has for itself. Pressed, it tells what is in there and offers what can be done with it. */
export function WorktreeButton({view, branch}: {view: View; branch: string}) {
  const [open, setOpen] = useState(false), label = say('작업 사본')
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop branches" content={open && <Worktree view={view} branch={branch} close={() => setOpen(false)}/>}>
    {trigger => <button type="button" className={'branch-now apart' + (view.worktree?.state === 'cleared' ? ' cleared' : '')} aria-label={label + ': ' + branch} title={view.worktree?.state === 'cleared' ? say('작업 사본을 치웠습니다') : label + ' · ' + branch} {...trigger}><Icon name="folders"/><span className="ell">{branch}</span></button>}
  </Popover>
}

/** Makes the folder of a cleared worktree again, with what was not committed there. */
function MakeAgain({id, done}: {id: string; done?: () => void}) {
  const [busy, setBusy] = useState(false)
  async function make() {
    setBusy(true)
    try { await request(conversationEndpoint(id) + '/make-worktree', {}); done?.() }
    catch (e) { toastFailure(e) }
    finally { setBusy(false) }
  }
  return <button type="button" className="btn" disabled={busy} onClick={() => void make()}>{busy ? say('만드는 중…') : say('다시 만들기')}</button>
}

/** Stands for the files of a worktree that was cleared. */
export const Cleared = ({id}: {id: string}) => <div className="cleared-worktree"><Icon name="folders"/><p>{say('작업 사본을 치웠습니다')}</p><MakeAgain id={id}/></div>

function Worktree({view, branch, close}: {view: View; branch: string; close: () => void}) {
  const {folder, origin, state} = view.worktree!, made = state === 'made', here = useHere(view.can_reveal)
  const [others, setOthers] = useState(false)
  const git = useRead<ProjectGit>(made ? '/api/projects/git?' + new URLSearchParams({repo: view.folder}) : '', 0), work = useRead<{files: ChangedFile[]}>(made ? conversationEndpoint(view.id) + '/diff?range=work' : '', 0)
  if (others) return <Branches repo={view.folder} label={say('브랜치 고르기')} close={close}/>
  const files = work?.data?.files ?? [], error = git?.error || work?.error
  const go = (run: () => unknown) => () => { close(); void Promise.resolve(run()).catch(toastFailure) }
  return <div className="worktree"><b>{branch}</b><div className="path">{folder}</div>
    {state === 'cleared' ? <><p>{say('작업 사본을 치웠습니다. 말을 보내면 다시 만듭니다.')}</p><MakeAgain id={view.id} done={close}/></> : <p>{[origin && say('{b}에서 시작', {b: origin}), git?.data && say('커밋 {n}개', {n: git.data.ahead ?? 0}), work?.data && say('커밋 안 한 파일 {n}개', {n: files.length})].filter(Boolean).join(' · ')} <Counts of={files}/></p>}
    {state === 'new' && <p>{say('말을 보내면 만듭니다')}</p>}
    {error && <div role="alert">{error}</div>}
    {made && <><PullAgain view={view} close={close}/><hr/><div className="menu" role="menu" aria-label={say('작업 사본')}>
      {!narrow() && here?.editor && <MenuLine name={say('편집기로 열기')} icon="ext" side={here.editor.name} press={go(() => openHere(view.id, folder, here))}/>}
      {!narrow() && available().includes('newTerminal') && <MenuLine name={say('터미널 열기')} icon="term" press={go(() => act('newTerminal'))}/>}
      <MenuLine name={say('경로 복사')} icon="copy" press={go(() => copyAndSay(folder, undefined, say('경로를 복사했습니다') + ' · ' + folder))}/>
      <MenuLine name={say('다른 브랜치로…')} icon="branch" press={() => setOthers(true)}/></div></>}</div>
}
