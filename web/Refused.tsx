import { useContext, type ReactNode } from 'react'
import './commit.css'
import type { Refusal } from './comparison'
import { IconButton } from './icons'
import { hidden } from './look'
import { Leads } from './open'
import { oneLine, withSecrets } from './Secret'
import { say } from './text'

// A shell reads other signs as more than a name, and a name may come from the remote.
const plain = (branch: string) => /^[\p{L}\p{N}][\p{L}\p{N}_./-]*$/u.test(branch)

/** Commits by their titles, and how many more there are. */
export const Titles = ({of, count}: {of: {id: string; title: string}[]; count: number}) => <ul className="titles">{of.map(({id, title}) => <li key={id}><code>{id}</code><span className="ell priv" title={hidden(title)}>{oneLine(title)}</span></li>)}
  {count > of.length && <li className="dim">{say('외 {n}개', {n: count - of.length})}</li>}</ul>

/** The folder of a project, told of in the window of a worktree. Its conversation does not write there: a new one does. */
export interface Elsewhere { repo: string; close: () => void }

/** Why Git did not send or bring a branch, with what helps. Theora merges nothing by itself and writes over nothing at the remote. */
export function Refused({of: {why, said, place = '', others}, branch, command, otherwise, project, close, dismiss, children}: {
  of: Refusal; branch: string; /** What the person can do in a terminal, where Git asks for the login. */ command: string; /** The words when only Git tells why. */ otherwise: string
  project?: Elsewhere; /** Something that helps was taken. */ close: () => void; /** The person read it, where it stays until then. */ dismiss?: () => void; children?: ReactNode
}) {
  const {files, write} = useContext(Leads)
  const take = () => { close(); project?.close() }
  const put = (words: string) => files && plain(branch) ? () => { take(); files.shells.put(words) } : undefined
  const login = why === 'login' && put(command), over = others && !project && put(`git push --force-with-lease=${branch}:${others.commit} origin ${branch}`)
  const words = why === 'split' ? project ? say('원격의 {name}에 새 커밋 {n}개가 있어 올리지 못했습니다.', {name: hidden(branch), n: others!.count}) : say('양쪽에 다른 커밋이 있습니다 · 이 PC {a}개, 원격 {b}개. 원격에만 있는 커밋:', {a: others!.here, b: others!.count})
    : why === 'covered' ? say('받으면 덮이는 파일이 있어 받지 않았습니다.') : why === 'taken' ? say('원격에 같은 이름의 브랜치가 이미 있습니다. 다른 PC에서 올린 것일 수 있습니다.')
    : why === 'login' ? say('이 PC의 Git이 {host}에 로그인되어 있지 않습니다. 터미널에서 같은 일을 한 번 해 로그인하세요.', {host: hidden(place.split('/')[0])})
    : why === 'hook' ? say('pre-push 훅이 막았습니다.') : why === 'refused' ? say('원격이 받지 않았습니다.') : otherwise
  return <div className="git-refused" role="status"><span>{words}</span>{dismiss && <IconButton name="close" label={say('닫기')} onClick={dismiss}/>}
    {others && <Titles of={others.commits} count={others.count}/>}{said && <pre className="priv">{withSecrets(said)}</pre>}
    {(login || others || children) && <div className="ways">{children}{login && <button type="button" className="btn" onClick={login}>{say('터미널에 넣기')}</button>}
      {over && <button type="button" className="btn" onClick={over}>{say('터미널에서 덮어쓰기')}</button>}
      {others && <button type="button" className="btn" onClick={() => { take(); write(say('원격의 {name}에 새 커밋이 있어. 받아서 합치고, 겹치는 곳이 있으면 양쪽 뜻을 살려서 풀어 줘.', {name: branch}), project?.repo) }}>{project ? say('새 대화에서 합쳐 달라고 하기') : say('모델에게 합쳐 달라고 하기')}</button>}</div>}</div>
}
