import { conversationPath, taskPath } from './api'
import { inApp } from './Desktop'
import { readScreen } from './route'
import { say } from './text'
import { copyAndSay } from './Toast'

/** Copies the address of a place in the console. That of the app stays right when the console gets another port. */
export function copyLink(path: string) {
  const address = (inApp() ? 'theora:/' : location.origin) + path
  return copyAndSay(address, undefined, say('주소를 복사했습니다') + ' · ' + address)
}

/** Reads such an address where a person pasted it, whichever port the console had then. */
export function readLink(text: string) {
  const path = /^(?:theora:\/|https?:\/\/[^/\s]+)(\/(?:c|task)\/[^\s?]+)(?:\?\S*)?$/.exec(text.trim())?.[1]
  const {conversation, id, hash} = readScreen(path ?? '')
  return path === undefined ? undefined : {conversation, id, path: conversation || id ? (id ? taskPath(id, conversation) : conversationPath(conversation)) + hash : ''}
}

// A run of these letters starts a path segment or belongs to the sentence.
// The alternatives are disjoint, and a run cannot split into shorter matches.
const scripts = String.raw`\p{Script=Hangul}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Han}`
const segment = String.raw`(?<=/)[${scripts}]+(?=[\s\w./?#%&=:+~!$'()*,;@-]|$)`
const body = (exclude: string) => String.raw`(?:[^\s<>"\x60・—“”‘’…\u3000-\u303f\uff01-\uff60\uffe0-\uffe6${scripts}${exclude}]|${segment})+`
export const plainURL = String.raw`(?:https?|theora)://${body(String.raw`'(){}|\\^`)}(?<=[\p{L}\p{M}\p{N}_/#=&%+-])`
const markdownURL = new RegExp('^https?://' + body(''), 'iu')

/** Markdown allows parentheses inside a URL. Leave trailing marks and unmatched closing parentheses outside. */
export function readURL(text: string) {
  const url = markdownURL.exec(text)?.[0]
  if (!url) return
  let extra = 0, end = url.length
  for (const c of url) {
    if (c === '(') extra--
    if (c === ')') extra++
  }
  while (end) {
    const c = url[end - 1]
    if (c === ')' && extra > 0) extra--
    else if (!"?!.,:;*_'~".includes(c)) break
    end--
  }
  return url.slice(0, end)
}
