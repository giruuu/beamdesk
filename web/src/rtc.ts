import type { InputEvent } from './gestures';

export interface ConnectionStats {
  rttMs: number | null;
  fps: number | null;
}

export type ConnectionState = 'disconnected' | 'connecting' | 'connected' | 'error';

export interface RtcClientCallbacks {
  onStateChange?: (state: ConnectionState, detail?: string) => void;
  onStats?: (stats: ConnectionStats) => void;
  onFileChannel?: (dc: RTCDataChannel | null) => void;
}

export interface RtcClientOptions {
  baseUrl?: string;
  iceServers?: RTCIceServer[];
  statsIntervalMs?: number;
}

interface SignalingMessage {
  type: 'auth' | 'auth_ok' | 'offer' | 'answer' | 'candidate' | 'error';
  pin?: string;
  sdp?: string;
  candidate?: RTCIceCandidateInit;
  error?: string;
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
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pin }),
  });

  if (!res.ok) {
    let message = `Pairing failed (${res.status})`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // Ignore non-JSON error bodies
    }
    throw new Error(message);
  }

  const data = (await res.json()) as { token?: string };
  if (!data.token) {
    throw new Error('Server did not return a session token');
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

  private async startSession(
    wsUrl: string,
    videoEl: HTMLVideoElement,
    iceServers: RTCIceServer[],
    relayPin?: string,
  ): Promise<void> {
    this.disconnect();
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
          this.callbacks.onStateChange?.('connected');
          break;
        case 'failed':
          this.callbacks.onStateChange?.('error', 'WebRTC connection failed');
          break;
        case 'closed':
        case 'disconnected':
          this.callbacks.onStateChange?.('disconnected');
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
        this.callbacks.onStateChange?.(
          'error',
          err instanceof Error ? err.message : 'Failed to create WebRTC offer',
        );
      }
    };

    ws.onmessage = async (event) => {
      try {
        const msg = JSON.parse(String(event.data)) as SignalingMessage;
        await this.handleSignal(msg);
      } catch (err) {
        this.callbacks.onStateChange?.(
          'error',
          err instanceof Error ? err.message : 'Invalid signaling message',
        );
      }
    };

    ws.onerror = () => {
      this.callbacks.onStateChange?.('error', 'WebSocket signaling error');
    };

    ws.onclose = () => {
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
      this.callbacks.onStateChange?.('error', msg.error ?? 'Signaling error');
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
