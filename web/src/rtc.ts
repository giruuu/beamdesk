import type { InputEvent } from './gestures';

export interface ConnectionStats {
  rttMs: number | null;
  fps: number | null;
}

export type ConnectionState = 'disconnected' | 'connecting' | 'connected' | 'error';

export interface RtcClientCallbacks {
  onStateChange?: (state: ConnectionState, detail?: string, code?: string) => void;
  onStats?: (stats: ConnectionStats) => void;
  onFileChannel?: (dc: RTCDataChannel | null) => void;
}

export interface RtcClientOptions {
  baseUrl?: string;
  iceServers?: RTCIceServer[];
  statsIntervalMs?: number;
}

export interface SignalingMessage {
  type: 'auth' | 'auth_ok' | 'offer' | 'answer' | 'candidate' | 'error';
  pin?: string;
  sdp?: string;
  candidate?: RTCIceCandidateInit;
  code?: string;
  error?: string;
}

export interface PairErrorPayload {
  error?: string;
  code?: string;
  remainingAttempts?: number;
}

export class PairApiError extends Error {
  readonly status?: number;
  readonly code?: string;
  readonly remainingAttempts?: number;

  constructor(
    message: string,
    opts: { status?: number; code?: string; remainingAttempts?: number } = {},
  ) {
    super(message);
    this.name = 'PairApiError';
    this.status = opts.status;
    this.code = opts.code;
    this.remainingAttempts = opts.remainingAttempts;
  }
}

export function formatPairNetworkError(err: unknown): string {
  if (err instanceof TypeError) {
    return 'Cannot reach your computer. Make sure your phone and computer are on the same Wi-Fi network (not Guest Wi-Fi), pause VPNs, or choose another Wi-Fi address on your computer’s BeamDesk Setup page.';
  }
  if (err instanceof Error && err.message.trim().length > 0) {
    return err.message;
  }
  return 'Unable to reach your computer. Check your Wi-Fi connection and try again.';
}

export function formatPairHttpError(status: number, body: PairErrorPayload = {}): string {
  const isLockedOut =
    status === 429 ||
    body.code === 'locked_out' ||
    (status === 401 && typeof body.remainingAttempts === 'number' && body.remainingAttempts <= 0);

  if (isLockedOut) {
    return 'Too many incorrect PIN attempts. Pairing is locked—click "New PIN / Unlock" on your computer’s BeamDesk Setup page to get a fresh PIN.';
  }

  if (status === 401 || body.code === 'invalid_pin') {
    if (typeof body.remainingAttempts === 'number') {
      const suffix = body.remainingAttempts === 1 ? '1 attempt left' : `${body.remainingAttempts} attempts left`;
      return `Incorrect PIN. Check the 6-digit code shown on your computer (${suffix}).`;
    }
    if (body.error && body.error.trim().length > 0) {
      return body.error.trim();
    }
    return 'Incorrect PIN. Check the 6-digit code shown on your computer.';
  }

  if (body.error && body.error.trim().length > 0) {
    return body.error.trim();
  }
  return 'Could not connect to your computer. Check the 6-digit PIN and try again.';
}

export function formatSignalingError(code?: string, rawError?: string): string {
  const trimmed = rawError?.trim() ?? '';

  if (code === 'capture_failed') {
    if (trimmed.includes('BeamDesk setup page') || trimmed.includes('Screen Recording')) {
      return trimmed;
    }
    const reason = trimmed ? ` (${trimmed})` : '';
    return `Screen capture could not start on your computer${reason}. Open the BeamDesk Setup page (/host) on your computer to check FFmpeg and Screen Recording permissions.`;
  }

  if (code === 'locked_out') {
    return 'Pairing is locked after too many wrong PIN attempts. Click "New PIN / Unlock" on your computer’s BeamDesk Setup page.';
  }

  if (code === 'invalid_pin') {
    return trimmed || 'Incorrect PIN. Check the 6-digit code shown on your computer.';
  }

  if (trimmed) {
    return trimmed;
  }
  if (code) {
    return `Could not connect to your computer (${code}). Try reconnecting.`;
  }
  return 'Could not connect to your computer. Check your Wi-Fi and try reconnecting.';
}

export async function fetchIceServers(baseUrl = ''): Promise<RTCIceServer[]> {
  try {
    const url = `${baseUrl.replace(/\/$/, '')}/api/ice`;
    const res = await fetch(url);
    if (!res.ok) return [{ urls: 'stun:stun.l.google.com:19302' }];
    const data = (await res.json()) as { iceServers?: RTCIceServer[] };
    if (Array.isArray(data.iceServers) && data.iceServers.length > 0) {
      return data.iceServers;
    }
  } catch {
    // Fallback to default STUN
  }
  return [{ urls: 'stun:stun.l.google.com:19302' }];
}

export async function pairWithPin(pin: string, baseUrl = ''): Promise<string> {
  const url = `${baseUrl.replace(/\/$/, '')}/api/pair`;
  let res: Response;
  try {
    res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin }),
    });
  } catch (err) {
    if (err instanceof TypeError) {
      throw new PairApiError(formatPairNetworkError(err), {
        code: 'network_unreachable',
      });
    }
    throw err;
  }

  if (!res.ok) {
    let body: PairErrorPayload = {};
    try {
      body = (await res.json()) as PairErrorPayload;
    } catch {
      // Ignore non-JSON error bodies
    }
    const inferredCode =
      body.code ??
      (res.status === 429 ? 'locked_out' : res.status === 401 ? 'invalid_pin' : undefined);
    throw new PairApiError(formatPairHttpError(res.status, body), {
      status: res.status,
      code: inferredCode,
      remainingAttempts: body.remainingAttempts,
    });
  }

  const data = (await res.json()) as { token?: string };
  if (!data.token) {
    throw new PairApiError('Could not start a session with your computer. Try connecting again.', {
      code: 'missing_token',
    });
  }
  return data.token;
}

export class BeamDeskClient {
  private readonly callbacks: RtcClientCallbacks;
  private readonly options: RtcClientOptions;

  private ws: WebSocket | null = null;
  private pc: RTCPeerConnection | null = null;
  private inputChannel: RTCDataChannel | null = null;
  private statsTimer: ReturnType<typeof setInterval> | null = null;
  private pendingCandidates: RTCIceCandidateInit[] = [];
  private remoteDescriptionSet = false;
  private hasError = false;

  constructor(callbacks: RtcClientCallbacks = {}, options: RtcClientOptions = {}) {
    this.callbacks = callbacks;
    this.options = options;
  }

  async connect(token: string, videoEl: HTMLVideoElement): Promise<void> {
    const wsUrl = this.buildWsUrl(token);
    await this.startSession(wsUrl, videoEl, this.options.iceServers ?? [{ urls: 'stun:stun.l.google.com:19302' }]);
  }

  async connectRelay(roomId: string, pin: string, videoEl: HTMLVideoElement): Promise<void> {
    const iceServers = this.options.iceServers ?? (await fetchIceServers(this.options.baseUrl));
    const wsUrl = this.buildRelayWsUrl(roomId);
    await this.startSession(wsUrl, videoEl, iceServers, pin);
  }

  private emitError(detail: string, code?: string): void {
    this.hasError = true;
    this.callbacks.onStateChange?.('error', detail, code);
  }

  private async startSession(
    wsUrl: string,
    videoEl: HTMLVideoElement,
    iceServers: RTCIceServer[],
    relayPin?: string,
  ): Promise<void> {
    this.disconnect();
    this.hasError = false;
    this.callbacks.onStateChange?.('connecting');

    const pc = new RTCPeerConnection({ iceServers });
    this.pc = pc;
    this.remoteDescriptionSet = false;
    this.pendingCandidates = [];

    pc.addTransceiver('video', { direction: 'recvonly' });

    const dc = pc.createDataChannel('input', { ordered: true });
    this.inputChannel = dc;

    const fileDc = pc.createDataChannel('file', { ordered: true });
    this.callbacks.onFileChannel?.(fileDc);

    pc.ontrack = (event) => {
      const stream = event.streams[0] ?? new MediaStream([event.track]);
      if (videoEl.srcObject !== stream) {
        videoEl.srcObject = stream;
      }
      const tryPlay = () => {
        void videoEl.play().catch(() => {
          // Autoplay may require user gesture on some mobile browsers
        });
      };
      videoEl.onloadedmetadata = tryPlay;
      tryPlay();
    };

    pc.onconnectionstatechange = () => {
      switch (pc.connectionState) {
        case 'connected':
          this.hasError = false;
          this.callbacks.onStateChange?.('connected');
          break;
        case 'failed':
          this.emitError(
            'Could not start the screen stream. Check that your phone and computer are on the same Wi-Fi network without Guest Wi-Fi isolation or VPN interference.',
            'webrtc_failed',
          );
          break;
        case 'closed':
        case 'disconnected':
          if (!this.hasError) {
            this.callbacks.onStateChange?.('disconnected');
          }
          break;
      }
    };

    const ws = new WebSocket(wsUrl);
    this.ws = ws;

    pc.onicecandidate = (event) => {
      if (event.candidate && ws.readyState === WebSocket.OPEN) {
        this.sendSignal({
          type: 'candidate',
          candidate: event.candidate.toJSON(),
        });
      }
    };

    ws.onopen = async () => {
      try {
        if (relayPin !== undefined) {
          this.sendSignal({ type: 'auth', pin: relayPin });
          return;
        }
        const offer = await pc.createOffer();
        await pc.setLocalDescription(offer);
        this.sendSignal({
          type: 'offer',
          sdp: offer.sdp ?? '',
        });
      } catch (err) {
        this.emitError(
          err instanceof Error ? err.message : 'Could not start the screen stream. Try reconnecting.',
          'offer_failed',
        );
      }
    };

    ws.onmessage = async (event) => {
      try {
        const msg = JSON.parse(String(event.data)) as SignalingMessage;
        await this.handleSignal(msg);
      } catch (err) {
        this.emitError(
          err instanceof Error
            ? err.message
            : 'Received an unexpected response from your computer. Try reconnecting.',
          'invalid_signal',
        );
      }
    };

    ws.onerror = () => {
      if (!this.hasError) {
        this.emitError(
          'Lost connection to your computer. Make sure BeamDesk is running and your phone is on the same Wi-Fi network, then try reconnecting.',
          'ws_error',
        );
      }
    };

    ws.onclose = () => {
      if (this.hasError) return;
      if (this.pc && this.pc.connectionState !== 'connected') {
        this.callbacks.onStateChange?.('disconnected');
      }
    };

    this.startStatsPolling();
  }

  sendInput(ev: InputEvent): boolean {
    if (!this.inputChannel || this.inputChannel.readyState !== 'open') {
      return false;
    }
    this.inputChannel.send(JSON.stringify(ev));
    return true;
  }

  disconnect(): void {
    if (this.statsTimer !== null) {
      clearInterval(this.statsTimer);
      this.statsTimer = null;
    }
    if (this.inputChannel) {
      this.inputChannel.close();
      this.inputChannel = null;
    }
    this.callbacks.onFileChannel?.(null);
    if (this.pc) {
      this.pc.close();
      this.pc = null;
    }
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
    this.pendingCandidates = [];
    this.remoteDescriptionSet = false;
    this.hasError = false;
  }

  private buildWsUrl(token: string): string {
    const encoded = encodeURIComponent(token);
    if (this.options.baseUrl) {
      const base = new URL(this.options.baseUrl);
      const proto = base.protocol === 'https:' ? 'wss:' : 'ws:';
      return `${proto}//${base.host}/ws?token=${encoded}`;
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${proto}//${window.location.host}/ws?token=${encoded}`;
  }

  private buildRelayWsUrl(roomId: string): string {
    const encoded = encodeURIComponent(roomId);
    if (this.options.baseUrl) {
      const base = new URL(this.options.baseUrl);
      const proto = base.protocol === 'https:' ? 'wss:' : 'ws:';
      return `${proto}//${base.host}/ws?room=${encoded}`;
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${proto}//${window.location.host}/ws?room=${encoded}`;
  }

  private sendSignal(msg: SignalingMessage): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(msg));
    }
  }

  private async handleSignal(msg: SignalingMessage): Promise<void> {
    if (!this.pc) return;

    if (msg.type === 'error') {
      this.emitError(formatSignalingError(msg.code, msg.error), msg.code);
      return;
    }

    if (msg.type === 'auth_ok') {
      const offer = await this.pc.createOffer();
      await this.pc.setLocalDescription(offer);
      this.sendSignal({
        type: 'offer',
        sdp: offer.sdp ?? '',
      });
      return;
    }

    if (msg.type === 'answer' && msg.sdp) {
      await this.pc.setRemoteDescription({ type: 'answer', sdp: msg.sdp });
      this.remoteDescriptionSet = true;
      for (const candidate of this.pendingCandidates) {
        await this.pc.addIceCandidate(candidate);
      }
      this.pendingCandidates = [];
      return;
    }

    if (msg.type === 'candidate' && msg.candidate) {
      if (!this.remoteDescriptionSet) {
        this.pendingCandidates.push(msg.candidate);
      } else {
        await this.pc.addIceCandidate(msg.candidate);
      }
    }
  }

  private startStatsPolling(): void {
    const interval = this.options.statsIntervalMs ?? 1000;
    this.statsTimer = setInterval(async () => {
      if (!this.pc || this.pc.connectionState !== 'connected') return;
      try {
        const report = await this.pc.getStats();
        let rttMs: number | null = null;
        let fps: number | null = null;

        report.forEach((stat) => {
          if (stat.type === 'candidate-pair' && stat.state === 'succeeded') {
            const pair = stat as RTCIceCandidatePairStats;
            if (typeof pair.currentRoundTripTime === 'number') {
              rttMs = Math.round(pair.currentRoundTripTime * 1000);
            }
          } else if (stat.type === 'inbound-rtp' && stat.kind === 'video') {
            const rtp = stat as RTCInboundRtpStreamStats;
            if (typeof rtp.framesPerSecond === 'number') {
              fps = Math.round(rtp.framesPerSecond);
            }
          }
        });

        this.callbacks.onStats?.({ rttMs, fps });
      } catch {
        // Ignore transient stats errors
      }
    }, interval);
  }
}
