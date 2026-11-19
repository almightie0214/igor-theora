import { useCallback, useEffect, useRef } from 'react';
import type { PointerEvent as ReactPointerEvent, RefObject } from 'react';
import {
  computePhotoDraw, initialPhotoView, photoGestureFromPoints, stepPinchGesture, zoomPhotoView,
} from './viewport';
import type { PhotoGesture, PhotoPoint, PhotoViewState } from './viewport';

function useStageObservers(
  active: boolean,
  stageRef: RefObject<HTMLDivElement | null>,
  draw: () => void,
  zoomBy: (factor: number, x?: number, y?: number, dx?: number, dy?: number) => void,
) {
  useEffect(() => {
    const stage = stageRef.current;
    if (!active || !stage) return;
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const rect = stage.getBoundingClientRect();
      const x = Number.isFinite(event.clientX) ? event.clientX - rect.left - rect.width / 2 : 0;
      const y = Number.isFinite(event.clientY) ? event.clientY - rect.top - rect.height / 2 : 0;
      zoomBy(Math.exp(-event.deltaY * 0.002), x, y);
    };
    stage.addEventListener('wheel', onWheel, { passive: false });
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(() => draw()) : null;
    observer?.observe(stage);
    return () => {
      stage.removeEventListener('wheel', onWheel);
      observer?.disconnect();
    };
  }, [active, stageRef, draw, zoomBy]);
}

function useStagePointers(
  imageRef: RefObject<ImageBitmap | null>,
  viewRef: RefObject<PhotoViewState>,
  draw: () => void,
) {
  const pointsRef = useRef(new Map<number, PhotoPoint>());
  const gestureRef = useRef<PhotoGesture | null>(null);

  const endGesture = useCallback(() => {
    pointsRef.current.clear();
    gestureRef.current = null;
  }, []);

  const onPointerDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (!imageRef.current || event.button > 0) return;
    pointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    try { event.currentTarget.setPointerCapture?.(event.pointerId); } catch { /* synthetic pointer */ }
    gestureRef.current = photoGestureFromPoints(pointsRef.current.values());
  }, [imageRef]);

  const onPointerMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const image = imageRef.current;
    if (!image || !pointsRef.current.has(event.pointerId)) return;
    const before = gestureRef.current;
    pointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    const after = photoGestureFromPoints(pointsRef.current.values());
    if (!before || !after) return;
    viewRef.current = stepPinchGesture(
      viewRef.current, image, before, after, event.currentTarget.getBoundingClientRect(),
    );
    gestureRef.current = after;
    draw();
  }, [imageRef, viewRef, draw]);

  const onPointerUp = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    pointsRef.current.delete(event.pointerId);
    gestureRef.current = photoGestureFromPoints(pointsRef.current.values());
  }, []);

  const onLostPointerCapture = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (pointsRef.current.has(event.pointerId)) endGesture();
  }, [endGesture]);

  return {
    endGesture,
    onPointerDown,
    onPointerMove,
    onPointerUp,
    onPointerCancel: endGesture,
    onLostPointerCapture,
  };
}

export function usePhotoStage(active: boolean) {
  const stageRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const imageRef = useRef<ImageBitmap | null>(null);
  const viewRef = useRef<PhotoViewState>(initialPhotoView());

  const draw = useCallback(() => {
    const stage = stageRef.current, canvas = canvasRef.current, image = imageRef.current;
    if (!stage || !canvas || !image) return;
    const next = computePhotoDraw(
      viewRef.current,
      { width: stage.clientWidth, height: stage.clientHeight },
      image,
      window.devicePixelRatio || 1,
    );
    if (!next) return;
    viewRef.current = next.view;
    canvas.style.width = `${next.draw.cssWidth}px`;
    canvas.style.height = `${next.draw.cssHeight}px`;
    canvas.width = next.draw.canvasWidth;
    canvas.height = next.draw.canvasHeight;
    canvas.getContext('2d')?.drawImage(image, next.draw.dx, next.draw.dy, next.draw.dw, next.draw.dh);
  }, []);

  const { endGesture, ...pointerProps } = useStagePointers(imageRef, viewRef, draw);

  const clearImage = useCallback(() => {
    imageRef.current?.close();
    imageRef.current = null;
    viewRef.current = initialPhotoView();
    endGesture();
    if (canvasRef.current) {
      canvasRef.current.width = 1;
      canvasRef.current.height = 1;
    }
  }, [endGesture]);

  const attachImage = useCallback((image: ImageBitmap) => {
    imageRef.current?.close();
    imageRef.current = image;
    viewRef.current = initialPhotoView();
    endGesture();
    draw();
  }, [draw, endGesture]);

  const fit = useCallback(() => {
    viewRef.current = initialPhotoView();
    draw();
  }, [draw]);

  const zoomBy = useCallback((factor: number, x = 0, y = 0, dx = 0, dy = 0) => {
    const image = imageRef.current;
    if (!image) return;
    viewRef.current = zoomPhotoView(viewRef.current, image, factor, x, y, dx, dy);
    draw();
  }, [draw]);

  useStageObservers(active, stageRef, draw, zoomBy);

  return { stageRef, canvasRef, attachImage, clearImage, fit, zoomBy, pointerProps };
}
