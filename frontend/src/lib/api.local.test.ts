import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  deleteInput,
  deletePitchStem,
  deletePitchSubgroup,
  deletePitchUpload,
  deleteSong,
  downloadUrl,
  ensureServerUploaded,
  getInputs,
  getPitchSubgroups,
  getPitchUploads,
  getResults,
  listStems,
  pitchDownloadUrl,
  pitchFile,
  pitchInputDownloadUrl,
  pitchStems,
  separateAudio,
  uploadAudio,
} from './api';
import { initRuntimeConfig, type LocalStorage } from './runtimeConfig';

const STORAGE: LocalStorage = {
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
      case 'list_local_pitch_uploads':
        return Promise.resolve([
          {
            name: 'a.wav',
            path: `${STORAGE.input_rubberband_dir}/a.wav`,
            subgroups: [
              {
                pitch: -1,
                files: [
                  {
                    name: 'a_pitch-1.wav',
                    path: `${STORAGE.input_rubberband_dir}/a_pitch-1/a_pitch-1.wav`,
                  },
                ],
              },
            ],
          },
        ]);
      case 'list_local_pitch_subgroups':
        return Promise.resolve([
          {
            pitch: 2,
            files: [
              {
                name: 'vocals_pitch+2.wav',
                path: `${STORAGE.stems_dir}/a/a_pitch+2/vocals_pitch+2.wav`,
              },
            ],
          },
        ]);
      case 'pitch_local_group':
        return Promise.resolve([`${STORAGE.stems_dir}/a/a_pitch+2/vocals_pitch+2.wav`]);
      case 'pitch_local_file':
        return Promise.resolve(
          `${STORAGE.input_rubberband_dir}/a_pitch+2/a_pitch+2.wav`,
        );
      case 'delete_local_input':
      case 'delete_local_group':
      case 'delete_local_pitch_upload':
      case 'delete_local_pitch_subgroup':
      case 'delete_local_pitch_stem':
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

describe('pitch operations in the native app', () => {
  it('lists uploads and subgroups with local commands, never fetch', async () => {
    const uploads = await getPitchUploads();
    expect(uploads[0].name).toBe('a.wav');
    expect(calls('list_local_pitch_uploads')[0][1]).toEqual({
      inputRubberbandDir: STORAGE.input_rubberband_dir,
      stemsDir: STORAGE.stems_dir,
    });

    const subgroups = await getPitchSubgroups('a');
    expect(subgroups[0].pitch).toBe(2);
    expect(calls('list_local_pitch_subgroups')[0][1]).toEqual({
      stemsDir: STORAGE.stems_dir,
      song: 'a',
    });

    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('deletes pitch uploads, subgroups and stems with local commands', async () => {
    await deletePitchUpload('../../a.wav');
    expect(calls('delete_local_pitch_upload')[0][1]).toEqual({
      inputRubberbandDir: STORAGE.input_rubberband_dir,
      name: 'a.wav',
    });

    await deletePitchSubgroup('a', 2);
    expect(calls('delete_local_pitch_subgroup')[0][1]).toEqual({
      stemsDir: STORAGE.stems_dir,
      song: 'a',
      pitch: 2,
    });

    await deletePitchStem('a', 2, '../vocals_pitch+2.wav');
    expect(calls('delete_local_pitch_stem')[0][1]).toEqual({
      stemsDir: STORAGE.stems_dir,
      song: 'a',
      pitch: 2,
      file: 'vocals_pitch+2.wav',
    });

    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('shifts audio locally and reuses local paths', async () => {
    const shifted = await pitchStems('a', 2);
    expect(calls('pitch_local_group')[0][1]).toEqual({
      stemsDir: STORAGE.stems_dir,
      song: 'a',
      pitch: 2,
    });
    expect(shifted.files[0].name).toBe('vocals_pitch+2.wav');

    const file = await pitchFile('a.wav', 2);
    expect(calls('pitch_local_file')[0][1]).toEqual({
      inputRubberbandDir: STORAGE.input_rubberband_dir,
      file: 'a.wav',
      pitch: 2,
    });
    expect(file.files[0].path).toBe(
      `${STORAGE.input_rubberband_dir}/a_pitch+2/a_pitch+2.wav`,
    );

    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('builds local asset URLs for pitch playback and downloads', () => {
    const inputUrl = pitchInputDownloadUrl('a.wav');
    expect(inputUrl).toBe(
      `asset://localhost/${encodeURIComponent(`${STORAGE.input_rubberband_dir}/a.wav`)}`,
    );

    const subgroupUrl = pitchDownloadUrl('a', 2, 'vocals_pitch+2.wav');
    expect(subgroupUrl).toBe(
      `asset://localhost/${encodeURIComponent(
        `${STORAGE.stems_dir}/a/a_pitch+2/vocals_pitch+2.wav`,
      )}`,
    );
    expect(subgroupUrl).not.toContain('/api/pitch/');
  });

  it('deleteSong removes the whole local group', async () => {
    await deleteSong('a');
    expect(calls('delete_local_group')[0][1]).toEqual({
      stemsDir: STORAGE.stems_dir,
      group: 'a',
    });
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
