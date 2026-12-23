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
