import { FileTransferClient, type FileEntry } from './files';
import { GestureRecognizer, getContainRect, type Rect, type TouchPoint } from './gestures';
import { initHostDashboard, isHostRoute } from './host';
import { BeamDeskClient, pairWithPin } from './rtc';
import {
  applyPinchTransform,
  DEFAULT_VIEWPORT,
  pinchMetrics,
  type ViewportState,
} from './zoom';

function initMobileClient(): void {
  const pairScreen = document.getElementById('pair-screen') as HTMLElement;
  const desktopScreen = document.getElementById('desktop-screen') as HTMLElement;
  const pairForm = document.getElementById('pair-form') as HTMLFormElement;
  const pinInput = document.getElementById('pin-input') as HTMLInputElement;
  const pairBtn = document.getElementById('pair-btn') as HTMLButtonElement;
  const pairError = document.getElementById('pair-error') as HTMLElement;
  const troubleCard = document.getElementById('trouble-card') as HTMLDetailsElement | null;

  const remoteVideo = document.getElementById('remote-video') as HTMLVideoElement;
  const videoStage = remoteVideo.parentElement as HTMLElement;
  const scrollStrip = document.getElementById('scroll-strip') as HTMLElement;
  const stageErrorOverlay = document.getElementById('stage-error-overlay') as HTMLElement;
  const stageErrorBadge = document.getElementById('stage-error-badge') as HTMLElement;
  const stageErrorTitle = document.getElementById('stage-error-title') as HTMLElement;
  const stageErrorDesc = document.getElementById('stage-error-desc') as HTMLElement;
  const stageErrorBackBtn = document.getElementById('stage-error-back-btn') as HTMLButtonElement;
  const stageErrorDismissBtn = document.getElementById(
    'stage-error-dismiss-btn',
  ) as HTMLButtonElement;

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
  const filesBtn = document.getElementById('files-btn') as HTMLButtonElement;
  const filesModal = document.getElementById('files-modal') as HTMLElement;
  const filesCloseBtn = document.getElementById('files-close-btn') as HTMLButtonElement;
  const sendFileBtn = document.getElementById('send-file-btn') as HTMLButtonElement;
  const refreshFilesBtn = document.getElementById('refresh-files-btn') as HTMLButtonElement;
  const filePicker = document.getElementById('file-picker') as HTMLInputElement;
  const fileStatus = document.getElementById('file-status') as HTMLElement;
  const fileListEl = document.getElementById('file-list') as HTMLElement;
  const modeBtn = document.getElementById('mode-btn') as HTMLButtonElement;
  const modeLabel = document.getElementById('mode-label') as HTMLElement;
  const rotateBtn = document.getElementById('rotate-btn') as HTMLButtonElement;
  const rotateLabel = document.getElementById('rotate-label') as HTMLElement;
  const keyboardBtn = document.getElementById('keyboard-btn') as HTMLButtonElement;
  const keyboardBar = document.getElementById('keyboard-bar') as HTMLElement;
  const keyboardDoneBtn = document.getElementById('keyboard-done-btn') as HTMLButtonElement;
  const fullscreenBtn = document.getElementById('fullscreen-btn') as HTMLButtonElement;
  const hideUiBtn = document.getElementById('hide-ui-btn') as HTMLButtonElement;
  const showUiBtn = document.getElementById('show-ui-btn') as HTMLButtonElement;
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

  function hideStageErrorOverlay(): void {
    stageErrorOverlay.classList.add('hidden');
  }

  function showStageErrorOverlay(detail?: string, code?: string): void {
    if (code === 'capture_failed') {
      stageErrorBadge.textContent = 'Host Screen Capture';
      stageErrorTitle.textContent = 'Desktop screen capture could not start';
      stageErrorDesc.textContent =
        detail ??
        'Open the BeamDesk Setup page (/host) on your computer to check FFmpeg and Screen Recording permissions (macOS may ask you to quit and reopen BeamDesk).';
    } else if (code === 'invalid_pin' || code === 'locked_out') {
      stageErrorBadge.textContent = 'Pairing Required';
      stageErrorTitle.textContent = 'PIN verification failed';
      stageErrorDesc.textContent =
        detail ?? 'Check the 6-digit PIN shown on your computer and reconnect.';
    } else {
      stageErrorBadge.textContent = 'Connection Issue';
      stageErrorTitle.textContent = 'Unable to stream desktop';
      stageErrorDesc.textContent =
        detail ??
        'The connection to your computer was interrupted. Make sure BeamDesk is running and both devices are on the same Wi-Fi network.';
    }
    stageErrorOverlay.classList.remove('hidden');
  }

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

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function renderFileList(entries: FileEntry[]): void {
    fileListEl.replaceChildren();
    if (entries.length === 0) {
      const emptyEl = document.createElement('div');
      emptyEl.style.color = 'var(--muted)';
      emptyEl.style.fontSize = '0.8rem';
      emptyEl.textContent =
        'No files in your computer’s Shared Files Folder yet (~/Downloads/BeamDesk by default). Tap "Send to Desktop" above to upload from your phone.';
      fileListEl.appendChild(emptyEl);
      return;
    }
    for (const entry of entries) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'file-item';
      const nameSpan = document.createElement('span');
      nameSpan.textContent = entry.name;
      const sizeSpan = document.createElement('span');
      sizeSpan.textContent = formatBytes(entry.size);
      btn.append(nameSpan, sizeSpan);
      btn.addEventListener('click', () => {
        fileTransfer.requestDownload(entry.name);
      });
      fileListEl.appendChild(btn);
    }
  }

  const fileTransfer = new FileTransferClient({
    onFileList: renderFileList,
    onProgress: (label, ratio) => {
      fileStatus.textContent = `${label} (${Math.round(ratio * 100)}%)`;
    },
    onComplete: (msg) => {
      fileStatus.textContent = msg;
    },
    onError: (err) => {
      fileStatus.textContent = `Error: ${err}`;
    },
  });

  const client = new BeamDeskClient({
    onStateChange: (state, detail, code) => {
      statusDot.className = 'dot';
      if (state === 'connected') {
        statusDot.classList.add('connected');
        statusText.textContent = 'Connected';
        statsText.textContent = 'Connected';
        hideStageErrorOverlay();
      } else if (state === 'connecting') {
        statusText.textContent = 'Connecting';
        statsText.textContent = 'Connecting';
        hideStageErrorOverlay();
      } else if (state === 'error') {
        statusDot.classList.add('error');
        statusText.textContent = detail ?? 'Connection Issue';
        statsText.textContent = code === 'capture_failed' ? 'Capture Issue' : 'Connection Issue';
        showStageErrorOverlay(detail, code);
      } else {
        statusText.textContent = 'Disconnected';
        statsText.textContent = 'Disconnected';
      }
    },
    onStats: ({ rttMs, fps }) => {
      const parts: string[] = [];
      if (fps !== null) parts.push(`${fps} fps`);
      if (rttMs !== null) parts.push(`${rttMs} ms`);
      if (parts.length > 0) {
        statsText.textContent = parts.join(' · ');
      }
    },
    onFileChannel: (dc) => {
      fileTransfer.attach(dc);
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
    hideStageErrorOverlay();
    pairScreen.classList.add('hidden');
    desktopScreen.classList.remove('hidden');
  }

  function showPairing(): void {
    client.disconnect();
    hideStageErrorOverlay();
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

  const params = new URLSearchParams(window.location.search);
  const relayRoom = params.get('room')?.trim() ?? '';

  async function startPairing(pin: string): Promise<void> {
    pairError.textContent = '';
    pairBtn.disabled = true;
    try {
      if (relayRoom) {
        showDesktop();
        await client.connectRelay(relayRoom, pin.trim(), remoteVideo);
      } else {
        const token = await pairWithPin(pin.trim());
        showDesktop();
        await client.connect(token, remoteVideo);
      }
    } catch (err) {
      if (!desktopScreen.classList.contains('hidden')) {
        showPairing();
      }
      pairError.textContent = err instanceof Error ? err.message : 'Pairing failed';
      if (
        troubleCard &&
        err &&
        typeof err === 'object' &&
        'code' in err &&
        (err as { code?: string }).code === 'network_unreachable'
      ) {
        troubleCard.open = true;
      }
    } finally {
      pairBtn.disabled = false;
    }
  }

  pairForm.addEventListener('submit', (e) => {
    e.preventDefault();
    void startPairing(pinInput.value);
  });

  stageErrorBackBtn.addEventListener('click', () => {
    controlsSheet.classList.add('hidden');
    keyboardBar.classList.add('hidden');
    desktopScreen.classList.remove('ui-hidden');
    showPairing();
  });

  stageErrorDismissBtn.addEventListener('click', () => {
    hideStageErrorOverlay();
  });

  disconnectBtn.addEventListener('click', () => {
    controlsSheet.classList.add('hidden');
    keyboardBar.classList.add('hidden');
    desktopScreen.classList.remove('ui-hidden');
    showPairing();
  });

  hideUiBtn.addEventListener('click', () => {
    controlsSheet.classList.add('hidden');
    desktopScreen.classList.add('ui-hidden');
  });

  showUiBtn.addEventListener('click', () => {
    desktopScreen.classList.remove('ui-hidden');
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
    modePillBtn.title =
      next === 'trackpad'
        ? 'Trackpad Mode — slide to move cursor (tap to switch to Touch)'
        : 'Touch Mode — tap directly on screen (tap to switch to Trackpad)';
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

  filesBtn.addEventListener('click', () => {
    controlsSheet.classList.add('hidden');
    fileStatus.textContent = '';
    filesModal.classList.remove('hidden');
    fileTransfer.requestList();
  });

  filesCloseBtn.addEventListener('click', () => {
    filesModal.classList.add('hidden');
  });

  filesModal.addEventListener('click', (e) => {
    if (e.target === filesModal) {
      filesModal.classList.add('hidden');
    }
  });

  refreshFilesBtn.addEventListener('click', () => {
    fileTransfer.requestList();
  });

  sendFileBtn.addEventListener('click', () => {
    filePicker.click();
  });

  filePicker.addEventListener('change', async () => {
    const selected = Array.from(filePicker.files ?? []);
    filePicker.value = '';
    for (const f of selected) {
      try {
        await fileTransfer.uploadFile(f);
      } catch (err) {
        fileStatus.textContent =
          err instanceof Error ? err.message : 'Could not send file. Please try again.';
      }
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

  function isStageOverlayEvent(target: EventTarget | null): boolean {
    return target instanceof Element && Boolean(target.closest('#stage-error-overlay'));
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
      if (isStageOverlayEvent(e.target)) return;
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
            const rx =
              rect.width > 0
                ? Math.min(1, Math.max(0, (pts[0].clientX - rect.left) / rect.width))
                : 0;
            const ry =
              rect.height > 0
                ? Math.min(1, Math.max(0, (pts[0].clientY - rect.top) / rect.height))
                : 0;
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
      if (isStageOverlayEvent(e.target)) return;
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
      if (isStageOverlayEvent(e.target)) return;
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
  const urlPin = params.get('pin');
  if (urlPin) {
    pinInput.value = urlPin;
  }
}

if (isHostRoute(window.location.pathname)) {
  void initHostDashboard();
} else {
  initMobileClient();
}
