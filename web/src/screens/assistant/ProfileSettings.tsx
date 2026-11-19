import { useState } from 'react';
import { t } from '../../app/language';
import { IconButton, SmallLabelButton, StepSlider, TextInput } from '../../parts/controls';
import { Callout, SelectionList } from '../../parts/surfaces';
import { useSettings, useSettingsForm } from '../settings/contract';
import { SaveState, Section } from '../settings/fields';
import { normalizeProfile } from './types';
import type { AssistantProfile, NormalizedAssistantProfile } from './types';
import { AvatarSettings } from './AvatarSettings';
import { RuleSettings } from './RuleSettings';
import './assistant.css';

type ProfileForm = Pick<NormalizedAssistantProfile, 'name' | 'mode' | 'folders' | 'detect_threshold'> & { folder: string };
export function ProfileSettings() {
  const { controller, snapshot } = useSettings();
  const profile = normalizeProfile(snapshot.data?.assistant as AssistantProfile | undefined);
  const form = useSettingsForm<ProfileForm>('assistant-profile', { name: profile.name, mode: profile.mode, folders: profile.folders, detect_threshold: profile.detect_threshold, folder: '' });
  const value = form.value, busy = snapshot.saves.get('assistant-profile')?.phase === 'saving';
  const [warnings, setWarnings] = useState('');
  const change = (patch: Partial<ProfileForm>) => form.change({ ...value, ...patch });
  const levels = [0.5, 0.65, 0.95], labels = [t('엄격'), t('보통'), t('느슨')];
  const at = levels.indexOf(value.detect_threshold);
  if (at < 0) labels[0] = t('직접 지정 ({0})', value.detect_threshold);
  const save = () => {
    const payload = { name: value.name, mode: value.mode, folders: value.folders, detect_threshold: value.detect_threshold };
    controller.schedule('assistant-profile', { path: '/settings/assistant', payload, revision: true,
      apply: data => ({ ...data, assistant: { ...normalizeProfile(data.assistant as AssistantProfile | undefined), ...payload, name: payload.name.trim() } }),
      onSuccess: result => {
        controller.clearForm('assistant-profile', form.generation);
        setWarnings((result.warnings as { folder: string; operation: string; error: string }[] ?? []).map(w => `${w.folder} (${w.operation}): ${w.error}`).join('\n'));
      },
    }, '', 0);
  };
  return <>
    <Section id="assistant-profile" title={t('대화')}>
      <h3>{t('프로필')}</h3><AvatarSettings profile={profile} />
      <TextInput label={t('이름')} placeholder="Theora" maxLength={20} value={value.name} isDisabled={busy} onChange={name => change({ name })} />
      <h3>{t('새 대화 기본 범위')}</h3>
      <SelectionList label={t('새 대화 기본 범위')} selectedKey={value.mode} isDisabled={busy}
        items={[{ id: 'sandbox', label: t('안전 모드 (권장)'), description: t('파일은 작업 폴더 안에서만 바로 고치고, 밖은 행동 판정을 거칩니다. 명령은 보통 작업 폴더에만 쓸 수 있는 보호 상자 안에서 실행합니다. 보호 상자 밖 실행은 아래 규칙대로 허락·질문·차단합니다.') },
          { id: 'unrestricted', label: t('자유 모드'), description: t('파일을 어디서든 바로 고칩니다. 명령도 보호 상자 없이 실행합니다.') }]}
        onSelectionChange={mode => { if (mode) change({ mode: mode as AssistantProfile['mode'] }); }} />
      <p>{t('규칙에 없는 명령·MCP 쓰기 도구, 폴더 밖이나 큰 파일 쓰기, 외부 글을 읽은 뒤의 행동은 파괴 판정을 거칩니다. MCP 읽기 도구는 묻지 않고 씁니다. 파괴 판정과 매번 묻기 규칙에서만 승인을 요청하며, 판정하지 못하면 그 사실을 기록하고 승인 없이 실행합니다.')}</p>
      <h3>{t('작업 폴더')}</h3>
      {value.folders.map((folder, index) => <div className="assistant-folder" key={`${index}:${folder}`}>
        <TextInput label={t('작업 폴더')} value={folder} isReadOnly />
        <IconButton label={t('삭제')} icon="trash" isDisabled={busy} onPress={() => change({ folders: value.folders.filter((_, i) => i !== index) })} />
      </div>)}
      <TextInput label={t('폴더 경로 붙여넣기 (예: D:\\문서\\메모)')} value={value.folder} isDisabled={busy} onChange={folder => change({ folder })} />
      <SmallLabelButton isDisabled={busy || !value.folder} onPress={() => change({ folders: [...value.folders, value.folder], folder: '' })}>{t('추가')}</SmallLabelButton>
      <h3>{t('외부 글 경계')}</h3>
      <p>{t('웹 페이지·메일 같은 외부 글에 숨은 지시가 있으면 주입 의심으로 표시해 자료로만 넘기고, 그 글을 읽은 뒤의 행동은 판정합니다. 엄격할수록 더 자주 걸립니다.')}</p>
      <StepSlider label={t('외부 글 경계')} steps={labels} value={Math.max(0, at)} isDisabled={busy} onChange={index => change({ detect_threshold: levels[index] })} />
      <p>{t('이름·경계·규칙은 다음 턴부터, 기본 범위는 새 대화부터 적용됩니다.')}</p>
      <div className="assistant-actions"><SmallLabelButton isDisabled={busy} onPress={form.cancel}>{t('취소')}</SmallLabelButton>
        <SmallLabelButton isBusy={busy} onPress={save}>{t('저장')}</SmallLabelButton></div>
      <SaveState id="assistant-profile" />{warnings && <Callout kind="warning">{warnings}</Callout>}
    </Section>
    <RuleSettings profile={normalizeProfile(controller.savedData()?.assistant as AssistantProfile | undefined)} />
  </>;
}
