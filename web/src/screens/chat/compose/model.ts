import { useCallback, useEffect, useRef, useState } from 'react';
import { useDataSelector } from '../../../data';
import type { AssistantProfile } from '../../assistant';
import { useChatModelState } from '../../chat-models';
import type { ChatContext, ModelChoice, ModelProvider, ModelSettings } from '../../chat-models';
import type { QueueChat } from '../../chat-files';
import { useRead } from '../../workspace/useRead';
import type { ChatSession } from '../session';
import type { SendEnvironment } from './actions';
import type { ComposeOwner } from './owner';

const emptyProviders: readonly ModelProvider[] = [];
type AssistantSummary = Pick<AssistantProfile, 'name' | 'avatar'>;
type ComposeSettings = ModelSettings & { readonly assistant?: AssistantSummary };

function sameAssistant(a?: AssistantSummary, b?: AssistantSummary) {
  return a?.name === b?.name && a?.avatar === b?.avatar;
}
function useSettingsSnapshot(identity: string, data: ComposeSettings | undefined, fresh: boolean) {
  const valid = fresh && data?.roles && data?.models ? data : null;
  const [saved, setSaved] = useState<{ identity: string; data: ComposeSettings } | null>(null);
  if (valid && (saved?.identity !== identity || saved.data !== valid)) setSaved({ identity, data: valid });
  return valid ?? (saved?.identity === identity ? saved.data : null);
}
function useAssistantSnapshot(data: ComposeSettings | undefined, fresh: boolean) {
  const valid = fresh ? data?.assistant : undefined;
  const [saved, setSaved] = useState<AssistantSummary | undefined>(undefined);
  if (fresh && !sameAssistant(saved, valid)) setSaved(valid);
  return fresh ? valid : saved;
}
export function useComposeModel(session: ChatSession, editing: boolean, owner: ComposeOwner, key: string) {
  const target = session.target!, chat = session.chatId ?? session.detail?.chat.id ?? (target.kind === 'chat' ? target.chat : undefined);
  const identity = target.kind === 'goal'
    ? JSON.stringify(['goal', target.goal, target.project])
    : JSON.stringify([chat ?? 0, target.project]);
  const providers = useDataSelector(useCallback(
    state => (state.sources[target.project]?.providers ?? emptyProviders) as readonly ModelProvider[],
    [target.project],
  ));
  const [readScope, setReadScope] = useState(identity);
  const [visit, setVisit] = useState(0);
  const settingsKey = `settings:${identity}`, active = session.active && readScope === identity;
  // /api/settings has no SSE table signal, so each visible composer entry revalidates a settled read.
  const settingsRead = useRead<ComposeSettings>(
    [{ key: settingsKey, path: '/api/settings', revision: String(visit) }],
    active,
  )[settingsKey];
  const settledRef = useRef(false);
  useEffect(() => { settledRef.current = settingsRead.fresh; }, [settingsRead.fresh]);
  useEffect(() => {
    if (!active) return;
    return () => { if (settledRef.current) setVisit(count => count + 1); };
  }, [active]);
  const settings = useSettingsSnapshot(identity, settingsRead.data, settingsRead.fresh);
  const assistant = useAssistantSnapshot(settingsRead.data, settingsRead.fresh);
  const room = session.detail?.chat as ({ model?: ModelChoice } & QueueChat & ChatContext) | undefined;
  const model = useChatModelState({ chat: chat ?? 0, source: target.project, settings, room, editing });
  const { waitForWrites } = model;
  useEffect(() => {
    let current = true;
    void waitForWrites().then(() => { if (current) setReadScope(identity); });
    return () => { current = false; };
  }, [identity, waitForWrites]);
  const trackedModel = { ...model,
    selectModel: (choice: Pick<ModelChoice, 'provider' | 'model'>) => { model.selectModel(choice); owner.trackModel(key, model.waitForWrites()); },
    selectEffort: (index: number) => { model.selectEffort(index); owner.trackModel(key, model.waitForWrites()); },
    toggleFast: () => { model.toggleFast(); owner.trackModel(key, model.waitForWrites()); } };
  return { model: trackedModel, settings, settingsRead, assistant, room, providers };
}
export function sendEnvironment(session: ChatSession, selection: Pick<ReturnType<typeof useComposeModel>, 'model' | 'room'>): SendEnvironment {
  const target = session.target!;
  return { target, chat: session.chatId ?? session.detail?.chat.id ?? (target.kind === 'chat' ? target.chat : undefined),
    turns: session.detail?.turns ?? [], queuePaused: selection.room?.queue_paused, pendingChoice: selection.room?.pending_choice,
    stopping: !!session.detail?.chat.stopping || !!session.detail?.turns.some(turn => turn.stopping),
    model: selection.model.model, dirtyModel: selection.model.dirty };
}
