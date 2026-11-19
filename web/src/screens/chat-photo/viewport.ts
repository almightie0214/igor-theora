export type PhotoViewState = {
  zoom: number;
  x: number;
  y: number;
  fit: number;
};

export type PhotoSize = {
  width: number;
  height: number;
};

export type PhotoDrawRect = {
  canvasWidth: number;
  canvasHeight: number;
  cssWidth: number;
  cssHeight: number;
  dx: number;
  dy: number;
  dw: number;
  dh: number;
};

export type PhotoPoint = {
  x: number;
  y: number;
};

export type PhotoGesture = {
  x: number;
  y: number;
  d: number;
};

export function initialPhotoView(): PhotoViewState {
  return { zoom: 1, x: 0, y: 0, fit: 0 };
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

export function computePhotoDraw(
  view: PhotoViewState,
  stage: PhotoSize,
  image: PhotoSize,
  devicePixelRatio = 1,
): { view: PhotoViewState; draw: PhotoDrawRect } | null {
  const { width, height } = stage;
  if (!width || !height || !image.width || !image.height) return null;
  const fit = Math.min(1, width / image.width, height / image.height);
  const ratio = Number.isFinite(devicePixelRatio) && devicePixelRatio > 0 ? devicePixelRatio : 1;
  const scaledX = view.fit > 0 ? view.x * (fit / view.fit) : view.x;
  const scaledY = view.fit > 0 ? view.y * (fit / view.fit) : view.y;
  const scale = fit * view.zoom;
  const w = image.width * scale;
  const h = image.height * scale;
  const maxX = Math.max(0, (w - width) / 2);
  const maxY = Math.max(0, (h - height) / 2);
  const x = clamp(scaledX, -maxX, maxX);
  const y = clamp(scaledY, -maxY, maxY);
  return {
    view: { zoom: view.zoom, x, y, fit },
    draw: {
      cssWidth: width,
      cssHeight: height,
      canvasWidth: Math.max(1, Math.round(width * ratio)),
      canvasHeight: Math.max(1, Math.round(height * ratio)),
      dx: (width / 2 + x - w / 2) * ratio,
      dy: (height / 2 + y - h / 2) * ratio,
      dw: w * ratio,
      dh: h * ratio,
    },
  };
}

export function zoomPhotoView(
  view: PhotoViewState,
  image: PhotoSize,
  factor: number,
  x = 0,
  y = 0,
  dx = 0,
  dy = 0,
): PhotoViewState {
  if (!Number.isFinite(factor) || factor <= 0) return view;
  const zoom = Math.max(1, view.zoom * factor);
  const change = zoom / view.zoom;
  const nextX = x - (x - view.x) * change + dx;
  const nextY = y - (y - view.y) * change + dy;
  const finite = [zoom, nextX, nextY, image.width * view.fit * zoom, image.height * view.fit * zoom]
    .every(Number.isFinite);
  if (!finite) return view;
  return { zoom, x: nextX, y: nextY, fit: view.fit };
}

export function photoGestureFromPoints(points: Iterable<PhotoPoint>): PhotoGesture | null {
  const iter = points[Symbol.iterator]();
  const first = iter.next();
  if (first.done) return null;
  const second = iter.next();
  const a = first.value;
  const b = second.done ? a : second.value;
  return {
    x: (a.x + b.x) / 2,
    y: (a.y + b.y) / 2,
    d: Math.hypot(a.x - b.x, a.y - b.y),
  };
}

export function stepPinchGesture(
  view: PhotoViewState,
  image: PhotoSize,
  before: PhotoGesture,
  after: PhotoGesture,
  stageRect: { left: number; top: number; width: number; height: number },
): PhotoViewState {
  const factor = before.d > 0 && after.d > 0 ? after.d / before.d : 1;
  const anchorX = before.x - stageRect.left - stageRect.width / 2;
  const anchorY = before.y - stageRect.top - stageRect.height / 2;
  return zoomPhotoView(view, image, factor, anchorX, anchorY, after.x - before.x, after.y - before.y);
}
