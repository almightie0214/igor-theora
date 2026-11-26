import { useId, useLayoutEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { t } from '../../app/language';
import { useReload } from '../../header/ReloadBoundary';
import { IconToggle, SmallLabelButton, StatusIndicator, TextInput } from '../../parts/controls';
import { ModalDialog } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { keyErrorField } from './accountsModel';
import type { ProviderInfo } from './accountsModel';

const workspaceMessages = () => [
  t('워크스페이스 ID 형식 오류'),
  t('워크스페이스 ID 형식 오류: Console의 Workspaces에서 wrkspc_로 시작하는 ID를 복사하세요'),
  t('워크스페이스 ID가 필요하거나 올바르지 않습니다. 조직 범위 키에는 Console의 Workspaces에서 확인한 ID를 입력하세요 (HTTP 400)'),
  t('워크스페이스를 찾을 수 없거나 키의 계정에 접근 권한이 없습니다. ID와 권한을 확인하세요 (HTTP 404)'),
];
type Choice = { provider: ProviderInfo; key: string; workspace: string };

function useKeyStep({ choice, save, back, close, draft }: {
  choice: Choice | null; save: (choice: Choice) => Promise<void>; back: () => void; close: () => void; draft: (dirty: boolean) => void;
}) {
  const [key, setKey] = useState(''), [workspace, setWorkspace] = useState(''), [visible, setVisible] = useState(false);
  const [busy, setBusy] = useState(false), [invalid, setInvalid] = useState<{ field: 'key' | 'workspace'; message: string } | null>(null);
  const input = useRef<HTMLInputElement>(null), pending = useRef(false), composing = useRef(false);
  const caret = useRef<[number, number, 'forward' | 'backward' | 'none'] | null>(null);
  useLayoutEffect(() => {
    const saved = caret.current;
    if (!saved || !input.current) return;
    caret.current = null;
    const [start, end, direction] = saved;
    input.current.focus({ preventScroll: true }); input.current.setSelectionRange(start, end, direction);
  }, [visible]);
  const submit = async (event?: FormEvent) => {
    event?.preventDefault();
    if (!choice || pending.current || composing.current) return;
    pending.current = true; setBusy(true); setInvalid(null);
    try { await save({ ...choice, key, workspace }); }
    catch (problem) {
      const message = problem instanceof Error ? problem.message : String(problem);
      setInvalid({ field: keyErrorField(message, workspaceMessages()), message });
    } finally { pending.current = false; setBusy(false); }
  };
  const toggle = () => {
    const node = input.current;
    caret.current = node ? [node.selectionStart ?? 0, node.selectionEnd ?? 0, node.selectionDirection ?? 'none'] : null;
    setVisible(!visible);
  };
  const reset = () => { composing.current = false; setKey(''); setWorkspace(''); setVisible(false); setInvalid(null); draft(false); };
  if (!choice) return { reset, body: null, footer: null };
  return { reset,
    footer: <><SmallLabelButton onPress={() => { reset(); back(); }} isDisabled={busy}>{t('뒤로')}</SmallLabelButton>
      <SmallLabelButton onPress={close}>{t('취소')}</SmallLabelButton>
      <SmallLabelButton variant="primary" onPress={() => { void submit(); }} isBusy={busy}>{t('저장')}</SmallLabelButton></>,
    body: <form className="accounts-key-form" noValidate onSubmit={event => { void submit(event); }}
      onKeyDown={event => {
        if (event.key !== 'Enter' || !(event.target instanceof HTMLInputElement)) return;
        event.preventDefault();
        if (!event.repeat && !event.nativeEvent.isComposing && event.keyCode !== 229) void submit();
      }} onCompositionStart={() => { composing.current = true; }} onCompositionEnd={() => { composing.current = false; }}
      onBlur={() => { composing.current = false; }}>
      <div className="accounts-key-row">
        <TextInput autoFocus inputRef={input} label={t('API 키')} value={key} isDisabled={busy} autoComplete="off"
          type={visible ? 'text' : 'password'} error={invalid?.field === 'key' ? invalid.message : ''}
          onChange={next => { setKey(next); draft(!!(next || workspace)); }} />
        <IconToggle label={visible ? t('API 키 숨기기') : t('API 키 보기')} icon={visible ? 'eyeOff' : 'eye'}
          isSelected={visible} isDisabled={busy} onChange={toggle} />
      </div>
      {choice.provider.id === 'claude' && <TextInput label={t('워크스페이스 ID (선택)')} value={workspace} isDisabled={busy}
        autoComplete="off" placeholder="wrkspc_…" error={invalid?.field === 'workspace' ? invalid.message : ''}
        onChange={next => { setWorkspace(next); draft(!!(key || next)); }}
        description={t('조직 범위 키는 Claude Console의 Workspaces에서 ID를 복사하세요. 특정 워크스페이스에 속한 키는 비워 둡니다.')} />}
    </form>,
  };
}

function Choices({ providers, connect, choose, busy, error, restore }: {
  providers: readonly ProviderInfo[]; connect: (provider: string) => void; choose: (provider: ProviderInfo) => void;
  busy: boolean; error: string; restore: string;
}) {
  return <>
    <div className="accounts-choices">{providers.map(provider => <div key={provider.id} className="accounts-provider">
      <strong>{provider.name || provider.id}</strong>
      {provider.login && <SmallLabelButton isDisabled={busy} onPress={() => connect(provider.id)}
        aria-label={t('{0} 로그인', provider.name || provider.id)}>{t('구독')}</SmallLabelButton>}
      {provider.key && <SmallLabelButton isDisabled={busy} onPress={() => choose(provider)} autoFocus={provider.id === restore}
        aria-label={t('{0} API 키', provider.name || provider.id)}>{t('API')}</SmallLabelButton>}
    </div>)}</div>
    {busy && <p role="status">{t('로그인이 진행 중이다')}</p>}
    {error && <p className="accounts-error" role="alert">{error}</p>}
  </>;
}

export function AccountDialog({ providers, connect: login, save, close, draft }: {
  providers: readonly ProviderInfo[]; connect: (provider: string) => Promise<void>;
  save: (provider: string, key: string, workspace: string) => Promise<void>; close: () => void; draft: (dirty: boolean) => void;
}) {
  const [choice, setChoice] = useState<Choice | null>(null), [busy, setBusy] = useState(false), [error, setError] = useState('');
  const [restore, setRestore] = useState(''), pending = useRef(false);
  const connect = async (provider: string) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try { await login(provider); close(); }
    catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  const submit = async (value: Choice) => { await save(value.provider.id, value.key, value.workspace); close(); };
  const keyStep = useKeyStep({ choice, save: submit, close, draft,
    back: () => { setRestore(choice!.provider.id); setChoice(null); } });
  return <ModalDialog isOpen onOpenChange={open => { if (!open) close(); }}
    title={choice ? t('{0} API 키', choice.provider.name || choice.provider.id) : t('계정 추가')}
    footer={choice ? keyStep.footer : <SmallLabelButton onPress={close}>{t('취소')}</SmallLabelButton>}>
    {choice ? keyStep.body : <>
      <p className="accounts-note">{t('공급자에 로그인하거나 API 키를 저장합니다.')}</p>
      <Choices providers={providers} busy={busy} error={error} restore={restore} connect={provider => { void connect(provider); }}
        choose={provider => { keyStep.reset(); setChoice({ provider, key: '', workspace: '' }); }} />
    </>}
  </ModalDialog>;
}

export function AddAccountButton({ providers, connect, save }: {
  providers: readonly ProviderInfo[]; connect: (provider: string) => Promise<void>;
  save: (provider: string, key: string, workspace: string) => Promise<void>;
}) {
  const [open, setOpen] = useState<number | null>(null), sequence = useRef(0);
  const { register } = useReload(), { controller } = useSettings();
  const drafts = useRef(new Map<number, () => void>());
  const id = useId();
  // Registration follows the explicit draft lifecycle, not Activity effect cleanup.
  // Only a dirty marker is shared; credentials stay in the key form's memory.
  const draft = (owner: number, dirty: boolean) => {
    if (dirty && !drafts.current.has(owner)) drafts.current.set(owner, register({
      settle: controller.flush, dirty: () => drafts.current.has(owner),
    }));
    if (!dirty) { drafts.current.get(owner)?.(); drafts.current.delete(owner); }
  };
  return <><SmallLabelButton variant="primary" icon="plus" onPress={() => setOpen(++sequence.current)}>{t('계정 추가')}</SmallLabelButton>
    {open !== null && <AccountDialog key={`${id}:${open}`} providers={providers} connect={connect} save={save}
      draft={dirty => draft(open, dirty)} close={() => { draft(open, false); setOpen(current => current === open ? null : current); }} />}</>;
}

export function CliProvider({ status, note }: { status: 'done' | 'pending'; note: string }) {
  return <span className="accounts-cli"><StatusIndicator status={status} label={status === 'done' ? t('연결됨') : t('연결 안 됨')} />
    <span className="accounts-cli-note">{note}</span></span>;
}
