import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import { useAddress, useNavigate } from '../../../app/navigation';
import { t } from '../../../app/language';
import { useApi, useConsoleData } from '../../../data';
import { href } from '../../workspace/navigation';
import { targetKey } from '../../workspace/types';
import { useChatSession } from '../session';
import type { SendResult } from '../session';
import { useComposeModel, sendEnvironment } from './model';
import { ComposeActions, composeKey } from './actions';
import { ComposeOwnerContext } from './owner';
import type { LocalRequest } from './storage';

const visitKey = (target: LocalRequest['target']) => target.kind === 'new' ? JSON.stringify([target.project, 'new']) : targetKey(target);
class ComposerVisit {
  private closed = false;
  constructor(readonly identity: string) {}
  isCurrent = (request?: LocalRequest) => !this.closed && (!request || visitKey(request.target) === this.identity);
  close = () => { this.closed = true; };
}
class ComposerVisits {
  private current = new ComposerVisit('');
  private listeners = new Set<() => void>();
  constructor() { this.current.close(); }
  get = () => this.current;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  enter(identity: string) {
    this.current.close();
    const visit = new ComposerVisit(identity);
    this.current = visit;
    this.listeners.forEach(listener => listener());
    return visit.close;
  }
}

function useComposeOwner() {
  const owner = useContext(ComposeOwnerContext);
  if (!owner) throw new Error('ComposeProvider is required');
  return owner;
}
function composerScope(session: ReturnType<typeof useChatSession>) {
  const target = session.target!;
  const chat = session.chatId ?? session.detail?.chat.id ?? (target.kind === 'chat' ? target.chat : undefined);
  const goal = session.detail?.chat.goal ?? (target.kind === 'goal' ? target.goal : undefined);
  const key = composeKey(goal ? { kind: 'goal', project: target.project, goal } : target, chat);
  return { target, chat, goal, key };
}
export function useComposer() {
  const session = useChatSession(), api = useApi(), store = useConsoleData(), owner = useComposeOwner();
  const navigate = useNavigate(), address = useAddress();
  const { target, chat, goal, key } = composerScope(session);
  const identity = visitKey(target), visits = useMemo(() => new ComposerVisits(), []);
  const visit = useSyncExternalStore(visits.subscribe, visits.get, visits.get);
  const isCurrent = visit.isCurrent, inputRef = useRef<HTMLTextAreaElement>(null);
  const focus = () => { if (isCurrent()) inputRef.current?.focus({ preventScroll: true }); };
  const actions = useMemo(() => new ComposeActions(owner, api, isCurrent,
    project => store.tables({ project, tables: ['design_chats', 'design_turns'] })), [owner, api, isCurrent, store]);
  const read = () => owner.get(key), entry = useSyncExternalStore(owner.subscribe, read, read);
  useLayoutEffect(() => {
    const node = inputRef.current;
    if (node) { node.style.height = 'auto'; node.style.height = `${node.scrollHeight}px`; }
  }, [entry.draft.text]);
  const selection = useComposeModel(session, !!entry.draft.edit, owner, key);
  const environment = sendEnvironment(session, selection);
  const notFound = session.read.phase === 'error' && session.read.errorKind === 'not-found';
  const vanished = acceptedVanished(target, entry, chat, notFound);
  const acceptedTurn = vanished ? undefined : entry.accepted;
  environment.accepted = !!acceptedTurn;
  useAcceptedObservation(owner, key, entry, session.detail?.turns ?? [], vanished);
  if (acceptedTurn && !environment.turns.some(turn => turn.id === acceptedTurn.id)) environment.turns = [...environment.turns, acceptedTurn];
  environment.stopping ||= environment.turns.some(turn => turn.id === entry.stopTarget && !turn.answer && !turn.error && turn.delivery !== 'done');
  const latest = useRef(environment);
  useLayoutEffect(() => visits.enter(identity), [visits, identity]);
  useLayoutEffect(() => { latest.current = environment; });
  useEffect(() => {
    void owner.load(key).then(async () => {
      if (goal && chat) await owner.adopt(composeKey({ kind: 'chat', project: target.project, chat }, chat), key, isCurrent);
    }).catch(error => owner.patch(key, { error: String(error) }));
  }, [owner, key, goal, chat, target.project, isCurrent]);
  const requestIDs = JSON.stringify((session.detail?.turns ?? []).map(turn => (turn as { request_id?: string }).request_id));
  useEffect(() => {
    if (!entry.ready) return;
    const ids = new Set(JSON.parse(requestIDs) as (string | undefined)[]);
    for (const request of owner.get(key).draft.requests) if (ids.has(request.payload.request_id)) owner.updateRequest(key, request);
  }, [owner, key, requestIDs, entry.ready]);
  const refresh = () => { store.tables({ project: target.project, tables: ['design_chats', 'design_turns'] }); };
  const accepted = async (reply: SendResult, request: LocalRequest) => {
    if (request.target.kind === 'goal') {
      if (reply.chat > 0) session.bindChat?.(request.target, reply.chat);
      return;
    }
    if (isCurrent(request)) navigate(href({ kind: 'chat', project: request.target.project, chat: reply.chat }, address.project));
  };
  const current = () => isCurrent() ? latest.current : environment;
  const wait = async () => {
    await selection.model.waitForWrites();
    if (!isCurrent()) throw new Error(t('요청 취소'));
  };
  const addFiles = (files: File[]) => {
    const slot = owner.slot(key);
    if (!owner.get(slot).ready) return Promise.resolve();
    return owner.files.enqueue(files, { isValid: () => owner.get(slot).ready, getFiles: () => owner.get(slot).draft.files,
      commit: next => { owner.change(slot, { files: next }); }, onError: error => owner.patch(slot, { error: error.message }) });
  };
  return { session, api, target, chat, key, owner, entry, actions, environment, current, ...selection, accepted, acceptedTurn, addFiles, refresh,
    isCurrent, inputRef, focus,
    send: (transferred?: () => void, restored?: () => void) => actions.send(owner.slot(key), current, wait, accepted, transferred, restored) };
}
export type Composer = ReturnType<typeof useComposer>;

function acceptedVanished(
  target: LocalRequest['target'],
  entry: import('./owner').ComposeEntry,
  chat: number | undefined,
  notFound: boolean,
) {
  if (!entry.accepted) return false;
  if (notFound) return true;
  if (target.kind === 'new') return false;
  if (entry.boundChat !== undefined) return chat !== undefined && entry.acceptedChat !== undefined && chat !== entry.acceptedChat;
  return entry.acceptedChat !== undefined && chat !== entry.acceptedChat;
}
function useAcceptedObservation(
  owner: import('./owner').ComposeOwner,
  key: string,
  entry: import('./owner').ComposeEntry,
  turns: readonly import('../types').Turn[],
  vanished: boolean,
) {
  const accepted = entry.accepted;
  const observed = Boolean(accepted && turns.some(turn => turn.id === accepted.id && (turn.edit_version ?? 0) >= (accepted.edit_version ?? 0)));
  const stopped = entry.stopTarget !== undefined && turns.some(turn => turn.id === entry.stopTarget && (turn.answer || turn.error || turn.delivery === 'done'));
  useEffect(() => {
    if (vanished) owner.patch(key, { accepted: undefined, acceptedChat: undefined, stopTarget: undefined });
    else if (observed) owner.patch(key, { accepted: undefined, acceptedChat: undefined });
    if (stopped) owner.patch(key, { stopTarget: undefined });
  }, [owner, key, vanished, observed, stopped]);
}
