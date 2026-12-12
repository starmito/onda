import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount, unmount } from 'svelte';
import HelpPage from './HelpPage.svelte';

const health = {
	version: 'v3.5.21',
	backend: { version: 'v3.5.21', ok: true },
	frontend: { version: 'v3.5.21', ok: true },
	pipeline: { version: 'v3.5.21', ok: true },
	gpu: { ok: true, name: 'NVIDIA GeForce RTX 3070', total_mb: 8192, used_mb: 700, free_mb: 7492, temperature_c: 45, type: 'cuda', usable_by_torch: true },
	disk: { ok: true, free_mb: 100000 },
	onnxruntime: { available: true, cuda: true, version: '1.30.0', providers: ['CUDAExecutionProvider'], verification: 'ok' },
};

describe('HelpPage', () => {
	let target: HTMLElement;

	beforeEach(() => {
		target = document.createElement('div');
		document.body.appendChild(target);
		vi.stubGlobal(
			'fetch',
			vi.fn().mockResolvedValue({
				ok: true,
				json: async () => health,
			}),
		);
	});

	afterEach(() => {
		vi.unstubAllGlobals();
		target.remove();
	});

	it('enlaza al repositorio del proyecto en GitHub', () => {
		const app = mount(HelpPage, { target });
		const link = target.querySelector('a.about-link') as HTMLAnchorElement | null;
		expect(link).not.toBeNull();
		expect(link?.getAttribute('href')).toBe('https://github.com/starmito/onda');
		expect(link?.getAttribute('target')).toBe('_blank');
		expect(link?.getAttribute('rel')).toContain('noopener');
		unmount(app);
	});
});
