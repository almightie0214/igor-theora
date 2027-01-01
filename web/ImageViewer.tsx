import { useContext, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { atHand } from './attach'
import { download } from './download'
import { CopyButton, IconButton } from './icons'
import { Uploading } from './Loading'
import { asPng, copyPicture, savePicture } from './picture'
import { Pin, PictureComments, usePinning } from './Pin'
import { say } from './text'
import { toastFailure } from './Toast'

/** about is what a comment calls it, where its name says too little. */
export interface Picture { url: string; name: string; about?: string; /** It is on its way to the server. */ arriving?: boolean }

/** Thumbnails that open a full-screen viewer. */
export function ImageViewer({images, namesOnly, remove}: {
  images: Picture[]; namesOnly?: boolean; remove?: (index: number) => void
}) {
  const [index, setIndex] = useState<number>()
  return <><div className="thumbs">{images.map(({url, name, arriving}, i) => <span key={i}>
    <button className={namesOnly ? 'btn' : 'thumbnail'} onClick={() => setIndex(i)}>
      {namesOnly ? name : <img src={atHand(url)} alt={name}/>}
    </button>
    {arriving && <Uploading name={name}/>}
    {remove && <IconButton name="close" className="thumb-remove" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}</div>
    {index !== undefined && images[index] && <Viewer images={images} start={index} close={() => setIndex(undefined)}/>}
  </>
}

/** Lies over the picture itself, wherever it is in its box. */
function Over({picture, children}: {picture: RefObject<HTMLImageElement | null>; children: ReactNode}) {
  const [at, setAt] = useState<CSSProperties>()
  useLayoutEffect(() => {
    const img = picture.current!
    const measure = () => {
      const pad = parseFloat(getComputedStyle(img).paddingLeft), wide = img.clientWidth - 2 * pad, high = img.clientHeight - 2 * pad
      const k = Math.min(wide / img.naturalWidth, high / img.naturalHeight), width = img.naturalWidth * k, height = img.naturalHeight * k
      setAt({left: img.offsetLeft + pad + (wide - width) / 2, top: img.offsetTop + pad + (high - height) / 2, width, height})
    }
    const sized = new ResizeObserver(measure)
    sized.observe(img)
    // The next one comes in the same box.
    img.addEventListener('load', measure)
    return () => { sized.disconnect(); img.removeEventListener('load', measure) }
  }, [picture])
  return at && <div className="viewer-over" style={at}>{children}</div>
}

/** The whole screen for one picture at a time. It fits a fixed stage, so the viewer never changes size. paper puts a drawing on the page's own ground. */
export function Viewer({images, start = 0, paper, close}: {images: Picture[]; start?: number; paper?: boolean; close: () => void}) {
  // One that the server did not take leaves the pictures, also while it is shown.
  const [at, setIndex] = useState(start), index = Math.min(at, images.length - 1)
  const [zoom, setZoom] = useState(1)
  const picture = useRef<HTMLImageElement>(null), comment = useContext(PictureComments), [pinning, setPinning] = usePinning()
  // The width it has when it fits, which the zoom multiplies.
  const fitted = useRef(0)
  const image = images[index], url = atHand(image.url), drawing = image.url.startsWith('data:image/svg')
  const png = () => asPng(url, paper ? getComputedStyle(picture.current!).backgroundColor : undefined)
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
      if ((e.target as Element).closest('textarea')) return
      const step = {ArrowLeft: -1, ArrowRight: 1}[e.key], by = {'+': .5, '=': .5, '-': -.5}[e.key]
      if (step && multiple && zoom <= 1) move(step)
      else if (by && !e.ctrlKey && !e.metaKey) scale(by)
      else return
      e.preventDefault()
    }}>
    {/* A mouse drag on the picture is a swipe, not the browser's picture drag, which would swallow the pointer events. */}
    <div className={zoom > 1 ? 'viewer-stage zoomed' : 'viewer-stage'}><img ref={picture} src={url} alt={image.name} className={paper ? 'paper' : undefined} draggable={false}
      style={zoom === 1 ? undefined : {width: fitted.current * zoom, maxWidth: 'none', maxHeight: 'none'}}/>
      {pinning && <Over key={index} picture={picture}><Pin label={say('{name}에 댓글', {name: image.name})} add={(at, text) => { close(); comment!(image.about ?? image.name, at, text) }}/></Over>}</div>
    {multiple && <><IconButton className="viewer-prev" name="left" label={say('이전 이미지')} onClick={() => move(-1)}/>
      <IconButton className="viewer-next" name="chev" label={say('다음 이미지')} onClick={() => move(1)}/></>}
    <div className="viewer-bar">
      {comment && <IconButton name="point" label={pinning ? say('짚기 끄기') : say('짚어서 댓글')} aria-pressed={pinning} onClick={() => setPinning(!pinning)}/>}
      <IconButton name="zoomout" label={say('작게#그림')} disabled={zoom <= .5} onClick={() => scale(-.5)}/>
      <IconButton name="zoomin" label={say('크게#그림')} disabled={zoom >= 4} onClick={() => scale(.5)}/>
      <CopyButton label={say('이미지 복사')} copy={() => copyPicture(png())}/>
      {drawing ? <IconButton name="dl" label={say('PNG로 저장')} onClick={() => void savePicture(image.name, png()).catch(toastFailure)}/>
        : <IconButton name="dl" label={say('내려받기')} onClick={() => download(image.name, image.url)}/>}
      <IconButton name="close" label={say('닫기')} onClick={close}/></div>
    <div className="viewer-caption" aria-live="polite">{pinning ? say('한 곳을 누르거나 네모로 끄세요') : <>{multiple && <span>{index + 1} / {images.length}</span>}<b>{image.name}</b></>}</div>
  </Dialog>
}
