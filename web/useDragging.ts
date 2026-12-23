import { useState, type DragEvent } from 'react'
import { fromPage, placeType } from './Attachments'
import type { Placing } from './RowMenu'
import type { Section } from './sections'
import { hideTip } from './Tips'

/** Rows dragged to another place in the list. Among the pinned and under a label the person's own order holds; elsewhere
 * time and state put them in order, so there a row can only stop being pinned or lose its label. The parts are what is
 * shown, and whole tells all that is in one: what is left out of the list keeps its place between the others. */
export function useDragging(parts: Section[], whole: (key: string) => string[], put: (ids: string[], to: Placing) => void, over: () => void) {
  const [held, setHeld] = useState('')
  const [spot, setSpot] = useState<{part?: Section; row?: string; after?: boolean}>()
  function find(e: DragEvent) {
    const at = e.target as HTMLElement
    const part = parts.find(p => p.key === at.closest<HTMLElement>('[data-part]')?.dataset.part)
    const row = part?.own ? at.closest<HTMLElement>('[data-row]') : null
    const {top = 0, height = 0} = row?.getBoundingClientRect() ?? {}
    return {part, row: row?.dataset.row, after: e.clientY > top + height / 2}
  }
  const pinned = () => parts.some(p => p.key === 'pins' && p.items.some(i => i.id === held))
  const takes = (part?: Section) => part?.own || part?.key === 'label:0' || pinned()
  function drop(e: DragEvent) {
    const {part, row, after} = find(e)
    if (!held || !takes(part)) return
    e.preventDefault()
    const all = part?.own ? whole(part.key) : undefined, order = all?.filter(id => id !== held)
    if (order) order.splice(row && row !== held ? order.indexOf(row) + Number(after) : row ? all!.indexOf(held) : order.length, 0, held)
    const label = /^label:(\d+)$/.exec(part?.key ?? '')
    put([held], {pinned: part?.key === 'pins', order, ...label && {label: Number(label[1])}})
  }
  function end() {
    setHeld('')
    setSpot(undefined)
    over()
  }
  return {held,
    /** The line where the row would go, or the part of the list that would take it. */
    mark: (id: string) => spot?.row === id && id !== held ? spot.after ? ' after' : ' before' : '',
    takes: (key: string) => spot?.part?.key === key && !spot.row,
    handlers: {
      onDragStart(e: DragEvent) {
        const row = (e.target as HTMLElement).closest<HTMLElement>('[data-row]')
        if (!row) return
        hideTip()
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData(placeType, row.dataset.place!)
        e.dataTransfer.setData('text/plain', row.querySelector('.t')?.textContent ?? '')
        // Changing the row while the browser takes its picture would end the drag.
        setTimeout(() => setHeld(row.dataset.row!))
      },
      onDragOver(e: DragEvent) {
        const to = find(e)
        if (!held || !takes(to.part)) return setSpot(undefined)
        e.preventDefault()
        e.dataTransfer.dropEffect = 'move'
        if (spot?.part?.key !== to.part?.key || spot?.row !== to.row || spot?.after !== to.after) setSpot(to)
      },
      onDragLeave(e: DragEvent<HTMLElement>) { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(undefined) },
      onDrop: drop, onDragEnd: end,
    }}
}

/** Files dragged in from outside go to the conversation whose row takes them. An empty id is a new conversation. */
export function useFileDrop(take: (id: string, files: File[]) => void) {
  const [over, setOver] = useState<string>()
  const brings = (e: DragEvent) => Array.from(e.dataTransfer.types).includes('Files') && !fromPage(e.dataTransfer)
  const rowOf = (e: DragEvent) => (e.target as Element).closest<HTMLElement>('[data-files]')?.dataset.files
  return {over, handlers: {
    onDragOver(e: DragEvent) {
      if (!brings(e)) return
      const id = rowOf(e)
      // Beside the rows nothing happens. The browser would open the file in place of the console.
      e.preventDefault()
      e.dataTransfer.dropEffect = id === undefined ? 'none' : 'copy'
      setOver(id)
    },
    onDragLeave(e: DragEvent<HTMLElement>) { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(undefined) },
    onDrop(e: DragEvent) {
      if (!brings(e)) return
      e.preventDefault()
      setOver(undefined)
      const id = rowOf(e), files = Array.from(e.dataTransfer.files)
      if (id !== undefined && files.length) take(id, files)
    },
  }}
}
