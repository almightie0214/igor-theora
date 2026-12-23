import { Marked, type Token, type Tokens } from 'marked'

export interface Formula { type: 'math'; raw: string; text: string; display: boolean }
export interface Note { type: 'note'; raw: string; id: string; tokens: Token[] }
export interface NoteRef { type: 'noteRef'; raw: string; id: string }

// Nothing here can match one text in two ways: the text comes from a model and may be long.
const strong = /^\*\*(?![\s*])((?:`[^`\n]*`|`(?![^`\n]*`)|[^*`]|\*(?!\*))+?)(?<!\s)\*\*(?!\*)/
const emphasis = /^\*(?![\s*])((?:`[^`\n]*`|`(?![^`\n]*`)|[^*`\n])+?)(?<!\s)\*(?!\*)/
const formulas = [/^\$\$([^$]+?)\$\$/, /^\$(?![\s$])((?:\\.|[^$\\\n])+?)(?<!\s)\$(?![\w$])/, /^\\\((.+?)\\\)/s, /^\\\[(.+?)\\\]/s]
const formula = (raw: string, text: string, display: boolean): Formula => ({type: 'math', raw, text: text.trim(), display})
const escaped = (text: string) => text.replace(/[&<>"]/g, c => '&#' + c.charCodeAt(0) + ';')

/** Reads answers as GitHub does, but for what goes wrong beside Korean and for HTML, which stays text. */
const marked = new Marked({
  gfm: true, breaks: true,
  tokenizer: {
    // The standard leaves bold open when a bracket comes before the closing mark and a Korean particle after it.
    emStrong(src) {
      const m = strong.exec(src) ?? emphasis.exec(src)
      return m ? {type: m[0].startsWith('**') ? 'strong' : 'em', raw: m[0], text: m[1], tokens: this.lexer.inlineTokens(m[1])} as Tokens.Strong : false
    },
    // One tilde is a range, as in "1~3 and 5~7".
    del: src => src.startsWith('~~') ? false : undefined,
    // An address ends where Korean begins, for a particle follows it without a space.
    url(src) {
      let href = /^https?:\/\/[^\s<>"`\u0080-\uffff]+/i.exec(src)?.[0]
      if (!href) return
      for (let cut = ''; cut !== href;) {
        cut = href
        href = href.replace(/[?!.,:;*_'~]+$/, '')
        if (href.endsWith(')') && href.split(')').length > href.split('(').length) href = href.slice(0, -1)
      }
      return {type: 'link', raw: href, href, text: href, tokens: [{type: 'text', raw: href, text: href, escaped: false}]}
    },
    html: () => undefined,
    tag(src) {
      const raw = /^<br\s*\/?>/i.exec(src)?.[0]
      return raw ? {type: 'br', raw} as unknown as Tokens.Tag : undefined
    },
  },
  extensions: [{
    name: 'note', level: 'block', childTokens: ['tokens'],
    // What may follow a paragraph's line at once. Models start a list at any number there; the standard takes only 1.
    start: src => src.search(/(?<=\n)(?:\[\^[^\]\s]+\]:|\$\$|\\\[|\d{1,9}[.)] )/),
    tokenizer(src) {
      const m = /^\[\^([^\]\s]+)\]:[ \t]*((?:[^\n]|\n(?!\n|\[\^))+)(?:\n+|$)/.exec(src)
      return m ? {type: 'note', raw: m[0], id: m[1], tokens: this.lexer.inlineTokens(m[2])} : undefined
    },
    renderer(token) { return `<p>${escaped(token.id)}. ${this.parser.parseInline(token.tokens!)}</p>` },
  }, {
    name: 'noteRef', level: 'inline', start: src => src.indexOf('[^'),
    tokenizer(src) {
      const m = /^\[\^([^\]\s]+)\]/.exec(src)
      return m ? {type: 'noteRef', raw: m[0], id: m[1]} : undefined
    },
    renderer: token => `<sup>${escaped(token.id)}</sup>`,
  }, {
    name: 'mathBlock', level: 'block',
    tokenizer(src) {
      const m = /^(?:\$\$([^$]+?)\$\$|\\\[(.+?)\\\])[ \t]*(?:\n+|$)/s.exec(src)
      return m ? formula(m[0], m[1] ?? m[2], true) : undefined
    },
  }, {
    name: 'math', level: 'inline', start: src => src.search(/\$|\\[([]/),
    tokenizer(src) {
      for (const pattern of formulas) {
        const m = pattern.exec(src)
        if (m) return formula(m[0], m[1], false)
      }
    },
    renderer: token => escaped(token.raw.trim()),
  }],
})

export const read = (text: string) => marked.lexer(text)
/** The words as another program pastes them, with their headings, lists and tables. */
export const toHtml = (text: string) => marked.parse(text, {async: false})

/** The words of an answer still being written, with its open marks closed or held back, so that no bare mark flashes by. */
export function settled(text: string) {
  // The parser closes an open code block by itself, and nothing in it is a mark.
  if ((text.match(/^\s*```/gm) ?? []).length % 2) return text.replace(/\n\s*`{1,2}$/, '')
  const at = text.lastIndexOf('\n\n') + 1
  let tail = text.slice(at).replace(/(^|\n)[ \t]*(?:[-=*+#>`]+|\d{1,9}[.)]?)[ \t]*$/, '$1')
  // A table's first lines read as a row of bars until its rows come.
  if (/^\n?\|[^\n]*(?:\n[|:\- \t]*)?$/.test(tail)) tail = ''
  tail = tail.replace(/!?\[([^\]\n]*)\]\([^)\n]*$/, '$1').replace(/(?<![*\s])\*$/, '*'.repeat(tail.endsWith('**') ? 1 : 0))
  const bare = tail.replace(/`[^`\n]*`/g, '')
  if (bare.includes('`')) tail = tail.endsWith('`') ? tail.slice(0, -1) : tail + '`'
  else if (bare.split('$$').length % 2 === 0) tail = tail.slice(0, tail.lastIndexOf('$$'))
  else for (const mark of ['~~', '**']) {
    if (bare.split(mark).length % 2 === 0) tail = tail.endsWith(mark) ? tail.slice(0, -2) : tail.trimEnd() + mark
  }
  return text.slice(0, at) + tail
}
