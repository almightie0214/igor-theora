import { t } from '../../../app/language';
import type { ApiClient } from '../../../data';
import { ApiError } from '../../../data/errors';
import { sendMessage } from '../session';
import type { SendResult } from '../session';
import type { Target } from '../../workspace/navigation';
import type { ModelChoice } from '../../chat-models';
import type { Turn } from '../types';
import { pendingTurn } from '../types';
import type { ComposeOwner, ComposeTarget } from './owner';
import type { Draft, EditRequest, LocalRequest, Payload } from './storage';

export const composeKey = (target?: Target, chat?: number) => target?.kind === 'goal' ? JSON.stringify([target.project, 'goal', target.goal])
  : chat ? JSON.stringify([target?.project, 'chat', chat]) : target?.kind === 'new' ? 'new' : JSON.stringify(target);
export type SendEnvironment = {
  target: Target; chat?: number; turns: readonly Turn[]; queuePaused?: boolean; pendingChoice?: number; stopping: boolean; accepted?: boolean;
  model: ModelChoice | null; dirtyModel: boolean;
};
const uncertain = (error: unknown) => !(error instanceof ApiError) || error.status === 0 || error.status >= 500;
const reason = (error: unknown) => error instanceof Error ? error.message : String(error);
export const sendMode = (env: SendEnvironment) => env.queuePaused ? 'steer' : env.turns.some(pendingTurn) ? 'queue' : 'send';
export function validateMessage(text: string, count: number) {
  if (new TextEncoder().encode(text).length > 32768) throw new Error(t('메시지는 32 KiB 이하의 text여야 합니다'));
  if (!text.trim() && !count) throw new Error(t('메시지나 첨부를 추가하세요'));
}
function createPayload(draft: Draft, env: SendEnvironment): Payload {
  validateMessage(draft.text, draft.files.length);
  return { text: draft.text, request_id: crypto.randomUUID(), mode: sendMode(env), accepts_choices: true,
    attachments: draft.files.map(({ name, mime, data }) => ({ name, mime, data })),
    ...(env.dirtyModel && env.model ? { model: { ...env.model } } : {}) };
}
function acceptedTurn(reply: SendResult, request: LocalRequest): Turn {
  const input = (reply as SendResult & { input?: Turn }).input;
  return input ?? {
    id: reply.turn, text: request.payload.text, created_at: request.at,
    delivery: request.payload.mode === 'queue' ? 'queued' : 'ready',
  };
}
export type AcceptedCallback = (reply: SendResult, request: LocalRequest) => Promise<void>;
export class ComposeActions {
  constructor(readonly owner: ComposeOwner, private api: ApiClient, private isCurrent: (request?: LocalRequest) => boolean,
    private invalidate: (project: string) => void) {}
  async send(target: ComposeTarget, current: () => SendEnvironment, wait: () => Promise<unknown>, accepted: AcceptedCallback, transferred: () => void = () => {}, restored: () => void = () => {}) {
    const entry = this.owner.get(target);
    if (!entry.ready || entry.busy || entry.composing || this.blocked(target, current())) return;
    this.owner.patch(target, { busy: true, error: '' });
    try {
      await this.owner.files.whenIdle(); await wait();
      const env = current(), latest = this.owner.get(target);
      if (!latest.ready || latest.composing || this.blocked(target, env)) return;
      if (!env.target.project) throw new Error(t('프로젝트를 선택하세요'));
      if (latest.draft.editRequest) { await this.edit(target, env, latest.draft.editRequest); transferred(); return; }
      const draft = latest.draft, payload = createPayload(draft, env);
      if (draft.edit) {
        const request = { payload, target: draft.edit, generation: draft.generation, files: draft.files };
        this.owner.change(target, { editRequest: request }); await this.owner.persist(target);
        await this.edit(target, env, request); transferred(); return;
      }
      const request: LocalRequest = { payload, target: env.target, chat: env.chat, files: draft.files, state: 'sending', reason: '', at: new Date().toISOString() };
      await this.stage(target, request); transferred();
      await this.transmit(target, request, accepted, restored);
    } catch (error) { if (this.isCurrent()) this.owner.patch(target, { error: reason(error) }); }
    finally { this.owner.patch(target, { busy: false }); }
  }
  private async stage(target: ComposeTarget, request: LocalRequest) {
    const draft = this.owner.get(target).draft;
    this.owner.change(target, { requests: [...draft.requests, request], text: '', files: [] });
    try { await this.owner.persist(target); }
    catch (error) {
      this.owner.updateRequest(target, request, { state: 'rejected', reason: reason(error) });
      await this.owner.restore(target, request, () => this.isCurrent(request)).catch(() => {}); throw error;
    }
  }
  private blocked(target: ComposeTarget, env: SendEnvironment) {
    const draft = this.owner.get(target).draft;
    return env.stopping || env.accepted || !!env.pendingChoice && !!draft.edit || draft.requests.some(request => request.state !== 'rejected');
  }
  async retry(target: ComposeTarget, request: LocalRequest, accepted: AcceptedCallback) {
    const entry = this.owner.get(target);
    if (!entry.ready || entry.busy || request.state === 'rejected' || !entry.draft.requests.some(r => r.payload.request_id === request.payload.request_id)) return;
    this.owner.patch(target, { busy: true, error: this.isCurrent(request) ? '' : entry.error });
    try { await this.transmit(target, request, accepted); }
    catch (error) { if (this.isCurrent(request)) this.owner.patch(target, { error: reason(error) }); }
    finally { this.owner.patch(target, { busy: false }); }
  }
  private async transmit(target: ComposeTarget, request: LocalRequest, accepted: AcceptedCallback, restored: () => void = () => {}) {
    this.owner.updateRequest(target, request, { state: 'sending' }); await this.owner.persist(target);
    let reply: SendResult;
    try { reply = await sendMessage(this.api, request.target, request.chat, request.payload); }
    catch (error) {
      // An authoritative request_id observation may already have retired this outbox item.
      if (!this.owner.get(target).draft.requests.some(item => item.payload.request_id === request.payload.request_id)) return;
      const state = uncertain(error) ? 'uncertain' : 'rejected';
      this.owner.updateRequest(target, request, { state, reason: reason(error) });
      if (this.isCurrent(request)) this.owner.patch(target, { error: state === 'uncertain' ? t('전송 결과 미확인 · 같은 요청을 재전송하세요') : reason(error) });
      await this.owner.persist(target);
      if (state === 'rejected' && await this.owner.restore(target, request, () => this.isCurrent(request))) restored();
      return;
    }
    this.invalidate(request.target.project);
    this.owner.acceptSend(target, acceptedTurn(reply, request), reply.chat, request.target.kind === 'goal', !request.chat);
    const roomKey = composeKey(request.target, reply.chat), destination = request.chat ? target : roomKey;
    try {
      this.owner.updateRequest(target, request);
      try { await this.owner.persist(target); }
      finally { if (!request.chat) await this.owner.adopt(target, roomKey, () => this.isCurrent(request)); }
    } catch (error) { this.acceptedError(destination, error); }
    // Server acceptance remains true even when local cleanup fails.
    try { await accepted(reply, request); }
    catch (error) { this.acceptedError(destination, error); }
  }
  private acceptedError(target: ComposeTarget, error: unknown) {
    this.owner.patch(target, { error: `${t('메시지는 수용됨 · 저장 상태를 다시 불러오세요')} · ${reason(error)}` });
  }
  private async edit(target: ComposeTarget, env: SendEnvironment, request: EditRequest) {
    try {
      const { mode: _mode, ...payload } = request.payload; void _mode;
      const reply = await this.api.post<{ input?: Turn; turn: number }>('/design/queue/edit', { ...payload, chat: env.chat, turn: request.target.id, edit_version: request.target.edit_version }, { project: env.target.project });
      this.invalidate(env.target.project);
      const entry = this.owner.get(target), same = entry.draft.generation === request.generation && !entry.composing;
      const sent = new Set(request.files.map(file => file.id));
      this.owner.change(target, { edit: undefined, editRequest: undefined, files: entry.draft.files.filter(file => !sent.has(file.id)), ...(same ? { text: '' } : {}) });
      this.owner.acceptEdit(target, reply.input, env.chat);
      await this.owner.persist(target);
    } catch (error) {
      if (!uncertain(error)) this.owner.change(target, { editRequest: undefined });
      throw error;
    }
  }
}
