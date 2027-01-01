export interface Place { x: number; y: number; w: number; h: number }
export type Placed = Place & {name: string}

/** What lies between frames that were given their place here. Names over the frames stay as large when the board is small,
 * and two screens of a PC beside each other are small in a panel. */
const beside = 48, below = 192
/** How wide a row of frames gets: two screens of a PC. */
const row = 2700

const covers = (a: Place, b: Place) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

/** Leaves the frames of fixed where they are, and pushes the others to the right or down as far as it takes to cover none.
 * was is how they lay before one grew: what lay beside another stays beside it, what lay below it below. */
export function spread<F extends Placed>(fixed: F[], others: F[], was: F[] = []): F[] {
  const settled = [...fixed], before = (f: F) => was.find(w => w.name === f.name) ?? f
  for (const f of [...others].sort((a, b) => a.x + a.y - b.x - b.y)) {
    let at = f
    for (let hit; (hit = settled.find(s => covers(s, at)));) {
      const right = hit.x + hit.w + beside, down = hit.y + hit.h + below, from = before(hit), mine = before(f)
      const aside = mine.x >= from.x + from.w, under = mine.y >= from.y + from.h
      at = {...at, ...((aside === under ? right - at.x < down - at.y : aside) ? {x: right} : {y: down})}
    }
    settled.push(at)
  }
  return settled
}

/** Lays out a board: frames with a place keep it unless they came to cover each other, the rest follow below in rows. */
export function arrange<F extends Partial<Place> & {name: string; w: number; h: number}>(frames: F[]): (F & Placed)[] {
  const isPlaced = (f: F): f is F & Placed => f.x !== undefined && f.y !== undefined
  const out = new Map(spread([], frames.filter(isPlaced)).map(f => [f.name, f])), kept = [...out.values()]
  const left = kept.length ? Math.min(...kept.map(f => f.x)) : 0
  let x = left, y = kept.length ? Math.max(...kept.map(f => f.y + f.h)) + below : 0, high = 0
  for (const f of frames) {
    if (isPlaced(f)) continue
    if (x > left && x + f.w > left + row) { x = left; y += high + below; high = 0 }
    out.set(f.name, {...f, x, y})
    x += f.w + beside
    high = Math.max(high, f.h)
  }
  return frames.map(f => out.get(f.name)!)
}

/** The free place nearest to where a frame was dropped. */
export function nearest(at: Place, others: Place[]): Place {
  const xs = [at.x, ...others.flatMap(o => [o.x - at.w - beside, o.x + o.w + beside])]
  const ys = [at.y, ...others.flatMap(o => [o.y - at.h - below, o.y + o.h + below])]
  const far = (p: Place) => Math.hypot(p.x - at.x, p.y - at.y)
  return xs.flatMap(x => ys.map(y => ({...at, x, y}))).sort((a, b) => far(a) - far(b)).find(p => !others.some(o => covers(o, p))) ?? at
}
