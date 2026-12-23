import { useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { IconButton } from './icons'
import { say } from './text'

/** Thumbnails that open a full-screen viewer; the picture fits a fixed stage, so the viewer never changes size. */
export function ImageViewer({images, namesOnly, remove}: {
  images: {url: string; name: string}[]; namesOnly?: boolean; remove?: (index: number) => void
}) {
  const [index, setIndex] = useState<number>()
  const image = index === undefined ? undefined : images[index]
  const multiple = images.length > 1
  function move(offset: number) {
    setIndex((index! + offset + images.length) % images.length)
  }
  // A sideways swipe turns the picture; the click that ends it does not close the viewer.
  const swipe = useRef({x: 0, y: 0, done: false})
  return <><div className="thumbs">{images.map(({url, name}, i) => <span key={i}>
    <button className={namesOnly ? 'btn' : 'thumbnail'} onClick={() => setIndex(i)}>
      {namesOnly ? name : <img src={url} alt={name}/>}
    </button>
    {remove && <IconButton name="close" className="thumb-remove" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}</div>
    {image && <Dialog isOpen variant="fullscreen" padding={0} aria-label={say('이미지 보기')} className="image-viewer"
      onOpenChange={open => {if (!open) setIndex(undefined)}}
      onPointerDown={e => {swipe.current = {x: e.clientX, y: e.clientY, done: false}}}
      onPointerUp={e => {
        const dx = e.clientX - swipe.current.x, dy = e.clientY - swipe.current.y
        if (Math.abs(dx) < 48 || Math.abs(dx) < Math.abs(dy) * 1.5) return
        swipe.current.done = true
        if (multiple) move(dx < 0 ? 1 : -1)
      }}
      onClick={e => {
        if (swipe.current.done) swipe.current.done = false
        else if (e.target === e.currentTarget || (e.target as HTMLElement).classList.contains('viewer-stage')) setIndex(undefined)
      }}
      onKeyDown={e => {
        if (multiple && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
          e.preventDefault()
          move(e.key === 'ArrowLeft' ? -1 : 1)
        }
      }}>
      {/* A mouse drag on the picture is a swipe, not the browser's picture drag, which would swallow the pointer events. */}
      <div className="viewer-stage"><img src={image.url} alt={image.name} draggable={false}/></div>
      {multiple && <><IconButton className="viewer-prev" name="left" label={say('이전 이미지')} onClick={() => move(-1)}/>
        <IconButton className="viewer-next" name="chev" label={say('다음 이미지')} onClick={() => move(1)}/></>}
      <IconButton className="viewer-close" name="close" label={say('닫기')} onClick={() => setIndex(undefined)}/>
      <div className="viewer-caption">{multiple && <span>{index! + 1} / {images.length}</span>}<b>{image.name}</b></div>
    </Dialog>}
  </>
}
