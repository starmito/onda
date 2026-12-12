import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount } from 'svelte';
import StoragePanel from './StoragePanel.svelte';

let target: HTMLDivElement;
let invokeMock: ReturnType<typeof vi.fn>;

const STORAGE = {
  root_dir: '/home/onda/Onda',
  input_dir: '/home/onda/Onda/input',
  stems_dir: '/home/onda/Onda/stems',
  input_rubberband_dir: '/home/onda/Onda/input_rubberband',
  projects_dir: '/home/onda/Onda/projects',
  exports_dir: '/home/onda/Onda/exports',
  cache_dir: '/home/onda/Onda/cache',
  models_dir: '/home/onda/Onda/models',
  logs_dir: '/home/onda/Onda/logs',
};

const USAGE = [
  { key: 'input_dir', label: 'Entradas', path: STORAGE.input_dir, files: 1, bytes: 100 },
  { key: 'stems_dir', label: 'Resultados / stems', path: STORAGE.stems_dir, files: 3, bytes: 2048 },
];

const flush = () => new Promise((resolve) => setTimeout(resolve, 20));

function stubTauri() {
  invokeMock = vi.fn((cmd: string) => {
    switch (cmd) {
      case 'load_local_storage':
        return Promise.resolve({ ...STORAGE });
      case 'local_storage_usage':
        return Promise.resolve(USAGE);
      case 'save_local_storage':
        return Promise.resolve(undefined);
      case 'pick_folder':
        return Promise.resolve('/nuevo/stems');
      default:
        return Promise.resolve(undefined);
    }
  });
  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: { invoke: invokeMock },
  };
}

function calls(cmd: string): unknown[][] {
  return invokeMock.mock.calls.filter((call) => call[0] === cmd);
}

function rows(): HTMLElement[] {
  return Array.from(target.querySelectorAll('.storage-row')) as HTMLElement[];
}

function rowByLabel(label: string): HTMLElement {
  const found = rows().find((row) => row.querySelector('.row-label')?.textContent?.trim() === label);
  if (!found) throw new Error(`No existe la fila ${label}`);
  return found;
}

function render() {
  return mount(StoragePanel, { target });
}

beforeEach(() => {
  document.body.innerHTML = '';
  target = document.createElement('div');
  document.body.appendChild(target);
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('fetch no permitido'))));
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('StoragePanel', () => {
  it('muestra las 9 carpetas locales con su ruta', async () => {
    stubTauri();
    const app = render();
    await flush();

    const labels = rows().map((row) => row.querySelector('.row-label')?.textContent?.trim());
    expect(labels).toEqual([
      'Carpeta raíz',
      'Entradas',
      'Resultados / stems',
      'Subidas de tono',
      'Proyectos',
      'Exportaciones',
      'Caché',
      'Modelos',
      'Registros',
    ]);

    expect(rowByLabel('Resultados / stems').querySelector('input')?.value).toBe(STORAGE.stems_dir);
    expect(calls('load_local_storage').length).toBe(1);

    unmount(app);
  });

  it('no llama a fetch ni a getApiBase', async () => {
    stubTauri();
    const app = render();
    await flush();

    expect(globalThis.fetch).not.toHaveBeenCalled();

    unmount(app);
  });

  it('Guardar persiste con save_local_storage', async () => {
    stubTauri();
    const app = render();
    await flush();

    const saveButton = Array.from(target.querySelectorAll('button')).find(
      (el) => el.textContent?.trim() === 'Guardar',
    ) as HTMLButtonElement;
    saveButton.click();
    await flush();

    expect(calls('save_local_storage').length).toBe(1);
    expect(calls('save_local_storage')[0][1]).toEqual({ storage: STORAGE });

    unmount(app);
  });

  it('«Elegir carpeta» usa el diálogo nativo y actualiza la ruta', async () => {
    stubTauri();
    const app = render();
    await flush();

    const stemsRow = rowByLabel('Resultados / stems');
    const pick = Array.from(stemsRow.querySelectorAll('button')).find((el) =>
      el.textContent?.includes('Elegir carpeta'),
    ) as HTMLButtonElement;
    pick.click();
    await flush();

    expect(calls('pick_folder').length).toBe(1);
    expect(calls('pick_folder')[0][1]).toEqual({ initial: STORAGE.stems_dir });
    expect((stemsRow.querySelector('input') as HTMLInputElement).value).toBe('/nuevo/stems');

    unmount(app);
  });

  it('al cambiar la raíz actualiza las subcarpetas por defecto sin tocar las personalizadas', async () => {
    stubTauri();
    const app = render();
    await flush();

    // Personalizamos las entradas antes de cambiar la raíz.
    const inputRow = rowByLabel('Entradas');
    const input = inputRow.querySelector('input') as HTMLInputElement;
    input.value = '/música/mis-entradas';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();

    const rootInput = rowByLabel('Carpeta raíz').querySelector('input') as HTMLInputElement;
    rootInput.value = '/nuevo/root';
    rootInput.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();

    expect((rowByLabel('Carpeta raíz').querySelector('input') as HTMLInputElement).value).toBe('/nuevo/root');
    expect((rowByLabel('Entradas').querySelector('input') as HTMLInputElement).value).toBe('/música/mis-entradas');
    expect((rowByLabel('Resultados / stems').querySelector('input') as HTMLInputElement).value).toBe('/nuevo/root/stems');
    expect((rowByLabel('Modelos').querySelector('input') as HTMLInputElement).value).toBe('/nuevo/root/models');

    unmount(app);
  });

  it('muestra el uso local por carpeta cuando está disponible', async () => {
    stubTauri();
    const app = render();
    await flush();

    const stemsUsage = rowByLabel('Resultados / stems').querySelector('.row-usage')?.textContent ?? '';
    expect(stemsUsage).toContain('3 archivo(s)');
    expect(stemsUsage).toContain('2.00 KB');

    unmount(app);
  });
});
