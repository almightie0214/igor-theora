import type { DecisionSpec, TranscriptTurn } from '../turns/types';

export type ChoiceAnswerDraft = {
  readonly option_id: string;
  readonly text?: string;
};

export type ChoiceAnswerPayloadItem = {
  readonly option_id: string;
  readonly text?: string;
};

export type ChoiceAnswerRequest = {
  readonly chat: number;
  readonly source_turn_id: number;
  readonly request_id: string;
  readonly accepts_choices: true;
  readonly answers: readonly ChoiceAnswerPayloadItem[];
};

export type PendingChoiceCardProps = {
  readonly chatId?: number;
  readonly turn: TranscriptTurn;
  readonly decision: DecisionSpec;
  readonly project: string;
};
