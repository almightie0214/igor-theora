import { useRef, useState } from 'react';
import { FileTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout, ConfirmDialog } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { AssistantIdentity } from './AssistantTurn';
import type { AssistantProfile } from './types';

export async function avatarPNG(file: File) {
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) throw new Error(t('PNG·JPEG·WebP 사진을 골라 주세요.'));
  const image = await createImageBitmap(file);
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = 256;
  try {
    const side = Math.min(image.width, image.height), context = canvas.getContext('2d');
    if (!context) throw new Error(t('사진을 줄이지 못했습니다. 다른 사진으로 다시 시도하세요.'));
    context.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, 256, 256);
  } finally { image.close(); }
  return new Promise<Blob>((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error(t('사진을 줄이지 못했습니다. 다른 사진으로 다시 시도하세요.'))), 'image/png'));
}
export function AvatarSettings({ profile }: { profile: AssistantProfile }) {
  const { controller } = useSettings(), pending = useRef(false);
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [failedFile, setFailedFile] = useState<File | null>(null);
  const [photo, setPhoto] = useState<{ base: string; value: string }>();
  const avatar = photo?.base === profile.avatar ? photo.value : profile.avatar;
  const version = useRef(0);
  const upload = async (file: File) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError(''); setFailedFile(null);
    try {
      await controller.track((async () => {
        const blob = await avatarPNG(file);
        await controller.api.post('/settings/assistant/avatar', {}, { raw: { body: blob, contentType: 'image/png' } });
        setPhoto({ base: profile.avatar, value: `upload-${++version.current}` });
      })());
    } catch (failure) { setFailedFile(file); setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  const remove = async () => {
    if (pending.current) return;
    pending.current = true; setBusy(true);
    try { await controller.track(controller.api.post('/settings/assistant/avatar/delete', {})); setPhoto({ base: profile.avatar, value: '' }); setError(''); setFailedFile(null); }
    finally { pending.current = false; setBusy(false); }
  };
  return <><div className="assistant-actions">
    <AssistantIdentity profile={{ ...profile, avatar }} photoOnly />
    <FileTrigger acceptedFileTypes={['image/png', 'image/jpeg', 'image/webp']} onSelect={files => { const file = files?.[0]; if (file) void upload(file); }}>
      <SmallLabelButton isDisabled={busy}>{t('사진 바꾸기')}</SmallLabelButton>
    </FileTrigger>
    <ConfirmDialog title={t('사진 삭제')} description={t('사진 삭제')} confirmLabel={t('삭제')}
      trigger={<SmallLabelButton isDisabled={busy || !avatar}>{t('사진 삭제')}</SmallLabelButton>} onConfirm={remove} />
  </div>{error && <Callout kind="error">{error}{failedFile && <SmallLabelButton onPress={() => { void upload(failedFile); }}>{t('다시 시도')}</SmallLabelButton>}</Callout>}</>;
}
