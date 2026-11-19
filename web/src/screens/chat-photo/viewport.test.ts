import { describe, expect, it } from 'vitest';
import {
  computePhotoDraw, initialPhotoView, photoGestureFromPoints, stepPinchGesture, zoomPhotoView,
} from './viewport';

describe('computePhotoDraw', () => {
  it.each([
    {
      name: 'does not upscale images smaller than the stage',
      stage: { width: 400, height: 300 },
      image: { width: 100, height: 80 },
      dpr: 1,
      expected: { cssWidth: 400, cssHeight: 300, dw: 100, dh: 80, dx: 150, dy: 110, fit: 1 },
    },
    {
      name: 'fits large images proportionally and scales for devicePixelRatio',
      stage: { width: 200, height: 120 },
      image: { width: 400, height: 200 },
      dpr: 2,
      expected: { cssWidth: 200, cssHeight: 120, dw: 400, dh: 200, dx: 0, dy: 20, fit: 0.5 },
    },
    {
      name: 'fits tall portrait images by stage height',
      stage: { width: 300, height: 150 },
      image: { width: 150, height: 300 },
      dpr: 1,
      expected: { cssWidth: 300, cssHeight: 150, dw: 75, dh: 150, dx: 112.5, dy: 0, fit: 0.5 },
    },
  ])('$name', ({ stage, image, dpr, expected }) => {
    const result = computePhotoDraw(initialPhotoView(), stage, image, dpr);
    expect(result).not.toBeNull();
    expect(result!.view.fit).toBeCloseTo(expected.fit);
    expect(result!.draw.cssWidth).toBe(expected.cssWidth);
    expect(result!.draw.cssHeight).toBe(expected.cssHeight);
    expect(result!.draw.canvasWidth).toBe(expected.cssWidth * dpr);
    expect(result!.draw.canvasHeight).toBe(expected.cssHeight * dpr);
    expect(result!.draw.dw).toBeCloseTo(expected.dw);
    expect(result!.draw.dh).toBeCloseTo(expected.dh);
    expect(result!.draw.dx).toBeCloseTo(expected.dx);
    expect(result!.draw.dy).toBeCloseTo(expected.dy);
  });

  it('returns null when stage or image has zero size', () => {
    expect(computePhotoDraw(initialPhotoView(), { width: 0, height: 100 }, { width: 100, height: 100 })).toBeNull();
    expect(computePhotoDraw(initialPhotoView(), { width: 100, height: 0 }, { width: 100, height: 100 })).toBeNull();
    expect(computePhotoDraw(initialPhotoView(), { width: 100, height: 100 }, { width: 0, height: 100 })).toBeNull();
  });

  it('clamps pan to image edges and preserves relative pan center across stage resize', () => {
    const image = { width: 400, height: 200 };
    const initial = computePhotoDraw(initialPhotoView(), { width: 200, height: 120 }, image, 1)!;
    const zoomed = zoomPhotoView(initial.view, image, 2, -40, 0, 1000, 0);
    const drawn = computePhotoDraw(zoomed, { width: 200, height: 120 }, image, 1)!;
    expect(drawn.draw.dx).toBe(0);

    const resized = computePhotoDraw(drawn.view, { width: 300, height: 180 }, image, 1)!;
    expect(resized.view.fit).toBeCloseTo(0.75);
    expect(resized.draw.dw / 300).toBeCloseTo(drawn.draw.dw / 200);
    const oldCenter = (100 - drawn.draw.dx) / drawn.draw.dw;
    const newCenter = (150 - resized.draw.dx) / resized.draw.dw;
    expect(newCenter).toBeCloseTo(oldCenter);
  });
});

describe('zoomPhotoView and gestures', () => {
  it('keeps the pointer anchor stationary during zoom and rejects invalid factors', () => {
    const image = { width: 400, height: 200 };
    const start = computePhotoDraw(initialPhotoView(), { width: 200, height: 120 }, image, 1)!;
    const anchorX = 60 - 100;
    const anchorY = 60 - 60;
    const zoomed = computePhotoDraw(
      zoomPhotoView(start.view, image, 1.5, anchorX, anchorY),
      { width: 200, height: 120 },
      image,
      1,
    )!;
    expect(zoomed.draw.dw).toBeGreaterThan(start.draw.dw);
    expect((60 - zoomed.draw.dx) / zoomed.draw.dw).toBeCloseTo((60 - start.draw.dx) / start.draw.dw);

    expect(zoomPhotoView(start.view, image, 0)).toBe(start.view);
    expect(zoomPhotoView(start.view, image, -2)).toBe(start.view);
    expect(zoomPhotoView(start.view, image, Number.NaN)).toBe(start.view);
    expect(zoomPhotoView(start.view, image, 1e308)).toBe(start.view);
    expect(zoomPhotoView(start.view, image, 0.25).zoom).toBe(1);
  });

  it('computes pinch zoom and falls back smoothly to single-finger pan', () => {
    const image = { width: 400, height: 200 };
    const rect = { left: 0, top: 0, width: 200, height: 120 };
    const start = computePhotoDraw(initialPhotoView(), { width: 200, height: 120 }, image, 1)!;
    expect(photoGestureFromPoints([])).toBeNull();

    const g1 = photoGestureFromPoints([{ x: 60, y: 60 }, { x: 140, y: 60 }])!;
    const g2 = photoGestureFromPoints([{ x: 60, y: 60 }, { x: 180, y: 60 }])!;
    expect(g1.d).toBe(80);
    expect(g2.d).toBe(120);

    const pinched = stepPinchGesture(start.view, image, g1, g2, rect);
    expect(pinched.zoom).toBeCloseTo(1.5);

    const singleBefore = photoGestureFromPoints([{ x: 60, y: 60 }])!;
    const singleAfter = photoGestureFromPoints([{ x: 80, y: 60 }])!;
    const panned = stepPinchGesture(pinched, image, singleBefore, singleAfter, rect);
    expect(panned.zoom).toBeCloseTo(1.5);
    expect(panned.x).toBeCloseTo(pinched.x + 20);
  });
});
