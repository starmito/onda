import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount } from 'svelte';
import SystemSettings from './SystemSettings.svelte';

let target: HTMLDivElement;
let invokeMock: ReturnType<typeof vi.fn>;

const flush = () => new Promise((resolve) => setTimeout(resolve, 20));

function stubTauri(mode: 'local' | 'server') {
  invokeMock = vi.fn((cmd: string) => {
    if (cmd === 'load_settings') {
      return Promise.resolve({
        server_url: 'http://127.0.0.1:3001',
        server_token: '',
        mode,
      });
    }
    return Promise.resolve(undefined);
  });
  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: { invoke: invokeMock },
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  target = document.createElement('div');
  document.body.appendChild(target);
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('sin servidor'))));
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('SystemSettings', () => {
  it('en modo local no llama al servidor y avisa', async () => {
    stubTauri('local');
    const app = mount(SystemSettings, { target });
    await flush();

    expect(globalThis.fetch).not.toHaveBeenCalled();
    const notice = target.querySelector('.server-only-notice') as HTMLElement | null;
    expect(notice).not.toBeNull();
    expect(notice?.textContent).toContain('solo aplican cuando la inferencia se ejecuta en un servidor');

    unmount(app);
  });
});
