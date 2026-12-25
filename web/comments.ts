import { rangeOf, type PanelComment } from './Code'
import { rangeName } from './comparison'
import { spotName } from './Pin'
import { hideSecrets } from './Secret'
import type { Ran } from './terminalCommands'
import { say } from './text'

// What a comment chip says, and the form the next words carry it in (the server writes the same).
export const commentLine = (c: PanelComment) => c.page ? c.page.errors ? say('페이지 오류') : say('화면 요소') : c.pick ? say('고른 것') : c.canvas || c.picture ? (c.picture ?? say('캔버스 {name}', {name: c.canvas!}))+(c.at ? ' · '+spotName(c.at) : '') : c.path ? c.path+(c.line ? ':'+rangeOf(c.line,c.to) : ' · '+rangeName(c.range))+(c.deleted ? ' '+say('지운 줄') : '')
  : c.plan ? say('계획') : c.side ? say('곁질문의 답') : c.of ? say('‘{name}’의 답', {name: c.of.length > 20 ? c.of.slice(0,20)+'…' : c.of}) : c.text ? say('댓글') : say('인용')
export const commentIcon = (c: PanelComment) => c.page ? c.page.errors ? 'alert' : 'pick' : c.text ? 'comment' : 'quote'
/** What a command of the person's own printed at its end. */
export const ranComment = (ran: Ran): PanelComment => ({path: '', line: 0, range: '', text: '',
  quote: hideSecrets([ran.command, say('종료 코드 {code}', {code: ran.exit}), ran.output().split('\n').slice(-40).join('\n')].join('\n'))})
export const commentWords = (c: PanelComment) => [c.quote.trim(),c.page?.code,c.text].filter(Boolean).join('\n\n')
