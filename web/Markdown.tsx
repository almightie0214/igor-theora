import { createContext, createElement, Fragment, lazy, memo, Suspense, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useAnnounce } from '@astryxdesign/core/hooks'
import type { MarkedToken, Token, Tokens } from 'marked'
import { conversationEndpoint } from './api'
import { CodeBlock, Live } from './CodeBlock'
import { pathFrom, rawUrl, type FileText } from './files'
import { Icon } from './icons'
import { Viewer } from './ImageViewer'
import { Link } from './Link'
import { read, settled, type Formula as FormulaToken, type Note, type NoteRef } from './marks'
import { Leads, links, targetOf, type Target } from './open'
import { usePreferences, type Preferences } from './preferences'
import { hideSecrets, withSecrets } from './Secret'
import { Table, type Cell } from './Table'
import { say } from './text'
import { useRead } from './useRead'

const Formula = lazy(() => import('./Formula'))

type Known = MarkedToken | FormulaToken | Note | NoteRef
/** The footnotes of the text, by the name a mark gives. */
const Notes = createContext<Note[]>([])
/** The words are those of a link, so what they name is no link of its own. */
const Linked = createContext(false)

/** Words of an answer being written are elements of their own, so that each fades in once, as it comes. */
function Words({text}: {text: string}) {
  const live = useContext(Live), {smooth} = usePreferences()
  return live && smooth ? text.split(/(?<=\s)/).map((word, i) => <span className="fresh" key={i}>{word}</span>) : text
}
function Links({text}: {text: string}) {
  const {files} = useContext(Leads), linked = useContext(Linked)
  const out: ReactNode[] = []
  let last = 0
  for (const m of linked ? [] : text.matchAll(links)) {
    const to = targetOf(m[0])
    if (!to || (to.kind === 'file' || to.kind === 'folder') && !files) continue
    out.push(<Words key={last} text={text.slice(last, m.index)}/>, <Link key={'at' + m.index} to={to}/>)
    last = m.index + m[0].length
  }
  return <>{out}<Words key={last} text={text.slice(last)}/></>
}

function plainPath(address: string) {
  try { return decodeURI(address) } catch { return address /* The name holds a bare percent sign. */ }
}

function CodeSpan({text}: {text: string}) {
  const linked = useContext(Linked), to = linked || hideSecrets(text) !== text ? undefined : targetOf(text)
  if (to) return <Link to={to}/>
  return <>{/^#(?:[0-9a-f]{6}|[0-9a-f]{8})$/i.test(text) && <span className="swatch" style={{background: text}}/>}
    {withSecrets(text, part => part && <code>{part}</code>)}</>
}

function Anchor({token}: {token: Tokens.Link}) {
  const {files} = useContext(Leads), file = files?.folder !== undefined && !/^(?:[a-z][\w+.-]+:|#)/i.test(token.href)
  const to: Target | undefined = file ? {kind: 'file', path: pathFrom(files!.folder!, plainPath(token.href.replace(/[?#].*/, '')))} : targetOf(token.href), words = <Inline tokens={token.tokens}/>
  return to ? <Link to={to}><Linked value={true}>{words}</Linked></Link> : words
}

/** about is what a comment on it calls it. */
function Drawn({url, name, about}: {url: string; name: string; about?: string}) {
  const [big, setBig] = useState(false)
  return <><button type="button" className="local-img" onClick={() => setBig(true)}><img src={url} alt={name || say('그림')} referrerPolicy="no-referrer"/></button>
    {big && <Viewer images={[{url, name: name || say('그림'), about}]} close={() => setBig(false)}/>}</>
}
/** A picture file of this computer. One that cannot be shown stays a link, with the reason. */
function LocalPicture({path, name}: {path: string; name: string}) {
  const {conversation = '', folder} = useContext(Leads).files ?? {}
  if (folder !== undefined) path = pathFrom(folder, path)
  const file = useRead<FileText>(conversation && conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}), 0), {type = '', text, modified} = file?.data ?? {}
  const url = type.startsWith('image/') ? rawUrl(conversation, path, modified) : /\.svg$/i.test(path) && text && 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(text)
  const wrong = file?.error || file?.data?.gone && say('파일이 없습니다')
  return url ? <Drawn url={url} name={name} about={path}/> : <>{file && <Icon name="image"/>} <Link to={{kind: 'file', path}}>{name || undefined}</Link>{wrong && <span className="dim"> · {wrong}</span>}</>
}
/** Asking for a picture tells its address to whoever keeps it, and a model misled by a text could write a secret there.
 * So one on the web comes only when the person asks for it. */
function WebPicture({url, name}: {url: string; name: string}) {
  const [wanted, setWanted] = useState(false)
  return wanted ? <Drawn url={url} name={name} about={url}/> : <span className="remote-img"><Icon name="image"/><code title={url}>{url}</code>
    <button type="button" className="btn" onClick={() => setWanted(true)}>{say('그림 불러오기')}</button></span>
}
function Picture({token}: {token: Tokens.Image}) {
  const {href, text} = token
  if (/^https?:/i.test(href)) return <WebPicture url={href} name={text}/>
  if (/^data:image\//i.test(href)) return <Drawn url={href} name={text}/>
  return <LocalPicture path={plainPath(href.replace(/^file:\/\/\/?(?=[A-Za-z]:|\/)/i, ''))} name={text}/>
}

function NoteMark({id}: {id: string}) {
  const note = useContext(Notes).find(n => n.id === id)
  if (!note) return <>[^{id}]</>
  return <sup><button type="button" title={plain(note.tokens)} onClick={e => e.currentTarget.closest('.markdown')!.querySelector(`[data-note="${CSS.escape(id)}"]`)?.scrollIntoView({block: 'nearest'})}>{id}</button></sup>
}

const Inline = ({tokens}: {tokens: Token[]}) => tokens.map((token, i) => <Span key={i} token={token as Known}/>)
function Span({token}: {token: Known}) {
  switch (token.type) {
    case 'text': return token.tokens ? <Inline tokens={token.tokens}/> : withSecrets(token.text, part => <Links text={part}/>)
    case 'escape': return token.text
    case 'codespan': return <CodeSpan text={token.text}/>
    case 'strong': case 'em': case 'del': return createElement(token.type, null, <Inline tokens={token.tokens}/>)
    case 'br': return <br/>
    case 'link': return <Anchor token={token}/>
    case 'image': return <Picture token={token}/>
    case 'math': return <Suspense fallback={<code>{token.text}</code>}><Formula text={token.text} display={token.display}/></Suspense>
    case 'noteRef': return <NoteMark id={token.id}/>
    default: return token.raw
  }
}
/** What the words say without their marks. */
const plain = (tokens: Token[]): string => (tokens as Known[]).map(token => token.type === 'br' ? ' ' : 'tokens' in token && token.tokens ? plain(token.tokens) : 'text' in token ? token.text : token.raw).join('')

function Item({item}: {item: Tokens.ListItem}) {
  // Without a blank line around it, an item's words are no paragraph.
  const body = item.tokens.filter(token => token.type !== 'checkbox').map((token, i) => token.type === 'text' ? <Span key={i} token={token as Known}/> : <Block key={i} token={token as Known}/>)
  if (!item.task) return <li>{body}</li>
  return <li><span className={item.checked ? 'tick on' : 'tick'} role="img" aria-label={item.checked ? say('마침') : say('남음')}>{item.checked && <Icon name="check"/>}</span><div>{body}</div></li>
}

/** One part of a text. While an answer is written only its last part changes, so the others are not drawn again. */
const Block = memo(function Block({token}: {token: Known}) {
  switch (token.type) {
    case 'space': case 'def': case 'note': return null
    case 'hr': return <hr/>
    case 'paragraph': return <p><Inline tokens={token.tokens}/></p>
    case 'heading': return createElement('h' + token.depth, null, <Inline tokens={token.tokens}/>)
    case 'blockquote': return <blockquote><Blocks tokens={token.tokens}/></blockquote>
    case 'code': {
      const lang = token.lang?.split(/\s/)[0] ?? ''
      return lang === 'math' ? <Suspense fallback={null}><Formula text={token.text} display/></Suspense> : <CodeBlock lang={lang} code={token.text}/>
    }
    case 'list': {
      const items = token.items.map((item, i) => <Item key={i} item={item}/>)
      return token.ordered ? <ol start={token.start === 1 ? undefined : Number(token.start)}>{items}</ol> : <ul className={token.items.some(item => item.task) ? 'tasks' : undefined}>{items}</ul>
    }
    case 'table': {
      const cell = ({tokens}: Tokens.TableCell): Cell => ({text: plain(tokens), body: <Inline tokens={tokens}/>})
      return <Table head={token.header.map(cell)} rows={token.rows.map(row => row.map(cell))} align={token.align}/>
    }
    default: return <p><Span token={token}/></p>
  }
}, (a, b) => a.token.raw === b.token.raw)
const Blocks = ({tokens}: {tokens: Token[]}) => tokens.map((token, i) => <Block key={i} token={token as Known}/>)

export const Markdown = memo(function Markdown({text}: {text: string}) {
  const tokens = useMemo(() => read(text), [text])
  const notes = tokens.filter(token => token.type === 'note') as unknown as Note[]
  return <Notes value={notes}><div className="markdown"><Blocks tokens={tokens}/>
    {!!notes.length && <div className="fnotes">{notes.map(note => <div key={note.id} data-note={note.id}>{note.id}. <Inline tokens={note.tokens}/></div>)}</div>}</div></Notes>
})

/** Tells a screen reader the answer being written a paragraph at a time: letter by letter it would never finish a sentence. */
export function ReadAloud({text, ended}: {text: string; ended: boolean}) {
  const announce = useAnnounce()
  // Paragraphs that came before this page did are not read out.
  const told = useRef(Math.max(0, text.lastIndexOf('\n\n')))
  useEffect(() => {
    // A reply begun again replaces the words told so far.
    if (text.length < told.current) told.current = 0
    const end = ended ? text.length : text.lastIndexOf('\n\n')
    if (end <= told.current) return
    announce(hideSecrets(read(text.slice(told.current, end)).map(token => plain([token])).join('\n').trim()))
    told.current = end
  }, [text, ended, announce])
  return null
}

const pace = {letter: 28, word: 55, paragraph: 100}
/** Where the shown words end next. The further the model is ahead, the longer the step, so the screen never falls far behind. */
function next(text: string, shown: number, unit: Preferences['reveal']) {
  if (unit === 'paragraph') return Math.max(shown, text.lastIndexOf('\n\n'))
  const step = shown + Math.ceil((text.length - shown) / 8)
  if (unit === 'letter') return Math.min(text.length, Math.max(step, shown + 2))
  const end = text.slice(step).search(/\s/)
  return end < 0 ? text.length : step + end
}
/** An answer still being written. Its words come out in the unit the person chose, whatever pieces the model sends. */
export function LiveMarkdown({text}: {text: string}) {
  const {reveal} = usePreferences()
  // Words that came before this page did are there at once.
  const [shown, setShown] = useState(text.length)
  if (shown > text.length) setShown(text.length)
  const latest = useRef(text)
  latest.current = text
  const behind = shown < text.length
  useEffect(() => {
    if (!behind) return
    const timer = setInterval(() => setShown(n => next(latest.current, n, reveal)), pace[reveal])
    return () => clearInterval(timer)
  }, [behind, reveal])
  return <Live value={true}><Markdown text={settled(text.slice(0, shown))}/></Live>
}
