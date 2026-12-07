import { GestureRecognizer, getContainRect, type Rect, type TouchPoint } from './gestures';
import { BeamDeskClient, pairWithPin } from './rtc';
import {
  applyPinchTransform,
  DEFAULT_VIEWPORT,
  pinchMetrics,
  type ViewportState,
} from './zoom';

const pairScreen = document.getElementById('pair-screen') as HTMLElement;
const desktopScreen = document.getElementById('desktop-screen') as HTMLElement;
const pairForm = document.getElementById('pair-form') as HTMLFormElement;
const pinInput = document.getElementById('pin-input') as HTMLInputElement;
const pairBtn = document.getElementById('pair-btn') as HTMLButtonElement;
const pairError = document.getElementById('pair-error') as HTMLElement;

const remoteVideo = document.getElementById('remote-video') as HTMLVideoElement;
const videoStage = remoteVideo.parentElement as HTMLElement;
const scrollStrip = document.getElementById('scroll-strip') as HTMLElement;
const statusDot = document.getElementById('status-dot') as HTMLElement;
const statusText = document.getElementById('status-text') as HTMLElement;
const statsText = document.getElementById('stats-text') as HTMLElement;
const zoomResetBtn = document.getElementById('zoom-reset-btn') as HTMLButtonElement;
const modePillBtn = document.getElementById('mode-pill-btn') as HTMLButtonElement;
const menuBtn = document.getElementById('menu-btn') as HTMLButtonElement;
const controlsSheet = document.getElementById('controls-sheet') as HTMLElement;
const helpBtn = document.getElementById('help-btn') as HTMLButtonElement;
const helpModal = document.getElementById('gesture-help') as HTMLElement;
const helpCloseBtn = document.getElementById('help-close-btn') as HTMLButtonElement;
const modeBtn = document.getElementById('mode-btn') as HTMLButtonElement;
const modeLabel = document.getElementById('mode-label') as HTMLElement;
const rotateBtn = document.getElementById('rotate-btn') as HTMLButtonElement;
const rotateLabel = document.getElementById('rotate-label') as HTMLElement;
const keyboardBtn = document.getElementById('keyboard-btn') as HTMLButtonElement;
const keyboardBar = document.getElementById('keyboard-bar') as HTMLElement;
const keyboardDoneBtn = document.getElementById('keyboard-done-btn') as HTMLButtonElement;
const fullscreenBtn = document.getElementById('fullscreen-btn') as HTMLButtonElement;
const disconnectBtn = document.getElementById('disconnect-btn') as HTMLButtonElement;
const keyboardProxy = document.getElementById('keyboard-proxy') as HTMLInputElement;
const modButtons = Array.from(document.querySelectorAll<HTMLButtonElement>('.mod-btn'));

const gestures = new GestureRecognizer();
const stickyState = new Map<string, boolean>();
let viewport: ViewportState = { ...DEFAULT_VIEWPORT };
let activePinch: { distance: number; midX: number; midY: number } | null = null;
let pinchTransformed = false;
let rotated = false;
let longPressTimer: ReturnType<typeof setTimeout> | null = null;
let longPressTriggered = false;
let touchDownPos: { x: number; y: number } | null = null;

function spawnRipple(clientX: number, clientY: number, kind: 'left' | 'right' = 'left'): void {
  const stageRect = videoStage.getBoundingClientRect();
  const el = document.createElement('span');
  el.className = kind === 'right' ? 'touch-ripple right' : 'touch-ripple';
  el.style.left = `${clientX - stageRect.left}px`;
  el.style.top = `${clientY - stageRect.top}px`;
  videoStage.appendChild(el);
  setTimeout(() => el.remove(), 380);
  navigator.vibrate?.(kind === 'right' ? 16 : 8);
}

function clearLongPress(): void {
  if (longPressTimer !== null) {
    clearTimeout(longPressTimer);
    longPressTimer = null;
  }
}

function renderViewport(): void {
  const stageRect = videoStage.getBoundingClientRect();
  if (rotated && stageRect.width > 0 && stageRect.height > 0) {
    remoteVideo.style.width = `${stageRect.height}px`;
    remoteVideo.style.height = `${stageRect.width}px`;
    remoteVideo.style.position = 'absolute';
    remoteVideo.style.left = '50%';
    remoteVideo.style.top = '50%';
    remoteVideo.style.transformOrigin = 'center center';
    const scale = viewport.scale <= 1.01 ? 1 : viewport.scale;
    remoteVideo.style.transform = `translate(calc(-50% + ${viewport.panX}px), calc(-50% + ${viewport.panY}px)) scale(${scale}) rotate(90deg)`;
  } else {
    remoteVideo.style.width = '';
    remoteVideo.style.height = '';
    remoteVideo.style.position = '';
    remoteVideo.style.left = '';
    remoteVideo.style.top = '';
    remoteVideo.style.transformOrigin = '0 0';
    if (viewport.scale <= 1.01) {
      viewport = { ...DEFAULT_VIEWPORT };
      remoteVideo.style.transform = '';
    } else {
      remoteVideo.style.transform = `translate(${viewport.panX}px, ${viewport.panY}px) scale(${viewport.scale})`;
    }
  }

  if (viewport.scale <= 1.01) {
    viewport = { ...DEFAULT_VIEWPORT };
    zoomResetBtn.classList.add('hidden');
  } else {
    zoomResetBtn.textContent = `${viewport.scale.toFixed(1)}x`;
    zoomResetBtn.classList.remove('hidden');
  }
}

const client = new BeamDeskClient({
  onStateChange: (state, detail) => {
    statusDot.className = 'dot';
    if (state === 'connected') {
      statusDot.classList.add('connected');
      statusText.textContent = 'Connected';
    } else if (state === 'connecting') {
      statusText.textContent = 'Connecting';
    } else if (state === 'error') {
      statusDot.classList.add('error');
      statusText.textContent = detail ?? 'Error';
    } else {
      statusText.textContent = 'Disconnected';
    }
  },
  onStats: ({ rttMs, fps }) => {
    const parts: string[] = [];
    if (fps !== null) parts.push(`${fps} fps`);
    if (rttMs !== null) parts.push(`${rttMs} ms`);
    statsText.textContent = parts.join(' · ');
  },
});

function toTouchPoints(list: TouchList): TouchPoint[] {
  const pts: TouchPoint[] = [];
  for (let i = 0; i < list.length; i++) {
    const t = list.item(i);
    if (t) {
      pts.push({
        identifier: t.identifier,
        clientX: t.clientX,
        clientY: t.clientY,
      });
    }
  }
  return pts;
}

function showDesktop(): void {
  pairScreen.classList.add('hidden');
  desktopScreen.classList.remove('hidden');
}

function showPairing(): void {
  client.disconnect();
  releaseAllStickyModifiers();
  viewport = { ...DEFAULT_VIEWPORT };
  activePinch = null;
  renderViewport();
  desktopScreen.classList.add('hidden');
  pairScreen.classList.remove('hidden');
  statsText.textContent = '';
}

function releaseAllStickyModifiers(): void {
  for (const btn of modButtons) {
    const key = btn.dataset.key;
    if (key && stickyState.get(key)) {
      stickyState.set(key, false);
      btn.classList.remove('active');
      client.sendInput({ type: 'key', key, down: false });
    }
  }
}

async function startPairing(pin: string): Promise<void> {
  pairError.textContent = '';
  pairBtn.disabled = true;
  try {
    const token = await pairWithPin(pin.trim());
    showDesktop();
    await client.connect(token, remoteVideo);
  } catch (err) {
    pairError.textContent = err instanceof Error ? err.message : 'Pairing failed';
  } finally {
    pairBtn.disabled = false;
  }
}

pairForm.addEventListener('submit', (e) => {
  e.preventDefault();
  void startPairing(pinInput.value);
});

disconnectBtn.addEventListener('click', () => {
  controlsSheet.classList.add('hidden');
  keyboardBar.classList.add('hidden');
  showPairing();
});

menuBtn.addEventListener('click', () => {
  controlsSheet.classList.toggle('hidden');
});

zoomResetBtn.addEventListener('click', () => {
  viewport = { ...DEFAULT_VIEWPORT };
  renderViewport();
});

function toggleInputMode(): void {
  const next = gestures.getMode() === 'trackpad' ? 'touch' : 'trackpad';
  gestures.setMode(next);
  modeLabel.textContent = next === 'trackpad' ? 'Trackpad' : 'Touch';
  modePillBtn.textContent = next === 'trackpad' ? 'TP' : 'Touch';
  modePillBtn.classList.toggle('active', next === 'touch');
  controlsSheet.classList.add('hidden');
}

modeBtn.addEventListener('click', toggleInputMode);
modePillBtn.addEventListener('click', toggleInputMode);

helpBtn.addEventListener('click', () => {
  controlsSheet.classList.add('hidden');
  helpModal.classList.remove('hidden');
});

helpCloseBtn.addEventListener('click', () => {
  helpModal.classList.add('hidden');
});

helpModal.addEventListener('click', (e) => {
  if (e.target === helpModal) {
    helpModal.classList.add('hidden');
  }
});

rotateBtn.addEventListener('click', () => {
  rotated = !rotated;
  gestures.setRotated(rotated);
  viewport = { ...DEFAULT_VIEWPORT };
  rotateLabel.textContent = rotated ? 'On' : 'Off';
  controlsSheet.classList.add('hidden');
  renderViewport();
});

window.addEventListener('resize', () => {
  if (rotated) renderViewport();
});

fullscreenBtn.addEventListener('click', () => {
  const orientation = screen.orientation as ScreenOrientation & {
    lock?: (o: string) => Promise<void>;
    unlock?: () => void;
  };
  if (document.fullscreenElement) {
    orientation?.unlock?.();
    void document.exitFullscreen().catch(() => {});
  } else {
    void document.documentElement
      .requestFullscreen?.()
      .then(() => orientation?.lock?.('landscape').catch(() => {}))
      .catch(() => {});
  }
});

function videoTargetRect(): Rect {
  return getContainRect(
    remoteVideo.getBoundingClientRect(),
    remoteVideo.videoWidth,
    remoteVideo.videoHeight,
    rotated,
  );
}

// One-handed right-edge scroll strip (works at any zoom level)
let scrollStripLastY: number | null = null;
scrollStrip.addEventListener(
  'touchstart',
  (e) => {
    e.preventDefault();
    e.stopPropagation();
    const t = e.touches.item(0);
    if (!t) return;
    scrollStripLastY = t.clientY;
    scrollStrip.classList.add('active');
  },
  { passive: false },
);

scrollStrip.addEventListener(
  'touchmove',
  (e) => {
    e.preventDefault();
    e.stopPropagation();
    const t = e.touches.item(0);
    if (!t || scrollStripLastY === null) return;
    const dy = (t.clientY - scrollStripLastY) * 1.5;
    scrollStripLastY = t.clientY;
    if (dy !== 0) {
      client.sendInput({ type: 'scroll', x: 0, y: 0, deltaY: dy, useCursor: true });
    }
  },
  { passive: false },
);

const endScrollStrip = (e: TouchEvent): void => {
  e.preventDefault();
  e.stopPropagation();
  scrollStripLastY = null;
  scrollStrip.classList.remove('active');
};
scrollStrip.addEventListener('touchend', endScrollStrip, { passive: false });
scrollStrip.addEventListener('touchcancel', endScrollStrip, { passive: false });

// Touch gesture + pinch-zoom + long-press wiring
videoStage.addEventListener(
  'touchstart',
  (e) => {
    e.preventDefault();
    controlsSheet.classList.add('hidden');
    const pts = toTouchPoints(e.touches);
    clearLongPress();
    longPressTriggered = false;

    if (pts.length === 1) {
      touchDownPos = { x: pts[0].clientX, y: pts[0].clientY };
      longPressTimer = setTimeout(() => {
        longPressTriggered = true;
        gestures.onTouchCancel();
        if (gestures.getMode() === 'trackpad') {
          client.sendInput({ type: 'click', x: 0, y: 0, button: 'right', useCursor: true });
        } else {
          const rect = videoTargetRect();
          const rx = rect.width > 0 ? Math.min(1, Math.max(0, (pts[0].clientX - rect.left) / rect.width)) : 0;
          const ry = rect.height > 0 ? Math.min(1, Math.max(0, (pts[0].clientY - rect.top) / rect.height)) : 0;
          client.sendInput({
            type: 'click',
            x: rotated ? ry : rx,
            y: rotated ? 1 - rx : ry,
            button: 'right',
          });
        }
        spawnRipple(pts[0].clientX, pts[0].clientY, 'right');
      }, 380);
    } else {
      touchDownPos = null;
    }

    if (pts.length === 2) {
      activePinch = pinchMetrics(pts[0], pts[1]);
      pinchTransformed = false;
    } else {
      activePinch = null;
    }
    const events = gestures.onTouchStart(pts, videoTargetRect(), e.timeStamp);
    for (const ev of events) client.sendInput(ev);
  },
  { passive: false },
);

videoStage.addEventListener(
  'touchmove',
  (e) => {
    e.preventDefault();
    if (longPressTriggered) return;
    const pts = toTouchPoints(e.touches);
    if (touchDownPos && pts.length === 1) {
      if (Math.hypot(pts[0].clientX - touchDownPos.x, pts[0].clientY - touchDownPos.y) > 8) {
        clearLongPress();
      }
    } else {
      clearLongPress();
    }

    if (pts.length === 2 && activePinch) {
      const next = pinchMetrics(pts[0], pts[1]);
      const distDelta = Math.abs(next.distance - activePinch.distance);
      if (viewport.scale > 1.01 || distDelta > 6 || pinchTransformed) {
        viewport = applyPinchTransform(
          viewport,
          activePinch.distance,
          next.distance,
          activePinch.midX,
          activePinch.midY,
          next.midX,
          next.midY,
          videoStage.getBoundingClientRect(),
        );
        activePinch = next;
        pinchTransformed = true;
        renderViewport();
        return;
      }
    }
    const events = gestures.onTouchMove(pts, videoTargetRect());
    for (const ev of events) client.sendInput(ev);
  },
  { passive: false },
);

videoStage.addEventListener(
  'touchend',
  (e) => {
    e.preventDefault();
    clearLongPress();
    const pts = toTouchPoints(e.touches);
    if (pts.length < 2) {
      activePinch = null;
    }
    if (longPressTriggered) {
      if (pts.length === 0) longPressTriggered = false;
      return;
    }
    if (pinchTransformed && pts.length === 0) {
      pinchTransformed = false;
      gestures.onTouchCancel();
      return;
    }
    const events = gestures.onTouchEnd(pts, videoTargetRect(), e.timeStamp);
    for (const ev of events) {
      client.sendInput(ev);
      if (ev.type === 'click' && touchDownPos) {
        spawnRipple(touchDownPos.x, touchDownPos.y, ev.button === 'right' ? 'right' : 'left');
      }
    }
    if (pts.length === 0) touchDownPos = null;
  },
  { passive: false },
);

videoStage.addEventListener('touchcancel', () => {
  clearLongPress();
  longPressTriggered = false;
  touchDownPos = null;
  activePinch = null;
  pinchTransformed = false;
  gestures.onTouchCancel();
});

// Soft keyboard + contextual shortcut bar
keyboardBtn.addEventListener('click', () => {
  controlsSheet.classList.add('hidden');
  const open = keyboardBar.classList.toggle('hidden');
  keyboardBtn.classList.toggle('active', !open);
  if (!open) {
    keyboardProxy.focus();
  } else {
    keyboardProxy.blur();
  }
});

keyboardDoneBtn.addEventListener('click', () => {
  keyboardBar.classList.add('hidden');
  keyboardBtn.classList.remove('active');
  keyboardProxy.blur();
});

const specialKeys = new Set([
  'Enter',
  'Backspace',
  'Tab',
  'Escape',
  'ArrowUp',
  'ArrowDown',
  'ArrowLeft',
  'ArrowRight',
]);

keyboardProxy.addEventListener('keydown', (e) => {
  if (!specialKeys.has(e.key)) return;
  e.preventDefault();
  client.sendInput({ type: 'key', key: e.key, down: true });
});

keyboardProxy.addEventListener('keyup', (e) => {
  if (!specialKeys.has(e.key)) return;
  e.preventDefault();
  client.sendInput({ type: 'key', key: e.key, down: false });
});

// Handle text input via input event so Android/iOS virtual keyboards never double-type
keyboardProxy.addEventListener('input', () => {
  const val = keyboardProxy.value;
  if (!val) return;
  for (const ch of val) {
    client.sendInput({ type: 'key', key: ch, down: true });
    client.sendInput({ type: 'key', key: ch, down: false });
  }
  keyboardProxy.value = '';
});

// Modifier bar
for (const btn of modButtons) {
  btn.addEventListener('click', () => {
    const key = btn.dataset.key;
    if (!key) return;

    if (btn.dataset.sticky === 'true') {
      const next = !stickyState.get(key);
      stickyState.set(key, next);
      btn.classList.toggle('active', next);
      client.sendInput({ type: 'key', key, down: next });
    } else {
      client.sendInput({ type: 'key', key, down: true });
      client.sendInput({ type: 'key', key, down: false });
    }
  });
}

// Auto-fill PIN if present in QR URL query string (?pin=123456)
const params = new URLSearchParams(window.location.search);
const urlPin = params.get('pin');
if (urlPin) {
  pinInput.value = urlPin;
}
