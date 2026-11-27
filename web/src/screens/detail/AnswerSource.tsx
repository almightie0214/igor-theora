import { useId } from 'react';
import { t } from '../../app/language';

export type AnswerEntry = {
  readonly turn: number;
  readonly role: 'question' | 'human' | 'designer';
  readonly text: string;
  readonly attachments?: readonly string[];
};

export type AnswerSource = {
  readonly chat: number;
  readonly question: number;
  readonly input: number;
  readonly from: number;
  readonly to: number;
  readonly entries: readonly AnswerEntry[];
};

function EntryItem({ entry }: { entry: AnswerEntry }) {
  if (entry.role === 'human') {
    return <div className="answer-source-entry">
      {entry.text !== '' && <p className="answer-source-text" data-user="">{entry.text}</p>}
      {Boolean(entry.attachments?.length) && (
        <p className="answer-source-attachments" data-user="">{entry.attachments!.join(', ')}</p>
      )}
    </div>;
  }
  const label = entry.role === 'question' ? t('Task 질문') : t('설계자');
  return <div className="answer-source-entry">
    <div className="answer-source-role">{label}</div>
    <p className="answer-source-text">{entry.text}</p>
  </div>;
}

export function AnswerSourceView({ body, sourceTurn, source }: {
  body: string;
  sourceTurn?: string | number;
  source?: AnswerSource;
}) {
  const id = useId();
  if (!source && !sourceTurn) {
    return <div className="answer-source">
      <section className="answer-source-block" aria-labelledby={`${id}-direct`}>
        <div id={`${id}-direct`} className="answer-source-head">{t('사람 답')}</div>
        <p className="answer-source-text" data-user="">{body}</p>
      </section>
    </div>;
  }
  return <div className="answer-source">
    <section className="answer-source-block" aria-labelledby={`${id}-orig`}>
      <div id={`${id}-orig`} className="answer-source-head">{t('사람 원문')}</div>
      {source && source.entries.length > 0
        ? source.entries.map(entry => <EntryItem key={`${entry.turn}-${entry.role}`} entry={entry} />)
        : <p className="answer-source-missing">{t('원문 대화 없음')}</p>}
    </section>
    <section className="answer-source-block" aria-labelledby={`${id}-interp`}>
      <div id={`${id}-interp`} className="answer-source-head">{t('설계자 해석 · 사람 결정 아님')}</div>
      <p className="answer-source-text">{body}</p>
    </section>
  </div>;
}
