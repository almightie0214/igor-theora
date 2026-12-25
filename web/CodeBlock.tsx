import { createContext, lazy, memo, Suspense, useContext, useEffect, useState } from 'react'
import { painted, useColours, type Piece } from './colours'
import { CopyButton, Icon, IconButton } from './icons'
import { Leads } from './open'
import { openUnder } from './PointMenu'
import { usePreferences } from './preferences'
import { SaveFile } from './SaveFile'
import { withSecrets } from './Secret'
import { say } from './text'

const Diagram = lazy(() => import('./Diagram'))

/** Whether the words around are of an answer still being written: nothing folds or turns into a drawing under the reader's eyes. */
export const Live = createContext(false)
// Code the person watched being written stays open when the answer ends.
const watched = new Set<string>()
const shellCode = /^(sh|bash|zsh|shell|powershell|pwsh|ps1|cmd|bat|console)$/
/** What of the code is typed: of a copied screen only what stands after its prompts, not what the commands printed. */
const typedIn = (lang: string, code: string) => lang === 'console' && /^\$ /m.test(code) ? [...code.matchAll(/^\$ (.*)/gm)].map(([, command]) => command).join('\n') : code
const start = (code: string) => code.slice(0, 200)

const Row = memo(function Row({text, diff, pieces}: {text: string; diff: boolean; pieces?: Piece[]}) {
  const kind = !diff ? '' : text.startsWith('@@') ? 'h' : text[0] === '+' ? 'a' : text[0] === '-' ? 'd' : ''
  return <span className={'ln ' + kind}>{kind === 'h' ? text : <>{diff && text[0]}{withSecrets(diff ? text.slice(1) : text, (part, from) => painted(part, pieces, from))}</>}</span>
}, (a, b) => a.text === b.text && a.diff === b.diff && String(a.pieces) === String(b.pieces))

export function CodeBlock({lang, code}: {lang: string; code: string}) {
  const live = useContext(Live), {files} = useContext(Leads)
  const {wrap, save} = usePreferences()
  const lines = code.split('\n'), long = lines.length > 30, diff = lang === 'diff'
  // Of code still being written only whole lines get their colours, so that they are not worked out anew with every word.
  const colours = useColours(live ? code.slice(0, code.lastIndexOf('\n') + 1) : code, diff ? '' : lang.toLowerCase())
  const [open, setOpen] = useState(() => watched.has(start(code)))
  const [saving, setSaving] = useState(false)
  useEffect(() => { if (live && long) watched.add(start(code)) }, [live, long, code])
  if (lang === 'mermaid' && !live) return <Suspense fallback={null}><Diagram code={code}/></Suspense>
  const folded = long && !open && !live
  const wrapLabel = wrap ? say('줄바꿈 끄기') : say('줄바꿈')
  return <div className={wrap ? 'cb wrapped' : 'cb'}>
    <div className="cbh"><span>{lang || say('글#코드')}</span><span className="gap"/>
      <IconButton name="wrap" label={wrapLabel} aria-pressed={wrap} onClick={() => void save({wrap: !wrap})}/>
      {files && !live && shellCode.test(lang) && <IconButton name="term" label={say('터미널에 넣기')} onClick={() => files.shells.put(typedIn(lang, code))}/>}
      <CopyButton text={code} label={say('코드 복사')}/>
      {files && !live && <IconButton name="more" label={say('다르게 쓰기')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('다르게 쓰기'), [[{name: say('새 파일로 저장…'), icon: 'save', run: () => setSaving(true)}]])}/>}</div>
    {saving && files && <SaveFile text={code} lang={lang} files={files} close={() => setSaving(false)}/>}
    <pre tabIndex={0}><code>{(folded ? lines.slice(0, 20) : lines).map((line, i) => <Row key={i} text={line} diff={diff} pieces={live && i === lines.length - 1 ? undefined : colours?.[i]}/>)}</code></pre>
    {long && !live && <button type="button" className="more" onClick={() => setOpen(folded)}>
      <Icon name={folded ? 'down' : 'up'}/>{folded ? say('{n}줄 더 보기', {n: lines.length - 20}) : say('접기')}</button>}
  </div>
}
