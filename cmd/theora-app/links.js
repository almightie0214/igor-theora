(() => {
  if (window.theoraOpen) return
  const open = window.theoraOpen = href => {
    const url = new URL(href, location.href)
    if (/^https?:$/.test(url.protocol)) chrome.webview.postMessage('open ' + url.href)
  }
  window.open = (href, target) => {
    if (href && href !== 'about:blank') { open(href); return null }
    let closed = false
    const visit = value => { if (!closed) { open(value); closed = true } }
    const address = { set href(value) { visit(value) }, assign: visit, replace: visit }
    return { close() { closed = true }, get closed() { return closed },
      get location() { return address }, set location(value) { visit(value) } }
  }
  function link(event) {
    const a = event.target.closest?.('a[href]')
    if (a && !event.defaultPrevented && (a.target.toLowerCase() === '_blank' || event.ctrlKey || event.button === 1)) {
      event.preventDefault()
      open(a.href)
    }
  }
  document.addEventListener('click', link, true)
  document.addEventListener('auxclick', link, true)
})()
