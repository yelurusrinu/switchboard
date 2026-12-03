const CAPTURE_WORKLET = `
class Capture extends AudioWorkletProcessor {
  process(inputs) {
    const ch = inputs[0] && inputs[0][0];
    if (ch) this.port.postMessage(ch.slice(0));
    return true;
  }
}
registerProcessor('ew-capture', Capture);
`;

const TARGET_RATE = 16000;
// 40 ms per packet at 16 kHz: small enough for quick turn-taking, large enough to keep the socket quiet.
const PACKET_SAMPLES = 640;

export interface Mic {
  stop: () => void;
  setMuted: (muted: boolean) => void;
}

export async function startMic(onPcm: (pcm: ArrayBuffer) => void, onLevel: (rms: number) => void): Promise<Mic> {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 },
  });
  const ctx = new AudioContext();
  const url = URL.createObjectURL(new Blob([CAPTURE_WORKLET], { type: 'application/javascript' }));
  await ctx.audioWorklet.addModule(url);
  URL.revokeObjectURL(url);
  const src = ctx.createMediaStreamSource(stream);
  const node = new AudioWorkletNode(ctx, 'ew-capture');
  src.connect(node);

  const ratio = ctx.sampleRate / TARGET_RATE;
  let carry: number[] = [];
  let pos = 0;
  let out = new Int16Array(PACKET_SAMPLES);
  let fill = 0;
  let muted = false;

  node.port.onmessage = (e: MessageEvent<Float32Array>) => {
    const input = e.data;
    let sum = 0;
    for (let i = 0; i < input.length; i++) sum += input[i] * input[i];
    onLevel(Math.sqrt(sum / input.length));
    if (muted) return;
    const buf = carry.length ? Float32Array.from([...carry, ...input]) : input;
    while (pos + ratio <= buf.length) {
      const start = Math.floor(pos);
      const end = Math.min(buf.length, Math.floor(pos + ratio));
      let acc = 0;
      for (let i = start; i < end; i++) acc += buf[i];
      const v = Math.max(-1, Math.min(1, acc / Math.max(1, end - start)));
      out[fill++] = v < 0 ? v * 0x8000 : v * 0x7fff;
      if (fill === PACKET_SAMPLES) {
        onPcm(out.buffer);
        out = new Int16Array(PACKET_SAMPLES);
        fill = 0;
      }
      pos += ratio;
    }
    const keepFrom = Math.floor(pos);
    carry = Array.from(buf.subarray(keepFrom));
    pos -= keepFrom;
  };

  return {
    stop: () => {
      node.port.onmessage = null;
      stream.getTracks().forEach((t) => t.stop());
      void ctx.close();
    },
    setMuted: (m) => {
      muted = m;
    },
  };
}

export class Player {
  private ctx: AudioContext | null = null;
  private next = 0;
  private sources = new Set<AudioBufferSourceNode>();
  onSpeaking: (speaking: boolean) => void = () => {};

  private context(): AudioContext {
    if (!this.ctx) this.ctx = new AudioContext({ sampleRate: 24000 });
    if (this.ctx.state === 'suspended') void this.ctx.resume();
    return this.ctx;
  }

  unlock() {
    this.context();
  }

  play(pcm: ArrayBuffer) {
    const ctx = this.context();
    const ints = new Int16Array(pcm);
    if (ints.length === 0) return;
    const buffer = ctx.createBuffer(1, ints.length, 24000);
    const data = buffer.getChannelData(0);
    for (let i = 0; i < ints.length; i++) data[i] = ints[i] / 0x8000;
    const src = ctx.createBufferSource();
    src.buffer = buffer;
    src.connect(ctx.destination);
    const at = Math.max(ctx.currentTime + 0.02, this.next);
    src.start(at);
    this.next = at + buffer.duration;
    this.sources.add(src);
    if (this.sources.size === 1) this.onSpeaking(true);
    src.onended = () => {
      this.sources.delete(src);
      if (this.sources.size === 0) this.onSpeaking(false);
    };
  }

  stop() {
    for (const s of this.sources) {
      try {
        s.stop();
      } catch {
        // already ended
      }
    }
    this.sources.clear();
    this.next = 0;
    this.onSpeaking(false);
  }

  close() {
    this.stop();
    void this.ctx?.close();
    this.ctx = null;
  }
}
