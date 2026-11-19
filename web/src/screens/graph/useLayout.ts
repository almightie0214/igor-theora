import { useEffect, useState } from 'react';
import { calculate } from './layout';
import type { Calculator, Geometry, Topology } from './layout';
import type { Group } from './model';

type Snapshot = { group: Group; geometry: Geometry };

/** Geometry depends only on topology; the published snapshot owns its matching rows. */
export function useLayout(group: Group, calculator: Calculator = calculate) {
  const topology = group.topology;
  const [retry, setRetry] = useState(0);
  const [state, setState] = useState<{ key: string; geometryKey: string; geometry?: Geometry; error: string; pending: boolean; at: string }>({
    key: '', geometryKey: '', error: '', pending: true, at: '',
  });
  const [snapshot, setSnapshot] = useState<Snapshot>();
  // Metadata may refresh with stable geometry; a topology change keeps the entire
  // last successful node/edge set until its replacement is ready.
  if (state.geometry && state.geometryKey === topology && (snapshot?.geometry !== state.geometry || snapshot.group !== group)) {
    setSnapshot({ group, geometry: state.geometry });
  }
  useEffect(() => {
    let live = true;
    void Promise.resolve().then(() => {
      if (live) setState(previous => ({ ...previous, key: topology, pending: true, error: '' }));
    });
    void calculator(JSON.parse(topology) as Topology).then(geometry => {
      if (live) setState({ key: topology, geometryKey: topology, geometry, error: '', pending: false, at: new Date().toISOString() });
    }, error => {
      if (live) setState(previous => ({ ...previous, key: topology, pending: false, error: String(error.message ?? error) }));
    });
    return () => { live = false; };
  }, [topology, calculator, retry]);
  return { snapshot, error: state.error, at: state.at, pending: state.key !== topology || state.pending, retry: () => setRetry(value => value + 1) };
}
