import type { ElkNode } from 'elkjs/lib/elk-api';

export const card = { width: 200, height: 96 } as const;
export type Point = readonly [number, number];
export type Edge = { id: string; source: string; target: string; wait: boolean };
export type Route = Edge & { points: readonly Point[] };
export type Geometry = { positions: Record<string, { x: number; y: number }>; routes: Route[]; width: number; height: number };
export type Topology = { nodes: { id: string }[]; edges: Edge[] };
export type Calculator = (input: Topology) => Promise<Geometry>;
export type ElkConstructor = new () => { layout: (graph: ElkNode) => Promise<ElkNode> };
export type ElkLoader = () => Promise<ElkConstructor>;

export const pathText = (points: readonly Point[]) => points.map((p, i) => `${i ? 'L' : 'M'} ${p[0]} ${p[1]}`).join(' ');
const segments = (points: readonly Point[]): [Point, Point][] => points.slice(1).map((p, i) => [points[i], p]);
function overlap(a: Point, b: Point, c: Point, d: Point) {
  const axis = a[1] === b[1] ? 0 : 1, fixed = 1 - axis;
  return a[fixed] === b[fixed] && c[fixed] === d[fixed] && a[fixed] === c[fixed]
    && Math.min(Math.max(a[axis], b[axis]), Math.max(c[axis], d[axis])) > Math.max(Math.min(a[axis], b[axis]), Math.min(c[axis], d[axis]));
}
function unrelatedOverlap(edges: readonly Route[]) {
  return edges.some((e, i) => edges.slice(i + 1).some(f => e.source !== f.source && e.target !== f.target
    && segments(e.points).some(([a, b]) => segments(f.points).some(([c, d]) => overlap(a, b, c, d)))));
}
export function elkInput({ nodes, edges }: Topology, split: boolean): ElkNode {
  const fan = new Map(nodes.map(n => [n.id, new Set(edges.filter(e => e.source === n.id).map(e => e.target)).size]));
  const input = (e: Edge) => `${e.target}:in${split && (fan.get(e.source) ?? 0) > 1 ? `:${e.source}` : ''}`;
  return { id: 'root', layoutOptions: {
    'elk.algorithm': 'layered', 'elk.direction': 'RIGHT', 'elk.edgeRouting': 'ORTHOGONAL',
    'elk.spacing.nodeNode': '24', 'elk.layered.spacing.nodeNodeBetweenLayers': '48',
    'elk.spacing.edgeEdge': '10', 'elk.layered.spacing.edgeEdgeBetweenLayers': '10',
    'elk.padding': '[top=16,left=32,bottom=16,right=32]', 'elk.randomSeed': '1',
  }, children: nodes.map(n => ({ id: n.id, ...card, layoutOptions: { 'elk.portConstraints': 'FIXED_POS' }, ports: [
    { id: `${n.id}:out`, x: card.width, y: card.height / 2, layoutOptions: { 'elk.port.side': 'EAST' } },
    ...[...new Set([`${n.id}:in`, ...edges.filter(e => e.target === n.id).map(input)])]
      .map(id => ({ id, x: 0, y: card.height / 2, layoutOptions: { 'elk.port.side': 'WEST' } })),
  ] })), edges: edges.map(e => ({ id: e.id, sources: [`${e.source}:out`], targets: [input(e)] })) };
}
export function geometry(result: ElkNode, edges: readonly Edge[]): Geometry {
  const positions = Object.fromEntries((result.children ?? []).map(n => [n.id, { x: n.x ?? 0, y: n.y ?? 0 }]));
  const routes = edges.map(e => {
    const sections = result.edges?.find(r => r.id === e.id)?.sections;
    if (sections?.length !== 1) throw new Error('ELK edge has no single section');
    const s = sections[0];
    return { ...e, points: [s.startPoint, ...(s.bendPoints ?? []), s.endPoint].map(p => [p.x, p.y] as Point) };
  });
  return { positions, routes, width: result.width ?? 0, height: result.height ?? 0 };
}
function enters(a: Point, b: Point, p: { x: number; y: number }) {
  return a[1] === b[1]
    ? a[1] > p.y && a[1] < p.y + card.height && Math.max(a[0], b[0]) > p.x && Math.min(a[0], b[0]) < p.x + card.width
    : a[0] > p.x && a[0] < p.x + card.width && Math.max(a[1], b[1]) > p.y && Math.min(a[1], b[1]) < p.y + card.height;
}
function validateEdge(e: Route, positions: Geometry['positions']) {
  const s = positions[e.source], t = positions[e.target], first = e.points[0], end = e.points.at(-1)!, prev = e.points.at(-2)!;
  if (!s || !t || first[0] !== s.x + card.width || first[1] !== s.y + card.height / 2
    || end[0] !== t.x || end[1] !== t.y + card.height / 2 || prev[1] !== end[1] || end[0] - prev[0] <= 3) {
    throw new Error('ELK central port or arrow approach invalid');
  }
  for (const [a, b] of segments(e.points)) {
    if (a[0] !== b[0] && a[1] !== b[1]) throw new Error('ELK edge is not orthogonal');
    if (Object.values(positions).some(p => enters(a, b, p))) throw new Error('ELK edge enters a card');
  }
}
export function validate(layout: Geometry) {
  layout.routes.forEach(e => validateEdge(e, layout.positions));
  if (unrelatedOverlap(layout.routes)) throw new Error('ELK unrelated edges share a segment');
  return layout;
}
const importELK: ElkLoader = async () => (await import('elkjs/lib/elk.bundled.js')).default;
// Import only when the first nonempty graph needs layout; rejected imports may be retried.
const loads = new WeakMap<ElkLoader, Promise<ElkConstructor>>();
export function loadELK(loader: ElkLoader = importELK): Promise<ElkConstructor> {
  let promise = loads.get(loader);
  if (!promise) {
    promise = loader().catch(error => { loads.delete(loader); throw error; });
    loads.set(loader, promise);
  }
  return promise;
}
export async function calculate(input: Topology, loader?: ElkLoader): Promise<Geometry> {
  const ELK = await loadELK(loader), elk = new ELK();
  let layout = geometry(await elk.layout(elkInput(input, false)), input.edges);
  if (unrelatedOverlap(layout.routes)) layout = geometry(await elk.layout(elkInput(input, true)), input.edges);
  return validate(layout);
}
