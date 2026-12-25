/** A cell as text. Titles come from conversations, and a spreadsheet would run one that begins as a formula. */
function cell(value: string | number) {
  const text = typeof value === 'number' ? String(value) : /^[=+\-@\t\r]/.test(value) ? "'" + value : value
  return /[",\r\n]/.test(text) ? '"' + text.replaceAll('"', '""') + '"' : text
}
/** The mark at the front lets Excel read what is not English. */
export const csv = (rows: (string | number)[][]) => '\ufeff' + rows.map(row => row.map(cell).join(',')).join('\r\n') + '\r\n'
