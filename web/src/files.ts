export interface FileEntry {
  name: string;
  size: number;
}

interface FileControlMsg {
  type: 'file_start' | 'file_end' | 'file_ack' | 'file_error' | 'list_files' | 'file_list' | 'get_file' | 'dl_start' | 'dl_end';
  name?: string;
  size?: number;
  files?: FileEntry[];
  error?: string;
}

const CHUNK_SIZE = 16 * 1024;

export interface FileTransferCallbacks {
  onFileList?: (files: FileEntry[]) => void;
  onProgress?: (label: string, ratio: number) => void;
  onComplete?: (message: string) => void;
  onError?: (error: string) => void;
}

export class FileTransferClient {
  private dc: RTCDataChannel | null = null;
  private readonly callbacks: FileTransferCallbacks;
  private dlName = '';
  private dlExpected = 0;
  private dlReceived = 0;
  private dlChunks: ArrayBuffer[] = [];

  constructor(callbacks: FileTransferCallbacks = {}) {
    this.callbacks = callbacks;
  }

  attach(dc: RTCDataChannel | null): void {
    this.dc = dc;
    if (!dc) return;

    dc.binaryType = 'arraybuffer';
    dc.onmessage = (event) => {
      if (typeof event.data === 'string') {
        this.handleControl(JSON.parse(event.data) as FileControlMsg);
      } else if (event.data instanceof ArrayBuffer) {
        this.handleChunk(event.data);
      }
    };
  }

  requestList(): void {
    if (!this.dc || this.dc.readyState !== 'open') {
      this.callbacks.onError?.(
        'File sharing isn’t ready yet. Wait until the green Connected dot appears, then try again.',
      );
      return;
    }
    this.dc.send(JSON.stringify({ type: 'list_files' }));
  }

  requestDownload(name: string): void {
    if (!this.dc || this.dc.readyState !== 'open') {
      this.callbacks.onError?.(
        'File sharing isn’t ready yet. Wait until the green Connected dot appears, then try again.',
      );
      return;
    }
    this.dc.send(JSON.stringify({ type: 'get_file', name }));
  }

  async uploadFile(file: File): Promise<void> {
    const dc = this.dc;
    if (!dc || dc.readyState !== 'open') {
      throw new Error(
        'File sharing isn’t ready yet. Wait until the green Connected dot appears, then try again.',
      );
    }

    dc.send(JSON.stringify({ type: 'file_start', name: file.name, size: file.size }));
    const buf = await file.arrayBuffer();
    let offset = 0;

    while (offset < buf.byteLength) {
      // Backpressure guard for WebRTC SCTP buffer
      if (dc.bufferedAmount > 512 * 1024) {
        await new Promise((r) => setTimeout(r, 15));
        continue;
      }
      const end = Math.min(offset + CHUNK_SIZE, buf.byteLength);
      dc.send(buf.slice(offset, end));
      offset = end;
      this.callbacks.onProgress?.(`Uploading ${file.name}`, buf.byteLength > 0 ? offset / buf.byteLength : 1);
    }

    dc.send(JSON.stringify({ type: 'file_end' }));
  }

  private handleControl(msg: FileControlMsg): void {
    switch (msg.type) {
      case 'file_list':
        this.callbacks.onFileList?.(msg.files ?? []);
        break;
      case 'file_ack':
        this.callbacks.onComplete?.(`Sent ${msg.name ?? 'file'} to your computer’s Shared Files Folder.`);
        this.requestList();
        break;
      case 'file_error':
        this.callbacks.onError?.(
          msg.error ?? 'File transfer failed. Make sure your computer is still connected and try again.',
        );
        break;
      case 'dl_start':
        this.dlName = msg.name ?? 'download';
        this.dlExpected = msg.size ?? 0;
        this.dlReceived = 0;
        this.dlChunks = [];
        this.callbacks.onProgress?.(`Downloading ${this.dlName}`, 0);
        break;
      case 'dl_end': {
        const blob = new Blob(this.dlChunks);
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = this.dlName;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 5000);
        this.callbacks.onComplete?.(`Downloaded ${this.dlName}`);
        this.dlChunks = [];
        break;
      }
    }
  }

  private handleChunk(chunk: ArrayBuffer): void {
    this.dlChunks.push(chunk);
    this.dlReceived += chunk.byteLength;
    if (this.dlExpected > 0) {
      this.callbacks.onProgress?.(`Downloading ${this.dlName}`, Math.min(1, this.dlReceived / this.dlExpected));
    }
  }
}
