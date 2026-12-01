import { useRef, useState } from 'react';
import { Pressable } from 'react-aria-components';
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton';
import { Forward } from 'lucide-react';
import { t } from '../../../app/language';
import { useNavigate } from '../../../app/navigation';
import { useApi } from '../../../data';
import { Callout, Menu } from '../../../parts/surfaces';

export function ForwardChat({ chat, turn, project, projects }: { chat: number; turn: number; project: string; projects: readonly { id: string; name: string }[] }) {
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
