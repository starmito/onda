import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount } from 'svelte';
import AppSettings from './AppSettings.svelte';

interface SavedPayload {
  mode: string;
  server_url: string;
  server_token: string;
}

let invokeMock: ReturnType<typeof vi.fn>;
let target: HTMLDivElement;

function stubTauri(loadResult: unknown) {
  invokeMock = vi.fn((cmd: string) => {
    if (cmd === 'load_settings') return Promise.resolve(loadResult);
    return Promise.resolve(undefined);
  });
  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: { invoke: invokeMock },
  };
}

function saveCalls(): SavedPayload[] {
  return invokeMock.mock.calls
    .filter((call) => call[0] === 'save_settings')
    .map((call) => (call[1] as { settings: SavedPayload }).settings);
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 20));

function render() {
  return mount(AppSettings, { target });
}

beforeEach(() => {
  document.body.innerHTML = '';
  target = document.createElement('div');
  document.body.appendChild(target);
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.restoreAllMocks();
});

describe('AppSettings', () => {
  it('en modo local fija URL/token y el selector nunca queda vacío', async () => {
    stubTauri({
      server_url: 'http://192.168.1.87:3000',
      server_token: 'token-guardado',
      mode: 'local',
    });

    const app = render();
    await flush();

    const select = target.querySelector('select.text-input') as HTMLSelectElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;

    expect(select.value).toBe('local');
    expect(url.value).toBe('http://127.0.0.1:3000');
    expect(token.value).toBe('');
    expect(url.disabled).toBe(true);
    expect(token.disabled).toBe(true);

    unmount(app);
  });

  it('en modo servidor habilita URL y token', async () => {
    stubTauri({
      server_url: 'http://192.168.1.87:3000',
      server_token: 'token-guardado',
      mode: 'server',
    });

    const app = render();
    await flush();

    const select = target.querySelector('select.text-input') as HTMLSelectElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;

    expect(select.value).toBe('server');
    expect(url.value).toBe('http://192.168.1.87:3000');
    expect(token.value).toBe('token-guardado');
    expect(url.disabled).toBe(false);
    expect(token.disabled).toBe(false);

    unmount(app);
  });

  it('al pasar a servidor habilita los campos y guarda el modo automáticamente', async () => {
    stubTauri(null);

    const app = render();
    await flush();

    const select = target.querySelector('select.text-input') as HTMLSelectElement;
    select.value = 'server';
    select.dispatchEvent(new Event('change', { bubbles: true }));
    await flush();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;
    expect(url.disabled).toBe(false);
    expect(token.disabled).toBe(false);

    const saved = saveCalls();
    expect(saved.length).toBeGreaterThanOrEqual(1);
    expect(saved[saved.length - 1]).toEqual({
      mode: 'server',
      server_url: 'http://127.0.0.1:3000',
      server_token: '',
    });

    unmount(app);
  });

  it('el botón Guardar persiste los cambios manuales de URL y token', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:3000', server_token: '', mode: 'server' });

    const app = render();
    await flush();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;
    url.value = 'http://10.0.0.5:3000';
    url.dispatchEvent(new Event('input', { bubbles: true }));
    token.value = 'nuevo-token';
    token.dispatchEvent(new Event('input', { bubbles: true }));

    const button = target.querySelector('.btn-save') as HTMLButtonElement;
    button.click();
    await flush();

    const saved = saveCalls();
    expect(saved.length).toBeGreaterThanOrEqual(1);
    expect(saved[saved.length - 1]).toEqual({
      mode: 'server',
      server_url: 'http://10.0.0.5:3000',
      server_token: 'nuevo-token',
    });

    unmount(app);
  });

  it('un modo inválido o vacío se normaliza a local', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:3000', server_token: 'x', mode: '' });

    const app = render();
    await flush();

    const select = target.querySelector('select.text-input') as HTMLSelectElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;

    expect(select.value).toBe('local');
    expect(url.value).toBe('http://127.0.0.1:3000');
    expect(url.disabled).toBe(true);

    unmount(app);
  });
});
