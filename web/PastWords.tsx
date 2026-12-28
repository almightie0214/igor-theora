import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import type { Again } from './conversation'
import { SearchList } from './SearchList'
import { say } from './text'
import { useRead } from './useRead'

/** Finds what the person sent before, to send it again. */
export default function PastWords({conversation, repo, use, close}: {conversation: string; repo: string; use: (words: Again) => void; close: () => void}) {
  const places = [...conversation ? [['chat', say('이 대화')]] : [], ...repo ? [['project', say('이 프로젝트')]] : [], ['all', say('전체')]]
  const [place, setPlace] = useState(places[0][0])
  const [query, setQuery] = useState('')
  const read = useRead<{conversation: string; title: string; text: string; again?: Again}[]>('/api/words?' + new URLSearchParams({
    q: query.trim(), conversation: place === 'chat' ? conversation : '', repo: place === 'project' ? repo : ''}), 0)
  // The list stays while the next one is read.
  const [found, setFound] = useState(read?.data)
  if (read?.data && read.data !== found) setFound(read.data)
  return <Dialog isOpen className="find-win" aria-label={say('지난 말 찾기')} onOpenChange={open => {if (!open) close()}}>
    <SearchList label={say('지난 말 찾기')} placeholder={say('지난 말 찾기')} query={query} setQuery={setQuery} none={found ? undefined : ''} rows={(found || []).map((w, i) => ({
      id: i + w.conversation, icon: 'undo', name: w.text, side: place === 'chat' ? undefined : <span className="priv">{w.title}</span>, title: w.text, run: () => use(w.again ?? {text: w.text, comments: []})}))}>
      <div className="find-kinds" role="group" aria-label={say('찾을 것')} onMouseDown={e => e.preventDefault()}>
        {places.map(([id, name]) => <button key={id} aria-pressed={id === place} onClick={() => setPlace(id)}>{name}</button>)}</div>
    </SearchList>
    {read?.error && <p className="pick-none" role="alert">{read.error}</p>}
  </Dialog>
}
