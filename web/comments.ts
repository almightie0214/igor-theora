import { rangeOf, type PanelComment } from './Code'
import { rangeName } from './comparison'
import { spotName } from './Pin'
import { say } from './text'

// What a comment chip says, and the form the next words carry it in (the server writes the same).
export const commentLine = (c: PanelComment) => c.canvas || c.picture ? (c.picture ?? say('캔버스 {name}', {name: c.canvas!}))+(c.at ? ' · '+spotName(c.at) : '') : c.path ? c.path+(c.line ? ':'+rangeOf(c.line,c.to) : ' · '+rangeName(c.range))+(c.deleted ? ' '+say('지운 줄') : '')
  : c.plan ? say('계획') : c.side ? say('곁질문의 답') : c.of ? say('‘{name}’의 답', {name: c.of.length > 20 ? c.of.slice(0,20)+'…' : c.of}) : c.text ? say('댓글') : say('인용')
export const commentWords = (c: PanelComment) => [c.quote.trim(),c.text].filter(Boolean).join('\n\n')
