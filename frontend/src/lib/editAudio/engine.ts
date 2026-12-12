import { clamp, dbToLinear, lerp, planGainSegments, type GainSegment, type Region } from './model';

/** A track as passed to the playback engine. */
export interface EngineTrack {
	id: string;
	url: string;
	gainDb: number;
	pan: number;
	mute: boolean;
	solo: boolean;
	regions: Region[];
}

export interface LoadProgress {
	trackId: string;
	loaded: number;
	total: number;
}

export interface GainAutomation {
	time: number;
	gain: number;
	linear: boolean;
}

export interface GainParamLike {
	setValueAtTime(value: number, time: number): unknown;
	linearRampToValueAtTime(value: number, time: number): unknown;
}

/**
 * Schedules one gain parameter from contiguous gain segments. `startAt` is the
 * AudioContext time at which playback begins and `offset` is the position
 * inside the timeline the playback starts from.
 */
export function scheduleGainSegments(
	param: GainParamLike,
	segments: GainSegment[],
	startAt: number,
	offset: number,
	baseGain: number,
): void {
	let scheduled = false;
	for (const segment of segments) {
		if (segment.end <= offset) continue;
		const start = Math.max(segment.start, offset);
		const ratio = segment.end > segment.start ? (start - segment.start) / (segment.end - segment.start) : 0;
		const from = segment.curve === 'linear' ? lerp(segment.from, segment.to, ratio) : segment.from;
		const time = startAt + (start - offset);
		param.setValueAtTime(from * baseGain, time);
		if (segment.curve === 'linear') {
			param.linearRampToValueAtTime(segment.to * baseGain, startAt + (segment.end - offset));
		}
		scheduled = true;
	}
	if (!scheduled) {
		param.setValueAtTime(baseGain, startAt);
	}
}

function concatChunks(chunks: Uint8Array[], total: number): Uint8Array {
	const out = new Uint8Array(total);
	let offset = 0;
	for (const chunk of chunks) {
		out.set(chunk, offset);
		offset += chunk.length;
	}
	return out;
}

/**
 * EditAudioEngine plays a set of tracks through a single AudioContext. All
 * tracks share the same start time so they stay synchronized. Silence regions
 * are applied as gain automation and never move the audio.
 */
export class EditAudioEngine {
	private ctx: AudioContext | null = null;
	private buffers = new Map<string, AudioBuffer>();
	private sources: AudioBufferSourceNode[] = [];
	private nodes: AudioNode[] = [];
	private startCtxTime = 0;
	private startOffset = 0;
	private pausedAt = 0;
	private timelineDuration = 0;
	private playing = false;
	private lastTracks: EngineTrack[] = [];

	get isPlaying(): boolean {
		return this.playing;
	}

	get duration(): number {
		return this.timelineDuration;
	}

	get currentTime(): number {
		if (!this.ctx || !this.playing) return this.pausedAt;
		const elapsed = this.ctx.currentTime - this.startCtxTime;
		return clamp(this.startOffset + elapsed, 0, this.timelineDuration);
	}

	isLoaded(trackId: string): boolean {
		return this.buffers.has(trackId);
	}

	bufferDuration(trackId: string): number | null {
		return this.buffers.get(trackId)?.duration ?? null;
	}

	unload(trackId: string): void {
		this.buffers.delete(trackId);
	}

	async ensureContext(): Promise<AudioContext> {
		if (!this.ctx) {
			const Ctor =
				window.AudioContext ??
				(window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
			if (!Ctor) {
				throw new Error('Este navegador no soporta Web Audio');
			}
			this.ctx = new Ctor();
		}
		if (this.ctx.state === 'suspended') {
			await Promise.race([
				this.ctx.resume(),
				new Promise<never>((_, reject) =>
					setTimeout(
						() =>
							reject(
								new Error(
									'El navegador no permite iniciar el audio. Revisa los permisos de sonido o el dispositivo de salida.',
								),
							),
						3000,
					),
				),
			]);
		}
		return this.ctx;
	}

	async loadTrack(track: EngineTrack, onProgress?: (progress: LoadProgress) => void): Promise<void> {
		if (this.buffers.has(track.id)) return;
		const res = await fetch(track.url);
		if (!res.ok) {
			throw new Error(`No se pudo cargar ${track.url} (HTTP ${res.status})`);
		}
		const total = Number(res.headers.get('content-length') ?? 0) || 0;
		let data: ArrayBuffer;
		if (res.body) {
			const reader = res.body.getReader();
			const chunks: Uint8Array[] = [];
			let received = 0;
			for (;;) {
				const { done, value } = await reader.read();
				if (done) break;
				if (value) {
					chunks.push(value);
					received += value.length;
					onProgress?.({ trackId: track.id, loaded: received, total });
				}
			}
			data = new Uint8Array(concatChunks(chunks, received)).buffer;
		} else {
			data = await res.arrayBuffer();
		}
		const ctx = await this.ensureContext();
		const buffer = await ctx.decodeAudioData(data.slice(0));
		this.buffers.set(track.id, buffer);
		onProgress?.({ trackId: track.id, loaded: total || data.byteLength, total: total || data.byteLength });
	}

	play(tracks: EngineTrack[], offset: number, duration: number): void {
		const ctx = this.ctx;
		if (!ctx) {
			throw new Error('El motor de audio no está preparado');
		}
		this.stopSources();
		this.lastTracks = tracks;
		this.timelineDuration = duration;
		this.startOffset = clamp(offset, 0, duration);
		this.startCtxTime = ctx.currentTime;
		const anySolo = tracks.some((track) => track.solo);

		for (const track of tracks) {
			const buffer = this.buffers.get(track.id);
			if (!buffer) continue;
			let trackOffset = this.startOffset;
			if (trackOffset >= buffer.duration - 1e-6) continue;
			if (trackOffset < 0) trackOffset = 0;

			const source = ctx.createBufferSource();
			source.buffer = buffer;
			const gain = ctx.createGain();
			source.connect(gain);

			let destination: AudioNode = gain;
			if (typeof ctx.createStereoPanner === 'function') {
				const panner = ctx.createStereoPanner();
				panner.pan.value = clamp(track.pan, -1, 1);
				gain.connect(panner);
				destination = panner;
				this.nodes.push(panner);
			}
			destination.connect(ctx.destination);

			const muted = track.mute || (anySolo && !track.solo);
			const baseGain = muted ? 0 : dbToLinear(track.gainDb);
			const segments = planGainSegments(track.regions, buffer.duration);
			scheduleGainSegments(gain.gain, segments, this.startCtxTime, trackOffset, baseGain);

			source.start(this.startCtxTime, trackOffset);
			this.sources.push(source);
			this.nodes.push(gain);
		}
		this.playing = true;
	}

	pause(): void {
		if (!this.playing) return;
		this.pausedAt = this.currentTime;
		this.stopSources();
		this.playing = false;
	}

	stop(): void {
		this.stopSources();
		this.playing = false;
		this.pausedAt = 0;
		this.startOffset = 0;
	}

	seek(time: number): void {
		const wasPlaying = this.playing;
		this.stopSources();
		this.playing = false;
		this.pausedAt = clamp(time, 0, this.timelineDuration);
		if (wasPlaying) {
			this.play(this.lastTracks, this.pausedAt, this.timelineDuration);
		}
	}

	destroy(): void {
		this.stop();
		this.buffers.clear();
		if (this.ctx) {
			void this.ctx.close();
			this.ctx = null;
		}
	}

	private stopSources(): void {
		for (const source of this.sources) {
			try {
				source.stop();
			} catch {
				// Already stopped: ignore.
			}
			try {
				source.disconnect();
			} catch {
				// Ignore disconnect errors on already-detached nodes.
			}
		}
		for (const node of this.nodes) {
			try {
				node.disconnect();
			} catch {
				// Ignore.
			}
		}
		this.sources = [];
		this.nodes = [];
	}
}
