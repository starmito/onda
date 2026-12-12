import { describe, expect, it } from 'vitest';
import {
	DEFAULT_FADE,
	dbToLinear,
	gainEnvelope,
	normalizeRegions,
	planGainSegments,
	silenceSegments,
	type EditProject,
	type Region,
	type Track,
} from './model';

function region(partial: Partial<Region> & Pick<Region, 'start' | 'end'>): Region {
	return {
		id: partial.id ?? `${partial.start}-${partial.end}`,
		start: partial.start,
		end: partial.end,
		action: partial.action ?? 'silence',
		fadeIn: partial.fadeIn ?? DEFAULT_FADE,
		fadeOut: partial.fadeOut ?? DEFAULT_FADE,
	};
}

function track(regions: Region[]): Track {
	return {
		id: 't1',
		name: 'Vocals',
		source: { song: 'cancion', subgroup: null, stem: 'vocals.wav' },
		gainDb: 0,
		pan: 0,
		mute: false,
		solo: false,
		regions,
	};
}

function project(tracks: Track[], duration = 10): EditProject {
	return {
		schema: 1,
		id: 'p1',
		name: 'Demo',
		sampleRate: 44100,
		duration,
		tracks,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
	};
}

function assertCoverage(segments: ReturnType<typeof planGainSegments>, duration: number) {
	expect(segments.length).toBeGreaterThan(0);
	expect(segments[0].start).toBeCloseTo(0, 9);
	expect(segments[segments.length - 1].end).toBeCloseTo(duration, 9);
	for (let i = 0; i < segments.length; i++) {
		expect(segments[i].end).toBeGreaterThan(segments[i].start);
		if (i > 0) {
			expect(segments[i].start).toBeCloseTo(segments[i - 1].end, 9);
		}
	}
}

describe('normalizeRegions', () => {
	it('orders regions and clamps them to the timeline', () => {
		const result = normalizeRegions([region({ start: 8, end: 12 }), region({ start: -1, end: 2 })], 10);
		expect(result.map((r) => [r.start, r.end])).toEqual([
			[0, 2],
			[8, 10],
		]);
	});

	it('drops empty or invalid regions', () => {
		expect(normalizeRegions([region({ start: 4, end: 4 }), region({ start: 5, end: 3 })], 10)).toEqual([]);
	});

	it('merges overlapping regions with the same action', () => {
		const result = normalizeRegions(
			[region({ id: 'a', start: 1, end: 4 }), region({ id: 'b', start: 3, end: 6 })],
			10,
		);
		expect(result).toHaveLength(1);
		expect(result[0].start).toBe(1);
		expect(result[0].end).toBe(6);
	});

	it('does not merge regions with different actions', () => {
		const result = normalizeRegions(
			[region({ start: 1, end: 4, action: 'silence' }), region({ start: 3, end: 6, action: 'play' })],
			10,
		);
		expect(result).toHaveLength(2);
	});

	it('does not mutate the input array or region objects', () => {
		const original = [region({ start: 5, end: 8 })];
		const snapshot = JSON.parse(JSON.stringify(original));
		normalizeRegions(original, 10);
		expect(original).toEqual(snapshot);
	});
});

describe('silenceSegments', () => {
	it('returns only normalized silence regions', () => {
		const t = track([
			region({ start: 1, end: 3, action: 'play' }),
			region({ start: 4, end: 7, action: 'silence' }),
		]);
		const result = silenceSegments(t, 10);
		expect(result).toHaveLength(1);
		expect(result[0].action).toBe('silence');
		expect(result[0].start).toBe(4);
		expect(result[0].end).toBe(7);
	});
});

describe('planGainSegments', () => {
	it('covers the whole timeline with a single hold when there are no regions', () => {
		const segments = planGainSegments([], 10);
		assertCoverage(segments, 10);
		expect(segments).toEqual([{ start: 0, end: 10, from: 1, to: 1, curve: 'hold' }]);
	});

	it('covers the timeline around a middle silence with fades', () => {
		const segments = planGainSegments([region({ start: 2, end: 5, fadeIn: 0.1, fadeOut: 0.2 })], 10);
		assertCoverage(segments, 10);
		expect(segments[0]).toMatchObject({ start: 0, end: 2, from: 1, to: 1 });
		expect(segments).toContainEqual({ start: 2, end: 2.1, from: 1, to: 0, curve: 'linear' });
		expect(segments).toContainEqual({ start: 2.1, end: 4.8, from: 0, to: 0, curve: 'hold' });
		expect(segments).toContainEqual({ start: 4.8, end: 5, from: 0, to: 1, curve: 'linear' });
	});

	it('covers the timeline when silence starts at zero', () => {
		const segments = planGainSegments([region({ start: 0, end: 2, fadeIn: 0.05, fadeOut: 0.05 })], 10);
		assertCoverage(segments, 10);
		expect(segments[0]).toMatchObject({ start: 0, from: 1, to: 0 });
	});

	it('covers the timeline when silence reaches the end', () => {
		const segments = planGainSegments([region({ start: 8, end: 10, fadeIn: 0.05, fadeOut: 0.05 })], 10);
		assertCoverage(segments, 10);
		expect(segments[segments.length - 1]).toMatchObject({ end: 10, from: 0, to: 1 });
	});

	it('clamps fades longer than the region', () => {
		const segments = planGainSegments([region({ start: 4, end: 5, fadeIn: 5, fadeOut: 5 })], 10);
		assertCoverage(segments, 10);
		expect(segments.every((segment) => segment.start >= 4 - 1e-9 && segment.end <= 5 + 1e-9 || segment.end <= 4 || segment.start >= 5)).toBe(true);
	});

	it('covers the timeline across several silence regions', () => {
		const segments = planGainSegments(
			[region({ start: 1, end: 2 }), region({ start: 5, end: 6 }), region({ start: 9, end: 10 })],
			10,
		);
		assertCoverage(segments, 10);
	});
});

describe('gainEnvelope', () => {
	it('starts at 0 and ends at duration', () => {
		const envelope = gainEnvelope(track([region({ start: 3, end: 6, fadeIn: 0.1, fadeOut: 0.1 })]), 10);
		expect(envelope[0].time).toBe(0);
		expect(envelope[envelope.length - 1].time).toBe(10);
	});

	it('reaches zero gain inside a silence region', () => {
		const envelope = gainEnvelope(track([region({ start: 3, end: 6, fadeIn: 0.1, fadeOut: 0.1 })]), 10);
		const inside = envelope.filter((point) => point.time >= 3.1 - 1e-9 && point.time <= 5.9 + 1e-9);
		expect(inside.some((point) => point.gain === 0)).toBe(true);
	});

	it('returns a flat full-gain envelope without regions', () => {
		expect(gainEnvelope(track([]), 10)).toEqual([
			{ time: 0, gain: 1 },
			{ time: 10, gain: 1 },
		]);
	});
});

describe('duration invariant', () => {
	it('never changes the project duration through region operations', () => {
		const regions = [region({ start: 1, end: 12 }), region({ start: -2, end: 4 })];
		const p = project([track(regions)], 10);
		const before = p.duration;
		const t = p.tracks[0];

		normalizeRegions(t.regions, p.duration);
		silenceSegments(t, p.duration);
		gainEnvelope(t, p.duration);
		planGainSegments(t.regions, p.duration);

		expect(p.duration).toBe(before);
		expect(t.regions).toBe(regions);
	});
});

describe('dbToLinear', () => {
	it('maps 0 dB to unity and -6 dB to roughly half', () => {
		expect(dbToLinear(0)).toBe(1);
		expect(dbToLinear(-6)).toBeCloseTo(0.501, 2);
	});
});

describe('region actions', () => {
	it('never mutes audio because of a "play" region', () => {
		const segments = planGainSegments(
			[
				region({ start: 1, end: 3, action: 'play' }),
				region({ start: 6, end: 8, action: 'silence' }),
			],
			10,
		);
		assertCoverage(segments, 10);
		const ramps = segments.filter((s) => s.curve === 'linear' && (s.from === 0 || s.to === 0));
		expect(ramps).toHaveLength(2); // fade-in down + fade-out up of the real silence
		expect(segments.filter((s) => s.start === 1 && s.end === 3)).toHaveLength(0);
	});
});
