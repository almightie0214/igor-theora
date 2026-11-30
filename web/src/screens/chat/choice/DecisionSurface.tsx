import { Card } from '@astryxdesign/core/Card';
import type { ComponentProps } from 'react';
import { t } from '../../../app/language';
import './choice.css';

export function DecisionSurface({ turnId, kind, ...props }: ComponentProps<typeof Card> & {
  turnId: number;
  kind?: string;
}) {
  return <Card role="region" aria-label={t('결정 질문')} data-choice={String(turnId)}
    data-choice-kind={kind || undefined} {...props} />;
}
