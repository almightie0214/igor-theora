import { useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import { t } from '../../app/language';
import { IconButton, SmallLabelButton, StepSlider, TextInput } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from '../settings/contract';
import { SaveState, Section, useFieldFeedback } from '../settings/fields';
import type { SettingsData } from '../settings/types';
import { normalizeProfile } from './types';
import type { AssistantProfile, NormalizedAssistantProfile } from './types';
import { AvatarSettings } from './AvatarSettings';
import { RuleSettings } from './RuleSettings';
import './assistant.css';

const levels = [0.5, 0.65, 0.95] as const;

function isAbsolutePath(raw: string) {
  const value = raw.trim();
  return !!value && !value.includes('\0')
    && (/^[A-Za-z]:[\\/]/.test(value) || /^\\\\[^\\]+[\\/][^\\]+/.test(value) || value.startsWith('/'));
}
function folderKey(raw: string) {
  return raw.trim().replace(/[\\/]+/g, '/').replace(/\/$/, '').toLowerCase();
}
function profileBody(raw: SettingsData, patch: Partial<Pick<NormalizedAssistantProfile, 'name' | 'mode' | 'folders' | 'detect_threshold'>>) {
  const base = normalizeProfile(raw.assistant as AssistantProfile | undefined);
  return { name: base.name, mode: base.mode, folders: base.folders, detect_threshold: base.detect_threshold, ...patch };
}
function applyProfile(data: SettingsData, patch: Partial<Pick<NormalizedAssistantProfile, 'name' | 'mode' | 'folders' | 'detect_threshold'>>): SettingsData {
  const base = normalizeProfile(data.assistant as AssistantProfile | undefined);
  return { ...data, assistant: { ...base, ...patch } };
}
function formatWarnings(result: Record<string, unknown>) {
  return (result.warnings as { folder: string; operation: string; error: string }[] ?? [])
    .map(w => `${w.folder} (${w.operation}): ${w.error}`).join('\n');
}
function isCommitEnter(event: KeyboardEvent, composing: boolean) {
  return event.key === 'Enter' && !event.repeat && !composing && !event.nativeEvent.isComposing && event.keyCode !== 229;
}
function isCleanNameDraft(raw: string, saved: string, saving: boolean) {
  return !saving && (raw === '' || !!raw.trim()) && raw.trim() === saved;
}

function ProfileName({ onWarnings }: { onWarnings: (text: string) => void }) {
  const { controller, snapshot } = useSettings();
  const savedName = normalizeProfile(controller.savedData()?.assistant as AssistantProfile | undefined).name;
  const nameForm = useSettingsForm('assistant-name', savedName);
  const feedback = useFieldFeedback('assistant-name');
  const composing = useRef(false);
  const entry = snapshot.saves.get('assistant-name');
  const invalid = entry?.phase === 'invalid' ? entry.error : '';

  const commit = () => {
    const draft = controller.form<string>('assistant-name');
    if (!draft) return;
    const raw = draft.value, saving = controller.isSending('assistant-name');
    const active = controller.getSnapshot().saves.get('assistant-name');
    if ((active?.phase === 'pending' || active?.phase === 'saving') && active.payload.name === raw) {
      controller.attachForm('assistant-name', draft.generation);
      return;
    }
    if (isCleanNameDraft(raw, savedName, saving)) {
      controller.cancelPending('assistant-name');
      controller.clearForm('assistant-name');
      return;
    }
    const error = raw !== '' && !raw.trim() ? t('이름은 공백이 아닌 1~20자여야 합니다.') : '';
    controller.schedule('assistant-name', {
      path: '/settings/assistant', revision: true, revertOnError: true, payload: { name: raw },
      build: rawData => profileBody(rawData, { name: raw }),
      ...(error ? {} : { apply: (data: SettingsData) => applyProfile(data, { name: raw.trim() }) }),
      onSuccess: (result, formGeneration) => {
        if (formGeneration !== undefined) controller.clearForm('assistant-name', formGeneration);
        onWarnings(formatWarnings(result));
      },
    }, error, 0);
  };

  return <div className="settings-stack">
    <TextInput {...feedback} label={t('이름')} placeholder="Theora" maxLength={20} value={nameForm.value}
      error={invalid || undefined}
      onChange={name => {
        const saving = controller.isSending('assistant-name');
        if (!saving && name === savedName) { controller.cancelPending('assistant-name'); controller.clearForm('assistant-name'); return; }
        const clean = isCleanNameDraft(name, savedName, saving);
        if (clean || entry?.phase === 'invalid') controller.cancelPending('assistant-name');
        controller.edit('assistant-name', name, clean);
      }}
      onCompositionStart={() => { composing.current = true; }}
      onCompositionEnd={() => { composing.current = false; }}
      onKeyDown={event => { if (!isCommitEnter(event, composing.current)) return; event.preventDefault(); commit(); }}
      onBlur={() => { if (!composing.current) commit(); }} />
    {!invalid && <SaveState id="assistant-name" />}
  </div>;
}

function ProfileScope({ profile, onWarnings }: { profile: NormalizedAssistantProfile; onWarnings: (text: string) => void }) {
  const { controller, snapshot } = useSettings();
  const folderForm = useSettingsForm('assistant-folder', '');
  const [folderError, setFolderError] = useState('');
  const busy = snapshot.saves.get('assistant-scope')?.phase === 'saving';

  const saveScope = (mode: AssistantProfile['mode'], folders: string[], delay = 500) => {
    controller.schedule('assistant-scope', {
      path: '/settings/assistant', revision: true, revertOnError: true, payload: { mode, folders },
      build: rawData => profileBody(rawData, { mode, folders }),
      apply: data => applyProfile(data, { mode, folders }),
      onSuccess: result => onWarnings(formatWarnings(result)),
    }, '', delay);
  };
  const addFolder = () => {
    const candidate = folderForm.value.trim();
    if (!isAbsolutePath(candidate) || profile.folders.some(item => folderKey(item) === folderKey(candidate))) {
      setFolderError(t('작업 폴더는 중복 없는 절대 경로로 입력하세요.'));
      return;
    }
    setFolderError('');
    controller.clearForm('assistant-folder');
    saveScope(profile.mode, [...profile.folders, candidate], 500);
  };

  return <div className="settings-stack">
    <h3>{t('새 대화 기본 범위')}</h3>
    <SelectionList label={t('새 대화 기본 범위')} selectedKey={profile.mode} isDisabled={busy}
      items={[{ id: 'sandbox', label: t('안전 모드 (권장)'), description: t('파일은 작업 폴더 안에서만 바로 고치고, 밖은 행동 판정을 거칩니다. 명령은 보통 작업 폴더에만 쓸 수 있는 보호 상자 안에서 실행합니다. 보호 상자 밖 실행은 아래 규칙대로 허락·질문·차단합니다.') },
        { id: 'unrestricted', label: t('자유 모드'), description: t('파일을 어디서든 바로 고칩니다. 명령도 보호 상자 없이 실행합니다.') }]}
      onSelectionChange={mode => { if (mode && mode !== profile.mode) saveScope(mode as AssistantProfile['mode'], profile.folders, 500); }} />
    <p>{t('규칙에 없는 명령·MCP 쓰기 도구, 폴더 밖이나 큰 파일 쓰기, 외부 글을 읽은 뒤의 행동은 파괴 판정을 거칩니다. MCP 읽기 도구는 묻지 않고 씁니다. 파괴 판정과 매번 묻기 규칙에서만 승인을 요청하며, 판정하지 못하면 그 사실을 기록하고 승인 없이 실행합니다.')}</p>
    <h3>{t('작업 폴더')}</h3>
    {profile.folders.map((folder, index) => <div className="assistant-folder" key={`${index}:${folder}`}>
      <TextInput label={t('작업 폴더')} value={folder} isReadOnly />
      <IconButton label={t('삭제')} icon="trash" isDisabled={busy} onPress={() => saveScope(profile.mode, profile.folders.filter((_, i) => i !== index), 0)} />
    </div>)}
    <TextInput label={t('폴더 경로 붙여넣기 (예: D:\\문서\\메모)')} value={folderForm.value} isDisabled={busy}
      error={folderError || undefined}
      onChange={folder => {
        setFolderError('');
        if (folder) folderForm.change(folder);
        else controller.clearForm('assistant-folder');
      }}
      onKeyDown={event => { if (!isCommitEnter(event, false) || !folderForm.value) return; event.preventDefault(); addFolder(); }} />
    <SmallLabelButton isDisabled={busy || !folderForm.value} onPress={addFolder}>{t('추가')}</SmallLabelButton>
    <SaveState id="assistant-scope" />
  </div>;
}

function ProfileThreshold({ profile, onWarnings }: { profile: NormalizedAssistantProfile; onWarnings: (text: string) => void }) {
  const { controller } = useSettings();
  const [drag, setDrag] = useState<number | null>(null);
  const labels = [t('엄격'), t('보통'), t('느슨')];
  const at = levels.indexOf(profile.detect_threshold as (typeof levels)[number]);
  if (at < 0) labels[0] = t('직접 지정 ({0})', profile.detect_threshold);

  const saveThreshold = (next: number) => {
    controller.schedule('assistant-threshold', {
      path: '/settings/assistant', revision: true, revertOnError: true, payload: { detect_threshold: next },
      build: rawData => profileBody(rawData, { detect_threshold: next }),
      apply: data => applyProfile(data, { detect_threshold: next }),
      onSuccess: result => onWarnings(formatWarnings(result)),
    }, '', 500);
  };

  return <div className="settings-stack">
    <h3>{t('외부 글 경계')}</h3>
    <p>{t('웹 페이지·메일 같은 외부 글에 숨은 지시가 있으면 주입 의심으로 표시해 자료로만 넘기고, 그 글을 읽은 뒤의 행동은 판정합니다. 엄격할수록 더 자주 걸립니다.')}</p>
    <StepSlider label={t('외부 글 경계')} steps={labels} value={drag ?? Math.max(0, at)}
      onChange={setDrag}
      onChangeEnd={index => { setDrag(null); const next = levels[index]; if (next !== profile.detect_threshold) saveThreshold(next); }} />
    <SaveState id="assistant-threshold" />
  </div>;
}

export function ProfileSettings() {
  const { controller, snapshot } = useSettings();
  const profile = normalizeProfile(snapshot.data?.assistant as AssistantProfile | undefined);
  const [warnings, setWarnings] = useState('');
  return <>
    <Section id="assistant-profile" title={t('대화')}>
      <h3>{t('프로필')}</h3><AvatarSettings profile={profile} />
      <ProfileName onWarnings={setWarnings} />
      <ProfileScope profile={profile} onWarnings={setWarnings} />
      <ProfileThreshold profile={profile} onWarnings={setWarnings} />
      <p>{t('이름·경계·규칙은 다음 턴부터, 기본 범위는 새 대화부터 적용됩니다.')}</p>
      {warnings && <Callout kind="warning">{warnings}</Callout>}
    </Section>
    <RuleSettings profile={normalizeProfile(controller.savedData()?.assistant as AssistantProfile | undefined)} />
  </>;
}
