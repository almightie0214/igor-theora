import { useEffect, useEffectEvent, useState } from 'react';
import type { RefObject } from 'react';

export function useHeaderWidth(root: RefObject<HTMLElement | null>, onResize: (width: number) => void) {
  const [width, setWidth] = useState(window.innerWidth);
  const changed = useEffectEvent(onResize);
  useEffect(() => {
    const measure = () => {
      const next = root.current?.clientWidth || window.innerWidth;
      setWidth(next); changed(next);
    };
    const observer = new ResizeObserver(measure);
    if (root.current) observer.observe(root.current);
    measure();
    window.addEventListener('resize', measure);
    return () => { observer.disconnect(); window.removeEventListener('resize', measure); };
  }, [root]);
  return width;
}
