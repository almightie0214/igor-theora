import type { MouseEvent, ReactNode } from 'react';
import { t } from '../../app/language';
import { StatusIndicator } from '../../parts/controls';
import { SourceBox } from '../../parts/surfaces';
import { processText } from '../../shell/names';
import { TimeTag } from '../../parts/controls';
import { AnswerSourceView } from '../detail/AnswerSource';
import {
  decisionChatHref, decisionLinkHref, decisionRunHref, decisionVerdictLabel,
  decisionVerdictTone, isChatLinkedInHistory, isPositiveSeq,
} from './model';
import type { DecisionAdvice, DecisionHumanQuestion, DecisionQuestion, DecisionResponse, DecisionView } from './types';

type Navigate = (href: string, options?: { replace?: boolean }) => void;

function followLink(event: MouseEvent<HTMLAnchorElement>, href: string, onNavigate?: Navigate) {
  if (!onNavigate || event.defaultPrevented || event.button !== 0) return;
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  onNavigate(href);
}

function InternalLink({ href, className, onNavigate, children }: {
  href: string; className?: string; onNavigate?: Navigate; children: ReactNode;
}) {
  return <a className={className} href={href} onClick={event => followLink(event, href, onNavigate)}>{children}</a>;
}

function DecisionVerdict({ value }: { value: string }) {
  return <StatusIndicator status={decisionVerdictTone(value)} label={decisionVerdictLabel(value)} />;
}

function DecisionRunLink({ item, run, onNavigate }: { item: DecisionView; run: string; onNavigate?: Navigate }) {
  return <InternalLink className="decision-mono" href={decisionRunHref(item, run)} onNavigate={onNavigate}>run {run}</InternalLink>;
}

function DecisionSeqLink({ item, seq, onNavigate }: { item: DecisionView; seq: string; onNavigate?: Navigate }) {
  return <InternalLink className="decision-mono" href={decisionLinkHref(item, seq)} onNavigate={onNavigate}>D{seq}</InternalLink>;
}

function DecisionChatLink({ item, chatId, label, turn = '', onNavigate }: {
  item: DecisionView; chatId?: string; label: string; turn?: string; onNavigate?: Navigate;
}) {
  if (!isPositiveSeq(chatId)) return <>{t('대화 없음')}</>;
  return <InternalLink href={decisionChatHref(chatId, item.project)} onNavigate={onNavigate}>
    {label}{turn ? ` · #${turn}` : ''}
  </InternalLink>;
}

function HumanQuestionHistory({ item, question, now, onNavigate }: {
  item: DecisionView; question: DecisionHumanQuestion; now: number; onNavigate?: Navigate;
}) {
  const answers = question.answers ?? [];
  return <div className="decision-history">
    <span>{t('사람 질문')} #{question.seq} · <TimeTag at={question.at} now={now} /></span>
    <SourceBox text={question.body} />
    <p><DecisionChatLink item={item} chatId={question.chat_id} label={t('관련 대화')} turn={question.turn_id} onNavigate={onNavigate} /></p>
    {answers.length > 0 ? answers.map(answer => <div key={answer.input_id} className="decision-history">
      <span>
        {t('원천 입력')} #{answer.input_id}
        {answer.source_turn ? ` · #${answer.source_turn}` : ''} · <TimeTag at={answer.at} now={now} />
      </span>
      <AnswerSourceView body={answer.body} sourceTurn={answer.source_turn} source={answer.source} />
    </div>) : t('답 미기록')}
  </div>;
}

function AdviceHistory({ item, advice, now, onNavigate }: {
  item: DecisionView; advice?: readonly DecisionAdvice[]; now: number; onNavigate?: Navigate;
}) {
  const list = advice ?? [];
  if (!list.length) return <>{t('미기록')}</>;
  return <>{list.map(entry => <div key={entry.run_id} className="decision-history">
    <DecisionRunLink item={item} run={entry.run_id} onNavigate={onNavigate} /> · #{entry.request_id} · <DecisionVerdict value={entry.status} />
    <p data-user>{entry.instruction || '—'}</p>
    {entry.result && <SourceBox text={entry.result} />}
    <TimeTag at={entry.started_at} now={now} /> · <TimeTag at={entry.finished_at} now={now} />
    {entry.human_question && <HumanQuestionHistory item={item} question={entry.human_question} now={now} onNavigate={onNavigate} />}
  </div>)}</>;
}

function ResponseHistory({ item, now, onNavigate }: { item: DecisionView; now: number; onNavigate?: Navigate }) {
  const list: readonly DecisionResponse[] = item.responses ?? [];
  if (!list.length) return <>{item.response_status === 'unrecorded' ? t('미기록') : t('미확인')}</>;
  return <>{list.map(response => <div key={response.seq} className="decision-history">
    <DecisionSeqLink item={item} seq={response.seq} onNavigate={onNavigate} /> · <DecisionRunLink item={item} run={response.run_id} onNavigate={onNavigate} />
    {' · '}<TimeTag at={response.at} now={now} />
    {response.source_input ? ` · ${t('원천 입력')} #${response.source_input}` : ''}
    <dl className="decision-fields">
      <dt>{t('상황')}</dt><dd data-user>{response.situation || '—'}</dd>
      <dt>{t('고른 것')}</dt><dd data-user>{response.choice || '—'}</dd>
      <dt>{t('근거')}</dt><dd data-user>{response.reason || '—'}</dd>
    </dl>
  </div>)}</>;
}

function QuestionHistory({ item, now, onNavigate }: { item: DecisionView; now: number; onNavigate?: Navigate }) {
  const list: readonly DecisionQuestion[] = item.questions ?? [];
  if (!list.length) return <>{item.question_status === 'unlinked' ? t('연결 없음') : t('미확인')}</>;
  return <>{list.map(question => <div key={question.seq} className="decision-history">
    #{question.seq} · <DecisionRunLink item={item} run={question.run_id} onNavigate={onNavigate} />
    <dl className="decision-fields">
      <dt>{t('질문')}</dt><dd data-user>{question.question || '—'}</dd>
      <dt>{t('맥락')}</dt><dd data-user>{question.context || '—'}</dd>
    </dl>
    <AdviceHistory item={item} advice={question.advice} now={now} onNavigate={onNavigate} />
  </div>)}</>;
}

function DecisionOrigin({ item, now, onNavigate }: { item: DecisionView; now: number; onNavigate?: Navigate }) {
  return <>
    <DecisionRunLink item={item} run={item.run_id} onNavigate={onNavigate} />
    {' · '}{processText(item.attempt, item.round)}
    {item.lane ? ` · ${t('lane')}` : ''}
    {item.parent_run && <>{' · '}<DecisionRunLink item={item} run={item.parent_run} onNavigate={onNavigate} /></>}
    {' · '}<TimeTag at={item.at} now={now} />
  </>;
}

export function DecisionDetail({ item, now, onNavigate }: {
  item: DecisionView | null | undefined; now: number; onNavigate?: Navigate;
}) {
  if (item === null) return <p className="decision-empty">{t('다른 Task의 결정입니다.')}</p>;
  if (!item) return <p className="decision-empty">{t('결정 불러오는 중…')}</p>;
  const linked = isChatLinkedInHistory(item);
  return <dl className="decision-fields">
    <dt>{t('원천')}</dt>
    <dd><DecisionOrigin item={item} now={now} onNavigate={onNavigate} /></dd>
    {item.source_decision && <>
      <dt>{t('원천 결정')}</dt>
      <dd><DecisionSeqLink item={item} seq={item.source_decision} onNavigate={onNavigate} /></dd>
    </>}
    {item.source_input && <>
      <dt>{t('원천 입력')}</dt>
      <dd>#{item.source_input}</dd>
    </>}
    <dt>{t('상황')}</dt><dd data-user>{item.situation || '—'}</dd>
    <dt>{t('고른 것')}</dt><dd data-user>{item.choice || '—'}</dd>
    <dt>{t('근거')}</dt><dd data-user>{item.reason || '—'}</dd>
    <dt>{t('경로')}</dt><dd data-user>{(item.paths ?? []).join('\n') || '—'}</dd>
    <dt>{t('판정')}</dt>
    <dd>
      <DecisionVerdict value={item.verdict} />
      {Boolean(item.advice?.length) && <AdviceHistory item={item} advice={item.advice} now={now} onNavigate={onNavigate} />}
    </dd>
    <dt>{t('구현자 응답')}</dt>
    <dd>
      {item.response_status === 'recorded' ? t('기록됨') : ''}
      <ResponseHistory item={item} now={now} onNavigate={onNavigate} />
    </dd>
    <dt>{t('질문')}</dt>
    <dd><QuestionHistory item={item} now={now} onNavigate={onNavigate} /></dd>
    {!linked && <>
      <dt>{t('Goal 대화')}</dt>
      <dd><DecisionChatLink item={item} chatId={item.task_chat} label={t('Goal 대화')} onNavigate={onNavigate} /></dd>
    </>}
  </dl>;
}
