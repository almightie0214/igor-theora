import { useEffect, useState } from 'react';

export function useMinuteClock(running: boolean, fixedNow?: number): number {
  const [tick, setTick] = useState(() => Date.now());
  useEffect(() => {
    if (!running || fixedNow !== undefined) return;
    const update = () => setTick(Date.now());
    const timer = window.setInterval(update, 60_000);
    const frame = window.requestAnimationFrame(update);
    return () => {
      window.clearInterval(timer);
      window.cancelAnimationFrame(frame);
    };
  }, [running, fixedNow]);
  return fixedNow ?? tick;
}
