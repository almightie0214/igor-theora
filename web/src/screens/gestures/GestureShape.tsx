const vectors: Record<string, [number, number]> = { L: [-1, 0], R: [1, 0], U: [0, -1], D: [0, 1] };
export function GestureShape({ sequence }: { sequence: string }) {
  const points = [[0, 0]];
  let x = 0, y = 0, left = 0, top = 0, right = 0, bottom = 0;
  for (const direction of sequence) {
    const [dx, dy] = vectors[direction]; x += dx; y += dy; points.push([x, y]);
    left = Math.min(left, x); top = Math.min(top, y); right = Math.max(right, x); bottom = Math.max(bottom, y);
  }
  return <svg className="gesture-shape" viewBox={`${left - .5} ${top - .5} ${right - left + 1} ${bottom - top + 1}`} aria-hidden="true">
    <polyline points={points.map(point => point.join(',')).join(' ')} vectorEffect="non-scaling-stroke" /></svg>;
}
