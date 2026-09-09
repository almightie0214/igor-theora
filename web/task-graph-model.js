// Presentation relations only. Neither layout nor reachability grants admission.
export const taskIdentity = (goal, task) => JSON.stringify([goal, task]);

export function selectEndpoint(selected, identity, multiple) {
  if (!multiple) selected.clear();
  if (multiple && selected.has(identity)) selected.delete(identity);
  else selected.add(identity);
}

export function relations(bundle, task) {
  const walk = reverse => {
    const seen = new Set([task]), pending = [task];
    while (pending.length) {
      const current = pending.pop();
      for (const edge of bundle.Edges || []) {
        const from = reverse ? edge.To : edge.From, to = reverse ? edge.From : edge.To;
        if (from === current && !seen.has(to)) { seen.add(to); pending.push(to); }
      }
    }
    seen.delete(task);
    return seen;
  };
  const before = walk(true), after = walk(false);
  return {
    before: bundle.Tasks.filter(t => before.has(t.ID)).map(t => t.ID),
    after: bundle.Tasks.filter(t => after.has(t.ID)).map(t => t.ID),
    parallel: bundle.Tasks.filter(t => t.ID !== task && !before.has(t.ID) && !after.has(t.ID)).map(t => t.ID),
  };
}

export function runtimeReasons(runtime, task) {
  return [...new Set(Object.entries(runtime.Frontier?.Nodes || {}).filter(([, n]) => n.Task === task)
    .flatMap(([id, n]) => [...(n.Reasons || []), ...(runtime.Nodes?.[id]?.Reasons || [])]).map(r => r.Code))];
}

// Adjacent columns connect within their gap. Longer edges use separate lanes
// above every card, with dedicated side channels and distinct destination ports.
export function graphLayout(bundle) {
  const layers = graphLayers(bundle), columns = new Map();
  layers.forEach((layer, col) => layer.forEach(task => columns.set(task.ID, col)));
  const edges = (bundle.Edges || []).filter(e => columns.has(e.From) && columns.has(e.To));
  const detours = edges.filter(e => columns.get(e.To) !== columns.get(e.From) + 1);
  const gap = 40 + detours.length * 12, top = 16 + detours.length * 16;
  const positions = new Map();
  layers.forEach((layer, col) => layer.forEach((task, row) => positions.set(task.ID, { x: col * (220 + gap) + 12, y: row * 180 + top })));
  const port = (edge, key) => {
    const siblings = edges.filter(e => e[key] === edge[key]);
    return 10 + 140 * (siblings.indexOf(edge) + 1) / (siblings.length + 1);
  };
  const routes = edges.map(edge => {
    const from = positions.get(edge.From), to = positions.get(edge.To);
    const start = { x: from.x + 220, y: from.y + port(edge, 'From') };
    const end = { x: to.x - 4, y: to.y + port(edge, 'To') };
    const lane = detours.indexOf(edge);
    const points = lane < 0 ? [start, end] : [start,
      { x: start.x + 12 + lane * 6, y: start.y },
      { x: start.x + 12 + lane * 6, y: 8 + lane * 16 },
      { x: end.x - 12 - lane * 6, y: 8 + lane * 16 },
      { x: end.x - 12 - lane * 6, y: end.y }, end];
    const path = points.map((p, i) => `${i ? 'L' : 'M'} ${p.x} ${p.y}`).join(' ');
    return { edge, path: `${path} m -8 -5 l 8 5 l -8 5` };
  });
  return { positions, routes, width: Math.max(1, layers.length) * (220 + gap), height: top + Math.max(1, ...layers.map(l => l.length)) * 180 };
}

export function graphLayers(bundle) {
  const remaining = new Set(bundle.Tasks.map(t => t.ID)), layers = [];
  while (remaining.size) {
    const layer = bundle.Tasks.filter(t => remaining.has(t.ID) && !(bundle.Edges || []).some(e => e.To === t.ID && remaining.has(e.From)));
    // Corrupt projections remain visible rather than hanging the browser.
    if (!layer.length) { layers.push(bundle.Tasks.filter(t => remaining.has(t.ID))); break; }
    layers.push(layer);
    for (const task of layer) remaining.delete(task.ID);
  }
  return layers;
}
