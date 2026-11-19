import type { CSSProperties, ReactNode } from 'react';
import { Focusable, Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { contextDisplay } from './model-calc';
import type { ChatContext, ModelCatalog, ModelChoice } from './types';

export type ContextDisplayProps = { model: ModelChoice | null; models: ModelCatalog; context?: ChatContext | null };

export function ContextDisplay({ model, models, context }: ContextDisplayProps) {
  const display = contextDisplay(model, models, context, t);
  return <div className="chat-model-context" title={display.note} aria-description={display.note}>
    <span>{t('컨텍스트')}</span><span className="chat-context-value">{display.value}</span>
    {display.ratio && <span>{display.ratio}</span>}
    <small className="chat-context-note">{display.note}</small>
  </div>;
}

/** The compose send/stop slot owns this on PC; the picker uses it around its button otherwise. */
export function ChatContextGauge({ model, models, context, children, shape = 'circle' }: ContextDisplayProps & {
  children: ReactNode; shape?: 'circle' | 'button';
}) {
  const display = contextDisplay(model, models, context, t);
  return <span className="chat-context-gauge" data-shape={shape} data-tone={display.tone || undefined}
    style={{ '--context-fill': `${display.fill}%` } as CSSProperties}>
    {shape === 'button' ? <span className="chat-context-reading" aria-hidden="true" />
      : <TooltipTrigger delay={300}>
        <Focusable><span className="chat-context-reading" tabIndex={0} role="img" aria-label={display.description} /></Focusable>
        <Tooltip className="control-tooltip">{display.description}</Tooltip>
      </TooltipTrigger>}
    {children}
  </span>;
}
