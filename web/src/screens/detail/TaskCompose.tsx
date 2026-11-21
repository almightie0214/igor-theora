import { useLayoutEffect, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { t } from '../../app/language';
import { useApi } from '../../data';
import { MultilineInput, SmallLabelButton } from '../../parts/controls';
import { taskEnded } from './labels';
import { useOwnedDraft } from './useTaskDetail';
import type { TaskRow } from './useTaskDetail';
import './content.css';

type Selection = { start: number; end: number; direction: 'forward' | 'backward' | 'none'; focused: boolean };
type Draft = ReturnType<typeof useOwnedDraft>;
type SendState = { busy?: boolean; error?: string };

function useEditorSelection(input: RefObject<HTMLTextAreaElement | null>, positions: Map<string, Selection>, owner: string) {
  useLayoutEffect(() => {
    const node = input.current;
    if (!node) return;
    const saved = positions.get(owner);
    if (saved) {
      if (saved.focused) node.focus({ preventScroll: true });
      node.setSelectionRange(saved.start, saved.end, saved.direction);
    }
    return () => {
      positions.set(owner, { start: node.selectionStart, end: node.selectionEnd,
        direction: node.selectionDirection, focused: document.activeElement === node });
    };
  }, [input, owner, positions]);
}
function TaskQuestions({ task }: { task: TaskRow }) {
  const questions = task.human_questions;
  const target = questions[0] ? t('답할 질문 #{0}', questions[0].seq) : task.status === 'blocked' ? t('막힘에 대한 지시') : t('일반 지시');
  return <div className="detail-questions" role="region" aria-label={t('질문')} tabIndex={0}>
    <p>{target}</p>
    {!questions.length && task.status === 'blocked' && <p>{task.blocked_reason}</p>}
    {questions.map(question => <section key={question.seq}>
      <h3>{t('질문')} #{question.seq}</h3>
      <p>{question.summary}</p><p>{question.instruction}</p><p>{question.reason}</p>
      {question.chat && !taskEnded(task) && !task.closed && <a href={`/design/${question.chat}?source=${encodeURIComponent(task.project)}`}>{t('Goal 대화')}</a>}
    </section>)}
  </div>;
}
function ComposeEditor({ task, owner, draft, positions, state, send, visible }: {
  task: TaskRow; owner: string; draft: Draft; positions: Map<string, Selection>; state: SendState; send: () => void;
  visible: boolean;
}) {
  const input = useRef<HTMLTextAreaElement>(null), composing = useRef(false);
  useEditorSelection(input, positions, owner);
  const available = !taskEnded(task) && !task.closed && task.status !== 'closed';
  return <section className="detail-compose" hidden={!visible} aria-label={t('답변 · 지시')}
    onCompositionStart={() => { composing.current = true; }} onCompositionEnd={() => { composing.current = false; }}
    onKeyDown={event => {
      if (event.target !== input.current || event.key !== 'Enter' || !(event.ctrlKey || event.metaKey)) return;
      if (event.nativeEvent.isComposing || composing.current || event.keyCode === 229) return;
      event.preventDefault(); send();
    }}>
    <TaskQuestions task={task} />
    <MultilineInput label={t('답변 · 지시')} placeholder={t('답변 · 지시')} inputRef={input}
      value={draft.value} onChange={draft.setValue} error={state.error} />
    {available && <SmallLabelButton isBusy={!!state.busy} isDisabled={!draft.value.trim()} onPress={send}>
      {task.human_questions.length ? t('답변') : t('지시')}
    </SmallLabelButton>}
  </section>;
}

/** Keep mounted across tab changes; report the composer's own visibility to its enclosing disclosure. */
export function TaskCompose({ task, onVisible }: { task: TaskRow; onVisible?: (visible: boolean) => void }) {
  const api = useApi(), owner = JSON.stringify([task.project, task.goal, task.id]);
  const draft = useOwnedDraft(owner);
  const [positions] = useState(() => new Map<string, Selection>());
  const pending = useRef(new Set<string>());
  const [states, setStates] = useState<Record<string, SendState>>({});
  const visible = !taskEnded(task) && !task.closed && task.status !== 'closed' || !!draft.value;
  useLayoutEffect(() => { onVisible?.(visible); }, [onVisible, visible]);
  const update = (state: SendState) => setStates(before => ({ ...before, [owner]: state }));
  const send = async () => {
    if (pending.current.has(owner) || taskEnded(task) || task.closed || task.status === 'closed' || !draft.value.trim()) return;
    const sent = draft.capture();
    pending.current.add(owner); update({ busy: true });
    try {
      await api.post('/task/tell', { task: `${task.goal}/${task.id}`, text: sent.value }, { project: task.project, form: true });
      draft.commit(sent); update({});
    } catch (failure) { update({ error: failure instanceof Error ? failure.message : String(failure) }); }
    finally { pending.current.delete(owner); }
  };
  return <ComposeEditor key={owner} owner={owner} task={task} draft={draft} positions={positions} visible={visible}
    state={states[owner] ?? {}} send={() => { void send(); }} />;
}
