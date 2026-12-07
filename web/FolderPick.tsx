import { useState } from 'react'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'

interface Folder {name: string; path: string; git?: boolean}
interface FolderList {path: string; parent: string; git: boolean; folders: Folder[]}

// The folder holding the project, so its siblings show first; a drive keeps its root separator.
function parentOf(path: string) {
  const i = Math.max(path.lastIndexOf('\\'), path.lastIndexOf('/'))
  const up = path.slice(0, i)
  return /^[A-Za-z]:$/.test(up) ? up+'\\' : up || (i === 0 ? '/' : '')
}

/** Walks the console host's folders one level at a time. Only git folders can be chosen. */
export function FolderPick({repo, pick}: {repo: string; pick: (path: string) => void}) {
  const [path,setPath] = useState(() => parentOf(repo))
  const read = useRead<FolderList>('/api/folders?path='+encodeURIComponent(path),0)
  const list = read?.data
  return <div className="folders">
    {path && <div className="fhead">
      <IconButton name="up" label="위 폴더" onClick={() => setPath(list ? list.parent : parentOf(path))}/>
      <span className="fpath" title={path}><bdi>{path}</bdi></span>
      {list?.git && <button className="btn" onClick={() => pick(list.path)}>고르기</button>}
    </div>}
    {read?.error && <div role="alert" className="input-error">{read.error}</div>}
    {list && <ul aria-label={path || '드라이브'}>{list.folders.map(f => <li key={f.path}>
      <button className="fname" onClick={() => setPath(f.path)}>{f.name}{f.git && <small>git</small>}<Icon name="chev"/></button>
      {f.git && <IconButton name="check" label={f.name+' 고르기'} onClick={() => pick(f.path)}/>}
    </li>)}</ul>}
  </div>
}
