import type { ReactNode } from 'react'
import type { AccountList, Project } from './api'
import { conversationPath } from './api'
import { comparePath, comparedWith, modelCount } from './compared'
import { living, type Conversation } from './conversation'
import { relative } from './detail'
import { Icon } from './icons'
import { Branch, useBranches } from './Branch'
import { useNow } from './Quota'
import { say } from './text'

const ideas = [say('이 저장소가 무엇을 하는지 알려 줘'), say('최근 커밋에서 문제가 될 만한 곳을 찾아 줘'), say('실패하는 시험을 고쳐 줘'), say('README를 처음 보는 사람이 읽기 쉽게 고쳐 줘')]

function Step({n, name, about, done, open}: {n: number; name: string; about: string; done: boolean; open: () => void}) {
  return <button type="button" className={done ? 'step done' : 'step'} onClick={open}>
    <span className="no" role={done ? 'img' : undefined} aria-label={done ? say('마침') : undefined}>{done ? <Icon name="check"/> : n}</span>{name}<small>{about}</small></button>
}

/** What a new conversation offers under its box: what is still missing before the first one, and after that places to begin. */
export function Start({accounts, models, projects, conversations, words, suggest, selectRepo, chooseProject, navigate}: {
  accounts: AccountList; /** There is one to pick. */ models: boolean; projects: Project[]; conversations: Conversation[]
  words: string; suggest: (words: string) => void; selectRepo: (repo: string) => void; chooseProject: () => void; navigate: (path: string) => void
}) {
  const now = useNow()
  // Those that got the same words are one, which opens where they are compared.
  const chats: {id: string; title: string; path: string; at: string; models: number}[] = []
  for (const c of conversations) {
    const chat = living(c), models = comparedWith(conversations, c).length + 1, path = models > 1 ? comparePath(chat!.worktree!.compared!) : conversationPath(c.id)
    if (chat && chats.length < 3 && !chats.some(c => c.path === path)) chats.push({id: c.id, title: c.title, path, at: chat.active_at, models})
  }
  const recent = projects.slice(0, 3)
  const done = [accounts.accounts.some(a => a.logged_in), models, projects.length > 0 || conversations.length > 0]
  const branches = useBranches(done.every(Boolean) ? recent.map(p => p.repo) : [])
  if (!done.every(Boolean)) return <div className="steps">
    <Step n={1} done={done[0]} name={say('계정 연결')} about={say('Claude, OpenAI 같은 회사의 구독이나 키')} open={() => navigate('/settings/accounts')}/>
    <Step n={2} done={done[1]} name={say('모델 켜기')} about={say('대화에서 고를 모델')} open={() => navigate('/settings/models')}/>
    <Step n={3} done={done[2]} name={say('프로젝트 열기')} about={say('작업할 폴더')} open={chooseProject}/></div>
  const list = (name: string, rows: ReactNode[]) => rows.length > 0 && <section aria-label={name}><h3>{name}</h3>{rows}</section>
  return <>
    <div className="ideas">{ideas.map(idea => <button type="button" key={idea} onClick={() => suggest(!words || ideas.includes(words) ? idea : words.trimEnd() + '\n' + idea)}>{idea}</button>)}</div>
    <div className="recents">
      {list(say('최근 대화'), chats.map(c => <button type="button" className="srow" key={c.id} onClick={() => navigate(c.path)}><span className="t priv">{c.title || c.id}</span>{c.models > 1 && <span className="r">{modelCount(c.models)}</span>}<span className="r">{relative(c.at, now)}</span></button>))}
      {list(say('최근 프로젝트'), recent.map(p => <button type="button" className="srow" key={p.repo} title={p.repo} onClick={() => selectRepo(p.repo)}><span className="t priv">{p.name}</span>
        {branches[p.repo]?.branch && <span className="r priv"><Branch name={branches[p.repo].branch!}/></span>}</button>))}
    </div></>
}
