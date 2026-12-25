import { download } from './download'

/** A picture as PNG, which the clipboard takes and any program opens. A drawing has no dots of its own: twice its size stays sharp.
 * ground is the colour under one that leaves its own out. */
export async function asPng(url: string, ground?: string) {
  const picture = new Image(), drawing = url.startsWith('data:image/svg')
  picture.src = url
  await picture.decode()
  // Beyond that many dots on a side a browser draws nothing.
  const scale = drawing ? Math.min(2, 16000 / Math.max(picture.naturalWidth, picture.naturalHeight)) : 1
  const canvas = document.createElement('canvas'), context = canvas.getContext('2d')!
  canvas.width = picture.naturalWidth * scale
  canvas.height = picture.naturalHeight * scale
  if (ground) {
    context.fillStyle = ground
    context.fillRect(0, 0, canvas.width, canvas.height)
  }
  context.drawImage(picture, 0, 0, canvas.width, canvas.height)
  return new Promise<Blob>((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('empty picture')), 'image/png'))
}

/** The clipboard waits for the picture: it may be asked for only while the press lasts. */
export const copyPicture = (png: Promise<Blob>) => navigator.clipboard.write([new ClipboardItem({'image/png': png})])

export async function savePicture(name: string, png: Promise<Blob>) {
  const url = URL.createObjectURL(await png)
  download(name + '.png', url)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

const address = (svg: Element) => 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(new XMLSerializer().serializeToString(svg))

/** The drawing that markup is, if it is nothing but one, as a picture of the width it is shown at. look is the style of the page it is
 * shown in. A page has more than its markup shows, so one is no picture. */
export function pictureOf(markup: string, width: number, look: string) {
  const {body, head} = new DOMParser().parseFromString(markup, 'text/html'), svg = body.firstElementChild
  if (!(svg instanceof SVGSVGElement) || body.childElementCount > 1 || head.childElementCount || body.textContent!.trim() !== svg.textContent!.trim() || svg.querySelector('script')) return
  const box = svg.viewBox.baseVal, size = (name: string) => /^[\d.]+(px)?$/.test(svg.getAttribute(name) ?? '') ? parseFloat(svg.getAttribute(name)!) : 0
  const wide = size('width') || width, high = size('height') || (box?.width ? wide * box.height / box.width : 150)
  svg.setAttribute('width', String(wide))
  svg.setAttribute('height', String(high))
  Object.assign(svg.style, {width: wide + 'px', height: high + 'px', maxWidth: 'none', maxHeight: 'none'})
  const style = document.createElementNS(svg.namespaceURI, 'style')
  style.textContent = look
  svg.prepend(style)
  return address(svg)
}

/** A copy of a part of the page that looks the same without the page's styles. */
function still(from: Element) {
  const to = from.cloneNode() as HTMLElement | SVGElement, look = getComputedStyle(from)
  for (const name of look) to.style.setProperty(name, look.getPropertyValue(name))
  for (const child of from.childNodes) to.append(child instanceof Element ? still(child) : child.cloneNode())
  return to
}

/** A part of the page as a picture, on the page's own ground. */
export function pictureFrom(part: HTMLElement) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), whole = document.createElementNS(svg.namespaceURI, 'foreignObject')
  svg.setAttribute('width', String(part.offsetWidth))
  svg.setAttribute('height', String(part.offsetHeight))
  whole.setAttribute('width', '100%')
  whole.setAttribute('height', '100%')
  whole.append(still(part))
  svg.append(whole)
  return address(svg)
}
