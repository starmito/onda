import { describe, expect, it, vi } from 'vitest';
import { EditAudioEngine, scheduleGainSegments } from './engine';
import { planGainSegments, type Region } from './model';

class FakeAudioParam {
	calls: Array<{ kind: 'set' | 'ramp'; value: number; time: number }> = [];

	setValueAtTime(value: number, time: number): void {
		this.calls.push({ kind: 'set', value, time });
	}

	linearRampToValueAtTime(value: number, time: number): void {
		this.calls.push({ kind: 'ramp', value, time });
	}
}

function region(partial: Partial<Region> & Pick<Region, 'start' | 'end'>): Region {
	return {
		id: 'r',
		start: partial.start,
		end: partial.end,
		action: 'silence',
		fadeIn: partial.fadeIn ?? 0.1,
		fadeOut: partial.fadeOut ?? 0.1,
	};
}

describe('scheduleGainSegments', () => {
	it('schedules a hold at full gain when there is no silence', () => {
		const param = new FakeAudioParam();
		const segments = planGainSegments([], 10);
		scheduleGainSegments(param, segments, 5, 0, 1);
		expect(param.calls).toEqual([{ kind: 'set', value: 1, time: 5 }]);
	});

	it('ramps down to zero and back to full gain', () => {
		const param = new FakeAudioParam();
		const segments = planGainSegments([region({ start: 2, end: 4, fadeIn: 0.5, fadeOut: 0.5 })], 10);
		scheduleGainSegments(param, segments, 0, 0, 1);

		const ramps = param.calls.filter((call) => call.kind === 'ramp');
		expect(ramps).toEqual([
			{ kind: 'ramp', value: 0, time: 2.5 },
			{ kind: 'ramp', value: 1, time: 4 },
		]);
		expect(param.calls).toContainEqual({ kind: 'set', value: 0, time: 2.5 });
	});

	it('applies the base gain multiplier and skips segments before the offset', () => {
		const param = new FakeAudioParam();
		const segments = planGainSegments([region({ start: 2, end: 4, fadeIn: 0.5, fadeOut: 0.5 })], 10);
		scheduleGainSegments(param, segments, 100, 3, 0.5);

		// Playback starts at t=3, inside the silence hold: gain must be 0.
		expect(param.calls[0]).toEqual({ kind: 'set', value: 0, time: 100 });
		// The fade-out ramp reaches full gain one second after playback starts.
		expect(param.calls).toContainEqual({ kind: 'ramp', value: 0.5, time: 101 });
		expect(param.calls[param.calls.length - 1]).toEqual({ kind: 'set', value: 0.5, time: 101 });
	});

	it('schedules full gain when playback starts after the silence', () => {
		const param = new FakeAudioParam();
		const segments = planGainSegments([region({ start: 1, end: 2, fadeIn: 0.1, fadeOut: 0.1 })], 10);
		scheduleGainSegments(param, segments, 50, 5, 1);
		expect(param.calls).toEqual([{ kind: 'set', value: 1, time: 50 }]);
	});

	it('no se queda colgado si el navegador no deja arrancar el audio', async () => {
		vi.useFakeTimers();
		try {
			const engine = new EditAudioEngine();
			(engine as unknown as { ctx: unknown }).ctx = {
				state: 'suspended',
				resume: () => new Promise<void>(() => {}),
			};

			const pending = engine.ensureContext();
			const expectation = expect(pending).rejects.toThrow('no permite iniciar el audio');
			await vi.advanceTimersByTimeAsync(3100);
			await expectation;
		} finally {
			vi.useRealTimers();
		}
	});
});
