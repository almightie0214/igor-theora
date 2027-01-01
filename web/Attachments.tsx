import type { DragEvent } from 'react'
import type { Arriving } from './attach'
import type { DraftFile } from './draft'
import { FileChips } from './FileChips'
import { ImageViewer } from './ImageViewer'

// The server names a stored picture after what it is.
const isPicture = (f: DraftFile) => /\.(png|jpg|gif|webp)$/.test(f.stored)

/** Marks a drag that starts in the console. Only files dragged in from outside attach: a picture dragged within the
 * page (a thumbnail, the viewer) carries itself as a file, and dropping it here would attach a copy. */
export const pageDragType = 'application/x-theora-page'
/** Marks a drag of a conversation, a Task or a tab, and carries its address. */
export const placeType = 'application/x-theora-place'
export const fromPage = (data: DataTransfer) => Array.from(data.types).includes(pageDragType)

/** What makes an element take files dragged in from outside. */
export const takesFiles = (take: (files: File[]) => void) => ({
  onDragOver: (e: DragEvent) => {e.preventDefault(); if (fromPage(e.dataTransfer)) e.dataTransfer.dropEffect = 'none'},
  onDrop: (e: DragEvent) => {e.preventDefault(); if (!fromPage(e.dataTransfer)) take(Array.from(e.dataTransfer.files))},
})

/** Files attached to words not sent yet, and after them those on their way to the server. */
export function Attachments({files, arriving, link, remove, unfold}: {
  files: DraftFile[]; arriving: Arriving[]; link: (file: DraftFile) => string; remove: (file: DraftFile) => void; unfold?: (file: DraftFile, text: string) => void
}) {
  const pictures = files.filter(isPicture), papers = files.filter(f => !isPicture(f))
  const row = (there: DraftFile[], coming: Arriving[]) => ({
    shown: [...there.map(f => ({name: f.name, url: link(f)})), ...coming.map(a => ({name: a.from.name, url: a.url, arriving: !a.file}))],
    off: (i: number) => i < there.length ? remove(there[i]) : coming[i - there.length].stop(),
  })
  const images = row(pictures, arriving.filter(a => a.url)), chips = row(papers, arriving.filter(a => !a.url))
  return <>{!!images.shown.length && <ImageViewer images={images.shown} remove={images.off}/>}
    {!!chips.shown.length && <FileChips files={chips.shown} remove={chips.off} unfold={unfold && ((i, text) => unfold(papers[i], text))}/>}</>
}
