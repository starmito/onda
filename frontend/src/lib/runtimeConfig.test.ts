import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import {
  defaultLocalUrl,
  loadRuntimeSettings,
  saveRuntimeSettings,
} from './runtimeConfig';

function stubTauri(loadResult: unknown) {
  const invoke = vi.fn((cmd: string) => {
    if (cmd === 'load_settings') return Promise.resolve(loadResult);
    return Promise.resolve(undefined);
  });
  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: { invoke },
  };
  return invoke;
}

beforeEach(() => {
  vi.unstubAllEnvs();
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

describe('defaultLocalUrl', () => {
  it('en desarrollo apunta al banco :3001', () => {
    vi.stubEnv('DEV', true);
    expect(defaultLocalUrl()).toBe('http://127.0.0.1:3001');
  });

  it('en producción apunta al servidor :3000', () => {
    vi.stubEnv('DEV', false);
    expect(defaultLocalUrl()).toBe('http://127.0.0.1:3000');
  });
});

describe('saveRuntimeSettings', () => {
  it('en dev rechaza una URL de producción :3000 y no llama a invoke', async () => {
    vi.stubEnv('DEV', true);
    const invoke = stubTauri(null);

    await expect(
      saveRuntimeSettings({
        server_url: 'http://127.0.0.1:3000',
        server_token: '',
        mode: 'server',
      }),
    ).rejects.toThrow(':3001');

    expect(invoke).not.toHaveBeenCalled();
  });

  it('en dev permite el banco :3001', async () => {
    vi.stubEnv('DEV', true);
    const invoke = stubTauri(null);

    await saveRuntimeSettings({
      server_url: 'http://127.0.0.1:3001',
      server_token: '',
      mode: 'server',
    });

    expect(invoke).toHaveBeenCalledWith('save_settings', {
      settings: {
        server_url: 'http://127.0.0.1:3001',
        server_token: '',
        mode: 'server',
      },
    });
  });
});

describe('loadRuntimeSettings', () => {
  it('en dev corrige y persiste una URL de producción :3000', async () => {
    vi.stubEnv('DEV', true);
    const invoke = stubTauri({
      server_url: 'http://127.0.0.1:3000',
      server_token: '',
      mode: 'server',
    });

    const settings = await loadRuntimeSettings();

    expect(settings?.server_url).toBe('http://127.0.0.1:3001');
    expect(invoke).toHaveBeenCalledWith('save_settings', {
      settings: {
        server_url: 'http://127.0.0.1:3001',
        server_token: '',
        mode: 'server',
      },
    });
  });

  it('en dev deja intacta una URL del banco :3001', async () => {
    vi.stubEnv('DEV', true);
    const invoke = stubTauri({
      server_url: 'http://127.0.0.1:3001',
      server_token: '',
      mode: 'server',
    });

    const settings = await loadRuntimeSettings();

    expect(settings?.server_url).toBe('http://127.0.0.1:3001');
    expect(invoke.mock.calls.filter((call) => call[0] === 'save_settings')).toHaveLength(0);
  });
});
