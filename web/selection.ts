let terminal: (() => string) | undefined
/** The terminal draws its own selection, so it says what it is while it is there. */
export function offerSelection(read: () => string) {
  terminal = read
  return () => { if (terminal === read) terminal = undefined }
}
let lines: (() => void) | undefined
/** Lines that were taken by their numbers go into the message by the same key as selected words. */
export function offerLines(put: () => void) {
  lines = put
  return () => { if (lines === put) lines = undefined }
}
export const putLines = () => lines?.()
/** The words selected on the page or in the terminal. */
export const selectedWords = () => (String(getSelection() ?? '') || terminal?.() || '').trim()
