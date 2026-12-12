import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount, tick } from 'svelte';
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
      server_url: 'http://192.168.1.87:8080',
      server_token: 'token-guardado',
      mode: 'local',
    });

    const app = render();
    await flush();

    const select = target.querySelector('.select-root.text-input .select-trigger') as HTMLButtonElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;

    expect(select.textContent?.trim()).toBe('Local');
    expect(url.value).toBe('http://127.0.0.1:3001');
    expect(token.value).toBe('');
    expect(url.disabled).toBe(true);
    expect(token.disabled).toBe(true);

    unmount(app);
  });

  it('en modo servidor habilita URL y token', async () => {
    stubTauri({
      server_url: 'http://192.168.1.87:8080',
      server_token: 'token-guardado',
      mode: 'server',
    });

    const app = render();
    await flush();

    const select = target.querySelector('.select-root.text-input .select-trigger') as HTMLButtonElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;

    expect(select.textContent?.trim()).toBe('Servidor');
    expect(url.value).toBe('http://192.168.1.87:8080');
    expect(token.value).toBe('token-guardado');
    expect(url.disabled).toBe(false);
    expect(token.disabled).toBe(false);

    unmount(app);
  });

  it('al pasar a servidor habilita los campos sin guardar automáticamente', async () => {
    stubTauri(null);

    const app = render();
    await flush();

    const trigger = target.querySelector('.select-root.text-input .select-trigger') as HTMLButtonElement;
    trigger.click();
    await tick();
    const serverOption = Array.from(target.querySelectorAll('[role="option"]')).find(
      (el) => (el as HTMLElement).dataset.value === 'server',
    ) as HTMLButtonElement | undefined;
    serverOption?.click();
    await flush();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;
    expect(url.disabled).toBe(false);
    expect(token.disabled).toBe(false);

    expect(saveCalls().length).toBe(0);

    unmount(app);
  });

  it('el botón Guardar persiste los cambios manuales de URL y token', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:8080', server_token: '', mode: 'server' });

    const app = render();
    await flush();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    const token = target.querySelector('input[type="password"]') as HTMLInputElement;
    url.value = 'http://10.0.0.5:8080';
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
      server_url: 'http://10.0.0.5:8080',
      server_token: 'nuevo-token',
    });

    unmount(app);
  });

  it('el aviso Guardado caduca a los 2 segundos', async () => {
    vi.useFakeTimers();
    try {
      stubTauri({ server_url: 'http://192.168.1.87:8080', server_token: '', mode: 'server' });

      const app = render();
      await vi.advanceTimersByTimeAsync(0);

      const button = target.querySelector('.btn-save') as HTMLButtonElement;
      button.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(target.querySelector('.save-ok')).not.toBeNull();

      await vi.advanceTimersByTimeAsync(2000);
      expect(target.querySelector('.save-ok')).toBeNull();

      unmount(app);
    } finally {
      vi.useRealTimers();
    }
  });

  it('editar la URL oculta el aviso Guardado', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:8080', server_token: '', mode: 'server' });

    const app = render();
    await flush();

    const button = target.querySelector('.btn-save') as HTMLButtonElement;
    button.click();
    await flush();
    expect(target.querySelector('.save-ok')).not.toBeNull();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    url.value = 'http://10.0.0.9:8080';
    url.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();

    expect(target.querySelector('.save-ok')).toBeNull();

    unmount(app);
  });

  it('un modo inválido o vacío se normaliza a local', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:8080', server_token: 'x', mode: '' });

    const app = render();
    await flush();

    const select = target.querySelector('.select-root.text-input .select-trigger') as HTMLButtonElement;
    const url = target.querySelector('input[type="url"]') as HTMLInputElement;

    expect(select.textContent?.trim()).toBe('Local');
    expect(url.value).toBe('http://127.0.0.1:3001');
    expect(url.disabled).toBe(true);

    unmount(app);
  });

  it('en desarrollo usa el banco :3001 como URL local', async () => {
    stubTauri({ server_url: 'http://192.168.1.87:8080', server_token: '', mode: 'local' });

    const app = render();
    await flush();

    const url = target.querySelector('input[type="url"]') as HTMLInputElement;
    expect(url.value).toBe('http://127.0.0.1:3001');

    unmount(app);
  });

  it('en desarrollo muestra el aviso del banco de pruebas', async () => {
    stubTauri(null);

    const app = render();
    await flush();

    const notice = target.querySelector('.dev-notice') as HTMLElement | null;
    expect(notice).not.toBeNull();
    expect(notice?.textContent).toContain('banco de pruebas');
    expect(notice?.textContent).toContain(':3001');
    expect(notice?.textContent).toContain(':3000');

    unmount(app);
  });
});
