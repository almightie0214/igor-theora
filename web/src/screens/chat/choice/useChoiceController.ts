import { useEffect, useLayoutEffect, useMemo, useSyncExternalStore } from 'react';
import type { RefObject } from 'react';
import { t } from '../../../app/language';
import { ApiError, useApi, useConsoleData } from '../../../data';
import type { ApiClient, ConsoleStore } from '../../../data';
import { useReloadDraft } from '../../../header/ReloadBoundary';
import type { DecisionSpec } from '../turns/types';
import { buildChoiceRequest, choiceDone, nextOpenQuestion } from './logic';
import type { ChoiceAnswerDraft, ChoiceAnswerRequest } from './types';

function makeRequestId(): string {
  return typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function focusDefaultComposer(cardNode: HTMLElement | null) {
  const pane = cardNode?.closest('.chat-pane');
  const textarea = pane?.querySelector<HTMLTextAreaElement>('.chat-compose-seat textarea:not([disabled])');
  textarea?.focus({ preventScroll: true });
}

function toReportedError(api: ApiClient, failure: unknown): ApiError {
  if (failure instanceof ApiError) return failure;
  const message = failure instanceof Error ? failure.message : String(failure);
  return new ApiError(message, 'network', api.errors.begin());
}

function openIndexForSubmit(currentOpen: number, from: number, questionCount: number): number {
  if (currentOpen >= 0) return currentOpen;
  return from >= 0 && from < questionCount ? from : questionCount - 1;
}

export type ChoiceCardSnapshot = {
  readonly answers: readonly (ChoiceAnswerDraft | null)[];
  readonly open: number;
  readonly retry: ChoiceAnswerRequest | null;
  readonly busy: boolean;
  readonly closing: boolean;
  readonly error: string;
};

export type ChoiceControllerInput = {
  readonly chatId?: number;
  readonly sourceTurnId: number;
  readonly project: string;
  readonly decision: DecisionSpec;
  readonly cardRef: RefObject<HTMLElement | null>;
  readonly onFocusQuestion: (index: number) => void;
};

class ChoiceCardStore {
  private state: ChoiceCardSnapshot;
  private listeners = new Set<() => void>();
  // Effect activity tracks visibility/DOM attachment, not request ownership lifetime.
  private active = false;
  private submitted = false;
  private inflight: Promise<void> | null = null;
  private pendingReload = false;
  private pendingErrorReport: ApiError | null = null;
  private onFocusQuestion: (index: number) => void = () => {};

  constructor(
    private readonly api: ApiClient,
    private readonly store: ConsoleStore,
    private readonly chatId: number | undefined,
    private readonly sourceTurnId: number,
    private readonly project: string,
    private readonly questionCount: number,
    private readonly cardRef: RefObject<HTMLElement | null>,
  ) {
    this.state = {
      answers: Array.from({ length: questionCount }, () => null),
      open: 0,
      retry: null,
      busy: false,
      closing: false,
      error: '',
    };
  }

  getSnapshot = () => this.state;

  hasDirty = (): boolean => {
    if (this.submitted) return false;
    if (this.cardRef.current && !this.cardRef.current.isConnected) return false;
    return this.state.retry !== null || this.state.answers.some(answer => Boolean(answer?.option_id || answer?.text));
  };

  settle = (): Promise<void> => this.inflight ?? Promise.resolve();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  start = () => {
    this.active = true;
    if (this.pendingReload) {
      this.pendingReload = false;
      this.store.tables({ project: this.project, tables: ['design_chats', 'design_turns'] });
    }
    if (this.pendingErrorReport) {
      const error = this.pendingErrorReport;
      this.pendingErrorReport = null;
      this.api.errors.report(error);
    }
    return () => { this.active = false; };
  };

  syncFocusHandler(onFocusQuestion: (index: number) => void) {
    this.onFocusQuestion = onFocusQuestion;
  }

  private publish(patch: Partial<ChoiceCardSnapshot>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach(listener => listener());
  }

  private get canAct(): boolean {
    return Boolean(this.chatId && this.chatId > 0);
  }

  private get isLocked(): boolean {
    return this.state.busy || this.state.closing || Boolean(this.state.retry);
  }

  private requestReload() {
    if (this.active) {
      this.store.tables({ project: this.project, tables: ['design_chats', 'design_turns'] });
      return;
    }
    this.pendingReload = true;
  }

  private reportError(error: ApiError) {
    if (this.active) {
      this.api.errors.report(error);
      return;
    }
    this.pendingErrorReport = error;
  }

  toggleQuestion = (index: number) => {
    if (this.isLocked) return;
    this.publish({ open: this.state.open === index ? -1 : index });
  };

  selectOption = (index: number, optionId: string) => {
    if (this.isLocked) return;
    const next = this.state.answers.slice();
    next[index] = { ...next[index], option_id: optionId };
    this.publish({ answers: next });
  };

  updateNote = (index: number, text: string) => {
    if (this.isLocked) return;
    const existing = this.state.answers[index];
    if (!existing?.option_id) return;
    const next = this.state.answers.slice();
    next[index] = { ...existing, text };
    this.publish({ answers: next });
  };

  advance = (from: number) => {
    if (choiceDone(this.state.answers, this.questionCount)) {
      void this.submitAnswer(from);
      return;
    }
    if (this.isLocked) return;
    const next = nextOpenQuestion(this.state.answers, this.state.open + 1);
    if (next < 0) return;
    this.publish({ open: next });
    this.onFocusQuestion(next);
  };

  private resolvePayload(): ChoiceAnswerRequest {
    if (this.state.retry) return this.state.retry;
    return buildChoiceRequest({
      chatId: this.chatId!,
      sourceTurnId: this.sourceTurnId,
      answers: this.state.answers,
      requestId: makeRequestId(),
    });
  }

  private handleAnswerError(failure: unknown) {
    if (failure instanceof ApiError && failure.kind === 'cancelled') return;
    if (failure instanceof ApiError && failure.status > 0) {
      const retry = failure.status < 500 ? null : this.state.retry;
      this.publish({ error: failure.message, retry });
      this.requestReload();
      return;
    }
    this.publish({ error: t('답 전송 결과 미확인 · 같은 답을 재확인하세요') });
    this.reportError(toReportedError(this.api, failure));
  }

  submitAnswer = async (from = -1) => {
    if (!this.canAct || this.state.busy || this.state.closing) return;
    if (!choiceDone(this.state.answers, this.questionCount)) return;
    const payload = this.resolvePayload();
    const nextOpen = openIndexForSubmit(this.state.open, from, this.questionCount);
    this.publish({ retry: payload, open: nextOpen, busy: true, error: '' });
    const request = this.api.post('/design/choice/answer', payload, { project: this.project }).then(() => {
      this.submitted = true;
      this.requestReload();
    });
    this.inflight = request.catch(() => {});
    try {
      await request;
    } catch (failure) {
      this.handleAnswerError(failure);
    } finally {
      this.inflight = null;
      this.publish({ busy: false });
    }
  };

  private handleCloseError(failure: unknown) {
    if (failure instanceof ApiError && failure.kind === 'cancelled') return;
    if (failure instanceof ApiError && failure.status === 409) {
      this.requestReload();
      return;
    }
    this.publish({ error: failure instanceof Error ? failure.message : String(failure) });
  }

  closeCard = async () => {
    if (!this.canAct || this.state.busy || this.state.closing) return;
    this.publish({ closing: true, error: '' });
    try {
      const body = { chat: this.chatId!, source_turn_id: this.sourceTurnId };
      await this.api.post('/design/choice/close', body, { project: this.project });
      this.submitted = true;
      this.requestReload();
      if (this.active) focusDefaultComposer(this.cardRef.current);
    } catch (failure) {
      this.handleCloseError(failure);
    } finally {
      this.publish({ closing: false });
    }
  };
}

export function useChoiceController({
  chatId, sourceTurnId, project, decision, cardRef, onFocusQuestion,
}: ChoiceControllerInput) {
  const api = useApi();
  const store = useConsoleData();
  const questionCount = decision.questions.length;
  const owner = useMemo(
    () => new ChoiceCardStore(api, store, chatId, sourceTurnId, project, questionCount, cardRef),
    [api, store, chatId, sourceTurnId, project, questionCount, cardRef],
  );

  useEffect(() => owner.start(), [owner]);
  useLayoutEffect(() => { owner.syncFocusHandler(onFocusQuestion); }, [owner, onFocusQuestion]);
  useReloadDraft(owner.hasDirty, owner.settle);

  const state = useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  return {
    ...state,
    canAct: Boolean(chatId && chatId > 0),
    locked: state.busy || state.closing || Boolean(state.retry),
    done: choiceDone(state.answers, questionCount),
    toggleQuestion: owner.toggleQuestion,
    selectOption: owner.selectOption,
    updateNote: owner.updateNote,
    advance: owner.advance,
    closeCard: owner.closeCard,
  };
}
