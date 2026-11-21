import { useLayoutEffect, useRef } from 'react';
import { t } from '../../app/language';
import { Button, Icon, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Callout, SourceBox } from '../../parts/surfaces';
import { stamp } from '../detail/labels';
import { readDecisionQuery } from '../detail/navigation';
import type { DetailTabSlotProps } from '../detail/tabs';
import { useMinuteClock } from './clock';
import { DecisionDetail } from './DecisionDetail';
import { decisionTotalPages, decisionVerdictLabel, decisionVerdictTone, tabEntries } from './model';
import { useDecisionTab } from './useDecisionTab';
import './decisions.css';

function DecisionError({ error }: { error: string }) {
  if (!error) return null;
  return <Callout kind="error">
    <div>{t('결정을 불러오지 못했습니다.')}</div>
    <details className="decision-error-details">
      <summary>{t('원문')}</summary>
      <SourceBox text={error} />
    </details>
  </Callout>;
}

export function DecisionTab({ taskRef, selected, hostActive, documentVisible, address, onNavigate }: DetailTabSlotProps) {
  const active = selected && hostActive && documentVisible;
  const targetSeq = readDecisionQuery(address.query);
  const { state, toggle, setPage, refresh } = useDecisionTab(taskRef, { active, targetSeq });
  const now = useMinuteClock(active);
  const rootRef = useRef<HTMLDivElement>(null);
  const refreshRef = useRef<HTMLButtonElement>(null);
  const headRefs = useRef(new Map<string, HTMLButtonElement>());
  const focusedRef = useRef<{ seq: string; node: HTMLElement } | null>(null);

  useLayoutEffect(() => {
    const saved = focusedRef.current;
    if (!saved || !active) return;
    if (saved.node.isConnected) return;
    const current = document.activeElement;
    if (current && current !== document.body && !rootRef.current?.contains(current)) return;
    const fallback = (saved.seq ? headRefs.current.get(saved.seq) : null) ?? refreshRef.current;
    if (fallback?.isConnected) {
      fallback.focus({ preventScroll: true });
      focusedRef.current = { seq: saved.seq, node: fallback };
    } else {
      focusedRef.current = null;
    }
  });

  const pages = decisionTotalPages(state.total);
  const entries = tabEntries(state.rows, state.open, state.items);

  return <div ref={rootRef} className="decision-tab" onFocusCapture={event => {
    if (!(event.target instanceof HTMLElement)) return;
    const entry = event.target.closest<HTMLElement>('[data-decision-entry]');
    focusedRef.current = { seq: entry?.dataset.decisionEntry ?? '', node: event.target };
  }}>
    <div className="decision-tools">
      <SmallLabelButton ref={refreshRef} onPress={refresh}>{t('결정 다시 읽기')}</SmallLabelButton>
      <span role="status" className="decision-status-text">
        {state.busy && <Icon name="spinner" label={t('결정 불러오는 중…')} className="control-spin" />}
        {state.at ? t('마지막 확인 {0}', stamp(state.at)) : ''}
      </span>
      {state.page > 1 && <SmallLabelButton onPress={() => setPage(state.page - 1)}>{t('이전')}</SmallLabelButton>}
      <span>{t('{0} / {1} 페이지', state.page, pages)}</span>
      {state.page < pages && <SmallLabelButton onPress={() => setPage(state.page + 1)}>{t('다음')}</SmallLabelButton>}
    </div>
    <DecisionError error={state.error} />
    {entries.length > 0 ? entries.map(row => {
      const open = state.open.has(row.seq);
      const bodyId = `decision-body-${row.seq}`;
      return <section key={row.seq} className="decision-entry" data-decision-entry={row.seq}>
        <Button
          ref={node => {
            if (node) headRefs.current.set(row.seq, node);
            else headRefs.current.delete(row.seq);
          }}
          className="decision-head"
          aria-expanded={open}
          aria-controls={bodyId}
          onPress={() => toggle(row.seq)}
        >
          <span className="decision-mono">D{row.seq}</span>
          <span data-user className="decision-clip">{row.situation}</span>
          <span data-user className="decision-clip">{row.choice}</span>
          <StatusIndicator status={decisionVerdictTone(row.verdict)} label={decisionVerdictLabel(row.verdict)} />
        </Button>
        {open && <div id={bodyId} className="decision-body">
          <DecisionDetail item={state.items.get(row.seq)} now={now} onNavigate={onNavigate} />
        </div>}
      </section>;
    }) : state.rows !== null ? (
      <p className="decision-empty">{t('결정 기록이 없습니다.')}</p>
    ) : state.error ? null : (
      <p className="decision-empty">{t('결정 불러오는 중…')}</p>
    )}
  </div>;
}
