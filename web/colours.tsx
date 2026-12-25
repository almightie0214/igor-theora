import { useEffect, useMemo, useSyncExternalStore, type ReactNode } from 'react'
import type { HLJSApi } from 'highlight.js'

/** Some words of a line of code and what the grammar of its language calls them. */
export type Piece = [kind: string, words: string]

// The grammars load when code first shows. Until then it is plain.
let grammars: HLJSApi | undefined, asked = false
const waiting = new Set<() => void>()
const subscribe = (tell: () => void) => { waiting.add(tell); return () => { waiting.delete(tell) } }
function load() {
  if (asked) return
  asked = true
  import('./hljs').then(m => { grammars = m.default; waiting.forEach(tell => tell()) }, () => { asked = false })
}

const signs: Record<string, string> = {amp: '&', lt: '<', gt: '>', quot: '"', '#x27': "'"}
/** Cuts what the grammars wrote into lines. A piece is of the innermost thing it stands in. */
function linesOf(html: string) {
  const lines: Piece[][] = [[]], open: string[] = []
  for (const [, kind, shut, words] of html.matchAll(/<span class="([^"]*)">|(<\/span>)|([^<]+)/g)) {
    if (kind !== undefined) open.push(kind)
    else if (shut) open.pop()
    else for (const [i, part] of words.replace(/&(amp|lt|gt|quot|#x27);/g, (_, sign) => signs[sign]).split('\n').entries()) {
      if (i) lines.push([])
      if (part) lines.at(-1)!.push([open.at(-1) ?? '', part])
    }
  }
  return lines
}

const most = 5000
/** The colours of code line by line, or nothing while they are not known, for a language no grammar is there for, and for very long code. */
export function useColours(code: string, language: string): Piece[][] | undefined {
  const known = useSyncExternalStore(subscribe, () => grammars), wanted = !!code && !!language
  useEffect(() => { if (wanted) load() }, [wanted])
  return useMemo(() => {
    if (!wanted || !known?.getLanguage(language) || code.split('\n', most + 1).length > most) return
    return linesOf(known.highlight(code, {language, ignoreIllegals: true}).value)
  }, [known, code, language, wanted])
}

const text = (lines: {kind: string; text: string}[], without: string) => lines.filter(l => l.kind !== without).map(l => l.kind === 'h' ? '' : l.text).join('\n')
/** The colours of the lines of a change. What was and what is are each read as one text, so that a comment over many lines stays one. */
export function useChangeColours(lines: {kind: string; text: string}[], language: string): (Piece[] | undefined)[] {
  const now = useColours(useMemo(() => text(lines, 'd'), [lines]), language)
  const was = useColours(useMemo(() => lines.some(l => l.kind === 'd') ? text(lines, 'a') : '', [lines]), language)
  return useMemo(() => {
    let before = 0, after = 0
    return lines.map(({kind}) => {
      const pieces = kind === 'd' ? was?.[before] : now?.[after]
      if (kind !== 'a') before++
      if (kind !== 'd') after++
      return pieces
    })
  }, [lines, now, was])
}

/** Draws words that stand in a line from a place on in the colours of the line. */
export function painted(words: string, pieces?: Piece[], from = 0): ReactNode {
  if (!pieces) return words
  const out: ReactNode[] = [], end = from + words.length
  let at = 0
  for (const [kind, piece] of pieces) {
    const part = piece.slice(Math.max(0, from - at), Math.max(0, end - at))
    if (part) out.push(kind ? <span key={at} className={kind}>{part}</span> : part)
    at += piece.length
  }
  return out
}

const names: Record<string, string> = {htm: 'html', jsonl: 'json', jsonc: 'json', mdx: 'md', psm1: 'ps1', psd1: 'ps1', gradle: 'kotlin'}
/** The language a file is written in, by its name. */
export function languageOf(path: string) {
  const name = path.split(/[\\/]/).pop()!.toLowerCase(), ending = name.split('.').pop()!
  return name === 'go.mod' ? 'go' : names[ending] ?? ending
}
