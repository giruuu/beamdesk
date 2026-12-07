import { describe, expect, it } from 'vitest';
import { applyPinchTransform, clampPan, clampScale, DEFAULT_VIEWPORT } from './zoom';

describe('zoom helpers', () => {
  it('clamps scale between 1 and 4', () => {
    expect(clampScale(0.5)).toBe(1);
    expect(clampScale(2.5)).toBe(2.5);
    expect(clampScale(10)).toBe(4);
  });

  it('clamps pan to keep zoomed content within stage bounds', () => {
    expect(clampPan(50, 50, 2, 400, 300)).toEqual({ panX: 0, panY: 0 });
    expect(clampPan(-500, -500, 2, 400, 300)).toEqual({ panX: -400, panY: -300 });
    expect(clampPan(-50, -50, 1, 400, 300)).toEqual({ panX: 0, panY: 0 });
  });

  it('scales around pinch midpoint', () => {
    const stage = { left: 0, top: 0, width: 400, height: 300 };
    const next = applyPinchTransform(DEFAULT_VIEWPORT, 100, 200, 200, 150, 200, 150, stage);
    expect(next.scale).toBe(2);
    expect(next.panX).toBe(-200);
    expect(next.panY).toBe(-150);
  });
});
