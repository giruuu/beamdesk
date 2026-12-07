export interface Rect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface Point {
  x: number;
  y: number;
}

export interface TouchPoint {
  identifier: number;
  clientX: number;
  clientY: number;
}

export type MouseButton = 'left' | 'right' | 'middle';

export type InputMode = 'trackpad' | 'touch';

export type InputEvent =
  | { type: 'move'; x: number; y: number }
  | { type: 'rmove'; dx: number; dy: number }
  | { type: 'mousedown'; x: number; y: number; button: MouseButton; useCursor?: boolean }
  | { type: 'mouseup'; x: number; y: number; button: MouseButton; useCursor?: boolean }
  | { type: 'click'; x: number; y: number; button: MouseButton; useCursor?: boolean }
  | { type: 'scroll'; x: number; y: number; deltaY: number; useCursor?: boolean }
  | { type: 'key'; key: string; down: boolean };

function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  if (value < 0) return 0;
  if (value > 1) return 1;
  return value;
}

/**
 * Normalizes client coordinates into [0, 1] relative to the target rect.
 * When rotated is true (90deg clockwise), maps screen Y -> X and inverted screen X -> Y.
 */
export function normalizeCoords(
  clientX: number,
  clientY: number,
  rect: Rect,
  rotated = false,
): Point {
  const rx = rect.width > 0 ? clamp01((clientX - rect.left) / rect.width) : 0;
  const ry = rect.height > 0 ? clamp01((clientY - rect.top) / rect.height) : 0;
  if (rotated) {
    return { x: ry, y: clamp01(1 - rx) };
  }
  return { x: rx, y: ry };
}

/**
 * Computes the actual rendered video frame rect inside an HTMLVideoElement
 * using object-fit: contain (excluding letterbox/pillarbox bars).
 */
export function getContainRect(
  container: Rect,
  videoWidth: number,
  videoHeight: number,
  rotated = false,
): Rect {
  if (container.width <= 0 || container.height <= 0 || videoWidth <= 0 || videoHeight <= 0) {
    return container;
  }
  const effectiveVideoW = rotated ? videoHeight : videoWidth;
  const effectiveVideoH = rotated ? videoWidth : videoHeight;
  const containerAspect = container.width / container.height;
  const videoAspect = effectiveVideoW / effectiveVideoH;

  if (videoAspect > containerAspect) {
    // Letterboxed top and bottom
    const renderedHeight = container.width / videoAspect;
    const offsetY = (container.height - renderedHeight) / 2;
    return {
      left: container.left,
      top: container.top + offsetY,
      width: container.width,
      height: renderedHeight,
    };
  }

  // Pillarboxed left and right
  const renderedWidth = container.height * videoAspect;
  const offsetX = (container.width - renderedWidth) / 2;
  return {
    left: container.left + offsetX,
    top: container.top,
    width: renderedWidth,
    height: container.height,
  };
}

export interface GestureOptions {
  mode?: InputMode;
  tapMoveThresholdPx?: number;
  tapMaxDurationMs?: number;
  scrollSensitivity?: number;
  trackpadSensitivity?: number;
  doubleTapDragWindowMs?: number;
}

export class GestureRecognizer {
  private mode: InputMode;
  private readonly tapMoveThresholdPx: number;
  private readonly tapMaxDurationMs: number;
  private readonly scrollSensitivity: number;
  private readonly trackpadSensitivity: number;
  private readonly doubleTapDragWindowMs: number;

  private active = false;
  private maxFingers = 0;
  private moved = false;
  private startTime = 0;
  private startPos: { clientX: number; clientY: number } | null = null;
  private lastPos: { clientX: number; clientY: number } | null = null;
  private lastTapTime = 0;
  private dragging = false;
  private rotated = false;

  constructor(options: GestureOptions = {}) {
    this.mode = options.mode ?? 'trackpad';
    this.tapMoveThresholdPx = options.tapMoveThresholdPx ?? 10;
    this.tapMaxDurationMs = options.tapMaxDurationMs ?? 350;
    this.scrollSensitivity = options.scrollSensitivity ?? 1;
    this.trackpadSensitivity = options.trackpadSensitivity ?? 1.35;
    this.doubleTapDragWindowMs = options.doubleTapDragWindowMs ?? 300;
  }

  setMode(mode: InputMode): void {
    this.mode = mode;
    this.reset();
  }

  getMode(): InputMode {
    return this.mode;
  }

  setRotated(rotated: boolean): void {
    this.rotated = rotated;
  }

  onTouchStart(touches: readonly TouchPoint[], _rect: Rect, now = Date.now()): InputEvent[] {
    if (touches.length === 0) return [];

    if (!this.active) {
      this.active = true;
      this.moved = false;
      this.startTime = now;
      this.maxFingers = touches.length;
      const center = this.centroid(touches);
      this.startPos = center;
      this.lastPos = center;

      // Tap-and-a-half drag in trackpad mode: second touch down shortly after a tap starts a drag.
      if (
        this.mode === 'trackpad' &&
        touches.length === 1 &&
        this.lastTapTime > 0 &&
        now - this.lastTapTime <= this.doubleTapDragWindowMs
      ) {
        this.dragging = true;
        this.lastTapTime = 0;
        return [{ type: 'mousedown', x: 0, y: 0, button: 'left', useCursor: true }];
      }
      return [];
    }

    if (touches.length > this.maxFingers) {
      this.maxFingers = touches.length;
      const center = this.centroid(touches);
      this.startPos = center;
      this.lastPos = center;
    }

    return [];
  }

  onTouchMove(touches: readonly TouchPoint[], rect: Rect): InputEvent[] {
    if (!this.active || touches.length === 0) return [];

    const center = this.centroid(touches);
    if (!this.startPos) this.startPos = center;
    if (!this.lastPos) this.lastPos = center;

    const totalDx = center.clientX - this.startPos.clientX;
    const totalDy = center.clientY - this.startPos.clientY;
    const totalDist = Math.hypot(totalDx, totalDy);

    if (!this.moved && totalDist <= this.tapMoveThresholdPx) {
      return [];
    }

    this.moved = true;

    if (touches.length === 1 && this.maxFingers === 1) {
      if (this.mode === 'trackpad') {
        const rawDx = center.clientX - this.lastPos.clientX;
        const rawDy = center.clientY - this.lastPos.clientY;
        this.lastPos = center;
        const w = rect.width > 0 ? rect.width : 1;
        const h = rect.height > 0 ? rect.height : 1;
        const stepPx = Math.hypot(rawDx, rawDy);
        // Subtle acceleration: slow movements stay precise, fast swipes cross the screen.
        const accel = this.dragging ? 1 : 1 + Math.min(1.5, stepPx / 24);
        const dxNorm = (rawDx / w) * this.trackpadSensitivity * accel;
        const dyNorm = (rawDy / h) * this.trackpadSensitivity * accel;
        const dx = this.rotated ? dyNorm : dxNorm;
        const dy = this.rotated ? -dxNorm : dyNorm;
        if (dx === 0 && dy === 0) return [];
        return [{ type: 'rmove', dx, dy }];
      }

      this.lastPos = center;
      const { x, y } = normalizeCoords(center.clientX, center.clientY, rect, this.rotated);
      return [{ type: 'move', x, y }];
    }

    if (touches.length === 2) {
      const dy = (center.clientY - this.lastPos.clientY) * this.scrollSensitivity;
      this.lastPos = center;
      if (dy === 0) return [];
      if (this.mode === 'trackpad') {
        return [{ type: 'scroll', x: 0, y: 0, deltaY: dy, useCursor: true }];
      }
      const { x, y } = normalizeCoords(center.clientX, center.clientY, rect, this.rotated);
      return [{ type: 'scroll', x, y, deltaY: dy }];
    }

    this.lastPos = center;
    return [];
  }

  onTouchEnd(remainingTouches: readonly TouchPoint[], rect: Rect, now = Date.now()): InputEvent[] {
    if (!this.active) return [];

    // Wait until all fingers are lifted before finalizing a tap gesture.
    if (remainingTouches.length > 0) {
      return [];
    }

    const duration = now - this.startTime;
    const pos = this.startPos ?? this.lastPos;
    const maxFingers = this.maxFingers;
    const moved = this.moved;
    const wasDragging = this.dragging;

    this.reset();

    if (wasDragging) {
      return [{ type: 'mouseup', x: 0, y: 0, button: 'left', useCursor: true }];
    }

    if (!pos || moved || duration > this.tapMaxDurationMs) {
      return [];
    }

    if (this.mode === 'trackpad') {
      if (maxFingers === 1) {
        this.lastTapTime = now;
        return [{ type: 'click', x: 0, y: 0, button: 'left', useCursor: true }];
      }
      if (maxFingers === 2) {
        return [{ type: 'click', x: 0, y: 0, button: 'right', useCursor: true }];
      }
      return [];
    }

    const { x, y } = normalizeCoords(pos.clientX, pos.clientY, rect, this.rotated);
    if (maxFingers === 1) {
      return [{ type: 'click', x, y, button: 'left' }];
    }
    if (maxFingers === 2) {
      return [{ type: 'click', x, y, button: 'right' }];
    }

    return [];
  }

  onTouchCancel(): void {
    this.reset();
  }

  private reset(): void {
    this.active = false;
    this.maxFingers = 0;
    this.moved = false;
    this.dragging = false;
    this.startTime = 0;
    this.startPos = null;
    this.lastPos = null;
  }

  private centroid(touches: readonly TouchPoint[]): { clientX: number; clientY: number } {
    let sumX = 0;
    let sumY = 0;
    for (const t of touches) {
      sumX += t.clientX;
      sumY += t.clientY;
    }
    return {
      clientX: sumX / touches.length,
      clientY: sumY / touches.length,
    };
  }
}
