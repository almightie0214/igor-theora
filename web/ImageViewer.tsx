import { useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { download } from './download'
import { CopyButton, IconButton } from './icons'
import { say } from './text'

export interface Picture { url: string; name: string }

/** Thumbnails that open a full-screen viewer. */
export function ImageViewer({images, namesOnly, remove}: {
  images: Picture[]; namesOnly?: boolean; remove?: (index: number) => void
}) {
  const [index, setIndex] = useState<number>()
  return <><div className="thumbs">{images.map(({url, name}, i) => <span key={i}>
    <button className={namesOnly ? 'btn' : 'thumbnail'} onClick={() => setIndex(i)}>
      {namesOnly ? name : <img src={url} alt={name}/>}
    </button>
    {remove && <IconButton name="close" className="thumb-remove" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}</div>
    {index !== undefined && images[index] && <Viewer images={images} start={index} close={() => setIndex(undefined)}/>}
  </>
}

/** The clipboard takes a picture only as PNG, so any other is drawn once more. */
function asPng(img: HTMLImageElement) {
  const canvas = document.createElement('canvas')
  // A drawing has no size of its own in dots: twice its size stays sharp.
  const scale = img.src.startsWith('data:image/svg') ? 2 : 1
  canvas.width = img.naturalWidth * scale
  canvas.height = img.naturalHeight * scale
  const context = canvas.getContext('2d')!
  if (scale > 1) {
    context.fillStyle = getComputedStyle(img).backgroundColor
    context.fillRect(0, 0, canvas.width, canvas.height)
  }
  context.drawImage(img, 0, 0, canvas.width, canvas.height)
  return new Promise<Blob>((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('empty picture')), 'image/png'))
}

/** The whole screen for one picture at a time. It fits a fixed stage, so the viewer never changes size. paper puts a drawing on the page's own ground. */
export function Viewer({images, start = 0, paper, close}: {images: Picture[]; start?: number; paper?: boolean; close: () => void}) {
  const [index, setIndex] = useState(start)
  const [zoom, setZoom] = useState(1)
  const picture = useRef<HTMLImageElement>(null)
  // The width it has when it fits, which the zoom multiplies.
  const fitted = useRef(0)
  const image = images[index]
  const multiple = images.length > 1
  function move(offset: number) {
    setZoom(1)
    setIndex((index + offset + images.length) % images.length)
  }
  function scale(by: number) {
    if (zoom === 1) fitted.current = picture.current!.clientWidth
    setZoom(Math.min(4, Math.max(.5, zoom + by)))
  }
  // A sideways swipe turns the picture; the click that ends it does not close the viewer.
  const swipe = useRef({x: 0, y: 0, done: false})
  return <Dialog isOpen variant="fullscreen" padding={0} aria-label={say('이미지 보기')} className="image-viewer"
    onOpenChange={open => {if (!open) close()}}
    onPointerDown={e => {swipe.current = {x: e.clientX, y: e.clientY, done: false}}}
    onPointerUp={e => {
      const dx = e.clientX - swipe.current.x, dy = e.clientY - swipe.current.y
      // A larger picture is moved by its scroll bars and by touch.
      if (zoom > 1 || Math.abs(dx) < 48 || Math.abs(dx) < Math.abs(dy) * 1.5) return
      swipe.current.done = true
      if (multiple) move(dx < 0 ? 1 : -1)
    }}
    onClick={e => {
      if (swipe.current.done) swipe.current.done = false
      else if (e.target === e.currentTarget || (e.target as HTMLElement).classList.contains('viewer-stage')) close()
    }}
    onKeyDown={e => {
      const step = {ArrowLeft: -1, ArrowRight: 1}[e.key], by = {'+': .5, '=': .5, '-': -.5}[e.key]
      if (step && multiple && zoom <= 1) move(step)
      else if (by && !e.ctrlKey && !e.metaKey) scale(by)
      else return
      e.preventDefault()
    }}>
    {/* A mouse drag on the picture is a swipe, not the browser's picture drag, which would swallow the pointer events. */}
    <div className={zoom > 1 ? 'viewer-stage zoomed' : 'viewer-stage'}><img ref={picture} src={image.url} alt={image.name} className={paper ? 'paper' : undefined} draggable={false}
      style={zoom === 1 ? undefined : {width: fitted.current * zoom, maxWidth: 'none', maxHeight: 'none'}}/></div>
    {multiple && <><IconButton className="viewer-prev" name="left" label={say('이전 이미지')} onClick={() => move(-1)}/>
      <IconButton className="viewer-next" name="chev" label={say('다음 이미지')} onClick={() => move(1)}/></>}
    <div className="viewer-bar">
      <IconButton name="zoomout" label={say('작게')} disabled={zoom <= .5} onClick={() => scale(-.5)}/>
      <IconButton name="zoomin" label={say('크게')} disabled={zoom >= 4} onClick={() => scale(.5)}/>
      <CopyButton label={say('이미지 복사')} copy={() => navigator.clipboard.write([new ClipboardItem({'image/png': asPng(picture.current!)})])}/>
      <IconButton name="dl" label={say('내려받기')} onClick={() => download(image.name, image.url)}/>
      <IconButton name="close" label={say('닫기')} onClick={close}/></div>
    <div className="viewer-caption">{multiple && <span>{index + 1} / {images.length}</span>}<b>{image.name}</b></div>
  </Dialog>
}
