import { memo, useLayoutEffect, useRef, type ComponentProps, type PointerEvent, type ReactNode, type RefObject } from 'react'
import { conversationEndpoint, request } from './api'
import { languageOf, painted, useColours } from './colours'
import { DraftArea } from './DraftArea'
import { fileNamed } from './looking'
import { fromHtml } from './paste'
import { hideSecrets } from './Secret'
import { hideTip, showTip } from './Tips'

/** The description of each skill, by name. */
export type Skills = Map<string, string>
const Faint = ({children}: {children: ReactNode}) => <span className="mk">{children}</span>
const reference = (word: string) => <span className="ref" data-ref={word}>{word}</span>
// What a mark does to the words it holds. The marks themselves stay, only fainter, so every letter keeps its place.
const marks: [RegExp, (word: string, skills: Skills) => ReactNode][] = [
  [/`[^`]+`/g, word => <span className="co"><Faint>`</Faint>{word.slice(1, -1)}<Faint>`</Faint></span>],
  [/\*\*[^*]+\*\*/g, word => <><Faint>**</Faint><span className="bo">{word.slice(2, -2)}</span><Faint>**</Faint></>],
  [/(?<=^|\s)@[^\s@]+/g, reference],
  [/(?<=^|\s)\/[\w:-]+(?=\s|$)/g, (word, skills) => skills.has(word.slice(1)) ? reference(word) : word],
]

function paint(text: string, skills: Skills, from = 0): ReactNode[] {
  if (from === marks.length) return [text]
  const [mark, draw] = marks[from], out: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(mark)) {
    out.push(...paint(text.slice(last, m.index), skills, from + 1), draw(m[0], skills))
    last = m.index + m[0].length
  }
  return [...out, ...paint(text.slice(last), skills, from + 1)]
}
const Line = memo(function Line({line, skills}: {line: string; skills: Skills}) {
  const [, start, rest] = /^(#{1,6}\s|>\s?|\s*(?:[-*]|\d+\.)\s)?(.*)$/s.exec(line)!
  return <>{start && <Faint>{start}</Faint>}<span className={start?.startsWith('#') ? 'bo' : start?.startsWith('>') ? 'qu' : undefined}>{...paint(rest, skills)}</span>{'\n'}</>
})

/** The text box, with the same words painted behind it. The browser's own box takes the typing, so Korean input and
 * undo work as in any other; its letters are clear and only its caret shows. */
export function WordBox({value, skills, command, conversation, attach, pasteWords, ref, ...props}: Omit<ComponentProps<'textarea'>, 'value' | 'ref' | 'onPaste'> & {
  value: string; skills: Skills; ref: RefObject<HTMLTextAreaElement | null>
  /** The words are a command, where no mark means anything. */
  command?: boolean
  /** The conversation whose files a reference names. */
  conversation?: string
  attach: (files: File[]) => void
  /** Takes words too long for the box. */
  pasteWords: (text: string) => boolean
}) {
  const painted = useRef<HTMLDivElement>(null)
  const over = useRef('')
  const follow = () => { if (painted.current && ref.current) painted.current.scrollTop = ref.current.scrollTop }
  useLayoutEffect(follow)
  function leave() {
    if (over.current) hideTip()
    over.current = ''
  }
  // The words behind take no pointer, so the reference under it is found by place.
  function hover(e: PointerEvent) {
    if (e.pointerType !== 'mouse') return
    const inside = (r: DOMRect) => e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom
    const el = [...painted.current!.querySelectorAll<HTMLElement>('.ref')].find(el => [...el.getClientRects()].some(inside))
    const name = el?.dataset.ref || ''
    if (name === over.current) return
    leave()
    over.current = name
    const show = (words: ReactNode, look?: 'code-tip') => {if (words && over.current === name && el!.isConnected) showTip({at: el!.getBoundingClientRect(), words, look})}
    if (name.startsWith('/')) show(skills.get(name.slice(1)))
    // A name that leads nowhere has nothing to show.
    else if (name && conversation) void firstLines(conversation, name.slice(1)).then(words => show(words, 'code-tip'), () => {})
  }
  return <div className="edit">
    <div className="mirror" ref={painted} aria-hidden="true">{command ? value + '\n' : value.split('\n').map((line, i) => <Line key={i} line={line} skills={skills}/>)}</div>
    <DraftArea {...props} ref={ref} value={value} onScroll={follow} onPointerMove={hover} onPointerLeave={leave} onPaste={e => {
      if (props.readOnly) return
      const text = e.clipboardData.getData('text/plain'), html = fromHtml(e.clipboardData.getData('text/html'))
      const files = [...e.clipboardData.files]
      if (!html && files.length) attach(files)
      else if (pasteWords(html || text)) leave()
      // The browser's own step keeps the paste in the box's undo list.
      else if (html) document.execCommand('insertText', false, html)
      else return
      e.preventDefault()
    }}/>
  </div>
}

async function firstLines(conversation: string, name: string): Promise<ReactNode> {
  const {path, line = 1} = fileNamed(name)
  const {text} = await request<{text?: string}>(conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}))
  return text && <><b>{path}</b><Start code={text.split('\n').slice(line - 1, line + 8).map(line => hideSecrets(line).slice(0, 60)).join('\n')} language={languageOf(path)}/></>
}
function Start({code, language}: {code: string; language: string}) {
  const colours = useColours(code, language)
  return code.split('\n').map((line, i) => <span key={i}>{painted(line, colours?.[i])}{'\n'}</span>)
}
