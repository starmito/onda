export type RegionAction = 'play' | 'silence';

export interface Region {
	id: string;
	start: number;
	end: number;
	action: RegionAction;
	fadeIn: number;
	fadeOut: number;
}

export interface TrackSource {
	song: string;
	subgroup: string | null;
	stem: string;
}

export interface Track {
	id: string;
	name: string;
	source: TrackSource;
	gainDb: number;
	pan: number;
	mute: boolean;
	solo: boolean;
	regions: Region[];
}

export interface EditProject {
	schema: 1;
	id: string;
	name: string;
	sampleRate: number;
	duration: number;
	tracks: Track[];
	createdAt: string;
	updatedAt: string;
}

export interface EnvelopePoint {
	time: number;
	gain: number;
}

export interface GainSegment {
	start: number;
	end: number;
	from: number;
	to: number;
	curve: 'linear' | 'hold';
}

/** Default anti-click fade for silence regions, in seconds. */
export const DEFAULT_FADE = 0.008;

const EPS = 1e-9;

export function clamp(value: number, min: number, max: number): number {
	if (Number.isNaN(value)) return min;
	return Math.min(max, Math.max(min, value));
}

function isFiniteNumber(value: number): boolean {
	return typeof value === 'number' && Number.isFinite(value);
}

/**
 * normalizeRegions orders regions by start time, clamps them to the project
 * timeline, drops empty/invalid ranges and merges same-action overlaps.
 *
 * It always returns a new array; the input (and therefore the project duration)
 * is never mutated.
 */
export function normalizeRegions(regions: Region[], duration: number): Region[] {
	if (!Array.isArray(regions) || !isFiniteNumber(duration) || duration <= 0) {
		return [];
	}

	const cleaned: Region[] = [];
	for (const region of regions) {
		if (!region || (region.action !== 'play' && region.action !== 'silence')) continue;
		const start = clamp(region.start, 0, duration);
		const end = clamp(region.end, 0, duration);
		if (!isFiniteNumber(start) || !isFiniteNumber(end) || end - start <= EPS) continue;
		cleaned.push({
			id: region.id,
			start,
			end,
			action: region.action,
			fadeIn: isFiniteNumber(region.fadeIn) ? Math.max(0, region.fadeIn) : 0,
			fadeOut: isFiniteNumber(region.fadeOut) ? Math.max(0, region.fadeOut) : 0,
		});
	}

	cleaned.sort((a, b) => (a.start === b.start ? a.end - b.end : a.start - b.start));

	const merged: Region[] = [];
	for (const region of cleaned) {
		const last = merged[merged.length - 1];
		if (last && last.action === region.action && region.start <= last.end + EPS) {
			last.end = Math.max(last.end, region.end);
			// Keep the fade-out of the region that extends furthest.
			if (region.end >= last.end) {
				last.fadeOut = region.fadeOut;
			}
			continue;
		}
		merged.push({ ...region });
	}
	return merged;
}

/** Returns the normalized silence segments of a track. */
export function silenceSegments(track: Track, duration: number): Region[] {
	const list = (track?.regions ?? []).filter((region) => region.action === 'silence');
	return normalizeRegions(list, duration);
}

function silenceGainEnvelope(regions: Region[], duration: number): EnvelopePoint[] {
	const segments = planGainSegments(regions, duration);
	const points: EnvelopePoint[] = [];
	const push = (time: number, gain: number) => {
		const t = clamp(time, 0, duration);
		const g = clamp(gain, 0, 1);
		const last = points[points.length - 1];
		if (last && Math.abs(last.time - t) <= EPS) {
			last.gain = g;
			return;
		}
		points.push({ time: t, gain: g });
	};
	for (const segment of segments) {
		push(segment.start, segment.from);
		push(segment.end, segment.to);
	}
	if (points.length === 0) {
		return [
			{ time: 0, gain: 1 },
			{ time: duration, gain: 1 },
		];
	}
	if (points[0].time > 0) points.unshift({ time: 0, gain: 1 });
	const last = points[points.length - 1];
	if (last.time < duration) points.push({ time: duration, gain: 1 });
	return points;
}

/**
 * gainEnvelope returns the automation points for a track: a list of
 * `{ time, gain }` pairs covering the whole `[0, duration]` timeline. Silence
 * regions produce linear fades down/up around a zero-gain hold.
 */
export function gainEnvelope(track: Track, duration: number): EnvelopePoint[] {
	return silenceGainEnvelope((track?.regions ?? []).filter((r) => r.action === 'silence'), duration);
}

/**
 * planGainSegments converts the silence regions of a track into contiguous
 * gain segments that cover `[0, duration]` with no gaps and no overlaps.
 * Each segment ramps from `from` to `to` over `[start, end]`.
 */
export function planGainSegments(regions: Region[], duration: number): GainSegment[] {
	if (!isFiniteNumber(duration) || duration <= 0) return [];
	// Only silence regions change the envelope. A "play" region is either
	// redundant or, later, an explicit restore; it must never mute audio.
	const segments = normalizeRegions(
		regions.filter((region) => region.action === 'silence'),
		duration,
	);
	const out: GainSegment[] = [];
	let cursor = 0;

	for (const segment of segments) {
		if (segment.start > cursor + EPS) {
			out.push({ start: cursor, end: segment.start, from: 1, to: 1, curve: 'hold' });
			cursor = segment.start;
		}
		const length = segment.end - segment.start;
		const fadeIn = clamp(segment.fadeIn, 0, length);
		const fadeOut = clamp(segment.fadeOut, 0, length - fadeIn);

		if (fadeIn > EPS) {
			out.push({ start: segment.start, end: segment.start + fadeIn, from: 1, to: 0, curve: 'linear' });
		}
		const holdStart = segment.start + fadeIn;
		const holdEnd = segment.end - fadeOut;
		if (holdEnd > holdStart + EPS) {
			out.push({ start: holdStart, end: holdEnd, from: 0, to: 0, curve: 'hold' });
		}
		if (fadeOut > EPS) {
			out.push({ start: segment.end - fadeOut, end: segment.end, from: 0, to: 1, curve: 'linear' });
		}
		cursor = segment.end;
	}

	if (cursor < duration - EPS) {
		out.push({ start: cursor, end: duration, from: 1, to: 1, curve: 'hold' });
	}
	if (out.length === 0) {
		out.push({ start: 0, end: duration, from: 1, to: 1, curve: 'hold' });
	}
	return out;
}

/** Converts a gain in decibels to a linear multiplier. */
export function dbToLinear(db: number): number {
	if (!isFiniteNumber(db)) return 1;
	return Math.pow(10, db / 20);
}

/** Interpolates between two values by ratio (0..1). */
export function lerp(from: number, to: number, ratio: number): number {
	return from + (to - from) * clamp(ratio, 0, 1);
}
