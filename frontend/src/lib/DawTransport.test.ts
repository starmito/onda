import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount } from 'svelte';
import DawTransport from './DawTransport.svelte';

let target: HTMLDivElement;
let invokeMock: ReturnType<typeof vi.fn>;

type TrackInfo = {
  name: string;
  duration_secs: number;
  sample_rate: number;
  channels: number;
};

type StemGroup = { name: string; files: string[] };

let groupsResponse: StemGroup[];
let importTracks: TrackInfo[];
let levelsResponse: { tracks: number[]; master: number; clipping: boolean };

const flush = () => new Promise((resolve) => setTimeout(resolve, 20));

function calls(cmd: string): unknown[][] {
  return invokeMock.mock.calls.filter((call) => call[0] === cmd);
}

function defaultTracks(): TrackInfo[] {
  return [
    { name: 'bass.wav', duration_secs: 10, sample_rate: 44100, channels: 2 },
    { name: 'drums.wav', duration_secs: 10, sample_rate: 44100, channels: 2 },
    { name: 'piano.wav', duration_secs: 10, sample_rate: 44100, channels: 2 },
  ];
}

function stubTauri() {
  let state = 'stopped';
  let position = 0;

  groupsResponse = [
    { name: 'OJOS NEGROS(+1)', files: ['bass.wav', 'drums.wav', 'piano.wav'] },
  ];
  importTracks = defaultTracks();
  levelsResponse = { tracks: [0.3, 0.2, 0.1], master: 0.4, clipping: false };

  invokeMock = vi.fn((cmd: string, args?: Record<string, unknown>) => {
    switch (cmd) {
      case 'load_local_storage':
        return Promise.resolve({
          root_dir: '/home/onda/Onda',
          input_dir: '/home/onda/Onda/input',
          stems_dir: '/home/onda/Onda/stems',
          input_rubberband_dir: '/home/onda/Onda/input_rubberband',
          projects_dir: '/home/onda/Onda/projects',
          exports_dir: '/home/onda/Onda/exports',
          cache_dir: '/home/onda/Onda/cache',
          models_dir: '/home/onda/Onda/models',
          logs_dir: '/home/onda/Onda/logs',
        });
      case 'open_audio_dialog':
        return Promise.resolve('/music/song.wav');
      case 'load_track':
        return Promise.resolve({
          name: 'song.wav',
          duration_secs: 12.5,
          sample_rate: 44100,
          channels: 2,
        });
      case 'transport_state':
        return Promise.resolve({
          state,
          position_secs: position,
          duration_secs: 12.5,
        });
      case 'track_levels':
        return Promise.resolve(levelsResponse);
      case 'list_local_stem_groups':
        return Promise.resolve(groupsResponse);
      case 'import_local_stem_group':
        return Promise.resolve({ tracks: importTracks, warning: null });
      case 'clear_tracks':
        return Promise.resolve(undefined);
      case 'play':
        state = 'playing';
        return Promise.resolve(undefined);
      case 'pause':
        state = 'paused';
        return Promise.resolve(undefined);
      case 'stop':
        state = 'stopped';
        position = 0;
        return Promise.resolve(undefined);
      case 'seek':
        position = Number(args?.seconds ?? 0);
        return Promise.resolve(undefined);
      default:
        return Promise.resolve(undefined);
    }
  });

  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: { invoke: invokeMock },
  };
}

function render(onOpenStorage = vi.fn()) {
  return mount(DawTransport, {
    target,
    props: { onError: vi.fn(), onOpenStorage },
  });
}

function button(label: string): HTMLButtonElement {
  const found = Array.from(target.querySelectorAll('button')).find(
    (el) => el.textContent?.trim() === label,
  );
  if (!found) throw new Error(`No existe el botón ${label}`);
  return found as HTMLButtonElement;
}

async function openTrack() {
  button('Abrir audio').click();
  await flush();
}

async function chooseGroup(label: string) {
  const trigger = target.querySelector('.select-trigger') as HTMLButtonElement;
  trigger.click();
  await flush();
  const option = Array.from(target.querySelectorAll('.select-option')).find((el) =>
    el.textContent?.includes(label),
  );
  if (!option) throw new Error(`No existe la opción ${label}`);
  (option as HTMLButtonElement).click();
  await flush();
}

beforeEach(() => {
  document.body.innerHTML = '';
  target = document.createElement('div');
  document.body.appendChild(target);
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('DawTransport', () => {
  it('abre el diálogo y carga la pista seleccionada', async () => {
    stubTauri();
    const app = render();
    await flush();

    await openTrack();

    expect(calls('open_audio_dialog').length).toBe(1);
    expect(calls('load_track')[0][1]).toEqual({ path: '/music/song.wav' });
    expect(target.querySelector('.track-name')?.textContent).toBe('song.wav');
    expect(target.querySelector('.time.total')?.textContent).toBe('00:12.500');

    unmount(app);
  });

  it('envía play, pause y stop al backend', async () => {
    stubTauri();
    const app = render();
    await flush();
    await openTrack();

    button('Play').click();
    await flush();
    expect(calls('play').length).toBeGreaterThanOrEqual(1);
    expect(target.querySelector('.state')?.textContent).toBe('playing');

    button('Pause').click();
    await flush();
    expect(calls('pause').length).toBeGreaterThanOrEqual(1);
    expect(target.querySelector('.state')?.textContent).toBe('paused');

    button('Stop').click();
    await flush();
    expect(calls('stop').length).toBeGreaterThanOrEqual(1);
    expect(target.querySelector('.state')?.textContent).toBe('stopped');

    unmount(app);
  });

  it('previsualiza al mover la barra y hace un solo seek al soltar', async () => {
    stubTauri();
    const app = render();
    await flush();
    await openTrack();

    const progress = target.querySelector('input.progress') as HTMLInputElement;
    progress.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    progress.value = '3.5';
    progress.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();

    // Mientras se arrastra solo se previsualiza: todavía no se manda seek.
    expect(calls('seek').length).toBe(0);
    expect(target.querySelector('.time')?.textContent).toBe('00:03.500');

    progress.dispatchEvent(new Event('change', { bubbles: true }));
    progress.dispatchEvent(new Event('pointerup', { bubbles: true }));
    await flush();

    // `change` y `pointerup` cuentan como un único seek al soltar.
    expect(calls('seek').length).toBe(1);
    expect(calls('seek')[0][1]).toEqual({ seconds: 3.5 });

    unmount(app);
  });

  it('muestra el banner de error cuando el backend rechaza', async () => {
    stubTauri();
    invokeMock.mockImplementation((cmd: string) => {
      if (cmd === 'load_local_storage') {
        return Promise.resolve({ stems_dir: '/home/onda/Onda/stems' });
      }
      if (cmd === 'list_local_stem_groups') {
        return Promise.resolve([]);
      }
      if (cmd === 'transport_state') {
        return Promise.resolve({ state: 'stopped', position_secs: 0, duration_secs: 0 });
      }
      return Promise.reject(new Error('fallo de audio'));
    });

    const app = render();
    await flush();

    button('Abrir audio').click();
    await flush();

    const banner = target.querySelector('.error-banner');
    expect(banner).not.toBeNull();
    expect(banner?.textContent).toContain('fallo de audio');

    unmount(app);
  });

  it('avisa cuando no corre dentro de la app nativa', async () => {
    const app = render();
    await flush();

    expect(target.querySelector('.notice')?.textContent).toContain('solo disponible en la app nativa');

    unmount(app);
  });

  it('lee stems_dir de load_local_storage y escanea esa carpeta', async () => {
    stubTauri();
    const app = render();
    await flush();

    expect(calls('load_local_storage').length).toBe(1);
    expect(target.querySelector('.folder-path')?.textContent).toContain('/home/onda/Onda/stems');
    expect(calls('list_local_stem_groups').length).toBe(1);
    expect(calls('list_local_stem_groups')[0][1]).toEqual({
      stemsDir: '/home/onda/Onda/stems',
    });

    unmount(app);
  });

  it('el enlace de la carpeta navega a Ajustes → Almacenamiento', async () => {
    stubTauri();
    const onOpenStorage = vi.fn();
    const app = render(onOpenStorage);
    await flush();

    button('Cambiar en Ajustes → Almacenamiento').click();
    await flush();

    expect(onOpenStorage).toHaveBeenCalledTimes(1);

    unmount(app);
  });

  it('no tiene selector propio de carpeta ni guarda stems_dir', async () => {
    stubTauri();
    const app = render();
    await flush();

    expect(calls('open_stems_dir_dialog').length).toBe(0);
    expect(calls('save_stems_dir').length).toBe(0);
    expect(target.querySelectorAll('input[type="text"]').length).toBe(0);

    unmount(app);
  });

  it('Escanear refresca la lista de grupos', async () => {
    stubTauri();
    const app = render();
    await flush();

    const scansBefore = calls('list_local_stem_groups').length;
    button('Escanear').click();
    await flush();
    expect(calls('list_local_stem_groups').length).toBe(scansBefore + 1);

    unmount(app);
  });

  it('lista los grupos locales y sus subgrupos en el desplegable', async () => {
    stubTauri();
    groupsResponse = [
      { name: 'Grupo A', files: ['vocals.wav', 'drums.wav'] },
      { name: 'Grupo A/+1', files: ['vocals.wav'] },
    ];
    const app = render();
    await flush();

    const trigger = target.querySelector('.select-trigger') as HTMLButtonElement;
    trigger.click();
    await flush();

    const text = target.querySelector('.select-panel')?.textContent ?? '';
    expect(text).toContain('Grupos locales');
    expect(text).toContain('Grupo A');
    expect(text).toContain('Grupo A/+1');

    unmount(app);
  });

  it('importa un grupo local y muestra una pista por stem', async () => {
    stubTauri();
    const app = render();
    await flush();

    await chooseGroup('OJOS NEGROS(+1)');
    button('Importar grupo').click();
    await flush();

    expect(calls('import_local_stem_group').length).toBe(1);
    expect(calls('import_local_stem_group')[0][1]).toEqual({
      stemsDir: '/home/onda/Onda/stems',
      group: 'OJOS NEGROS(+1)',
    });

    const rows = target.querySelectorAll('.mixer-track');
    expect(rows.length).toBe(3);
    expect(rows[0].querySelector('.mixer-name')?.textContent).toBe('bass');

    unmount(app);
  });

  it('Borrar grupo borra del disco y vacía el mezclador si era el cargado', async () => {
    stubTauri();
    const app = render();
    await flush();

    await chooseGroup('OJOS NEGROS(+1)');
    button('Importar grupo').click();
    await flush();
    expect(target.querySelectorAll('.mixer-track').length).toBe(3);

    vi.stubGlobal('confirm', vi.fn(() => true));
    groupsResponse = [];
    button('Borrar grupo').click();
    await flush();

    expect(calls('delete_local_group').length).toBe(1);
    expect(calls('delete_local_group')[0][1]).toEqual({
      stemsDir: '/home/onda/Onda/stems',
      group: 'OJOS NEGROS(+1)',
    });
    expect(calls('clear_tracks').length).toBeGreaterThanOrEqual(1);
    expect(target.querySelectorAll('.mixer-track').length).toBe(0);

    unmount(app);
  });

  it('no borra el grupo si se cancela la confirmación', async () => {
    stubTauri();
    const app = render();
    await flush();

    await chooseGroup('OJOS NEGROS(+1)');
    vi.stubGlobal('confirm', vi.fn(() => false));
    button('Borrar grupo').click();
    await flush();

    expect(calls('delete_local_group').length).toBe(0);

    unmount(app);
  });

  it('«Vaciar mezclador» se presenta como solo sesión', async () => {
    stubTauri();
    const app = render();
    await flush();
    await openTrack();

    const clear = button('Vaciar mezclador');
    expect(clear.getAttribute('title')).toContain('no borra los ficheros');
    expect(target.querySelector('.clear-hint')?.textContent).toContain('no borra los ficheros');

    unmount(app);
  });

  it('avisa sin error cuando la carpeta no tiene grupos', async () => {
    stubTauri();
    groupsResponse = [];
    const app = render();
    await flush();

    const notice = target.querySelector('.notice') as HTMLElement | null;
    expect(notice?.textContent).toContain('No se encontraron grupos de audio');
    expect(target.querySelector('.error-banner')).toBeNull();

    unmount(app);
  });

  it('M/S/gain/pan llaman a los comandos correctos', async () => {
    stubTauri();
    const app = render();
    await flush();
    await openTrack();

    const row = target.querySelector('.mixer-track') as HTMLElement;
    const [muteButton, soloButton] = Array.from(row.querySelectorAll('.toggle')) as HTMLButtonElement[];

    muteButton.click();
    await flush();
    expect(calls('set_track_mute')[0][1]).toEqual({ id: 0, mute: true });
    expect(muteButton.getAttribute('aria-pressed')).toBe('true');

    soloButton.click();
    await flush();
    expect(calls('set_track_solo')[0][1]).toEqual({ id: 0, solo: true });

    const gain = row.querySelector('.gain-slider') as HTMLInputElement;
    gain.value = '-6';
    gain.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();
    expect(calls('set_track_gain')[0][1]).toEqual({ id: 0, db: -6 });

    const pan = row.querySelector('.pan-slider') as HTMLInputElement;
    pan.value = '0.5';
    pan.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();
    expect(calls('set_track_pan')[0][1]).toEqual({ id: 0, pan: 0.5 });

    unmount(app);
  });

  it('muestra los medidores y el clipping del master', async () => {
    stubTauri();
    levelsResponse = { tracks: [0.5, 0.2, 0.1], master: 1.2, clipping: true };
    const app = render();
    await flush();
    await openTrack();
    await flush();

    expect(target.querySelector('.clip-badge')?.textContent).toBe('CLIP');
    const fills = target.querySelectorAll('.meter-fill');
    expect(fills.length).toBeGreaterThan(0);

    unmount(app);
  });
});
