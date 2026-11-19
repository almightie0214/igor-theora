import { useState } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { Button } from '../../parts/controls';
import { dateAt, relative, stamp } from './labels';
import './execution.css';

export function TimeTag({ at, now, text }: { at?: string; now?: number; text?: string }) {
  const [initialNow] = useState(Date.now);
  const [expanded, setExpanded] = useState(false);
  const date = dateAt(at);
  if (!date || !at) return <>—</>;
  const absolute = stamp(at);
  return <TooltipTrigger delay={300} closeDelay={0}>
    <Button className="detail-time" aria-expanded={expanded} onPress={() => setExpanded(!expanded)}>
      <time dateTime={date.toISOString()}>{expanded ? absolute : text ?? relative(at, now ?? initialNow)}</time>
    </Button>
    <Tooltip className="control-tooltip" placement="top" offset={6}>{absolute}</Tooltip>
  </TooltipTrigger>;
}
