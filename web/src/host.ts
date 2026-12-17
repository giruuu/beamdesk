export type PermissionStatus = 'granted' | 'missing' | 'not_applicable';

export interface CandidateIP {
  ip: string;
  iface: string;
  preferred: boolean;
}

export interface PreflightStatus {
  os: string;
  ffmpegFound: boolean;
  ffmpegPath: string;
  installHint: string;
  screenRecording: PermissionStatus;
  accessibility: PermissionStatus;
}

export interface HostConfigView {
  port: number;
  fps: number;
  tls: boolean;
  shareDir: string;
  preferredIP: string;
  autoOpenBrowser: boolean;
  firstRunCompleted: boolean;
  relayURL: string;
  relaySecretSet: boolean;
  stunURL: string;
  turnURL: string;
  turnUser: string;
  turnPassSet: boolean;
}

export interface HostStatus {
  firstRun: boolean;
  pin: string;
  lockedOut: boolean;
  remainingAttempts: number;
  port: number;
  scheme: string;
  selectedIP: string;
  candidateIPs: CandidateIP[];
  pairURL: string;
  relayPairURL: string;
  shareDir: string;
  configPath: string;
  restartRequired: boolean;
  preflight: PreflightStatus;
  config: HostConfigView;
}

export interface HostConfigPatch {
  port?: number;
  fps?: number;
  tls?: boolean;
  shareDir?: string;
  preferredIP?: string;
  autoOpenBrowser?: boolean;
  firstRunCompleted?: boolean;
  relayURL?: string;
  relaySecret?: string;
  clearRelaySecret?: boolean;
  stunURL?: string;
  turnURL?: string;
  turnUser?: string;
  turnPass?: string;
  clearTurnPass?: boolean;
}

export interface HostConfigResponse {
  ok: boolean;
  restartRequired: boolean;
  status: HostStatus;
}

export type PermissionTarget = 'accessibility' | 'screen_recording';

export interface HostPermissionsResponse {
  ok: boolean;
  preflight: PreflightStatus;
}

export interface HostResetPinResponse {
  ok: boolean;
  pin: string;
  pairURL: string;
  relayPairURL: string;
  status: HostStatus;
}

export type WizardStepKey = 'ffmpeg' | 'permissions' | 'pair';

export interface WizardReadiness {
  wizardProminent: boolean;
  ffmpegReady: boolean;
  showMacPermissions: boolean;
  screenRecordingReady: boolean;
  accessibilityReady: boolean;
  permissionsReady: boolean;
  readyToPair: boolean;
  activeStep: WizardStepKey;
  totalSteps: number;
  stepNumbers: {
    ffmpeg: number;
    permissions: number | null;
    pair: number;
  };
}

export interface HostSettingsFormInput {
  port: string | number;
  fps: string | number;
  tls: boolean;
  shareDir: string;
  autoOpenBrowser: boolean;
  relayURL: string;
  relaySecret: string;
  clearRelaySecret: boolean;
  stunURL: string;
  turnURL: string;
  turnUser: string;
  turnPass: string;
  clearTurnPass: boolean;
}

const KNOWN_CLI_PREFIX =
  /^(brew|winget|scoop|choco|sudo|apt|apt-get|dnf|yum|pacman|zypper|apk|nix-env|nix|port)\b/i;

export function isHostRoute(pathname: string): boolean {
  return pathname === '/host' || pathname.startsWith('/host/');
}

export function evaluateWizardReadiness(status: HostStatus): WizardReadiness {
  const showMacPermissions = status.preflight.os === 'darwin';
  const ffmpegReady = Boolean(status.preflight.ffmpegFound);
  const screenRecordingReady =
    !showMacPermissions || status.preflight.screenRecording !== 'missing';
  const accessibilityReady =
    !showMacPermissions || status.preflight.accessibility !== 'missing';
  const permissionsReady = screenRecordingReady && accessibilityReady;
  const readyToPair = ffmpegReady && permissionsReady;
  const wizardProminent = Boolean(status.firstRun || !ffmpegReady || !permissionsReady);

  let activeStep: WizardStepKey = 'pair';
  if (!ffmpegReady) {
    activeStep = 'ffmpeg';
  } else if (!permissionsReady) {
    activeStep = 'permissions';
  }

  return {
    wizardProminent,
    ffmpegReady,
    showMacPermissions,
    screenRecordingReady,
    accessibilityReady,
    permissionsReady,
    readyToPair,
    activeStep,
    totalSteps: showMacPermissions ? 3 : 2,
    stepNumbers: {
      ffmpeg: 1,
      permissions: showMacPermissions ? 2 : null,
      pair: showMacPermissions ? 3 : 2,
    },
  };
}

export function extractInstallCommand(installHint: string): string {
  const trimmed = installHint.trim();
  if (!trimmed) return '';
  const colonIdx = trimmed.lastIndexOf(':');
  if (colonIdx !== -1 && colonIdx < trimmed.length - 1) {
    const candidate = trimmed.slice(colonIdx + 1).trim();
    if (KNOWN_CLI_PREFIX.test(candidate)) {
      return candidate;
    }
  }
  return trimmed;
}

export function buildQrImageUrl(selectedIP: string, cacheBust: number, baseUrl = ''): string {
  const base = baseUrl.replace(/\/$/, '');
  const params = new URLSearchParams();
  const ip = selectedIP.trim();
  if (ip) {
    params.set('ip', ip);
  }
  params.set('t', String(cacheBust));
  return `${base}/api/host/qr.png?${params.toString()}`;
}

function parseWholeNumber(value: string | number): number | null {
  if (typeof value === 'number') {
    return Number.isInteger(value) ? value : null;
  }
  const trimmed = value.trim();
  if (!/^\d+$/.test(trimmed)) {
    return null;
  }
  const parsed = Number(trimmed);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

export function buildHostConfigPatch(
  form: HostSettingsFormInput,
  baseline?: HostConfigView,
): HostConfigPatch {
  const portNum = parseWholeNumber(form.port);
  if (portNum === null || portNum < 1024 || portNum > 65535) {
    throw new Error('Port must be a whole number between 1024 and 65535.');
  }

  const fpsNum = parseWholeNumber(form.fps);
  if (fpsNum === null || fpsNum < 1 || fpsNum > 120) {
    throw new Error('Video smoothness (FPS) must be a whole number between 1 and 120.');
  }

  const shareDir = form.shareDir.trim();
  if (!shareDir) {
    throw new Error('Shared Files Folder cannot be empty.');
  }

  const normalized = {
    port: portNum,
    fps: fpsNum,
    tls: Boolean(form.tls),
    shareDir,
    autoOpenBrowser: Boolean(form.autoOpenBrowser),
    relayURL: form.relayURL.trim(),
    stunURL: form.stunURL.trim(),
    turnURL: form.turnURL.trim(),
    turnUser: form.turnUser.trim(),
  };

  const patch: HostConfigPatch = baseline
    ? {}
    : {
        ...normalized,
      };

  if (baseline) {
    if (normalized.port !== baseline.port) patch.port = normalized.port;
    if (normalized.fps !== baseline.fps) patch.fps = normalized.fps;
    if (normalized.tls !== baseline.tls) patch.tls = normalized.tls;
    if (normalized.shareDir !== baseline.shareDir) patch.shareDir = normalized.shareDir;
    if (normalized.autoOpenBrowser !== baseline.autoOpenBrowser) {
      patch.autoOpenBrowser = normalized.autoOpenBrowser;
    }
    if (normalized.relayURL !== baseline.relayURL) patch.relayURL = normalized.relayURL;
    if (normalized.stunURL !== baseline.stunURL) patch.stunURL = normalized.stunURL;
    if (normalized.turnURL !== baseline.turnURL) patch.turnURL = normalized.turnURL;
    if (normalized.turnUser !== baseline.turnUser) patch.turnUser = normalized.turnUser;
  }

  const nextRelaySecret = form.relaySecret.trim();
  if (nextRelaySecret.length > 0) {
    patch.relaySecret = nextRelaySecret;
  } else if (form.clearRelaySecret) {
    patch.clearRelaySecret = true;
  }

  const nextTurnPass = form.turnPass.trim();
  if (nextTurnPass.length > 0) {
    patch.turnPass = nextTurnPass;
  } else if (form.clearTurnPass) {
    patch.clearTurnPass = true;
  }

  return patch;
}

export function formatHostApiError(
  err: unknown,
  fallback = 'Unable to complete host request.',
): string {
  if (err instanceof TypeError) {
    return 'Cannot reach the local BeamDesk service. Make sure BeamDesk is still running on this computer.';
  }
  if (err instanceof Error && err.message.trim().length > 0) {
    return err.message;
  }
  return fallback;
}

async function parseHostJson<T>(res: Response, fallbackMessage: string): Promise<T> {
  if (!res.ok) {
    let message = `${fallbackMessage} (${res.status})`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) {
        message = body.error;
      }
    } catch {
      // Keep HTTP status fallback
    }
    throw new Error(message);
  }
  return (await res.json()) as T;
}

export async function fetchHostStatus(baseUrl = ''): Promise<HostStatus> {
  const url = `${baseUrl.replace(/\/$/, '')}/api/host/status`;
  const res = await fetch(url, { headers: { Accept: 'application/json' } });
  return parseHostJson<HostStatus>(res, 'Failed to load BeamDesk status');
}

export async function updateHostConfig(
  patch: HostConfigPatch,
  baseUrl = '',
): Promise<HostConfigResponse> {
  const url = `${baseUrl.replace(/\/$/, '')}/api/host/config`;
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(patch),
  });
  return parseHostJson<HostConfigResponse>(res, 'Failed to save settings');
}

export async function requestHostPermission(
  target: PermissionTarget,
  baseUrl = '',
): Promise<HostPermissionsResponse> {
  const url = `${baseUrl.replace(/\/$/, '')}/api/host/permissions`;
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ target }),
  });
  return parseHostJson<HostPermissionsResponse>(res, 'Failed to trigger permission prompt');
}

export async function resetHostPin(baseUrl = ''): Promise<HostResetPinResponse> {
  const url = `${baseUrl.replace(/\/$/, '')}/api/host/reset-pin`;
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({}),
  });
  return parseHostJson<HostResetPinResponse>(res, 'Failed to generate new PIN');
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false;
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback to temporary textarea below
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', 'true');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const copied = document.execCommand('copy');
    area.remove();
    return copied;
  } catch {
    return false;
  }
}

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function createPermissionBadge(state: PermissionStatus): HTMLElement {
  if (state === 'granted') {
    return el('span', 'host-badge ok', '✓ Granted');
  }
  if (state === 'missing') {
    return el('span', 'host-badge warn', 'Permission Needed');
  }
  return el('span', 'host-badge muted', 'Not Required');
}

interface SettingsFormRefs {
  form: HTMLFormElement;
  fpsSelect: HTMLSelectElement;
  shareDirInput: HTMLInputElement;
  portInput: HTMLInputElement;
  autoOpenCheckbox: HTMLInputElement;
  tlsCheckbox: HTMLInputElement;
  advancedDetails: HTMLDetailsElement;
  relayUrlInput: HTMLInputElement;
  relaySecretInput: HTMLInputElement;
  relaySecretBadge: HTMLElement;
  clearRelaySecretWrap: HTMLElement;
  clearRelaySecretCheckbox: HTMLInputElement;
  stunUrlInput: HTMLInputElement;
  turnUrlInput: HTMLInputElement;
  turnUserInput: HTMLInputElement;
  turnPassInput: HTMLInputElement;
  turnPassBadge: HTMLElement;
  clearTurnPassWrap: HTMLElement;
  clearTurnPassCheckbox: HTMLInputElement;
  saveBtn: HTMLButtonElement;
  feedbackEl: HTMLElement;
  configPathEl: HTMLElement;
}

export async function initHostDashboard(): Promise<void> {
  document.documentElement.classList.add('host-mode');
  document.body.classList.add('host-mode');
  document.title = 'BeamDesk — Host Control Center';

  const pairScreen = document.getElementById('pair-screen');
  const desktopScreen = document.getElementById('desktop-screen');
  const hostScreen = document.getElementById('host-screen');

  pairScreen?.classList.add('hidden');
  desktopScreen?.classList.add('hidden');
  if (!hostScreen) return;
  hostScreen.classList.remove('hidden');

  let currentStatus: HostStatus | null = null;
  let qrCacheBust = Date.now();
  let forceShowChecklist = false;
  let topNotice: { kind: 'info' | 'ok' | 'error'; text: string } | null = null;
  let busyAction = false;

  const shell = el('div', 'host-shell');

  // Header
  const header = el('header', 'host-header');
  const titleGroup = el('div', 'host-title-group');
  const titleRow = el('div', 'host-title-row');
  const brandTitle = el('h1', 'host-title', 'BeamDesk');
  const pillBadge = el('span', 'host-badge muted', 'Loading...');
  titleRow.append(brandTitle, pillBadge);
  const subtitle = el(
    'p',
    'host-subtitle',
    'Control your computer from your phone — no terminal or app store required.',
  );
  titleGroup.append(titleRow, subtitle);

  const headerActions = el('div', 'host-header-actions');
  const refreshBtn = el('button', 'host-btn ghost', 'Refresh Status');
  refreshBtn.type = 'button';
  headerActions.appendChild(refreshBtn);
  header.append(titleGroup, headerActions);

  // Persistent banners container (restart required + action errors/notices)
  const bannersWrap = el('div', 'host-banners');

  // Dynamic wizard / pairing area
  const dynamicArea = el('div', 'host-main-stack');

  // Settings Panel (persistent form so background status checks don't wipe unsaved edits)
  const settingsRefs = buildSettingsCard();
  settingsRefs.form.classList.add('hidden');

  shell.append(header, bannersWrap, dynamicArea, settingsRefs.form);
  hostScreen.replaceChildren(shell);

  function syncSettingsFormFromStatus(status: HostStatus): void {
    const cfg = status.config;
    settingsRefs.form.classList.remove('hidden');

    // Preserve custom FPS option if user has a non-30/60 value in config.json
    const fpsStr = String(cfg.fps);
    const hasOption = Array.from(settingsRefs.fpsSelect.options).some((o) => o.value === fpsStr);
    if (!hasOption) {
      const customOpt = document.createElement('option');
      customOpt.value = fpsStr;
      customOpt.textContent = `${cfg.fps} FPS (Custom)`;
      settingsRefs.fpsSelect.appendChild(customOpt);
    }
    settingsRefs.fpsSelect.value = fpsStr;

    settingsRefs.shareDirInput.value = cfg.shareDir;
    settingsRefs.portInput.value = String(cfg.port);
    settingsRefs.autoOpenCheckbox.checked = cfg.autoOpenBrowser;
    settingsRefs.tlsCheckbox.checked = cfg.tls;

    settingsRefs.relayUrlInput.value = cfg.relayURL;
    settingsRefs.stunUrlInput.value = cfg.stunURL;
    settingsRefs.turnUrlInput.value = cfg.turnURL;
    settingsRefs.turnUserInput.value = cfg.turnUser;

    syncSecretFieldUI(
      cfg.relaySecretSet,
      settingsRefs.relaySecretInput,
      settingsRefs.relaySecretBadge,
      settingsRefs.clearRelaySecretWrap,
      settingsRefs.clearRelaySecretCheckbox,
      'Optional shared secret for relay',
    );
    syncSecretFieldUI(
      cfg.turnPassSet,
      settingsRefs.turnPassInput,
      settingsRefs.turnPassBadge,
      settingsRefs.clearTurnPassWrap,
      settingsRefs.clearTurnPassCheckbox,
      'Optional TURN password',
    );

    if (cfg.relayURL || cfg.turnURL || cfg.relaySecretSet || cfg.turnPassSet) {
      settingsRefs.advancedDetails.open = true;
    }

    settingsRefs.configPathEl.textContent = status.configPath
      ? `Saved in ${status.configPath}`
      : '';
  }

  function syncSecretFieldUI(
    isSaved: boolean,
    input: HTMLInputElement,
    badge: HTMLElement,
    clearWrap: HTMLElement,
    clearCheckbox: HTMLInputElement,
    emptyPlaceholder: string,
  ): void {
    input.value = '';
    clearCheckbox.checked = false;
    input.placeholder = isSaved ? '(Saved)' : emptyPlaceholder;
    badge.classList.toggle('hidden', !isSaved);
    clearWrap.classList.toggle('hidden', !isSaved);
  }

  function renderBanners(): void {
    bannersWrap.replaceChildren();

    if (currentStatus?.restartRequired) {
      const restartBanner = el('div', 'host-banner warn');
      restartBanner.setAttribute('role', 'status');
      const strong = el(
        'strong',
        undefined,
        'Restart BeamDesk to apply port, HTTPS, or relay changes',
      );
      const detail = el(
        'span',
        undefined,
        'Your updated settings are saved to disk and will take effect the next time BeamDesk starts.',
      );
      restartBanner.append(strong, detail);
      bannersWrap.appendChild(restartBanner);
    }

    if (topNotice) {
      const noticeBanner = el('div', `host-banner ${topNotice.kind}`);
      noticeBanner.setAttribute('role', topNotice.kind === 'error' ? 'alert' : 'status');
      noticeBanner.textContent = topNotice.text;
      bannersWrap.appendChild(noticeBanner);
    }
  }

  function renderHeaderBadge(): void {
    if (!currentStatus) {
      pillBadge.className = 'host-badge muted';
      pillBadge.textContent = 'Offline';
      return;
    }
    const readiness = evaluateWizardReadiness(currentStatus);
    if (currentStatus.lockedOut) {
      pillBadge.className = 'host-badge danger';
      pillBadge.textContent = 'PIN Locked Out';
    } else if (!readiness.readyToPair) {
      pillBadge.className = 'host-badge warn';
      pillBadge.textContent = 'Setup Required';
    } else if (currentStatus.firstRun) {
      pillBadge.className = 'host-badge accent';
      pillBadge.textContent = 'First-Run Setup';
    } else {
      pillBadge.className = 'host-badge ok';
      pillBadge.textContent = 'Ready to Connect';
    }
  }

  function flashButtonLabel(btn: HTMLButtonElement, tempText: string, restoreText: string): void {
    btn.textContent = tempText;
    setTimeout(() => {
      btn.textContent = restoreText;
    }, 1800);
  }

  async function refreshStatus(feedbackMessage?: string): Promise<void> {
    if (busyAction) return;
    busyAction = true;
    refreshBtn.disabled = true;
    try {
      const prevNull = currentStatus === null;
      currentStatus = await fetchHostStatus();
      qrCacheBust = Date.now();
      topNotice = feedbackMessage ? { kind: 'ok', text: feedbackMessage } : null;
      if (prevNull) {
        syncSettingsFormFromStatus(currentStatus);
      } else if (currentStatus.configPath) {
        settingsRefs.configPathEl.textContent = `Saved in ${currentStatus.configPath}`;
      }
    } catch (err) {
      topNotice = { kind: 'error', text: formatHostApiError(err) };
    } finally {
      busyAction = false;
      refreshBtn.disabled = false;
      renderAll();
    }
  }

  function renderStep1Ffmpeg(status: HostStatus, readiness: WizardReadiness): HTMLElement {
    const stepCard = el(
      'section',
      `host-step-card ${readiness.ffmpegReady ? 'done' : 'active warn'}`,
    );

    const stepHead = el('div', 'host-step-head');
    const left = el('div', 'host-step-title-wrap');
    const num = el(
      'span',
      `host-step-num ${readiness.ffmpegReady ? 'ok' : 'warn'}`,
      readiness.ffmpegReady ? '✓' : String(readiness.stepNumbers.ffmpeg),
    );
    const heading = el('h3', 'host-step-title', 'Screen Capture Engine (FFmpeg)');
    left.append(num, heading);

    const badge = readiness.ffmpegReady
      ? el('span', 'host-badge ok', '✓ Installed')
      : el('span', 'host-badge warn', 'Missing');
    stepHead.append(left, badge);
    stepCard.appendChild(stepHead);

    if (readiness.ffmpegReady) {
      const okDesc = el(
        'p',
        'host-step-desc',
        'Hardware-accelerated H.264 screen encoding is ready.',
      );
      stepCard.appendChild(okDesc);
      if (status.preflight.ffmpegPath) {
        const pathBox = el('code', 'host-code-pill', status.preflight.ffmpegPath);
        stepCard.appendChild(pathBox);
      }
    } else {
      const warnBox = el('div', 'host-callout amber');
      const desc = el(
        'p',
        'host-step-desc',
        'BeamDesk uses FFmpeg to capture and stream your display at 60 FPS. Install it once, then click Check Again.',
      );
      warnBox.appendChild(desc);

      const hintText =
        status.preflight.installHint ||
        'Install FFmpeg (run Install-FFmpeg.bat on Windows or brew install ffmpeg on Mac) and click Check Again.';
      const hintLabel = el('div', 'host-hint-label', hintText);
      warnBox.appendChild(hintLabel);

      const commandToCopy = extractInstallCommand(hintText);
      const cmdRow = el('div', 'host-cmd-row');
      const cmdCode = el('code', 'host-cmd-code', commandToCopy);
      const copyCmdBtn = el('button', 'host-btn secondary', 'Copy');
      copyCmdBtn.type = 'button';
      copyCmdBtn.addEventListener('click', async () => {
        const ok = await copyTextToClipboard(commandToCopy);
        flashButtonLabel(copyCmdBtn, ok ? 'Copied!' : 'Copy Failed', 'Copy');
      });
      cmdRow.append(cmdCode, copyCmdBtn);
      warnBox.appendChild(cmdRow);

      const actions = el('div', 'host-step-actions');
      const checkBtn = el('button', 'host-btn primary', 'Check Again');
      checkBtn.type = 'button';
      checkBtn.disabled = busyAction;
      checkBtn.addEventListener('click', () => {
        checkBtn.textContent = 'Checking...';
        checkBtn.disabled = true;
        void refreshStatus();
      });
      actions.appendChild(checkBtn);
      warnBox.appendChild(actions);

      stepCard.appendChild(warnBox);
    }

    return stepCard;
  }

  function renderStep2MacPermissions(status: HostStatus, readiness: WizardReadiness): HTMLElement {
    const stepCard = el(
      'section',
      `host-step-card ${readiness.permissionsReady ? 'done' : readiness.activeStep === 'permissions' ? 'active warn' : ''}`,
    );

    const stepHead = el('div', 'host-step-head');
    const left = el('div', 'host-step-title-wrap');
    const num = el(
      'span',
      `host-step-num ${readiness.permissionsReady ? 'ok' : 'warn'}`,
      readiness.permissionsReady ? '✓' : String(readiness.stepNumbers.permissions ?? 2),
    );
    const heading = el('h3', 'host-step-title', 'Mac Permissions');
    left.append(num, heading);

    const badge = readiness.permissionsReady
      ? el('span', 'host-badge ok', '✓ All Granted')
      : el('span', 'host-badge warn', 'Action Needed');
    stepHead.append(left, badge);
    stepCard.appendChild(stepHead);

    const intro = el(
      'p',
      'host-step-desc',
      'macOS requires your approval so BeamDesk can view your display and move the cursor from your phone.',
    );
    stepCard.appendChild(intro);

    const permList = el('div', 'host-perm-list');

    permList.appendChild(
      buildPermissionRow(
        'Screen Recording',
        'Allows BeamDesk to stream your Mac screen to your phone.',
        status.preflight.screenRecording,
        'screen_recording',
      ),
    );
    permList.appendChild(
      buildPermissionRow(
        'Accessibility',
        'Allows BeamDesk to move the pointer, click, scroll, and type.',
        status.preflight.accessibility,
        'accessibility',
      ),
    );
    stepCard.appendChild(permList);

    const reopenNote = el(
      'div',
      'host-note',
      'Note: If you opened BeamDesk via BeamDesk.app or Start BeamDesk.command, grant permissions to Terminal (or BeamDesk if run directly). After enabling Screen Recording, macOS may ask you to quit and reopen before live video starts.',
    );
    stepCard.appendChild(reopenNote);

    const actions = el('div', 'host-step-actions');
    const checkBtn = el('button', 'host-btn secondary', 'Check Again');
    checkBtn.type = 'button';
    checkBtn.disabled = busyAction;
    checkBtn.addEventListener('click', () => {
      checkBtn.textContent = 'Checking...';
      checkBtn.disabled = true;
      void refreshStatus();
    });
    actions.appendChild(checkBtn);
    stepCard.appendChild(actions);

    return stepCard;
  }

  function buildPermissionRow(
    label: string,
    description: string,
    permState: PermissionStatus,
    target: PermissionTarget,
  ): HTMLElement {
    const row = el('div', 'host-perm-row');
    const info = el('div', 'host-perm-info');
    const topLine = el('div', 'host-perm-topline');
    const nameEl = el('strong', undefined, label);
    const badge = createPermissionBadge(permState);
    topLine.append(nameEl, badge);
    const descEl = el('span', 'host-perm-desc', description);
    info.append(topLine, descEl);

    const grantBtn = el(
      'button',
      permState === 'missing' ? 'host-btn primary' : 'host-btn ghost',
      'Grant Access',
    );
    grantBtn.type = 'button';
    grantBtn.disabled = busyAction;
    grantBtn.addEventListener('click', async () => {
      if (busyAction || !currentStatus) return;
      busyAction = true;
      grantBtn.disabled = true;
      grantBtn.textContent = 'Opening...';
      try {
        const res = await requestHostPermission(target);
        currentStatus = { ...currentStatus, preflight: res.preflight };
        topNotice = {
          kind: 'info',
          text:
            target === 'screen_recording'
              ? 'Check macOS System Settings → Privacy & Security → Screen Recording and enable Terminal (when launched from BeamDesk.app) or BeamDesk. Quit and reopen if macOS prompts you.'
              : 'Check macOS System Settings → Privacy & Security → Accessibility and enable Terminal (when launched from BeamDesk.app) or BeamDesk.',
        };
      } catch (err) {
        topNotice = { kind: 'error', text: formatHostApiError(err) };
      } finally {
        busyAction = false;
        renderAll();
      }
    });

    row.append(info, grantBtn);
    return row;
  }

  function renderConnectPhoneCard(
    status: HostStatus,
    readiness: WizardReadiness,
    asWizardStep: boolean,
  ): HTMLElement {
    const card = el(
      'section',
      asWizardStep
        ? `host-step-card ${readiness.activeStep === 'pair' ? 'active' : ''}`
        : 'host-card',
    );

    const head = el('div', 'host-step-head');
    const left = el('div', 'host-step-title-wrap');
    if (asWizardStep) {
      const num = el('span', 'host-step-num accent', String(readiness.stepNumbers.pair));
      left.appendChild(num);
    }
    const heading = el('h3', 'host-step-title', 'Connect Your Phone');
    left.appendChild(heading);

    const statusBadge = status.lockedOut
      ? el('span', 'host-badge danger', 'Locked Out')
      : readiness.readyToPair
        ? el('span', 'host-badge ok', 'Ready to Scan')
        : el('span', 'host-badge muted', 'Complete Steps Above First');
    head.append(left, statusBadge);
    card.appendChild(head);

    if (status.lockedOut) {
      const lockoutAlert = el(
        'div',
        'host-callout danger',
        'Pairing is temporarily locked after too many wrong PIN attempts. Click "New PIN / Unlock" below to generate a fresh PIN and re-enable connections.',
      );
      lockoutAlert.setAttribute('role', 'alert');
      card.appendChild(lockoutAlert);
    }

    const pairGrid = el('div', 'host-pair-grid');

    // Left: QR frame
    const candidates = status.candidateIPs ?? [];
    const hasNoLanWithoutRelay = !status.relayPairURL && candidates.length === 0;
    const qrCol = el('div', 'host-qr-col');
    const qrFrame = el('div', 'host-qr-frame');
    const qrImg = el('img', 'host-qr-img');
    const qrFallback = el(
      'div',
      'host-qr-fallback hidden',
      'QR image unavailable. Open the pairing link below on your phone.',
    );
    if (hasNoLanWithoutRelay) {
      qrImg.classList.add('hidden');
      qrFallback.textContent =
        'No Wi-Fi or local network address detected. Connect this computer to Wi-Fi and click Refresh to generate a phone QR code.';
      qrFallback.classList.remove('hidden');
    } else {
      const qrIP =
        status.relayPairURL || !candidates.some((c) => c.ip === status.selectedIP)
          ? ''
          : status.selectedIP;
      qrImg.alt = `BeamDesk pairing QR code for ${status.relayPairURL || status.pairURL}`;
      qrImg.src = buildQrImageUrl(qrIP, qrCacheBust);
      qrImg.addEventListener('error', () => {
        qrImg.classList.add('hidden');
        qrFallback.classList.remove('hidden');
      });
    }
    qrFrame.append(qrImg, qrFallback);
    const qrCaption = el(
      'span',
      'host-qr-caption',
      'Point your iPhone or Android camera at the QR code',
    );
    qrCol.append(qrFrame, qrCaption);

    // Right: PIN, Wi-Fi Network Selector, Link & Actions
    const detailsCol = el('div', 'host-pair-details');

    // PIN block
    const pinBlock = el('div', 'host-pin-block');
    const pinLabel = el('span', 'host-field-label', '6-Digit Pairing PIN');
    const pinValue = el('div', 'host-pin-display', status.pin || '------');
    pinBlock.append(pinLabel, pinValue);
    if (!status.lockedOut && status.remainingAttempts < 5) {
      const attemptsNote = el(
        'span',
        'host-field-help warn-text',
        `${status.remainingAttempts} attempt${status.remainingAttempts === 1 ? '' : 's'} remaining before lockout`,
      );
      pinBlock.appendChild(attemptsNote);
    }
    detailsCol.appendChild(pinBlock);

    // Wi-Fi / Network Selector
    const netField = el('div', 'host-field');
    const netLabel = el('label', 'host-field-label', 'Wi-Fi / Network Selector');
    netLabel.htmlFor = 'host-ip-select';
    const netSelect = el('select', 'host-select');
    netSelect.id = 'host-ip-select';
    netSelect.disabled = busyAction;

    if (hasNoLanWithoutRelay) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = 'No Wi-Fi / LAN address detected';
      netSelect.appendChild(opt);
    } else if (candidates.length === 0) {
      const opt = document.createElement('option');
      opt.value = status.selectedIP || '';
      opt.textContent = status.selectedIP
        ? `${status.selectedIP} (current)`
        : 'No Wi-Fi / LAN address detected';
      netSelect.appendChild(opt);
    } else {
      const hasSelected = candidates.some((c) => c.ip === status.selectedIP);
      if (status.selectedIP && !hasSelected) {
        const currentOpt = document.createElement('option');
        currentOpt.value = status.selectedIP;
        currentOpt.textContent = `${status.selectedIP} (selected)`;
        netSelect.appendChild(currentOpt);
      }
      for (const candidate of candidates) {
        const opt = document.createElement('option');
        opt.value = candidate.ip;
        opt.textContent = `${candidate.ip} — ${candidate.iface}${candidate.preferred ? ' (Preferred)' : ''}`;
        netSelect.appendChild(opt);
      }
      if (status.selectedIP) {
        netSelect.value = status.selectedIP;
      }
    }

    netSelect.addEventListener('change', async () => {
      const nextIP = netSelect.value;
      if (!nextIP || busyAction) return;
      busyAction = true;
      netSelect.disabled = true;
      try {
        const res = await updateHostConfig({ preferredIP: nextIP });
        currentStatus = res.status;
        qrCacheBust = Date.now();
        topNotice = {
          kind: 'ok',
          text: res.status.relayPairURL
            ? `Updated local Wi-Fi pairing link for ${nextIP} (QR code continues using your active Internet Relay link).`
            : `Updated pairing QR code for network address ${nextIP}.`,
        };
      } catch (err) {
        topNotice = { kind: 'error', text: formatHostApiError(err) };
      } finally {
        busyAction = false;
        renderAll();
      }
    });

    const netHelp = el(
      'span',
      'host-field-help',
      'Using a VPN, Docker, or Ethernet + Wi-Fi? Pick the Wi-Fi address on the same network as your phone.',
    );
    netField.append(netLabel, netSelect, netHelp);
    detailsCol.appendChild(netField);

    // Pairing URL display + Copy
    const urlField = el('div', 'host-field');
    const urlLabel = el('span', 'host-field-label', 'Local Wi-Fi Pairing Link');
    const urlRow = el('div', 'host-cmd-row');
    const urlCode = el(
      'code',
      'host-cmd-code',
      hasNoLanWithoutRelay
        ? 'Connect to Wi-Fi to get a local pairing link'
        : status.pairURL || 'Unavailable',
    );
    const copyLinkBtn = el('button', 'host-btn secondary', 'Copy Pairing Link');
    copyLinkBtn.type = 'button';
    copyLinkBtn.disabled = hasNoLanWithoutRelay || !status.pairURL;
    copyLinkBtn.addEventListener('click', async () => {
      const ok = await copyTextToClipboard(status.pairURL);
      flashButtonLabel(copyLinkBtn, ok ? 'Copied!' : 'Copy Failed', 'Copy Pairing Link');
    });
    urlRow.append(urlCode, copyLinkBtn);
    urlField.append(urlLabel, urlRow);
    detailsCol.appendChild(urlField);

    if (status.relayPairURL) {
      const relayField = el('div', 'host-field');
      const relayLabel = el('span', 'host-field-label', 'Internet Relay Pairing Link');
      const relayRow = el('div', 'host-cmd-row');
      const relayCode = el('code', 'host-cmd-code', status.relayPairURL);
      const copyRelayBtn = el('button', 'host-btn ghost', 'Copy Relay Link');
      copyRelayBtn.type = 'button';
      copyRelayBtn.addEventListener('click', async () => {
        const ok = await copyTextToClipboard(status.relayPairURL);
        flashButtonLabel(copyRelayBtn, ok ? 'Copied!' : 'Copy Failed', 'Copy Relay Link');
      });
      relayRow.append(relayCode, copyRelayBtn);
      relayField.append(relayLabel, relayRow);
      detailsCol.appendChild(relayField);
    }

    // Action row: New PIN / Unlock + Mark Setup Complete
    const actionRow = el('div', 'host-action-row');
    const resetPinBtn = el(
      'button',
      status.lockedOut ? 'host-btn danger-solid' : 'host-btn secondary',
      'New PIN / Unlock',
    );
    resetPinBtn.type = 'button';
    resetPinBtn.disabled = busyAction;
    resetPinBtn.addEventListener('click', async () => {
      if (busyAction) return;
      busyAction = true;
      resetPinBtn.disabled = true;
      resetPinBtn.textContent = 'Generating...';
      try {
        const res = await resetHostPin();
        currentStatus = res.status;
        qrCacheBust = Date.now();
        topNotice = {
          kind: 'ok',
          text: 'Generated a new 6-digit PIN and unlocked phone pairing.',
        };
      } catch (err) {
        topNotice = { kind: 'error', text: formatHostApiError(err) };
      } finally {
        busyAction = false;
        renderAll();
      }
    });
    actionRow.appendChild(resetPinBtn);

    if (status.firstRun || !status.config.firstRunCompleted) {
      const completeBtn = el('button', 'host-btn primary', 'Mark Setup Complete');
      completeBtn.type = 'button';
      completeBtn.disabled = busyAction;
      completeBtn.addEventListener('click', async () => {
        if (busyAction) return;
        busyAction = true;
        completeBtn.disabled = true;
        completeBtn.textContent = 'Saving...';
        try {
          const res = await updateHostConfig({ firstRunCompleted: true });
          currentStatus = res.status;
          forceShowChecklist = false;
          topNotice = {
            kind: 'ok',
            text: 'First-run setup marked complete.',
          };
        } catch (err) {
          topNotice = { kind: 'error', text: formatHostApiError(err) };
        } finally {
          busyAction = false;
          renderAll();
        }
      });
      actionRow.appendChild(completeBtn);
    }

    detailsCol.appendChild(actionRow);
    pairGrid.append(qrCol, detailsCol);
    card.appendChild(pairGrid);
    return card;
  }

  function renderDynamicArea(): void {
    dynamicArea.replaceChildren();

    if (!currentStatus) {
      const emptyCard = el('section', 'host-card');
      const title = el('h2', 'host-section-title', 'Connecting to local BeamDesk host...');
      const desc = el(
        'p',
        'host-step-desc',
        topNotice?.text ??
          'Loading setup checklist, Wi-Fi addresses, and pairing QR code from your computer.',
      );
      const retryBtn = el('button', 'host-btn primary', 'Retry Connection');
      retryBtn.type = 'button';
      retryBtn.disabled = busyAction;
      retryBtn.addEventListener('click', () => {
        void refreshStatus();
      });
      emptyCard.append(title, desc, retryBtn);
      dynamicArea.appendChild(emptyCard);
      return;
    }

    const readiness = evaluateWizardReadiness(currentStatus);
    const showFullStepper = readiness.wizardProminent || forceShowChecklist;

    if (showFullStepper) {
      const wizardContainer = el('section', 'host-card host-wizard-card');
      const wizardHeader = el('div', 'host-wizard-header');
      const wizardTitleWrap = el('div');
      const eyebrow = el(
        'div',
        'host-eyebrow',
        readiness.wizardProminent
          ? `Guided Setup · ${readiness.totalSteps} Steps`
          : 'System Setup Checklist',
      );
      const wizardTitle = el(
        'h2',
        'host-section-title',
        readiness.wizardProminent
          ? 'Get BeamDesk Ready for Your Phone'
          : 'System Preflight & Pairing Checklist',
      );
      wizardTitleWrap.append(eyebrow, wizardTitle);

      if (!readiness.wizardProminent && forceShowChecklist) {
        const collapseBtn = el('button', 'host-btn ghost', 'Hide Completed Checks');
        collapseBtn.type = 'button';
        collapseBtn.addEventListener('click', () => {
          forceShowChecklist = false;
          renderAll();
        });
        wizardHeader.append(wizardTitleWrap, collapseBtn);
      } else {
        wizardHeader.appendChild(wizardTitleWrap);
      }

      const stepsStack = el('div', 'host-steps-stack');
      stepsStack.appendChild(renderStep1Ffmpeg(currentStatus, readiness));
      if (readiness.showMacPermissions) {
        stepsStack.appendChild(renderStep2MacPermissions(currentStatus, readiness));
      }
      stepsStack.appendChild(renderConnectPhoneCard(currentStatus, readiness, true));

      wizardContainer.append(wizardHeader, stepsStack);
      dynamicArea.appendChild(wizardContainer);
    } else {
      // Compact green summary bar for Steps 1 (& 2) + primary Connect Your Phone card
      const summaryBar = el('div', 'host-preflight-summary');
      const summaryLeft = el('div', 'host-preflight-summary-text');
      const checkIcon = el('span', 'host-badge ok', '✓ System Ready');
      const summaryMsg = el(
        'span',
        undefined,
        readiness.showMacPermissions
          ? 'FFmpeg screen encoder and macOS permissions are active.'
          : 'FFmpeg screen encoder is active and ready.',
      );
      summaryLeft.append(checkIcon, summaryMsg);

      const showStepsBtn = el('button', 'host-btn ghost', 'Show Setup Checklist');
      showStepsBtn.type = 'button';
      showStepsBtn.addEventListener('click', () => {
        forceShowChecklist = true;
        renderAll();
      });
      summaryBar.append(summaryLeft, showStepsBtn);

      dynamicArea.append(
        summaryBar,
        renderConnectPhoneCard(currentStatus, readiness, false),
      );
    }
  }

  function buildSettingsCard(): SettingsFormRefs {
    const form = el('form', 'host-card host-settings-card');
    form.noValidate = true;

    const head = el('div', 'host-settings-head');
    const headText = el('div');
    const title = el('h2', 'host-section-title', 'Host Settings');
    const sub = el(
      'p',
      'host-step-desc',
      'Configure video quality, shared files, network security, and optional away-from-home relay.',
    );
    headText.append(title, sub);
    head.appendChild(headText);
    form.appendChild(head);

    const grid = el('div', 'host-settings-grid');

    // Video Smoothness (FPS)
    const fpsField = el('div', 'host-field');
    const fpsLabel = el('label', 'host-field-label', 'Video Smoothness');
    fpsLabel.htmlFor = 'host-fps-select';
    const fpsSelect = el('select', 'host-select');
    fpsSelect.id = 'host-fps-select';
    const opt60 = document.createElement('option');
    opt60.value = '60';
    opt60.textContent = '60 FPS (Smooth)';
    const opt30 = document.createElement('option');
    opt30.value = '30';
    opt30.textContent = '30 FPS (Battery Saver)';
    fpsSelect.append(opt60, opt30);
    const fpsHelp = el(
      'span',
      'host-field-help',
      '60 FPS feels native on Wi-Fi; 30 FPS lowers phone battery and bandwidth use.',
    );
    fpsField.append(fpsLabel, fpsSelect, fpsHelp);

    // Port
    const portField = el('div', 'host-field');
    const portLabel = el('label', 'host-field-label', 'Listening Port');
    portLabel.htmlFor = 'host-port-input';
    const portInput = el('input', 'host-input');
    portInput.id = 'host-port-input';
    portInput.type = 'number';
    portInput.min = '1024';
    portInput.max = '65535';
    portInput.required = true;
    const portHelp = el(
      'span',
      'host-field-help',
      'Default is 8443. Changing the port requires restarting BeamDesk.',
    );
    portField.append(portLabel, portInput, portHelp);

    // Shared Files Folder
    const shareField = el('div', 'host-field full-span');
    const shareLabel = el('label', 'host-field-label', 'Shared Files Folder');
    shareLabel.htmlFor = 'host-share-input';
    const shareDirInput = el('input', 'host-input');
    shareDirInput.id = 'host-share-input';
    shareDirInput.type = 'text';
    shareDirInput.required = true;
    const shareHelp = el(
      'span',
      'host-field-help',
      'Files sent from your phone or downloaded from your computer use this folder.',
    );
    shareField.append(shareLabel, shareDirInput, shareHelp);

    grid.append(fpsField, portField, shareField);
    form.appendChild(grid);

    // Toggles
    const togglesWrap = el('div', 'host-toggles');

    // Auto-open browser
    const autoOpenRow = el('label', 'host-toggle-row');
    const autoOpenCheckbox = document.createElement('input');
    autoOpenCheckbox.type = 'checkbox';
    autoOpenCheckbox.id = 'host-auto-open';
    const autoOpenCopy = el('div', 'host-toggle-copy');
    autoOpenCopy.append(
      el('strong', undefined, 'Open Setup Page on Launch'),
      el(
        'span',
        'host-field-help',
        'Automatically open this Host Control Center in your desktop browser when BeamDesk starts.',
      ),
    );
    autoOpenRow.append(autoOpenCheckbox, autoOpenCopy);

    // Self-Signed HTTPS
    const tlsRow = el('label', 'host-toggle-row');
    const tlsCheckbox = document.createElement('input');
    tlsCheckbox.type = 'checkbox';
    tlsCheckbox.id = 'host-tls-checkbox';
    const tlsCopy = el('div', 'host-toggle-copy');
    tlsCopy.append(
      el('strong', undefined, 'Self-Signed HTTPS'),
      el(
        'span',
        'host-field-help',
        'Standard home Wi-Fi works best with HTTPS off unless needed. Turning this on generates a self-signed certificate that shows a browser warning on your phone (screen video & controls are always encrypted). Requires restart.',
      ),
    );
    tlsRow.append(tlsCheckbox, tlsCopy);

    togglesWrap.append(autoOpenRow, tlsRow);
    form.appendChild(togglesWrap);

    // Collapsible Away from Home / Internet Relay (Advanced)
    const advancedDetails = el('details', 'host-advanced');
    const summary = el('summary', 'host-advanced-summary', 'Away from Home / Internet Relay (Advanced)');
    advancedDetails.appendChild(summary);

    const advBody = el('div', 'host-advanced-body');
    const advIntro = el(
      'p',
      'host-field-help',
      'Optional: connect when your phone and computer are on different networks (outside your home Wi-Fi) using a BeamDesk relay server.',
    );
    advBody.appendChild(advIntro);

    const advGrid = el('div', 'host-settings-grid');

    // Relay URL
    const relayUrlField = el('div', 'host-field');
    const relayUrlLabel = el('label', 'host-field-label', 'Relay Server URL');
    relayUrlLabel.htmlFor = 'host-relay-url';
    const relayUrlInput = el('input', 'host-input');
    relayUrlInput.id = 'host-relay-url';
    relayUrlInput.type = 'text';
    relayUrlInput.placeholder = 'https://relay.example.com';
    relayUrlField.append(relayUrlLabel, relayUrlInput);

    // Relay Secret
    const relaySecretField = el('div', 'host-field');
    const relaySecretLabelRow = el('div', 'host-label-row');
    const relaySecretLabel = el('label', 'host-field-label', 'Relay Shared Secret');
    relaySecretLabel.htmlFor = 'host-relay-secret';
    const relaySecretBadge = el('span', 'host-badge ok hidden', 'Saved');
    relaySecretLabelRow.append(relaySecretLabel, relaySecretBadge);
    const relaySecretInput = el('input', 'host-input');
    relaySecretInput.id = 'host-relay-secret';
    relaySecretInput.type = 'password';
    relaySecretInput.autocomplete = 'new-password';
    const clearRelaySecretWrap = el('label', 'host-clear-secret hidden');
    const clearRelaySecretCheckbox = document.createElement('input');
    clearRelaySecretCheckbox.type = 'checkbox';
    clearRelaySecretWrap.append(
      clearRelaySecretCheckbox,
      el('span', undefined, 'Clear saved relay secret on save'),
    );
    relaySecretInput.addEventListener('input', () => {
      if (relaySecretInput.value.trim().length > 0) {
        clearRelaySecretCheckbox.checked = false;
      }
    });
    relaySecretField.append(relaySecretLabelRow, relaySecretInput, clearRelaySecretWrap);

    // STUN URL
    const stunField = el('div', 'host-field');
    const stunLabel = el('label', 'host-field-label', 'STUN Server URL');
    stunLabel.htmlFor = 'host-stun-url';
    const stunUrlInput = el('input', 'host-input');
    stunUrlInput.id = 'host-stun-url';
    stunUrlInput.type = 'text';
    stunUrlInput.placeholder = 'stun:stun.l.google.com:19302';
    stunField.append(stunLabel, stunUrlInput);

    // TURN URL
    const turnUrlField = el('div', 'host-field');
    const turnUrlLabel = el('label', 'host-field-label', 'TURN Server URL');
    turnUrlLabel.htmlFor = 'host-turn-url';
    const turnUrlInput = el('input', 'host-input');
    turnUrlInput.id = 'host-turn-url';
    turnUrlInput.type = 'text';
    turnUrlInput.placeholder = 'turn:turn.example.com:3478';
    turnUrlField.append(turnUrlLabel, turnUrlInput);

    // TURN Username
    const turnUserField = el('div', 'host-field');
    const turnUserLabel = el('label', 'host-field-label', 'TURN Username');
    turnUserLabel.htmlFor = 'host-turn-user';
    const turnUserInput = el('input', 'host-input');
    turnUserInput.id = 'host-turn-user';
    turnUserInput.type = 'text';
    turnUserInput.autocomplete = 'off';
    turnUserField.append(turnUserLabel, turnUserInput);

    // TURN Password
    const turnPassField = el('div', 'host-field');
    const turnPassLabelRow = el('div', 'host-label-row');
    const turnPassLabel = el('label', 'host-field-label', 'TURN Password');
    turnPassLabel.htmlFor = 'host-turn-pass';
    const turnPassBadge = el('span', 'host-badge ok hidden', 'Saved');
    turnPassLabelRow.append(turnPassLabel, turnPassBadge);
    const turnPassInput = el('input', 'host-input');
    turnPassInput.id = 'host-turn-pass';
    turnPassInput.type = 'password';
    turnPassInput.autocomplete = 'new-password';
    const clearTurnPassWrap = el('label', 'host-clear-secret hidden');
    const clearTurnPassCheckbox = document.createElement('input');
    clearTurnPassCheckbox.type = 'checkbox';
    clearTurnPassWrap.append(
      clearTurnPassCheckbox,
      el('span', undefined, 'Clear saved TURN password on save'),
    );
    turnPassInput.addEventListener('input', () => {
      if (turnPassInput.value.trim().length > 0) {
        clearTurnPassCheckbox.checked = false;
      }
    });
    turnPassField.append(turnPassLabelRow, turnPassInput, clearTurnPassWrap);

    advGrid.append(
      relayUrlField,
      relaySecretField,
      stunField,
      turnUrlField,
      turnUserField,
      turnPassField,
    );
    advBody.appendChild(advGrid);
    advancedDetails.appendChild(advBody);
    form.appendChild(advancedDetails);

    // Footer with Save button + inline feedback + config path
    const footer = el('div', 'host-settings-footer');
    const saveRow = el('div', 'host-save-row');
    const saveBtn = el('button', 'host-btn primary', 'Save Settings');
    saveBtn.type = 'submit';
    const feedbackEl = el('span', 'host-save-feedback');
    feedbackEl.setAttribute('role', 'status');
    saveRow.append(saveBtn, feedbackEl);
    const configPathEl = el('div', 'host-config-path');
    footer.append(saveRow, configPathEl);
    form.appendChild(footer);

    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (busyAction) return;

      feedbackEl.className = 'host-save-feedback';
      feedbackEl.textContent = '';

      let patch: HostConfigPatch;
      try {
        patch = buildHostConfigPatch(
          {
            port: portInput.value,
            fps: fpsSelect.value,
            tls: tlsCheckbox.checked,
            shareDir: shareDirInput.value,
            autoOpenBrowser: autoOpenCheckbox.checked,
            relayURL: relayUrlInput.value,
            relaySecret: relaySecretInput.value,
            clearRelaySecret: clearRelaySecretCheckbox.checked,
            stunURL: stunUrlInput.value,
            turnURL: turnUrlInput.value,
            turnUser: turnUserInput.value,
            turnPass: turnPassInput.value,
            clearTurnPass: clearTurnPassCheckbox.checked,
          },
          currentStatus?.config,
        );
      } catch (validationErr) {
        feedbackEl.classList.add('error');
        feedbackEl.textContent =
          validationErr instanceof Error ? validationErr.message : 'Invalid settings.';
        return;
      }

      if (Object.keys(patch).length === 0) {
        feedbackEl.classList.add('ok');
        feedbackEl.textContent = 'All settings are already up to date.';
        return;
      }

      busyAction = true;
      saveBtn.disabled = true;
      saveBtn.textContent = 'Saving...';
      try {
        const res = await updateHostConfig(patch);
        currentStatus = res.status;
        if (res.restartRequired && currentStatus && !currentStatus.restartRequired) {
          currentStatus = { ...currentStatus, restartRequired: true };
        }
        qrCacheBust = Date.now();
        syncSettingsFormFromStatus(currentStatus);
        feedbackEl.classList.add('ok');
        feedbackEl.textContent = currentStatus.restartRequired
          ? 'Settings saved. Restart BeamDesk to apply port, HTTPS, or relay changes.'
          : 'Settings saved.';
      } catch (err) {
        feedbackEl.classList.add('error');
        feedbackEl.textContent = formatHostApiError(err, 'Failed to save settings.');
      } finally {
        busyAction = false;
        saveBtn.disabled = false;
        saveBtn.textContent = 'Save Settings';
        renderAll();
      }
    });

    return {
      form,
      fpsSelect,
      shareDirInput,
      portInput,
      autoOpenCheckbox,
      tlsCheckbox,
      advancedDetails,
      relayUrlInput,
      relaySecretInput,
      relaySecretBadge,
      clearRelaySecretWrap,
      clearRelaySecretCheckbox,
      stunUrlInput,
      turnUrlInput,
      turnUserInput,
      turnPassInput,
      turnPassBadge,
      clearTurnPassWrap,
      clearTurnPassCheckbox,
      saveBtn,
      feedbackEl,
      configPathEl,
    };
  }

  function renderAll(): void {
    renderHeaderBadge();
    renderBanners();
    renderDynamicArea();
  }

  refreshBtn.addEventListener('click', () => {
    void refreshStatus('Status refreshed.');
  });

  renderAll();
  await refreshStatus();
}
