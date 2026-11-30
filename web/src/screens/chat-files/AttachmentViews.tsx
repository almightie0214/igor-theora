import { useLayoutEffect, useRef } from 'react';
import { Link, Pressable } from 'react-aria-components';
import { Button as AstryxButton } from '@astryxdesign/core/Button';
import { IconButton as AstryxIconButton } from '@astryxdesign/core/IconButton';
import { Paperclip, X } from 'lucide-react';
import { t } from '../../app/language';
import { projectPath } from '../../data/api';
import { useApi } from '../../data/context';
import { usePhotoViewer } from '../chat-photo';
import type { PhotoItem, PhotoScope } from '../chat-photo';
import { CHAT_FILE_ACCEPT, formatAttachmentSize, isPhotoMime } from './files';
import type { ChatAttachment, DraftFile, ImagePreview } from './types';
import { BubbleFiles } from './media';
import './chat-files.css';

export function ChatFileInput({ onFiles, isDisabled = false }: {
  onFiles: (files: File[]) => void; isDisabled?: boolean;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  return <>
    <AstryxIconButton variant="ghost" size="sm" icon={<Paperclip size={16} />} label={t('파일 첨부')}
      tooltip={t('파일 첨부')} isDisabled={isDisabled}
      onClick={() => {
        const node = inputRef.current;
        if (!node || isDisabled) return;
        if (node.value) node.value = '';
        node.click();
      }} />
    <input ref={inputRef} type="file" multiple accept={CHAT_FILE_ACCEPT} hidden
      onClick={event => event.stopPropagation()}
      onChange={event => {
        const files = event.target.files;
        if (files?.length && !isDisabled) onFiles([...files]);
      }} />
  </>;
}
function PreviewCanvas({ preview, name }: { preview: ImagePreview; name: string }) {
  const ref = useRef<HTMLCanvasElement>(null);
  useLayoutEffect(() => {
    ref.current?.getContext('2d')?.drawImage(preview.canvas, 0, 0);
  }, [preview]);
  return <canvas ref={ref} width={preview.width} height={preview.height} role="img" aria-label={name} />;
}
function PhotoButton({ item, items, scope, preview, url, resolveTrigger, size }: {
  item: PhotoItem; items: readonly PhotoItem[]; scope?: PhotoScope; size: number;
  preview?: ImagePreview | null; url?: string; resolveTrigger?: () => HTMLElement | null;
}) {
  const viewer = usePhotoViewer();
  const ref = useRef<HTMLButtonElement>(null);
  // Pressable keeps the press inside the button, so a pressable queue bubble around it does not toggle.
  return <Pressable onPress={() => viewer.open({ items, index: items.indexOf(item), scope, trigger: ref.current,
    resolveTrigger: () => resolveTrigger?.() ?? ref.current })}>
    <AstryxButton ref={ref} variant="ghost" size="sm" className="chat-file-photo" label={`${t('사진 보기')} · ${item.name}`}>
      <span className="chat-file-photo-inner">
        {preview && <PreviewCanvas preview={preview} name={item.name} />}
        {url && <img src={url} alt="" />}
        <span data-user="">{item.name} · {formatAttachmentSize(size)}</span>
      </span>
    </AstryxButton>
  </Pressable>;
}
function DraftPhotoChip({ item, items, scope, preview, resolveTrigger, size }: {
  item: PhotoItem; items: readonly PhotoItem[]; scope?: PhotoScope; size: number;
  preview?: ImagePreview | null; resolveTrigger?: () => HTMLElement | null;
}) {
  const viewer = usePhotoViewer();
  const ref = useRef<HTMLButtonElement>(null);
  return <AstryxButton ref={ref} variant="ghost" size="sm" className="chat-draft-photo"
    label={`${t('사진 보기')} · ${item.name}`}
    onClick={() => viewer.open({ items, index: items.indexOf(item), scope, trigger: ref.current,
      resolveTrigger: () => resolveTrigger?.() ?? ref.current })}>
    <span className="chat-draft-photo-inner">
      {preview && <PreviewCanvas preview={preview} name={item.name} />}
      <span className="chat-draft-label" data-user="">{item.name} · {formatAttachmentSize(size)}</span>
    </span>
  </AstryxButton>;
}
function localPhotos(files: readonly DraftFile[]): PhotoItem[] {
  return files.filter(file => isPhotoMime(file.mime)).map(file => ({
    id: file.id, name: file.name, mime: file.mime,
    read: () => new Blob([new Uint8Array(file.bytes)], { type: file.mime }),
  }));
}
export type DraftAttachmentListProps = {
  files: readonly DraftFile[]; error?: string; isDisabled?: boolean; scope?: PhotoScope;
  onRemove: (index: number, file: DraftFile) => void;
  resolvePhotoTrigger?: (file: DraftFile) => HTMLElement | null;
};
export function DraftAttachmentList({ files, error = '', isDisabled, scope, onRemove, resolvePhotoTrigger }: DraftAttachmentListProps) {
  const photos = localPhotos(files);
  return <>
    <div className="chat-files chat-draft-files">
      {files.map((file, index) => <span key={file.id} className="chat-draft-chip">
        {isPhotoMime(file.mime)
          ? <DraftPhotoChip item={photos.find(item => item.id === file.id)!} items={photos} scope={scope}
              preview={file.preview} size={file.bytes.length} resolveTrigger={() => resolvePhotoTrigger?.(file) ?? null} />
          : <span className="chat-draft-name" data-user="">{file.name} · {formatAttachmentSize(file.bytes.length)}</span>}
        <AstryxIconButton variant="ghost" size="sm" icon={<X size={14} />} label={t('{0} 제거', file.name)}
          tooltip={t('{0} 제거', file.name)} isDisabled={isDisabled}
          onClick={() => onRemove(index, file)} />
      </span>)}
    </div>
    {error && <p className="chat-file-error" role="alert">{error}</p>}
  </>;
}
export function LocalAttachmentList({ files, scope, resolvePhotoTrigger }: {
  files: readonly DraftFile[]; scope?: PhotoScope;
  resolvePhotoTrigger?: (file: DraftFile) => HTMLElement | null;
}) {
  const photos = localPhotos(files);
  return <BubbleFiles items={files} render={file => <span className="chat-file">
      {isPhotoMime(file.mime)
        ? <PhotoButton item={photos.find(item => item.id === file.id)!} items={photos} scope={scope}
            preview={file.preview} size={file.bytes.length} resolveTrigger={() => resolvePhotoTrigger?.(file) ?? null} />
        : <span data-user="">{file.name} · {formatAttachmentSize(file.bytes.length)}</span>}
    </span>} />;
}
export function SentAttachmentList({ items, source, scope, allPhotos = items, resolvePhotoTrigger, layout = 'bubble' }: {
  items: readonly ChatAttachment[]; source: string; scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[]; resolvePhotoTrigger?: (id: number) => HTMLElement | null;
  layout?: 'bubble' | 'flat';
}) {
  const api = useApi();
  const photos: PhotoItem[] = allPhotos.filter(item => isPhotoMime(item.mime)).map(item => ({
    id: String(item.id), name: item.name, mime: item.mime,
    read: signal => api.getArrayBuffer(`/api/design/attachment/${item.id}`, { project: source, signal }),
  }));
  const render = (item: ChatAttachment) => {
      const path = projectPath(`/api/design/attachment/${item.id}`, source);
      return isPhotoMime(item.mime)
        ? <span className="chat-file" key={item.id}>
            <PhotoButton item={photos.find(photo => photo.id === String(item.id))!} items={photos}
              scope={scope} url={path} size={item.size} resolveTrigger={() => resolvePhotoTrigger?.(item.id) ?? null} />
          </span>
        : <Link key={item.id} className="chat-file" href={path} target="_blank" rel="noopener">
            <span data-user="">{item.name}</span> · {formatAttachmentSize(item.size)}
          </Link>;
  };
  if (!items.length) return null;
  return layout === 'flat' ? <div className="chat-files">{items.map(render)}</div>
    : <BubbleFiles items={items} render={render} />;
}
