/** Copied text with a shape of its own (headings, lists, links, code, tables) as Markdown; plain text gives ''. */
export function fromHtml(html: string): string {
  if (!/<(h[1-6]|strong|b|em|i|a|li|pre|code|table)\b/i.test(html)) return ''
  // Nothing in a parsed document loads or runs.
  return write(new DOMParser().parseFromString(html, 'text/html').body).replace(/[ \t]+\n/g, '\n').replace(/\n{3,}/g, '\n\n').trim()
}

function write(node: Node, bullet = '-'): string {
  if (node.nodeType === Node.TEXT_NODE) return node.textContent!.replace(/\s+/g, ' ')
  if (!(node instanceof HTMLElement)) return ''
  const inside = () => [...node.childNodes].map(child => write(child)).join('')
  const around = (mark: string) => inside().replace(/^(\s*)([^]*?)(\s*)$/, (all, before, text, after) => text ? before + mark + text + mark + after : all)
  const items = (mark: (i: number) => string) => '\n' + [...node.children].map((child, i) => write(child, mark(i))).join('') + '\n'
  switch (node.tagName) {
    case 'H1': case 'H2': case 'H3': case 'H4': case 'H5': case 'H6': return `\n\n${'#'.repeat(+node.tagName[1])} ${inside().trim()}\n\n`
    case 'STRONG': case 'B': return node.style.fontWeight === 'normal' ? inside() : around('**')
    case 'EM': case 'I': return around('*')
    case 'PRE': return fence(node.textContent!)
    case 'CODE': return '`' + node.textContent + '`'
    case 'A': return link(inside().trim(), node.getAttribute('href') || '')
    case 'UL': return items(() => '-')
    case 'OL': return items(i => i + 1 + '.')
    // What a list holds in an item goes under it.
    case 'LI': return `\n${bullet} ${inside().trim().replace(/\n+/g, '\n  ')}`
    case 'BR': return '\n'
    case 'TABLE': return table(node as HTMLTableElement)
    case 'BLOCKQUOTE': return `\n\n${inside().trim().replace(/^/gm, '> ')}\n\n`
    case 'P': case 'DIV': case 'SECTION': case 'ARTICLE': return `\n\n${inside().trim()}\n\n`
    case 'STYLE': case 'SCRIPT': case 'TITLE': case 'META': return ''
  }
  return inside()
}
const fence = (code: string) => '\n\n```\n' + code.trimEnd() + '\n```\n\n'
const link = (text: string, address: string) => /^(https?|mailto):/.test(address) && text && text !== address ? `[${text}](${address})` : text
function table(node: HTMLTableElement) {
  const rows = [...node.rows].map(row => '| ' + [...row.cells].map(cell => cell.textContent!.trim().replace(/\s+/g, ' ').replaceAll('|', '\\|')).join(' | ') + ' |')
  return '\n\n' + [rows[0], '|' + '---|'.repeat(node.rows[0]?.cells.length || 1), ...rows.slice(1)].join('\n') + '\n\n'
}
