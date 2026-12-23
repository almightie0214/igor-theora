import type { Screen } from './route'

/** A command as a shell gets it, for the person to run: without the ends of lines after it and what would work the screen or answer the shell. */
export function commandText(text: string) {
  const command = text.replace(/\r\n?/g, '\n').replace(/(?![\n\t])\p{Cc}/gu, '').trim()
  // A tab would ask the shell to complete the word before it.
  return command.includes('\n') ? command : command.replaceAll('\t', ' ')
}

const waiting = new Map<string, string>(), told = new Set<() => void>()
/** Which shell of which run of the console. */
export type Place = Pick<Screen, 'conversation' | 'run' | 'shell'>
const keyOf = ({conversation, run, shell}: Place) => [conversation, run, shell].join('/')
/** Keeps a command until the screen of its shell is there to put it in. */
export function typeInto(shell: Place, command: string) {
  waiting.set(keyOf(shell), command)
  told.forEach(tell => tell())
}
/** Takes the command that waits for a shell. */
export function typedFor(shell: Place) {
  const key = keyOf(shell), command = waiting.get(key)
  waiting.delete(key)
  return command
}
export function onTyped(tell: () => void) { told.add(tell); return () => { told.delete(tell) } }
