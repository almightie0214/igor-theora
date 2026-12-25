import { conversationEndpoint } from './api'
import { download } from './download'
import type { Shape } from './icons'

/** A file as the server reads it for the screen. */
export interface FileText {
  path: string; text?: string
  /** A notebook as Markdown. */
  drawn?: string
  /** What the browser shows by itself, such as image/png. */
  type?: string
  binary?: boolean; size: number; modified: number; truncated: boolean; gone?: boolean
}

export const base = (path: string) => path.split(/[\\/]/).pop()!
export const size = (n: number) => n < 1024 ? n + 'B' : n < 1 << 20 ? Math.round(n / 1024) + 'KB' : (n / (1 << 20)).toFixed(1) + 'MB'
export const fileShape = (path: string): Shape => /\.(png|jpe?g|gif|webp|svg|bmp|ico|avif)$/i.test(path) ? 'image'
  : /\.(mp3|wav|flac|m4a|ogg|opus)$/i.test(path) ? 'music' : /\.(mp4|m4v|webm|mov|mkv|avi)$/i.test(path) ? 'film' : 'file'

/** Where the bytes of a file are read. The time it was changed makes the browser ask again for one that is not the same any more. */
export const rawUrl = (conversation: string, path: string, modified?: number) =>
  conversationEndpoint(conversation) + '/raw?' + new URLSearchParams({path, ...modified && {at: String(modified)}})
export const getFile = (conversation: string, path: string) => download(base(path), rawUrl(conversation, path))

export const isAbsolute = (path: string) => /^(?:[A-Za-z]:[\\/]|[\\/])/.test(path)
/** A path as the project names it. One outside keeps its own form. */
export function inProject(path: string, repo: string) {
  const plain = (s: string) => s.replaceAll('\\', '/'), root = plain(repo).replace(/\/$/, '') + '/'
  if (plain(path).toLowerCase().startsWith(root.toLowerCase())) return plain(path).slice(root.length)
  return isAbsolute(path) ? path : plain(path)
}
/** A path that a file names, seen from the folder the file is in. */
export function pathFrom(folder: string, path: string) {
  if (isAbsolute(path)) return path
  const parts = folder.split(/[\\/]/).filter((part, i) => part || !i && folder)
  for (const part of path.split(/[\\/]/)) {
    if (part === '..' && parts.length && parts.at(-1) !== '..') parts.pop()
    else if (part && part !== '.') parts.push(part)
  }
  return parts.join('/')
}

/** The cells of a table written with commas or tabs, up to a number of rows. */
export function cellsOf(text: string, separator: string, most: number) {
  const cell = new RegExp(`(?:"((?:[^"]|"")*)"|([^${separator}\\r\\n]*))(${separator}|\\r?\\n|$)`, 'y'), rows: string[][] = [[]]
  text = text.replace(/^\ufeff/, '').replace(/\r?\n$/, '')
  for (let m = cell.exec(text); m; m = cell.exec(text)) {
    rows.at(-1)!.push(m[1]?.replaceAll('""', '"') ?? m[2])
    if (!m[3] || m[3] !== separator && rows.length === most) break
    if (m[3] !== separator) rows.push([])
  }
  return rows
}
