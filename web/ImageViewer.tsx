import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { IconButton } from './icons'

export function ImageViewer({images, namesOnly, remove}: {
  images: {url: string; name: string}[]; namesOnly?: boolean; remove?: (index: number) => void
}) {
  const [index, setIndex] = useState<number>()
  const image = index === undefined ? undefined : images[index]
  const multiple = images.length > 1
  function move(offset: number) {
    setIndex((index! + offset + images.length) % images.length)
  }
  return <><div className="thumbs">{images.map(({url, name}, i) => <span key={i}>
    <button className={namesOnly ? 'btn' : 'thumbnail'} onClick={() => setIndex(i)}>
      {namesOnly ? name : <img src={url} alt={name}/>}
    </button>
    {remove && <IconButton name="close" label={name+' 빼기'} onClick={() => remove(i)}/>}
  </span>)}</div>
    {image && <Dialog isOpen aria-label="이미지 보기" className="image-viewer" width="fit-content" maxHeight="94dvh"
      onOpenChange={open => {if (!open) setIndex(undefined)}} onKeyDown={e => {
        if (multiple && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
          e.preventDefault()
          move(e.key === 'ArrowLeft' ? -1 : 1)
        }
      }}>
      <div className="image-actions">
        {multiple && <><IconButton name="back" label="이전 이미지" onClick={() => move(-1)}/>
          <IconButton name="arrow" label="다음 이미지" onClick={() => move(1)}/></>}
        <IconButton name="close" label="닫기" onClick={() => setIndex(undefined)}/>
      </div>
      <img src={image.url} alt={image.name}/>
    </Dialog>}
  </>
}
