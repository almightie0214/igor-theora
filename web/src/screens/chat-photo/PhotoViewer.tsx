import { useCallback, useEffect, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Dialog as AriaDialog, Modal, ModalOverlay } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, IconButton, SmallLabelButton } from '../../parts/controls';
import { ToastDestination } from '../../parts/surfaces';
import type { PhotoBytes, PhotoItem } from './types';
import { usePhotoStage } from './usePhotoStage';
import './chat-photo.css';

export type PhotoViewerProps = {
  isOpen: boolean;
  sessionKey: number;
  items: readonly PhotoItem[];
  initialIndex: number;
  onClose: (restoreFocus?: boolean) => void;
};

type LoadStatus = 'loading' | 'ready' | 'error';

function toBlob(data: PhotoBytes, mime: string): Blob {
  if (data instanceof Blob) return data;
  const part = data instanceof Uint8Array ? new Uint8Array(data) : data;
  return new Blob([part], { type: mime });
}

function usePhotoLoader(
  item: PhotoItem | undefined,
  attachImage: (image: ImageBitmap) => void,
  clearImage: () => void,
  onStatus: (status: LoadStatus) => void,
) {
  useEffect(() => {
    if (!item) return;
    let active = true;
    const controller = new AbortController();
    const load = async () => {
      try {
        const data = await item.read(controller.signal);
        if (!active) return;
        const image = await createImageBitmap(toBlob(data, item.mime));
        if (!active) { image.close(); return; }
        attachImage(image);
        onStatus('ready');
      } catch {
        if (!active) return;
        clearImage();
        onStatus('error');
      }
    };
    void load();
    return () => { active = false; controller.abort(); clearImage(); };
  }, [item, attachImage, clearImage, onStatus]);
}

function usePhotoFullscreen(
  surfaceRef: RefObject<HTMLDivElement | null>,
  onFullViewChange: (full: boolean) => void,
  onNativeFullChange: (native: boolean) => void,
) {
  const [fullStatus, setFullStatus] = useState('');
  const fullStateRef = useRef({ full: false, native: false, sequence: 0, mounted: true });

  useEffect(() => {
    const state = fullStateRef.current;
    const surface = surfaceRef.current;
    state.mounted = true;
    const onFullscreenChange = () => {
      if (!surface) return;
      if (document.fullscreenElement === surface) {
        state.native = true;
        onNativeFullChange(true);
        return;
      }
      if (state.native) {
        state.native = false;
        state.full = false;
        onNativeFullChange(false);
        onFullViewChange(false);
        setFullStatus('');
      }
    };
    document.addEventListener('fullscreenchange', onFullscreenChange);
    return () => {
      state.mounted = false;
      state.sequence++;
      document.removeEventListener('fullscreenchange', onFullscreenChange);
      if (surface && document.fullscreenElement === surface) {
        void document.exitFullscreen?.().catch(() => {});
      }
      onNativeFullChange(false);
      onFullViewChange(false);
    };
  }, [surfaceRef, onFullViewChange, onNativeFullChange]);

  const exitFull = async (surface: HTMLDivElement | null, sequence: number) => {
    const state = fullStateRef.current;
    if (surface && document.fullscreenElement === surface) {
      try { await document.exitFullscreen(); } catch { return; }
    }
    if (state.mounted && sequence === state.sequence) {
      state.full = false;
      onFullViewChange(false);
      setFullStatus('');
    }
  };

  const enterFull = async (surface: HTMLDivElement | null, sequence: number) => {
    const state = fullStateRef.current;
    state.full = true;
    onFullViewChange(true);
    setFullStatus('');
    try {
      if (!surface?.requestFullscreen) throw new Error('unsupported');
      await surface.requestFullscreen();
      if ((!state.mounted || sequence !== state.sequence || !state.full) && document.fullscreenElement === surface) {
        await document.exitFullscreen();
      }
    } catch {
      if (state.mounted && sequence === state.sequence && state.full) {
        setFullStatus(t('브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다'));
      }
    }
  };

  const toggleFull = () => {
    const state = fullStateRef.current;
    const sequence = ++state.sequence;
    const surface = surfaceRef.current;
    return state.full ? exitFull(surface, sequence) : enterFull(surface, sequence);
  };

  return { fullStatus, toggleFull };
}

function useViewerKeys(
  dialogRef: RefObject<HTMLDivElement | null>,
  surfaceRef: RefObject<HTMLDivElement | null>,
  move: (delta: number) => void,
  zoomBy: (factor: number) => void,
) {
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.isComposing) return;
      if (event.key === 'Escape' && document.fullscreenElement === surfaceRef.current) {
        event.stopPropagation();
        return;
      }
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
        event.preventDefault();
        event.stopPropagation();
        move(event.key === 'ArrowLeft' ? -1 : 1);
      } else if (event.key === '+' || event.key === '=' || event.key === '-') {
        event.preventDefault();
        event.stopPropagation();
        zoomBy(event.key === '-' ? 1 / 1.25 : 1.25);
      }
    };
    dialog.addEventListener('keydown', onKeyDown);
    return () => dialog.removeEventListener('keydown', onKeyDown);
  }, [dialogRef, surfaceRef, move, zoomBy]);
}

export function PhotoViewerDialog({ isOpen, sessionKey, items, initialIndex, onClose }: PhotoViewerProps) {
  const [fullView, setFullView] = useState(false);
  const [nativeFull, setNativeFull] = useState(false);
  return <ModalOverlay isOpen={isOpen} onOpenChange={open => { if (!open) onClose(true); }}
    isKeyboardDismissDisabled={nativeFull} className="surface-modal-overlay chat-photo-overlay"
    data-full-view={fullView || undefined}>
    <Modal className="surface-modal chat-photo-modal">
      {isOpen && items.length > 0 && <PhotoViewerContent key={sessionKey} items={items}
        initialIndex={initialIndex} onClose={onClose} fullView={fullView}
        onFullViewChange={setFullView} onNativeFullChange={setNativeFull} />}
    </Modal>
  </ModalOverlay>;
}

type ContentProps = {
  items: readonly PhotoItem[];
  initialIndex: number;
  onClose: (restoreFocus?: boolean) => void;
  fullView: boolean;
  onFullViewChange: (full: boolean) => void;
  onNativeFullChange: (native: boolean) => void;
};

function PhotoViewerContent({
  items, initialIndex, onClose, fullView, onFullViewChange, onNativeFullChange,
}: ContentProps) {
  const [index, setIndex] = useState(initialIndex);
  const [loadStatus, setLoadStatus] = useState<LoadStatus>('loading');
  const [nameExpanded, setNameExpanded] = useState(false);
  const dialogRef = useRef<HTMLDivElement>(null);
  const surfaceRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const prevRef = useRef<HTMLButtonElement>(null);
  const nextRef = useRef<HTMLButtonElement>(null);
  const { stageRef, canvasRef, attachImage, clearImage, fit, zoomBy, pointerProps } = usePhotoStage(true);
  const item = items[index] ?? items[0];

  useEffect(() => {
    closeRef.current?.focus({ preventScroll: true });
  }, []);

  usePhotoLoader(item, attachImage, clearImage, setLoadStatus);
  const { fullStatus, toggleFull } = usePhotoFullscreen(surfaceRef, onFullViewChange, onNativeFullChange);

  const move = useCallback((delta: number) => {
    const next = index + delta;
    if (next < 0 || next >= items.length) return;
    if (document.activeElement === nextRef.current && next === items.length - 1) {
      (prevRef.current ?? closeRef.current)?.focus({ preventScroll: true });
    } else if (document.activeElement === prevRef.current && next === 0) {
      (nextRef.current ?? closeRef.current)?.focus({ preventScroll: true });
    }
    clearImage();
    setIndex(next);
    setLoadStatus('loading');
    setNameExpanded(false);
  }, [index, items.length, clearImage]);

  useViewerKeys(dialogRef, surfaceRef, move, zoomBy);

  const statusText = loadStatus === 'loading' ? t('사진을 읽는 중입니다')
    : loadStatus === 'error' ? t('사진을 읽지 못했습니다') : '';

  return <AriaDialog ref={dialogRef} className="surface-dialog" aria-label={t('사진 보기')}>
    <div ref={surfaceRef} className="chat-photo-surface">
      <div className="chat-photo-head">
        <Button className="chat-photo-name" aria-expanded={nameExpanded}
          onPress={() => setNameExpanded(open => !open)}>{item.name}</Button>
        <span className="chat-photo-count">{`${index + 1} / ${items.length}`}</span>
        <IconButton ref={closeRef} className="chat-photo-close" icon="x" label={t('닫기')} autoFocus
          onPress={() => onClose(true)} />
      </div>
      <div className="chat-photo-stage">
        {items.length > 1 && <IconButton ref={prevRef} className="chat-photo-prev" icon="down" label={t('이전 사진')}
          isDisabled={index === 0} onPress={() => move(-1)} />}
        <div ref={stageRef} className="chat-photo-image" {...pointerProps}>
          <canvas ref={canvasRef} className="chat-photo-canvas" role="img"
            aria-label={item.name} hidden={loadStatus !== 'ready'} />
          <p className="chat-photo-status" role="status">{statusText}</p>
        </div>
        {items.length > 1 && <IconButton ref={nextRef} className="chat-photo-next" icon="down" label={t('다음 사진')}
          isDisabled={index === items.length - 1} onPress={() => move(1)} />}
      </div>
      <div className="chat-photo-tools">
        <SmallLabelButton className="chat-photo-zoom-out" onPress={() => zoomBy(1 / 1.25)}>
          {t('사진 축소')}</SmallLabelButton>
        <SmallLabelButton className="chat-photo-zoom-in" onPress={() => zoomBy(1.25)}>
          {t('사진 확대')}</SmallLabelButton>
        <SmallLabelButton className="chat-photo-fit" onPress={fit}>{t('화면 맞춤')}</SmallLabelButton>
        <SmallLabelButton className="chat-photo-full" aria-pressed={fullView}
          onPress={() => { void toggleFull(); }}>{t('전체화면')}</SmallLabelButton>
        <span className="chat-photo-full-status" role="status">{fullStatus}</span>
      </div>
    </div>
    <ToastDestination />
  </AriaDialog>;
}
