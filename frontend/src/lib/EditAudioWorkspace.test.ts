import { describe, expect, it, vi } from 'vitest';
import { mount, tick } from 'svelte';
import EditAudioWorkspace from './EditAudioWorkspace.svelte';
import type { EditProject } from './editAudio/model';
import type { EditSourcesResponse } from './editAudio/api';

vi.mock('wavesurfer.js', () => ({
	default: {
		create: () => ({
			load: () => {},
			destroy: () => {},
			on: () => () => {},
			getDuration: () => 10,
		}),
	},
}));

function makeProject(): EditProject {
	return {
		schema: 1,
		id: 'p1',
		name: 'Demo',
		sampleRate: 44100,
		duration: 10,
		tracks: [
			{
				id: 't1',
				name: 'Vocals',
				source: { song: 'cancion', subgroup: null, stem: 'vocals.wav' },
				gainDb: 0,
				pan: 0,
				mute: false,
				solo: false,
				regions: [],
			},
		],
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
	};
}

function makeSources(): EditSourcesResponse {
	return {
		songs: [
			{
				song: 'cancion',
				subgroups: [
					{
						name: 'Original',
						stems: [{ stem: 'vocals.wav', duration: 10, url: '/audio/vocals.wav' }],
					},
				],
			},
		],
	};
}

function dispatchPointer(target: Element, type: string, clientX: number) {
	const event = new MouseEvent(type, { clientX, bubbles: true, cancelable: true });
	target.dispatchEvent(event);
}

describe('EditAudioWorkspace', () => {
	it('creates a silence region without changing the duration', async () => {
		const project = makeProject();
		const onchange = vi.fn();
		const target = document.createElement('div');
		document.body.appendChild(target);

		mount(EditAudioWorkspace, {
			target,
			props: {
				project,
				sources: makeSources(),
				status: 'Guardado',
				saving: false,
				onchange,
				onsave: () => {},
				onsaveas: () => {},
				onnotify: () => {},
			},
		});
		await tick();

		const silenceButton = Array.from(target.querySelectorAll('button')).find((button) =>
			button.textContent?.includes('Silenciar'),
		);
		expect(silenceButton).toBeTruthy();
		silenceButton!.dispatchEvent(new MouseEvent('click', { bubbles: true }));

		const overlay = target.querySelector('[data-testid="lane-overlay-t1"]') as HTMLElement;
		expect(overlay).toBeTruthy();
		overlay.getBoundingClientRect = () =>
			({ left: 0, right: 1000, top: 0, bottom: 88, width: 1000, height: 88, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;

		dispatchPointer(overlay, 'pointerdown', 250);
		dispatchPointer(overlay, 'pointermove', 500);
		dispatchPointer(overlay, 'pointerup', 500);
		await tick();

		expect(onchange).toHaveBeenCalled();
		const next = onchange.mock.calls[0][0] as EditProject;
		expect(next.duration).toBe(10);
		expect(next.tracks[0].regions).toHaveLength(1);
		const region = next.tracks[0].regions[0];
		expect(region.action).toBe('silence');
		expect(region.start).toBeCloseTo(2.5, 3);
		expect(region.end).toBeCloseTo(5, 3);

		const painted = target.querySelector('.region-silence');
		expect(painted).toBeTruthy();
		expect(target.querySelectorAll('.region-silence').length).toBe(1);
	});

	it('removes the selected region with the Delete key', async () => {
		const project = makeProject();
		const onchange = vi.fn();
		const target = document.createElement('div');
		document.body.appendChild(target);

		mount(EditAudioWorkspace, {
			target,
			props: {
				project,
				sources: makeSources(),
				status: 'Guardado',
				saving: false,
				onchange,
				onsave: () => {},
				onsaveas: () => {},
				onnotify: () => {},
			},
		});
		await tick();

		Array.from(target.querySelectorAll('button'))
			.find((button) => button.textContent?.includes('Silenciar'))!
			.dispatchEvent(new MouseEvent('click', { bubbles: true }));

		const overlay = target.querySelector('[data-testid="lane-overlay-t1"]') as HTMLElement;
		overlay.getBoundingClientRect = () =>
			({ left: 0, right: 1000, top: 0, bottom: 88, width: 1000, height: 88, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;
		dispatchPointer(overlay, 'pointerdown', 100);
		dispatchPointer(overlay, 'pointermove', 300);
		dispatchPointer(overlay, 'pointerup', 300);
		await tick();

		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete', bubbles: true }));
		await tick();

		const last = onchange.mock.calls[onchange.mock.calls.length - 1][0] as EditProject;
		expect(last.duration).toBe(10);
		expect(last.tracks[0].regions).toHaveLength(0);
		expect(target.querySelector('.region-silence')).toBeFalsy();
	});
});
