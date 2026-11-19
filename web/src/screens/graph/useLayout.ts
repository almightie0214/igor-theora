import { useEffect, useState } from 'react';
import { calculate } from './layout';
import type { Calculator, Geometry, Topology } from './layout';

/** Geometry depends only on topology. Metadata always comes directly from current rows. */
export function useLayout(topology: string, calculator: Calculator = calculate) {
  const [retry, setRetry] = useState(0);
  const [state, setState] = useState<{ key: string; geometry?: Geometry; error: string; pending: boolean; at: string }>({
    key: '', error: '', pending: true, at: '',
  });
  useEffect(() => {
    let live = true;
    void Promise.resolve().then(() => {
      if (live) setState(previous => ({ ...previous, key: topology, pending: true, error: '' }));
    });
    void calculator(JSON.parse(topology) as Topology).then(geometry => {
      if (live) setState({ key: topology, geometry, error: '', pending: false, at: new Date().toISOString() });
    }, error => {
      if (live) setState(previous => ({ ...previous, key: topology, pending: false, error: String(error.message ?? error) }));
    });
    return () => { live = false; };
  }, [topology, calculator, retry]);
  return { ...state, pending: state.key !== topology || state.pending, retry: () => setRetry(value => value + 1) };
}
