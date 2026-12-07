import { describe, expect, it } from 'vitest';
import { GestureRecognizer, getContainRect, normalizeCoords, type Rect } from './gestures';

const rect: Rect = { left: 100, top: 50, width: 400, height: 200 };

describe('normalizeCoords', () => {
  it('normalizes coordinates inside rect to [0, 1]', () => {
    expect(normalizeCoords(300, 150, rect)).toEqual({ x: 0.5, y: 0.5 });
    expect(normalizeCoords(100, 50, rect)).toEqual({ x: 0, y: 0 });
    expect(normalizeCoords(500, 250, rect)).toEqual({ x: 1, y: 1 });
  });

  it('clamps out-of-bounds coordinates to [0, 1]', () => {
    expect(normalizeCoords(0, 0, rect)).toEqual({ x: 0, y: 0 });
    expect(normalizeCoords(700, 400, rect)).toEqual({ x: 1, y: 1 });
    expect(normalizeCoords(200, -20, rect)).toEqual({ x: 0.25, y: 0 });
  });

  it('handles zero-sized rect safely', () => {
    expect(normalizeCoords(100, 100, { left: 0, top: 0, width: 0, height: 0 })).toEqual({
      x: 0,
      y: 0,
    });
  });

  it('maps 90deg clockwise rotated coordinates accurately', () => {
    expect(normalizeCoords(500, 50, rect, true)).toEqual({ x: 0, y: 0 });
    expect(normalizeCoords(100, 250, rect, true)).toEqual({ x: 1, y: 1 });
  });
});

describe('getContainRect', () => {
  it('excludes top/bottom letterbox bars for wide video in portrait container', () => {
    const r = getContainRect({ left: 0, top: 40, width: 400, height: 800 }, 1600, 1000);
    expect(r.left).toBe(0);
    expect(r.width).toBe(400);
    expect(r.height).toBe(250);
    expect(r.top).toBe(40 + (800 - 250) / 2);
  });
});

describe('GestureRecognizer (touch mode)', () => {
  it('maps single tap to left click', () => {
    const gr = new GestureRecognizer({ mode: 'touch' });
    const t = [{ identifier: 1, clientX: 300, clientY: 150 }];

    expect(gr.onTouchStart(t, rect, 1000)).toEqual([]);
    expect(gr.onTouchEnd([], rect, 1100)).toEqual([
      { type: 'click', x: 0.5, y: 0.5, button: 'left' },
    ]);
  });

  it('maps two-finger tap to right click even with staggered release', () => {
    const gr = new GestureRecognizer({ mode: 'touch' });
    const f1 = { identifier: 1, clientX: 280, clientY: 140 };
    const f2 = { identifier: 2, clientX: 320, clientY: 160 };

    expect(gr.onTouchStart([f1, f2], rect, 1000)).toEqual([]);
    // First finger lifts
    expect(gr.onTouchEnd([f2], rect, 1080)).toEqual([]);
    // Second finger lifts
    expect(gr.onTouchEnd([], rect, 1110)).toEqual([
      { type: 'click', x: 0.5, y: 0.5, button: 'right' },
    ]);
  });

  it('maps single-finger drag to move events without emitting click', () => {
    const gr = new GestureRecognizer({ mode: 'touch', tapMoveThresholdPx: 8 });
    const start = [{ identifier: 1, clientX: 200, clientY: 100 }];
    const move1 = [{ identifier: 1, clientX: 300, clientY: 150 }];
    const move2 = [{ identifier: 1, clientX: 400, clientY: 200 }];

    expect(gr.onTouchStart(start, rect, 1000)).toEqual([]);
    expect(gr.onTouchMove(move1, rect)).toEqual([{ type: 'move', x: 0.5, y: 0.5 }]);
    expect(gr.onTouchMove(move2, rect)).toEqual([{ type: 'move', x: 0.75, y: 0.75 }]);
    expect(gr.onTouchEnd([], rect, 1200)).toEqual([]);
  });

  it('maps two-finger vertical drag to scroll events', () => {
    const gr = new GestureRecognizer({ mode: 'touch', tapMoveThresholdPx: 8, scrollSensitivity: 1 });
    const start = [
      { identifier: 1, clientX: 280, clientY: 100 },
      { identifier: 2, clientX: 320, clientY: 100 },
    ];
    const move = [
      { identifier: 1, clientX: 280, clientY: 130 },
      { identifier: 2, clientX: 320, clientY: 130 },
    ];

    expect(gr.onTouchStart(start, rect, 1000)).toEqual([]);
    expect(gr.onTouchMove(move, rect)).toEqual([
      { type: 'scroll', x: 0.5, y: 0.4, deltaY: 30 },
    ]);
    expect(gr.onTouchEnd([], rect, 1150)).toEqual([]);
  });

  it('does not emit click when touch exceeds tapMaxDurationMs', () => {
    const gr = new GestureRecognizer({ tapMaxDurationMs: 300 });
    const t = [{ identifier: 1, clientX: 300, clientY: 150 }];

    gr.onTouchStart(t, rect, 1000);
    expect(gr.onTouchEnd([], rect, 1500)).toEqual([]);
  });
});
