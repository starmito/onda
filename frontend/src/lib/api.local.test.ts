import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  deleteInput,
  downloadUrl,
  ensureServerUploaded,
  getInputs,
  getResults,
  listStems,
  separateAudio,
  uploadAudio,
} from './api';
import { initRuntimeConfig, type LocalStorage } from './runtimeConfig';

const STORAGE: LocalStorage = {
  root_dir: '/home/onda/Onda',
  input_dir: '/home/onda/Onda/input',
  stems_dir: '/home/onda/Onda/stems',
  projects_dir: '/home/onda/Onda/projects',
  exports_dir: '/home/onda/Onda/exports',
  cache_dir: '/home/onda/Onda/cache',
  models_dir: '/home/onda/Onda/models',
  logs_dir: '/home/onda/Onda/logs',
};

type InvokeCall = [string, unknown, unknown?];

let invokeMock: ReturnType<typeof vi.fn>;
let fetchMock: ReturnType<typeof vi.fn>;

function calls(cmd: string): InvokeCall[] {
  return (invokeMock.mock.calls as InvokeCall[]).filter((call) => call[0] === cmd);
}

function stubTauri(mode: 'local' | 'server') {
  invokeMock = vi.fn((cmd: string) => {
    switch (cmd) {
      case 'load_settings':
        return Promise.resolve({
          server_url: 'http://127.0.0.1:3001',
          server_token: '',
          mode,
        });
      case 'save_settings':
        return Promise.resolve();
      case 'load_local_storage':
        return Promise.resolve(STORAGE);
      case 'list_local_inputs':
        return Promise.resolve([
          {
            name: 'a.wav',
            path: `${STORAGE.input_dir}/a.wav`,
            source: 'input',
            song: 'a',
            processed: false,
          },
        ]);
      case 'list_local_results':
        return Promise.resolve([
          {
            song: 'a',
            files: [{ name: 'vocals.wav', path: `${STORAGE.stems_dir}/a/vocals.wav` }],
          },
        ]);
      case 'list_local_stems':
        return Promise.resolve({ output: { a: ['vocals.wav'] }, pitch: [] });
      case 'delete_local_input':
      case 'plugin:fs|write_file':
        return Promise.resolve();
      case 'plugin:fs|read_file':
        return Promise.resolve(new Uint8Array([1, 2, 3]).buffer);
      default:
        return Promise.resolve(null);
    }
  });

  (window as unknown as { __TAURI__?: unknown }).__TAURI__ = {
    core: {
      invoke: invokeMock,
      convertFileSrc: (path: string) => `asset://localhost/${encodeURIComponent(path)}`,
    },
  };
}

beforeEach(async () => {
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
  stubTauri('server');
  await initRuntimeConfig();
});

afterEach(() => {
  delete (window as unknown as { __TAURI__?: unknown }).__TAURI__;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('local listing in the native app', () => {
  it('getInputs calls the local command and never fetches', async () => {
    const inputs = await getInputs('all');

    expect(inputs).toHaveLength(1);
    expect(calls('list_local_inputs')).toHaveLength(1);
    const [, args] = calls('list_local_inputs')[0];
    expect((args as { inputDir: string }).inputDir).toBe(STORAGE.input_dir);
    expect((args as { include?: string }).include).toBe('all');
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('getResults calls the local command and never fetches', async () => {
    const results = await getResults();

    expect(results[0].song).toBe('a');
    expect(calls('list_local_results')).toHaveLength(1);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('listStems calls the local command and never fetches', async () => {
    const stems = await listStems();

    expect(stems.output.a).toEqual(['vocals.wav']);
    expect(calls('list_local_stems')).toHaveLength(1);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('deleteInput calls the local command with a sanitized name', async () => {
    await deleteInput('../../a.wav');

    const [, args] = calls('delete_local_input')[0];
    expect((args as { name: string }).name).toBe('a.wav');
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe('uploadAudio in the native app', () => {
  it('writes the file locally and uploads it in server mode', async () => {
    fetchMock.mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ path: '/app/data/input/cancion.flac' }),
    } as unknown as Response);

    const file = new File([new Uint8Array([1, 2, 3])], 'cancion.flac');
    const response = await uploadAudio(file);

    expect(calls('plugin:fs|write_file')).toHaveLength(1);
    const [, body, options] = calls('plugin:fs|write_file')[0];
    expect(body).toBeInstanceOf(Uint8Array);
    expect((options as { headers: Record<string, string> }).headers.path).toBe(
      encodeURIComponent(`${STORAGE.input_dir}/cancion.flac`),
    );

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(String(fetchMock.mock.calls[0][0])).toContain('/api/upload');
    expect(response.path).toBe('/app/data/input/cancion.flac');
  });

  it('only writes locally in local mode', async () => {
    stubTauri('local');
    await initRuntimeConfig();

    const file = new File([new Uint8Array([1])], 'cancion.wav');
    const response = await uploadAudio(file);

    expect(calls('plugin:fs|write_file')).toHaveLength(1);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(response.path).toBe(`${STORAGE.input_dir}/cancion.wav`);
  });
});

describe('ensureServerUploaded in the native app', () => {
  it('reads a restored local input from disk and uploads it', async () => {
    fetchMock.mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ path: '/app/data/input/a.wav' }),
    } as unknown as Response);

    const serverPath = await ensureServerUploaded(`${STORAGE.input_dir}/a.wav`);

    expect(calls('plugin:fs|read_file')).toHaveLength(1);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(String(fetchMock.mock.calls[0][0])).toContain('/api/upload');
    expect(serverPath).toBe('/app/data/input/a.wav');
  });

  it('keeps an already-uploaded server path without re-uploading', async () => {
    const serverPath = await ensureServerUploaded('/app/data/input/a.wav');

    expect(serverPath).toBe('/app/data/input/a.wav');
    expect(fetchMock).not.toHaveBeenCalled();
    expect(calls('plugin:fs|read_file')).toHaveLength(0);
  });
});

describe('downloadUrl in the native app', () => {
  it('returns an asset URL for the local stem', () => {
    const url = downloadUrl('a', 'vocals.wav');

    expect(url).toBe(
      `asset://localhost/${encodeURIComponent(`${STORAGE.stems_dir}/a/vocals.wav`)}`,
    );
    expect(url).not.toContain('/api/files/');
  });
});

describe('separateAudio in the native app', () => {
  it('refuses to run local inference with a clear message', async () => {
    stubTauri('local');
    await initRuntimeConfig();

    await expect(separateAudio({ preset: 'p', input: '/x.wav' })).rejects.toThrow(
      'La inferencia local llegará en beta.3',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
