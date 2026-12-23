import { useState } from 'react'
import { IconButton } from './icons'
import { useRead } from './useRead'
import { say } from './text'

interface Folder {name: string; path: string; git?: boolean}
interface FolderList {path: string; parent: string; folders: Folder[]}

// The folder holding the project, so its siblings show first; a drive keeps its root separator.
function parentOf(path: string) {
  const i = Math.max(path.lastIndexOf('\\'), path.lastIndexOf('/'))
  const up = path.slice(0, i)
  return /^[A-Za-z]:$/.test(up) ? up+'\\' : up || (i === 0 ? '/' : '')
}

/** Walks the console host's folders one level at a time. */
export function FolderPick({repo, pick}: {repo: string; pick: (path: string) => void}) {
  const [path,setPath] = useState(() => parentOf(repo))
  const read = useRead<FolderList>('/api/folders?path='+encodeURIComponent(path),0)
  const list = read?.data
  return <div className="folders">
    {path && <div className="fhead">
      <IconButton name="up" label={say('위 폴더')} onClick={() => setPath(list ? list.parent : parentOf(path))}/>
      <span className="fpath" title={path}><bdi>{path}</bdi></span>
      {list && <button className="btn" onClick={() => pick(list.path)}>{say('이 폴더 선택')}</button>}
    </div>}
    {read?.error && <div role="alert" className="input-error">{read.error}</div>}
    {list && <ul aria-label={path || say('드라이브')}>{list.folders.map(f => <li key={f.path}>
      <button className="fname" onClick={() => setPath(f.path)}>{f.name}{f.git && <small>git</small>}</button>
      {list.path && <IconButton name="check" label={say('{name} 고르기', {name: f.name})} onClick={() => pick(f.path)}/>}
    </li>)}</ul>}
  </div>
}
