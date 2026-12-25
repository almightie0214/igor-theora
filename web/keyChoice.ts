import { actionIds, actions, keyFor, keysOf, type ActionId, type KeyChoices } from './actions'
import { inApp } from './Desktop'
import { say } from './text'

// What a browser does by itself, without telling the page or whatever the page says.
const browsers = /^Ctrl\+(?:Shift\+)?(?:[TWN\d=-]|Tab)$/
// What a person writes with.
const writing = /^Ctrl\+(?:Shift\+)?(?:[CVXAZY]|Backspace|Delete|Left|Right|Up|Down|Home|End)$/
/** Acts whose key is read by the part of the screen that has the focus, or that share the key Escape in an order. */
export const isFixed = (id: ActionId) => !!actions[id].told || id === 'stop'
/** An act the console gave no key. */
export const isBare = (id: ActionId) => !actions[id].key && !actions[id].app

/** Why the key cannot be given to anything, or the act that has it already. */
export function barred(id: ActionId, key: string): {why: string; by?: ActionId} | undefined {
  if (!/^(?:Ctrl|Alt)\+/.test(key) && !/^(?:Shift\+)?F\d+$/.test(key)) return {why: say('Ctrl이나 Alt를 함께 누르거나 F1~F12를 누르세요')}
  if (writing.test(key)) return {why: say('글을 쓸 때 쓰는 키입니다')}
  if (!inApp() && browsers.test(key)) return {why: say('브라우저가 쓰는 키입니다')}
  const told = actionIds.find(other => actions[other].told && (['enter', 'ctrl-enter'] as const).some(send => keyFor(other, send).replace(/1~9$/, () => /\d$/.exec(key)?.[0] ?? '') === key))
  if (told) return {why: say('‘{name}’에 정해진 키입니다', {name: actions[told].name})}
  // One place of the screen can use a key that another place uses too, but not one that is heard everywhere.
  const by = actionIds.find(other => other !== id && !actions[other].told && (keysOf(other).key === key || inApp() && keysOf(other).app === key)
    && (!actions[id].only || !actions[other].only || actions[id].only === actions[other].only) && !(actions[id].key === key && actions[other].key === key))
  return by && {why: say('‘{name}’에서 씁니다', {name: actions[by].name}), by}
}

/** The choices once the act has this key, empty for none. What is as it was at first is not kept. */
export function withKey(choices: KeyChoices, id: ActionId, key: string): KeyChoices {
  const {[id]: own, ...rest} = choices, first = actions[id]
  if (key === (first.app && inApp() ? first.app : first.key ?? '')) return rest
  return {...rest, [id]: key && browsers.test(key) ? {...own, app: key} : {key}}
}
/** Takes the key from the act that has it. */
export function without(choices: KeyChoices, id: ActionId, key: string): KeyChoices {
  const now = keysOf(id)
  return {...choices, [id]: {key: now.key === key ? '' : now.key ?? '', app: now.app === key ? '' : now.app}}
}
