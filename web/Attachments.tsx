import type { DragEvent } from 'react'
import { errorText } from './api'
import type { DraftFile } from './draft'
import { FileChips } from './FileChips'
import { ImageViewer } from './ImageViewer'
import { say } from './text'

const maxBytes = 10*1024*1024
// The server names a stored picture after what it is.
const isPicture = (f: DraftFile) => /\.(png|jpg|gif|webp)$/.test(f.stored)

/** Marks a drag that starts in the console. Only files dragged in from outside attach: a picture dragged within the
 * page (a thumbnail, the viewer) carries itself as a file, and dropping it here would attach a copy. */
export const pageDragType = 'application/x-theora-page'
const fromPage = (data: DataTransfer) => Array.from(data.types).includes(pageDragType)

/** What makes an element take files dragged in from outside. */
export const takesFiles = (take: (files: File[]) => void) => ({
  onDragOver: (e: DragEvent) => {e.preventDefault(); if (fromPage(e.dataTransfer)) e.dataTransfer.dropEffect = 'none'},
  onDrop: (e: DragEvent) => {e.preventDefault(); if (!fromPage(e.dataTransfer)) take(Array.from(e.dataTransfer.files))},
})

/** Sends files to the server and tells which it kept and why it refused the others. */
export async function attachAll(files: File[], post: (file: File) => Promise<DraftFile>) {
  // The server refuses a larger file by breaking the upload off, and the browser would show only that.
  const results = await Promise.allSettled(files.map(async file => {
    if (file.size > maxBytes) throw new Error(say('{name} · 파일 하나는 10MiB까지 붙일 수 있습니다', {name: file.name}))
    return post(file)
  }))
  return {kept: results.flatMap(r => r.status === 'fulfilled' ? [r.value] : []), error: results.flatMap(r => r.status === 'rejected' ? [errorText(r.reason)] : []).join('\n')}
}

/** Files attached to words not sent yet. */
export function Attachments({files, link, remove, unfold}: {
  files: DraftFile[]; link: (file: DraftFile) => string; remove: (file: DraftFile) => void; unfold?: (file: DraftFile, text: string) => void
}) {
  const images = files.filter(isPicture), papers = files.filter(f => !isPicture(f))
  const shown = (list: DraftFile[]) => list.map(f => ({name: f.name, url: link(f)}))
  return <>{!!images.length && <ImageViewer images={shown(images)} remove={i => remove(images[i])}/>}
    {!!papers.length && <FileChips files={shown(papers)} remove={i => remove(papers[i])} unfold={unfold && ((i, text) => unfold(papers[i], text))}/>}</>
}
