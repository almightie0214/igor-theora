export function download(name: string, url: string) {
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
}
export function downloadText(name: string, text: string, type: string) {
  const url = URL.createObjectURL(new Blob([text], {type}))
  download(name, url)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
