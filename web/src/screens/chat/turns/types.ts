import type { ReactNode } from 'react';
import type { AssistantProfile, AssistantTurn } from '../../assistant/types';
import type { ChatAttachment, DraftFile, QueueAction, QueueChat } from '../../chat-files/types';
import type { Chat, ChatDetail, Turn } from '../types';

export type ChoiceOption = {
  readonly id: string;
  readonly label: string;
  readonly description?: string;
};

export type ChoiceQuestion = {
  readonly title: string;
  readonly description?: string;
  readonly recommended?: string;
  readonly options: readonly ChoiceOption[];
};

export type DecisionSpec = {
  readonly kind?: string;
  readonly questions: readonly ChoiceQuestion[];
};

export type TranscriptTurn = Turn & Omit<AssistantTurn, 'id'> & {
  readonly unread?: boolean;
  readonly uncached?: number;
  readonly cached?: number;
  readonly output?: number;
  readonly answered_model?: string;
  readonly forwardable?: boolean;
  readonly source_turn_id?: number;
  readonly choice_closed_at?: string;
  readonly decision?: DecisionSpec;
  readonly task_answer_status?: string;
  readonly applied?: boolean;
};

export type TranscriptChat = Chat & QueueChat & {
  readonly uncached?: number;
  readonly cached?: number;
  readonly output?: number;
};

export type TranscriptDetail = Omit<ChatDetail, 'chat' | 'turns'> & {
  readonly chat: TranscriptChat;
  readonly turns: readonly TranscriptTurn[];
};

export type LocalRequestState = 'sending' | 'uncertain' | 'rejected';

export type LocalRequest = {
  readonly key: string;
  readonly at: string;
  readonly state: LocalRequestState;
  readonly reason?: string;
  readonly payload: {
    readonly request_id: string;
    readonly text: string;
  };
  readonly files: readonly DraftFile[];
};

export type RenderChoice = (props: {
  turn: TranscriptTurn;
  decision: DecisionSpec;
  project: string;
  chatId?: number;
}) => ReactNode;

export type ForwardProject = {
  readonly id: string;
  readonly name: string;
};

export type TranscriptOptions = {
  readonly renderChoice?: RenderChoice;
  readonly localRequests?: readonly LocalRequest[];
  readonly activeLocalKey?: string;
  readonly onLocalAction?: (request: LocalRequest) => void;
  readonly editingTurnId?: number | null;
  readonly queueBusy?: boolean;
  readonly hasAccepted?: boolean;
  readonly isComposing?: boolean;
  readonly onQueueAction?: (turn: TranscriptTurn, action: QueueAction) => void;
  readonly profile?: Pick<AssistantProfile, 'name' | 'avatar'>;
  readonly projects?: readonly ForwardProject[];
  readonly allPhotos?: readonly ChatAttachment[];
};
