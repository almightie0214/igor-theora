let terminal: (() => string) | undefined
/** The terminal draws its own selection, so it says what it is while it is there. */
export function offerSelection(read: () => string) {
  terminal = read
  return () => { if (terminal === read) terminal = undefined }
}
/** The words selected on the page or in the terminal. */
export const selectedWords = () => (String(getSelection() ?? '') || terminal?.() || '').trim()
