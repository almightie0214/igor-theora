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

/** What a new conversation offers under its box: the one thing that is missing before it can begin, and then places to begin. */
export function Start({accounts, models, problem, repo, projects, conversations, words, suggest, selectRepo, navigate}: {
  accounts: AccountList; /** There is one to pick. */ models: boolean; /** Why a list of models could not be read. */ problem?: string; repo: string; projects: Project[]; conversations: Conversation[]
  words: string; suggest: (words: string) => void; selectRepo: (repo: string) => void; navigate: (path: string) => void
}) {
  const now = useNow()
  // Those that got the same words are one, which opens where they are compared.
  const chats: {id: string; title: string; path: string; at: string; models: number}[] = []
  for (const c of conversations) {
    const chat = living(c), models = comparedWith(conversations, c).length + 1, path = models > 1 ? comparePath(chat!.worktree!.compared!) : conversationPath(c.id)
    if (chat && chats.length < 3 && !chats.some(c => c.path === path)) chats.push({id: c.id, title: c.title, path, at: chat.active_at, models})
  }
  const connected = accounts.accounts.some(a => a.logged_in), recent = projects.slice(0, 3)
  const branches = useBranches(connected ? recent.map(p => p.repo) : [])
  const step = (name: string, about: string, path: string) => <div className="steps"><button type="button" className="step" onClick={() => navigate(path)}><Icon name="plus"/><span><b>{name}</b><small>{about}</small></span><Icon name="chev"/></button></div>
  if (!connected) return step(say('계정 추가'), say('쓰고 있는 서비스를 하나만 연결하면 모델까지 저절로 정해집니다'), '/settings/accounts')
  const list = (name: string, rows: ReactNode[]) => rows.length > 0 && <section aria-label={name}><h3>{name}</h3>{rows}</section>
  return <>
    {!models && step(say('쓸 모델이 없습니다'), problem ?? say('계정의 모델 목록을 읽는 중이거나, 크기를 아는 모델이 없습니다'), '/settings/models')}
    {/* They ask about a project, so there is one. */}
    {repo && <div className="ideas">{ideas.map(idea => <button type="button" key={idea} onClick={() => suggest(!words || ideas.includes(words) ? idea : words.trimEnd() + '\n' + idea)}>{idea}</button>)}</div>}
    <div className="recents">
      {list(say('최근 대화'), chats.map(c => <button type="button" className="srow" key={c.id} onClick={() => navigate(c.path)}><span className="t priv">{c.title || c.id}</span>{c.models > 1 && <span className="r">{modelCount(c.models)}</span>}<span className="r">{relative(c.at, now)}</span></button>))}
      {list(say('최근 프로젝트'), recent.map(p => <button type="button" className="srow" key={p.repo} title={p.repo} onClick={() => selectRepo(p.repo)}><span className="t priv">{p.name}</span>
        {branches[p.repo]?.branch && <span className="r priv"><Branch name={branches[p.repo].branch!}/></span>}</button>))}
    </div></>
}
