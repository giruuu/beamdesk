import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  buildHostConfigPatch,
  buildQrImageUrl,
  evaluateWizardReadiness,
  extractInstallCommand,
  formatHostApiError,
  isHostRoute,
  type HostSettingsFormInput,
  type HostStatus,
} from './host';
import {
  formatPairHttpError,
  formatPairNetworkError,
  formatSignalingError,
  PairApiError,
  pairWithPin,
} from './rtc';

function makeBaseHostStatus(overrides: Partial<HostStatus> = {}): HostStatus {
  const base: HostStatus = {
    firstRun: true,
    pin: '123456',
    lockedOut: false,
    remainingAttempts: 5,
    port: 8443,
    scheme: 'http',
    selectedIP: '192.168.1.25',
    candidateIPs: [{ ip: '192.168.1.25', iface: 'en0', preferred: true }],
    pairURL: 'http://192.168.1.25:8443/?pin=123456',
    relayPairURL: '',
    shareDir: '/Users/demo/Downloads/BeamDesk',
    configPath: '/Users/demo/Library/Application Support/BeamDesk/config.json',
    restartRequired: false,
    preflight: {
      os: 'darwin',
      ffmpegFound: true,
      ffmpegPath: '/opt/homebrew/bin/ffmpeg',
      installHint: 'Install FFmpeg with Homebrew: brew install ffmpeg',
      screenRecording: 'granted',
      accessibility: 'granted',
    },
    config: {
      port: 8443,
      fps: 60,
      tls: false,
      shareDir: '/Users/demo/Downloads/BeamDesk',
      preferredIP: '',
      autoOpenBrowser: true,
      firstRunCompleted: false,
      relayURL: '',
      relaySecretSet: false,
      stunURL: 'stun:stun.l.google.com:19302',
      turnURL: '',
      turnUser: '',
      turnPassSet: false,
    },
  };

  return {
    ...base,
    ...overrides,
    preflight: {
      ...base.preflight,
      ...(overrides.preflight ?? {}),
    },
    config: {
      ...base.config,
      ...(overrides.config ?? {}),
    },
  };
}

function makeBaseForm(overrides: Partial<HostSettingsFormInput> = {}): HostSettingsFormInput {
  return {
    port: '8443',
    fps: '60',
    tls: false,
    shareDir: '/Users/demo/Downloads/BeamDesk',
    autoOpenBrowser: true,
    relayURL: '',
    relaySecret: '',
    clearRelaySecret: false,
    stunURL: 'stun:stun.l.google.com:19302',
    turnURL: '',
    turnUser: '',
    turnPass: '',
    clearTurnPass: false,
    ...overrides,
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('isHostRoute', () => {
  it('matches /host and /host/* without false-matching sibling prefixes', () => {
    expect(isHostRoute('/host')).toBe(true);
    expect(isHostRoute('/host/')).toBe(true);
    expect(isHostRoute('/host/setup')).toBe(true);
    expect(isHostRoute('/')).toBe(false);
    expect(isHostRoute('/hosted')).toBe(false);
    expect(isHostRoute('')).toBe(false);
  });
});

describe('evaluateWizardReadiness', () => {
  it('keeps wizard prominent during firstRun on macOS even when preflight checks pass', () => {
    const status = makeBaseHostStatus({ firstRun: true });
    const readiness = evaluateWizardReadiness(status);

    expect(readiness.wizardProminent).toBe(true);
    expect(readiness.showMacPermissions).toBe(true);
    expect(readiness.ffmpegReady).toBe(true);
    expect(readiness.permissionsReady).toBe(true);
    expect(readiness.readyToPair).toBe(true);
    expect(readiness.activeStep).toBe('pair');
    expect(readiness.totalSteps).toBe(3);
    expect(readiness.stepNumbers).toEqual({ ffmpeg: 1, permissions: 2, pair: 3 });
  });

  it('collapses wizard once firstRun is false and all macOS checks are granted', () => {
    const status = makeBaseHostStatus({
      firstRun: false,
      config: { ...makeBaseHostStatus().config, firstRunCompleted: true },
    });
    const readiness = evaluateWizardReadiness(status);

    expect(readiness.wizardProminent).toBe(false);
    expect(readiness.readyToPair).toBe(true);
    expect(readiness.activeStep).toBe('pair');
  });

  it('promotes wizard and focuses Step 1 when FFmpeg is missing', () => {
    const status = makeBaseHostStatus({
      firstRun: false,
      preflight: {
        ...makeBaseHostStatus().preflight,
        ffmpegFound: false,
        ffmpegPath: '',
      },
    });
    const readiness = evaluateWizardReadiness(status);

    expect(readiness.wizardProminent).toBe(true);
    expect(readiness.ffmpegReady).toBe(false);
    expect(readiness.readyToPair).toBe(false);
    expect(readiness.activeStep).toBe('ffmpeg');
  });

  it('promotes wizard and focuses Step 2 when a macOS TCC permission is missing', () => {
    const status = makeBaseHostStatus({
      firstRun: false,
      preflight: {
        ...makeBaseHostStatus().preflight,
        screenRecording: 'missing',
        accessibility: 'granted',
      },
    });
    const readiness = evaluateWizardReadiness(status);

    expect(readiness.wizardProminent).toBe(true);
    expect(readiness.screenRecordingReady).toBe(false);
    expect(readiness.accessibilityReady).toBe(true);
    expect(readiness.permissionsReady).toBe(false);
    expect(readiness.readyToPair).toBe(false);
    expect(readiness.activeStep).toBe('permissions');
  });

  it('omits Mac Permissions step on Windows and uses a 2-step flow', () => {
    const status = makeBaseHostStatus({
      firstRun: false,
      preflight: {
        os: 'windows',
        ffmpegFound: true,
        ffmpegPath: 'C:\\Program Files\\ffmpeg\\bin\\ffmpeg.exe',
        installHint: 'Install FFmpeg: winget install Gyan.FFmpeg',
        screenRecording: 'not_applicable',
        accessibility: 'not_applicable',
      },
    });
    const readiness = evaluateWizardReadiness(status);

    expect(readiness.showMacPermissions).toBe(false);
    expect(readiness.permissionsReady).toBe(true);
    expect(readiness.wizardProminent).toBe(false);
    expect(readiness.totalSteps).toBe(2);
    expect(readiness.stepNumbers).toEqual({ ffmpeg: 1, permissions: null, pair: 2 });
  });
});

describe('extractInstallCommand and buildQrImageUrl', () => {
  it('extracts runnable package-manager commands from descriptive install hints', () => {
    expect(extractInstallCommand('Install FFmpeg with Homebrew: brew install ffmpeg')).toBe(
      'brew install ffmpeg',
    );
    expect(extractInstallCommand('Install FFmpeg with Winget: winget install Gyan.FFmpeg')).toBe(
      'winget install Gyan.FFmpeg',
    );
    expect(extractInstallCommand('Download FFmpeg from https://ffmpeg.org')).toBe(
      'Download FFmpeg from https://ffmpeg.org',
    );
  });

  it('builds cache-busted QR image URLs with optional candidate IP', () => {
    expect(buildQrImageUrl('192.168.1.25', 1700000000)).toBe(
      '/api/host/qr.png?ip=192.168.1.25&t=1700000000',
    );
    expect(buildQrImageUrl('', 1700000005, 'http://127.0.0.1:8443/')).toBe(
      'http://127.0.0.1:8443/api/host/qr.png?t=1700000005',
    );
  });
});

describe('buildHostConfigPatch', () => {
  it('preserves existing saved secrets when inputs are empty and clear flags are unchecked', () => {
    const patch = buildHostConfigPatch(
      makeBaseForm({
        port: '9443',
        fps: '30',
        tls: true,
        shareDir: '  /Users/demo/Desktop/Shared  ',
        autoOpenBrowser: false,
        relayURL: ' https://relay.example.com ',
        relaySecret: '   ',
        clearRelaySecret: false,
        turnURL: 'turn:turn.example.com:3478',
        turnUser: 'beam',
        turnPass: '',
        clearTurnPass: false,
      }),
    );

    expect(patch).toEqual({
      port: 9443,
      fps: 30,
      tls: true,
      shareDir: '/Users/demo/Desktop/Shared',
      autoOpenBrowser: false,
      relayURL: 'https://relay.example.com',
      stunURL: 'stun:stun.l.google.com:19302',
      turnURL: 'turn:turn.example.com:3478',
      turnUser: 'beam',
    });
    expect('relaySecret' in patch).toBe(false);
    expect('clearRelaySecret' in patch).toBe(false);
    expect('turnPass' in patch).toBe(false);
    expect('clearTurnPass' in patch).toBe(false);
    expect('preferredIP' in patch).toBe(false);
    expect('firstRunCompleted' in patch).toBe(false);
  });

  it('sets explicit clear flags when requested and no replacement secret is typed', () => {
    const patch = buildHostConfigPatch(
      makeBaseForm({
        clearRelaySecret: true,
        clearTurnPass: true,
      }),
    );

    expect(patch.clearRelaySecret).toBe(true);
    expect(patch.clearTurnPass).toBe(true);
    expect('relaySecret' in patch).toBe(false);
    expect('turnPass' in patch).toBe(false);
  });

  it('sends new secret values and suppresses clear flags when new credentials are entered', () => {
    const patch = buildHostConfigPatch(
      makeBaseForm({
        relaySecret: 'new-relay-secret',
        clearRelaySecret: true,
        turnPass: 'new-turn-pass',
        clearTurnPass: true,
      }),
    );

    expect(patch.relaySecret).toBe('new-relay-secret');
    expect(patch.turnPass).toBe('new-turn-pass');
    expect('clearRelaySecret' in patch).toBe(false);
    expect('clearTurnPass' in patch).toBe(false);
  });

  it('validates port, FPS, fractional numbers, and non-empty shared directory', () => {
    expect(() => buildHostConfigPatch(makeBaseForm({ port: '0' }))).toThrow(/Port/);
    expect(() => buildHostConfigPatch(makeBaseForm({ port: '70000' }))).toThrow(/Port/);
    expect(() => buildHostConfigPatch(makeBaseForm({ port: '8443.5' }))).toThrow(/Port/);
    expect(() => buildHostConfigPatch(makeBaseForm({ fps: '0' }))).toThrow(/FPS/);
    expect(() => buildHostConfigPatch(makeBaseForm({ fps: '60.5' }))).toThrow(/FPS/);
    expect(() => buildHostConfigPatch(makeBaseForm({ shareDir: '   ' }))).toThrow(
      /Shared Files Folder/,
    );
  });

  it('sends only changed fields when a baseline config is supplied', () => {
    const baseline = {
      ...makeBaseHostStatus().config,
      port: 49604,
      fps: 60,
    };
    const patch = buildHostConfigPatch(
      makeBaseForm({
        port: '49604',
        fps: '30',
      }),
      baseline,
    );
    expect(patch).toEqual({ fps: 30 });
    expect('port' in patch).toBe(false);
  });
});

describe('network, pairing, and signaling error formatting', () => {
  it('translates fetch TypeErrors into friendly Wi-Fi and host reachability guidance', () => {
    const mobileMsg = formatPairNetworkError(new TypeError('Failed to fetch'));
    expect(mobileMsg).toContain('same Wi-Fi network');
    expect(mobileMsg).toContain('Guest Wi-Fi');
    expect(mobileMsg).toContain('VPN');

    const hostMsg = formatHostApiError(new TypeError('Load failed'));
    expect(hostMsg).toContain('BeamDesk is still running');
  });

  it('formats 401 invalid_pin responses with remaining attempt counts', () => {
    expect(
      formatPairHttpError(401, {
        error: 'invalid pin',
        code: 'invalid_pin',
        remainingAttempts: 4,
      }),
    ).toContain('4 attempts left');

    expect(
      formatPairHttpError(401, {
        error: 'invalid pin',
        code: 'invalid_pin',
        remainingAttempts: 1,
      }),
    ).toContain('1 attempt left');
  });

  it('formats 429 locked_out responses with desktop unlock instructions', () => {
    const msg = formatPairHttpError(429, {
      error: 'too many failed attempts',
      code: 'locked_out',
      remainingAttempts: 0,
    });
    expect(msg).toContain('New PIN / Unlock');
  });

  it('formats capture_failed signaling errors without duplicating complete host messages', () => {
    const msg = formatSignalingError('capture_failed', 'ffmpeg not found');
    expect(msg).toContain('Screen capture could not start');
    expect(msg).toContain('ffmpeg not found');
    expect(msg).toContain('FFmpeg');
    expect(msg).toContain('Screen Recording');

    const serverComplete =
      "Connected, but your computer couldn't start screen sharing yet. Check the BeamDesk setup page on your computer (FFmpeg / Screen Recording permission).";
    expect(formatSignalingError('capture_failed', serverComplete)).toBe(serverComplete);
  });

  it('pairWithPin throws structured PairApiError for network, 401, and 429 failures', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockRejectedValueOnce(new TypeError('NetworkError when attempting to fetch')),
    );
    await expect(pairWithPin('123456', 'http://192.168.1.25:8443')).rejects.toMatchObject({
      name: 'PairApiError',
      code: 'network_unreachable',
    });

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce({
        ok: false,
        status: 401,
        json: async () => ({ error: 'bad pin', code: 'invalid_pin', remainingAttempts: 3 }),
      }),
    );
    try {
      await pairWithPin('000000', 'http://192.168.1.25:8443');
      expect.unreachable('Expected pairWithPin to throw');
    } catch (err) {
      expect(err).toBeInstanceOf(PairApiError);
      const apiErr = err as PairApiError;
      expect(apiErr.status).toBe(401);
      expect(apiErr.code).toBe('invalid_pin');
      expect(apiErr.remainingAttempts).toBe(3);
      expect(apiErr.message).toContain('3 attempts left');
    }

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce({
        ok: false,
        status: 429,
        json: async () => ({ error: 'locked', code: 'locked_out', remainingAttempts: 0 }),
      }),
    );
    await expect(pairWithPin('000000', 'http://192.168.1.25:8443')).rejects.toMatchObject({
      status: 429,
      code: 'locked_out',
      remainingAttempts: 0,
    });

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ token: 'tok_live_123' }),
      }),
    );
    await expect(pairWithPin('123456', 'http://192.168.1.25:8443')).resolves.toBe('tok_live_123');
  });
});
