import type { Rect, TouchPoint } from './gestures';

export interface ViewportState {
  scale: number;
  panX: number;
  panY: number;
}

export const DEFAULT_VIEWPORT: ViewportState = {
  scale: 1,
  panX: 0,
  panY: 0,
};

export function clampScale(scale: number, minScale = 1, maxScale = 4): number {
  if (!Number.isFinite(scale)) return minScale;
  return Math.min(maxScale, Math.max(minScale, scale));
}

export function clampPan(
  panX: number,
  panY: number,
  scale: number,
  stageWidth: number,
  stageHeight: number,
): { panX: number; panY: number } {
  if (scale <= 1 || stageWidth <= 0 || stageHeight <= 0) {
    return { panX: 0, panY: 0 };
  }
  const minX = stageWidth * (1 - scale);
  const minY = stageHeight * (1 - scale);
  return {
    panX: Math.min(0, Math.max(minX, panX)),
    panY: Math.min(0, Math.max(minY, panY)),
  };
}

export function pinchMetrics(
  t1: TouchPoint,
  t2: TouchPoint,
): { distance: number; midX: number; midY: number } {
  const dx = t2.clientX - t1.clientX;
  const dy = t2.clientY - t1.clientY;
  return {
    distance: Math.hypot(dx, dy),
    midX: (t1.clientX + t2.clientX) / 2,
    midY: (t1.clientY + t2.clientY) / 2,
  };
}

/**
 * Updates zoom and pan around the pinch midpoint relative to the video stage rect.
 */
export function applyPinchTransform(
  prev: ViewportState,
  prevDistance: number,
  nextDistance: number,
  prevMidX: number,
  prevMidY: number,
  nextMidX: number,
  nextMidY: number,
  stageRect: Rect,
): ViewportState {
  if (prevDistance <= 0 || nextDistance <= 0 || stageRect.width <= 0 || stageRect.height <= 0) {
    return prev;
  }

  const nextScale = clampScale(prev.scale * (nextDistance / prevDistance));
  const localX = prevMidX - stageRect.left;
  const localY = prevMidY - stageRect.top;

  // Keep the content point under the previous midpoint aligned with the new midpoint.
  const contentX = (localX - prev.panX) / prev.scale;
  const contentY = (localY - prev.panY) / prev.scale;

  const nextLocalX = nextMidX - stageRect.left;
  const nextLocalY = nextMidY - stageRect.top;

  const rawPanX = nextLocalX - contentX * nextScale;
  const rawPanY = nextLocalY - contentY * nextScale;
  const { panX, panY } = clampPan(rawPanX, rawPanY, nextScale, stageRect.width, stageRect.height);

  return { scale: nextScale, panX, panY };
}
