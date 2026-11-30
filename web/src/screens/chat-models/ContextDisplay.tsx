import { StatusDot } from '@astryxdesign/core/StatusDot';
import { Text } from '@astryxdesign/core/Text';
import { Tooltip } from '@astryxdesign/core/Tooltip';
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

/** Inline composer footer context reading ("문맥 n%" / "문맥 —"), with a leading dot for warning/critical. */
export function ChatContextText({ model, models, context }: ContextDisplayProps) {
  const display = contextDisplay(model, models, context, t);
  const label = t('문맥 {0}', display.ratio || '—');
  const dot = display.tone === 'critical'
    ? { variant: 'error' as const, label: t('위험') }
    : display.tone === 'warning'
      ? { variant: 'warning' as const, label: t('경고') }
      : null;
  return <Tooltip content={display.description} delay={300}>
    <span className="chat-context-text" tabIndex={0} role="note" aria-label={display.description}
      data-tone={display.tone || undefined}>
      {dot && <StatusDot variant={dot.variant} label={dot.label} />}
      <Text color="secondary" size="sm" hasTabularNumbers>{label}</Text>
    </span>
  </Tooltip>;
}
