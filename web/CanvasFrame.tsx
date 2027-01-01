import type { CSSProperties, ReactNode } from 'react'
import type { Placed } from './arrange'
import { GetDrawing, Render, type Roll, type Size } from './Render'

/** Where the person has a frame, and the size they gave it. What they did not choose is left out. */
export interface Kept { x?: number; y?: number; w?: number; h?: number }
/** width is what the assistant made the screen for. */
export interface Frame extends Kept { name: string; file: string; kind: 'html' | 'svg' | 'png'; width?: number; html?: string; image?: string; error?: string }
/** How large the content is when none of it is cut, and for which width that was found out. */
export interface Measured extends Size { at: number; done: boolean }

export const isSame = (a: Measured | undefined, b: Measured) => a?.w === b.w && a.h === b.h && a.at === b.at && a.done === b.done

const small = 640, pc = 1280
/** The width a frame is drawn at: a page by itself is made for a window, a fragment for a column. A picture has its own. */
export function widthOf(f: Frame, natural?: Size) {
  const given = f.w ?? f.width
  if (given || f.error) return given ?? small
  if (f.image) return Math.max(120, Math.min(natural?.w ?? small, pc))
  return f.kind === 'html' && /<!doctype|<html/i.test(f.html ?? '') ? pc : small
}

/** The size a frame has on the board. Until the content is measured it is the last one known. */
export function sizeOf(f: Frame, m?: Measured): Size {
  const w = widthOf(f, m)
  if (f.h || f.error || !m) return {w, h: f.h ?? 280}
  return f.image ? {w, h: highOf(f, w, m)} : {w: m.at === w ? m.w : w, h: m.h}
}
/** How tall a frame gets while it is drawn to a width: a picture keeps its shape, a page is measured once it is let go. */
export const highOf = (f: Frame, w: number, m?: Measured) => f.h ?? (f.image && m ? w * m.h / m.w : m?.h ?? 280)
export const isSized = (f: Frame, m?: Measured) => !!f.error || !!(f.w && f.h) || !!m?.done && (!!f.image || m.at === widthOf(f))

/** One frame of the board, with its name and what can be done with it above it. What is in a live one can be pressed; roll is then told of the wheel over it. */
export function CanvasFrame({frame: f, at, selected, live, moving, measured, roll, actions, children}: {
  frame: Frame; at: Placed; selected: boolean; live: boolean; moving: boolean; measured: (m: Measured) => void; roll: (r: Roll) => void; actions: ReactNode; children?: ReactNode
}) {
  const width = widthOf(f)
  return <div className={'cframe' + (selected ? ' sel' : '') + (live ? ' live' : '') + (moving ? ' moving' : '')} data-frame={f.name} style={{left: at.x, top: at.y, width: at.w, height: at.h, '--w': at.w} as CSSProperties}>
    <div className="ctop"><span className="cn">{f.name}</span>{actions}{!f.error && <GetDrawing title={f.name} html={f.html} image={f.image} width={at.w}/>}</div>
    <div className="cb">{f.error ? <div role="alert" className="interp">{f.error}</div>
      : f.image ? <img src={f.image} alt={f.name} onLoad={e => measured({at: 0, done: true, w: e.currentTarget.naturalWidth || 1, h: e.currentTarget.naturalHeight || 1})}/>
      : <Render html={f.html || ''} title={f.name} size="clip" width={width} roll={roll} whole={f.h ? undefined : (size, done) => measured({...size, done, at: width})}/>}
      {children}</div>
    <i className="edge"/><i className="corner"/></div>
}
