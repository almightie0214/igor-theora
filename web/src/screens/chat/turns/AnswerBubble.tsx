import { useState } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { t } from '../../../app/language';
import { AssistantForward } from '../../assistant';
import { CopyBodyButton, turnCopyText } from '../../chat-files';
import { ChatMarkdown } from './ChatMarkdown';
import { answerMetaDetail, localTime, reviewText } from './format';
import { TimeMark } from './TimeMark';
import { ResponseMessage } from './ResponseMessage';
import type { ForwardProject, TranscriptOptions, TranscriptTurn } from './types';

function AnswerBody({ turn, project }: { turn: TranscriptTurn; project: string }) {
  if (turn.error) return <p data-user="" className="chat-error-text">{t(turn.error)}</p>;
  if (turn.delivery === 'steered') return <p data-user="" className="chat-steered-text">{turn.answer}</p>;
  const content = turn.kind === 'review' ? reviewText(turn.answer ?? '') : (turn.answer ?? '');
  return <>
    {turn.said?.map((text, index) => <div key={index} data-user="" className="chat-said">
      <ChatMarkdown text={text} project={project} />
    </div>)}
    <div data-user="" className="chat-answer-body">
      <ChatMarkdown text={content} project={project} />
    </div>
  </>;
}

export function AnswerBubble({ turn, chatId, project, scopeKey, projects, profile }: {
  profile?: TranscriptOptions['profile'];
  turn: TranscriptTurn;
  chatId?: number;
  project: string;
  scopeKey: string;
  projects: readonly ForwardProject[];
}) {
  const [open, setOpen] = useState(false);
  if (!turn.answer && !turn.error) return null;
  const local = localTime(turn.answered_at);
  const metaLabel = local ? `${t('모델·토큰')} · ${local.clock}` : t('모델·토큰');
  return <ResponseMessage profile={profile} metadata={
    <div className="chat-bubble-meta chat-answer-meta" data-meta-open={open || undefined}>
      {open && <span className="chat-meta-detail">{answerMetaDetail(turn)}</span>}
      <div className="chat-meta-keep">
        {turn.answer && turn.forwardable === true && !!chatId && (
          <AssistantForward chat={chatId} turn={turn.id} project={project} projects={projects} />
        )}
        <CopyBodyButton kind="answer" copyId={turn.id} scopeKey={scopeKey} getText={() => turnCopyText(turn, 'answer')} />
        <Button variant="ghost" size="sm" className="chat-meta-fold" aria-expanded={open} label={metaLabel}
          onClick={() => setOpen(value => !value)}>
          {local ? <TimeMark at={turn.answered_at} /> : t('모델·토큰')}
        </Button>
      </div>
    </div>
  }>
    <AnswerBody turn={turn} project={project} />
  </ResponseMessage>;
}
