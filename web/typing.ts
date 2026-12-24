import type { Screen } from './route'
import type { Ran } from './terminalCommands'

/** A command as a shell gets it, for the person to run: without the ends of lines after it and what would work the screen or answer the shell. */
export function commandText(text: string) {
  const command = text.replace(/\r\n?/g, '\n').replace(/(?![\n\t])\p{Cc}/gu, '').trim()
  // A tab would ask the shell to complete the word before it.
  return command.includes('\n') ? command : command.replaceAll('\t', ' ')
}

/** Where a command that runs comes from. */
export interface Run {
  /** Hears of its end, from a shell that tells it. */
  ended: (ran: Ran) => void
  /** It did not run: the words go back. */
  back: () => void
}
/** What a shell gets to type. */
export interface Typed {
  command: string
  /** Has it run too. elsewhere: this shell is not free after all. */
  run?: Run & {elsewhere: () => void}
  /** Tells the person, when they are to run it, what it waits for. */
  told?: string
}
/** Which shell of which run of the console. */
export type Place = Pick<Screen, 'conversation' | 'run' | 'shell'>
const keyOf = ({conversation, run, shell}: Place) => [conversation, run, shell].join('/')

const waiting = new Map<string, Typed>(), told = new Set<() => void>()
/** Keeps a command until the screen of its shell is there to put it in. */
export function typeInto(shell: Place, typed: Typed) {
  waiting.set(keyOf(shell), typed)
  told.forEach(tell => tell())
}
/** Takes the command that waits for a shell. */
export function typedFor(shell: Place) {
  const key = keyOf(shell), typed = waiting.get(key)
  waiting.delete(key)
  return typed
}
export function onTyped(tell: () => void) { told.add(tell); return () => { told.delete(tell) } }

/** A command that runs for the message box, until its screen shows that it ended. began: as the shell itself tells the command. */
interface Errand { command: string; began?: boolean; ended: (ran: Ran) => void }
const errands = new Map<string, Errand>()
export const errandOf = (shell: Place) => errands.get(keyOf(shell))
export const sendErrand = (shell: Place, errand: Errand) => { errands.set(keyOf(shell), errand) }
export const endErrand = (shell: Place) => { errands.delete(keyOf(shell)) }
/** Whether the shell has a command from the message box, or is about to. */
export const busy = (shell: Place) => !!waiting.get(keyOf(shell))?.run || errands.has(keyOf(shell))
