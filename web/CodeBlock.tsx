import { createContext, lazy, memo, Suspense, useContext, useEffect, useState } from 'react'
import { highlight } from './Code'
import { CopyButton, Icon, IconButton } from './icons'
import { usePreferences } from './preferences'
import { withSecrets } from './Secret'
import { say } from './text'

const Diagram = lazy(() => import('./Diagram'))

/** Whether the words around are of an answer still being written: nothing folds or turns into a drawing under the reader's eyes. */
export const Live = createContext(false)
// Code the person watched being written stays open when the answer ends.
const watched = new Set<string>()
const start = (code: string) => code.slice(0, 200)

const Row = memo(function Row({text, diff}: {text: string; diff: boolean}) {
  const kind = !diff ? '' : text.startsWith('@@') ? 'h' : text[0] === '+' ? 'a' : text[0] === '-' ? 'd' : ''
  return <span className={'ln ' + kind}>{kind === 'h' ? text : <>{diff && text[0]}{withSecrets(diff ? text.slice(1) : text, highlight)}</>}</span>
})

export function CodeBlock({lang, code}: {lang: string; code: string}) {
  const live = useContext(Live)
  const {wrap, save} = usePreferences()
  const lines = code.split('\n'), long = lines.length > 30
  const [open, setOpen] = useState(() => watched.has(start(code)))
  useEffect(() => { if (live && long) watched.add(start(code)) }, [live, long, code])
  if (lang === 'mermaid' && !live) return <Suspense fallback={null}><Diagram code={code}/></Suspense>
  const folded = long && !open && !live
  const wrapLabel = wrap ? say('줄바꿈 끄기') : say('줄바꿈')
  return <div className={wrap ? 'cb wrapped' : 'cb'}>
    <div className="cbh"><span>{lang || say('글#코드')}</span><span className="gap"/>
      <IconButton name="wrap" label={wrapLabel} aria-pressed={wrap} onClick={() => void save({wrap: !wrap})}/>
      <CopyButton text={code} label={say('코드 복사')}/></div>
    <pre tabIndex={0}><code>{(folded ? lines.slice(0, 20) : lines).map((line, i) => <Row key={i} text={line} diff={lang === 'diff'}/>)}</code></pre>
    {long && !live && <button type="button" className="more" onClick={() => setOpen(folded)}>
      <Icon name={folded ? 'down' : 'up'}/>{folded ? say('{n}줄 더 보기', {n: lines.length - 20}) : say('접기')}</button>}
  </div>
}
