import { useContext, useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { conversationPath } from './api'
import { shows, type Attentions } from './attention'
import { branchRows, BranchPick } from './BranchPick'
import './commit.css'
import './worktree.css'
import type { ProjectGit } from './comparison'
import { living, type Conversation } from './conversation'
import type { Apart } from './draft'
import { Icon } from './icons'
import { Leads } from './open'
import { ChoiceList, SearchList } from './SearchList'
import { oneLine } from './Secret'
import { say } from './text'
import { useRead } from './useRead'

interface Chosen { repo: string; /** Empty for a folder that is in no repository, missing while that is not known. */ branch?: string; apart?: Apart | null; set: (apart: Apart | null) => void }

/** Where a new conversation works: in the folder of the project, or in one checked out for it alone, from a branch and with or
 * without what is not committed yet. */
export function Where({repo, branch, apart, set, version, back}: Chosen & {/** Another one when files of the project changed. */ version: number; back: () => void}) {
  const [open, setOpen] = useState(false), label = say('작업할 곳'), now = apart ? say('새 작업 사본') : say('프로젝트 폴더')
  const read = useRead<ProjectGit>(open || apart ? '/api/projects/git?' + new URLSearchParams({repo}) : '', version), git = read?.data
  const off = branch === '' ? say('Git 저장소가 아니어서 작업 사본을 만들 수 없습니다') : git && !git.commit ? say('커밋이 없는 저장소라 작업 사본을 만들 수 없습니다') : ''
  const compares = apart?.models && say('비교할 때는 늘 새 작업 사본에서 합니다. 한 폴더에서 함께 고치면 견줄 수 없습니다')
  const pick = (to: Apart | null) => () => { setOpen(false); set(to); back() }
  return <>
    <Popover label={label} placement="below" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop workplace" content={open && <ChoiceList label={label} rows={[
      {id: 'project', name: say('프로젝트 폴더'), detail: compares || say('파일을 바로 고칩니다'), off: compares, tall: true, icon: 'folder', on: !apart, run: pick(null)},
      {id: 'apart', name: say('새 작업 사본'), detail: off || say('따로 꺼낸 폴더에서 고치고, 끝나면 가져옵니다'), off, tall: true, icon: 'folders', on: !!apart, run: pick(apart ?? {branch: '', changes: false})}]}/>}>
      {trigger => <button type="button" className="ctx workplace" aria-label={label + ': ' + now} title={label} {...trigger}><Icon name={apart ? 'folders' : 'folder'}/><span>{now}</span></button>}
    </Popover>
    {!apart ? branch && <BranchPick repo={repo} branch={branch} className="ctx"/> : <>
      <From git={git} error={read?.error} apart={apart} branch={branch} set={apart => { set(apart); back() }}/>
      {!apart.branch && !!git?.work && <button type="button" className="ctx carry" role="switch" aria-checked={apart.changes} onClick={() => set({...apart, changes: !apart.changes})}>
        <span className="sw" aria-hidden="true" aria-checked={apart.changes}/><span>{say('커밋하지 않은 변경 {n}개 함께', {n: git.work})}</span></button>}</>}
  </>
}

/** The branch that a checkout starts from. The project stays on its own. */
function From({git, error, apart, branch, set}: {git?: ProjectGit; error?: string; apart: Apart; branch?: string; set: (apart: Apart) => void}) {
  const [open, setOpen] = useState(false), [query, setQuery] = useState(''), label = say('시작할 브랜치'), from = apart.branch || branch || ''
  const rows = git ? branchRows(git, query.trim(), name => ({on: name === from, run: () => { setOpen(false); set(name === git.branch ? {...apart, branch: ''} : {...apart, branch: name, changes: false}) }})) : []
  return <Popover label={label} placement="below" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop branches"
    content={open && <SearchList label={label} placeholder={say('브랜치 찾기')} query={query} setQuery={setQuery} rows={rows} none={git ? undefined : error || say('불러오는 중…')}/>}>
    {trigger => <button type="button" className="branch ctx" aria-label={label + ': ' + from} title={label} {...trigger}><Icon name="branch"/><span className="ell">{say('{b}에서 시작', {b: from})}</span></button>}
  </Popover>
}

/** Tells of a conversation that works in the folder of the project. It hinders nothing. */
export function WorksHere({conversations, live, set, repo}: {conversations: Conversation[]; live: Attentions; repo: string; set: () => void}) {
  const {go} = useContext(Leads)
  const other = conversations.find(c => living(c)?.folder === repo && shows(live, living(c)!).state === 'work')
  return other && <p className="works-here"><button type="button" className="priv" onClick={() => go(conversationPath(other.id), false)}>‘{oneLine(other.title)}’</button>
    {say('이 폴더에서 작업 중')}{' · '}<button type="button" onClick={set}>{say('작업 사본에서 하기')}</button></p>
}
