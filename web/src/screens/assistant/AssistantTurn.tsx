import { useRef, useState } from 'react';
import { Pressable } from 'react-aria-components';
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton';
import { Forward } from 'lucide-react';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { useApi } from '../../data';
import { Button, Icon, SmallLabelButton } from '../../parts/controls';
import { Callout, Dialog, Menu, SourceBox } from '../../parts/surfaces';
import type { AssistantAsk, AssistantProfile, AssistantRequest, AssistantTurn } from './types';
import './assistant.css';

export function AssistantIdentity({ profile, photoOnly = false }: { profile?: Pick<AssistantProfile, 'name' | 'avatar'>; photoOnly?: boolean }) {
  const name = profile?.name || 'Theora';
  return <span className="assistant-identity" aria-label={name}>
    {profile?.avatar ? <img src={`/api/assistant/avatar?v=${encodeURIComponent(profile.avatar)}`} alt={name} /> : <Icon name="chat" />}
    {!photoOnly && <span>{name}</span>}
  </span>;
}
export function requestKind(a: AssistantRequest) {
  if (a.kind === 'run') return t('명령');
  if (a.kind === 'send') return 'MCP';
  if (a.tool === 'edit_file') return t('고치기');
  if (a.tool === 'delete_file') return t('지우기');
  return a.exists ? t('덮어쓰기') : t('만들기');
}
export function requestText(a: AssistantRequest) {
  if (a.kind === 'run') return `argv ${JSON.stringify(a.argv, null, 2)}\ncwd ${a.cwd || ''}\noutside ${a.outside}`;
  if (a.kind === 'send') return `${a.tool}\n${a.input}`;
  return `${requestKind(a)}\n${a.path}\n${t('{0} 바이트', a.bytes)}\n${a.tool === 'edit_file' ? `old:\n${a.old ?? ''}\nnew:\n${a.new ?? ''}` : a.preview || ''}`;
}
function Approval({ ask, project }: { ask: AssistantAsk; project: string }) {
  const api = useApi(), pending = useRef(false);
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [accepted, setAccepted] = useState('');
  const { request: a } = ask, status = ask.status === 'pending' ? accepted || ask.status : ask.status;
  const decide = async (decision: 'allow' | 'deny') => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try {
      const result = await api.post<{ warning?: string }>('/design/decide', { run: ask.run, seq: a.seq, decision }, { project });
      setAccepted(decision); setError(result.warning || '');
    } catch (failure) { setError(String(failure instanceof Error ? failure.message : failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  if (status !== 'pending') {
    const labels: Record<string, string> = { allow: t('이번 승인'), deny: t('거부'), expired: t('만료 · 실행하지 않음') };
    const target = a.kind === 'run' ? a.argv?.slice(0, 2).join(' ') : a.kind === 'send' ? a.tool : a.path?.split(/[/\\]/).pop();
    return <><p>{requestKind(a)} · {target} · {labels[status] || status}</p>{error && <Callout kind="warning">{error}</Callout>}</>;
  }
  return <section className="assistant-approval" aria-label={t('승인 요청')}>
    <h3><Icon name="key" />{t('승인 요청')}</h3><p>{requestKind(a)}{a.outside && ` · ${t('샌드박스 밖')}`}</p>
    <SourceBox text={requestText(a)} /><p className="assistant-reason">{a.reason}</p>
    <div className="assistant-actions"><SmallLabelButton isDisabled={busy} onPress={() => { void decide('allow'); }}>{t('승인')}</SmallLabelButton>
      <SmallLabelButton isDisabled={busy} onPress={() => { void decide('deny'); }}>{t('거부')}</SmallLabelButton></div>
    {error && <Callout kind="error">{error}</Callout>}
  </section>;
}
/** Place after work records and before the answer (including an in-progress preview). */
export function AssistantApprovals({ turn, project }: { turn: AssistantTurn; project: string }) {
  return <>{turn.asks?.map(ask => <Approval key={`${project}:${ask.run}:${ask.request.seq}`} ask={ask} project={project} />)}
    {turn.blocked?.map((blocked, index) => <details key={`${index}:${blocked.source}`}><summary>{t('주입 의심 표시:')} {blocked.source}</summary>
      <SourceBox text={blocked.text} /></details>)}</>;
}
/** Place after the answer; the server only offers undo after run cleanup. */
export function AssistantUndo({ turn, project }: { turn: AssistantTurn; project: string }) {
  const api = useApi(), [open, setOpen] = useState(false), [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [result, setResult] = useState(''), pending = useRef(false);
  const undo = async () => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try {
      const reply = await api.post<{ restored: string[]; skipped: string[] }>('/design/undo', { turn: turn.id }, { project });
      setResult(t('되돌림: {0}\n뒤에 바뀌어 건너뜀: {1}', reply.restored.join(', ') || t('없음'), reply.skipped.join(', ') || t('없음'))); setOpen(false);
    } catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  return <>{!!turn.undo?.length && !result && <Dialog isOpen={open} onOpenChange={setOpen} isKeyboardDismissDisabled={busy}
    trigger={<SmallLabelButton>{t('되돌리기')}</SmallLabelButton>} title={t('파일 되돌리기')}
    description={t('이 턴이 바꾼 파일을 되돌릴까요? 뒤에 바뀐 파일은 건너뜁니다.')}
    footer={<><Button autoFocus isDisabled={busy} onPress={() => setOpen(false)}>{t('취소')}</Button>
      <Button variant="dangerConfirm" isBusy={busy} onPress={() => { void undo(); }}>{t('되돌리기')}</Button></>}>
    <ul>{turn.undo.map(path => <li key={path}><code>{path}</code></li>)}</ul>{error && <Callout kind="error">{error}</Callout>}
  </Dialog>}{(result || turn.undo_result) && <p className="assistant-reason">{result || turn.undo_result}</p>}</>;
}
export function AssistantForward({ chat, turn, project, projects }: { chat: number; turn: number; project: string; projects: readonly { id: string; name: string }[] }) {
  const api = useApi(), navigate = useNavigate(), pending = useRef(false);
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const targets = projects.filter(row => row.id !== project);
  const forward = async (target: string) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try {
      const result = await api.post<{ chat: number; project: string }>('/design/forward', { chat, turn, target }, { project });
      navigate(`/design/${result.chat}?source=${encodeURIComponent(result.project)}`);
    } catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  return <><Menu label={t('다른 프로젝트로 보내기')} trigger={<Pressable isDisabled={busy}>
    <AstryxIconButton variant="ghost" size="sm" icon={<Forward size={14} />} label={t('다른 프로젝트로 보내기')} tooltip={t('다른 프로젝트로 보내기')}
      isDisabled={busy} />
  </Pressable>}
    items={targets.length ? targets.map(row => ({ id: row.id, label: row.name, isDisabled: busy })) : [{ id: 'empty', label: t('등록된 다른 프로젝트가 없습니다.'), isDisabled: true }]}
    onAction={key => { void forward(String(key)); }} />{error && <Callout kind="error">{error}</Callout>}</>;
}
