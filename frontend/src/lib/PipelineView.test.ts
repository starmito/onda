import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, unmount, type ComponentProps } from 'svelte';
import PipelineView from './PipelineView.svelte';
import type { QueueFile } from './queueDefaults';
import type { QueueJob } from './api';

vi.mock('./api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./api')>();
  return {
    ...actual,
    getProcessesStatus: vi.fn(),
    separateAudio: vi.fn(),
    cancelQueue: vi.fn(),
  };
});

import * as api from './api';

const getProcessesStatusMock = api.getProcessesStatus as ReturnType<typeof vi.fn>;
const separateAudioMock = api.separateAudio as ReturnType<typeof vi.fn>;
const cancelQueueMock = api.cancelQueue as ReturnType<typeof vi.fn>;

function makeProcessStatus(overrides: Record<string, unknown> = {}) {
  return {
    queue_jobs: [],
    gpu: { total_mb: 0, used_mb: 0, free_mb: 0, runtime: 'cuda', name: 'test' },
    pipeline_process: { alive: false, pid: 0, cmd: '', elapsed_sec: 0 },
    blocked: [],
    ...overrides,
  };
}

describe('PipelineView', () => {
  let target: HTMLDivElement;

  beforeEach(() => {
    document.body.innerHTML = '';
    target = document.createElement('div');
    document.body.appendChild(target);
    vi.clearAllMocks();
    getProcessesStatusMock.mockResolvedValue(makeProcessStatus());
    separateAudioMock.mockResolvedValue({ status: 'queued', song: 'ui-test' });
    cancelQueueMock.mockResolvedValue({ status: 'cancelled' });
  });

  function render(props: Partial<ComponentProps<typeof PipelineView>> = {}) {
    const onQueueChange = vi.fn();
    const onViewResult = vi.fn();

    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'song.wav'),
        id: 'done-1',
        status: 'done',
        checked: false,
        path: 'uploads/song.wav',
      },
    ];

    const app = mount(PipelineView, {
      target,
      props: {
        queueFiles,
        savedPresets: [],
        hidePresetSelector: true,
        onQueueChange,
        onViewResult,
        ...props,
      } as any,
    });

    return { app, onQueueChange, onViewResult };
  }

  it('clicking the checkbox toggles the row but does not trigger onViewResult', () => {
    const { app, onQueueChange, onViewResult } = render();

    const checkbox = target.querySelector('input[type="checkbox"]') as HTMLInputElement;
    expect(checkbox).not.toBeNull();

    checkbox.click();

    expect(onViewResult).not.toHaveBeenCalled();
    expect(onQueueChange).toHaveBeenCalledTimes(1);

    const updated = onQueueChange.mock.calls[0][0] as QueueFile[];
    expect(updated[0].checked).toBe(true);
    expect(updated[0].userTouched).toBe(true);

    unmount(app);
  });

  it('clicking the rest of the done row triggers onViewResult', () => {
    const { app, onViewResult } = render();

    const row = target.querySelector('.queue-row') as HTMLDivElement;
    expect(row).not.toBeNull();
    expect(row.role).toBe('button');

    // Click on the progress area, well outside the checkbox, should navigate.
    const progress = target.querySelector('.queue-progress') as HTMLSpanElement;
    expect(progress).not.toBeNull();
    progress.click();

    expect(onViewResult).toHaveBeenCalledTimes(1);

    unmount(app);
  });

  it('shows a CPU badge next to a queue row that ran on CPU', () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'cpu-song.wav'),
        id: 'cpu-1',
        status: 'done',
        checked: false,
        path: 'uploads/cpu-song.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      {
        song: 'cpu-song',
        status: 'done',
        progress: 100,
        device: 'cpu',
        gpu_type: 'N/A',
        ran_on_cpu: true,
      },
    ];

    const { app } = render({ queueFiles, queueJobs });

    const badge = target.querySelector('.cpu-row-badge');
    expect(badge).not.toBeNull();
    expect(badge!.textContent).toBe('CPU');

    unmount(app);
  });

  it('does not show a CPU badge for GPU jobs', () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'cuda-song.wav'),
        id: 'cuda-1',
        status: 'done',
        checked: false,
        path: 'uploads/cuda-song.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      {
        song: 'cuda-song',
        status: 'done',
        progress: 100,
        device: 'cuda',
        gpu_type: 'NVIDIA GeForce RTX 5060 Ti',
        ran_on_cpu: false,
      },
    ];

    const { app } = render({ queueFiles, queueJobs });

    const badge = target.querySelector('.cpu-row-badge');
    expect(badge).toBeNull();

    unmount(app);
  });

  it('renders per-song progress bars when jobs are provided', () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'song.wav'),
        id: 's1',
        status: 'processing',
        checked: false,
        path: 'uploads/song.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      {
        song: 'song',
        status: 'processing',
        progress: 50,
        current_step: 2,
        total_steps: 2,
        step_name: 'Modelo B',
        device: 'cuda',
        steps: [
          { id: 'step-a', name: 'Modelo A', status: 'done', progress: 100, eta: 0, elapsed: 30 },
          { id: 'step-b', name: 'Modelo B', status: 'running', progress: 60, eta: 90, elapsed: 20 },
        ],
      },
    ];

    const { app } = render({
      queueFiles,
      queueJobs,
      separating: true,
      hidePresetSelector: true,
      currentProgress: 0.5,
    });

    const rows = target.querySelectorAll('[data-testid="job-row"]');
    expect(rows.length).toBe(1);

    const pcts = Array.from(target.querySelectorAll('.job-pct')).map((el) => el.textContent);
    expect(pcts).toContain('50%');

    const globalPct = target.querySelector('.progress-pct')?.textContent;
    expect(globalPct).toBe('50%');

    unmount(app);
  });

  it('shows the progress panel for API-launched jobs without local queue files', () => {
    const queueFiles: QueueFile[] = [];
    const queueJobs: QueueJob[] = [
      {
        song: 'api-song',
        status: 'processing',
        progress: 40,
        current_step: 1,
        total_steps: 2,
        step_name: 'Voz',
        device: 'cuda',
        steps: [
          { id: 'vocal', name: 'Voz', status: 'running', progress: 80, eta: 10, elapsed: 20 },
          { id: 'demucs', name: 'Demucs', status: 'queued', progress: 0, eta: 0, elapsed: 0 },
        ],
      },
    ];

    const { app } = render({
      queueFiles,
      queueJobs,
      separating: true,
      pipelineStatus: 'running',
      hidePresetSelector: true,
      currentProgress: 0.4,
    });

    expect(target.querySelector('[data-testid="jobs-list"]')).not.toBeNull();
    const rows = target.querySelectorAll('[data-testid="job-row"]');
    expect(rows.length).toBe(1);

    const pcts = Array.from(target.querySelectorAll('.job-pct')).map((el) => el.textContent);
    expect(pcts).toContain('40%');

    unmount(app);
  });

  it('renders one bar per song when multiple jobs are active', () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'a.wav'),
        id: 'a1',
        status: 'processing',
        checked: false,
        path: 'uploads/a.wav',
      },
      {
        file: new File([], 'b.wav'),
        id: 'b1',
        status: 'waiting',
        checked: false,
        path: 'uploads/b.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      { song: 'a', status: 'processing', progress: 50, current_step: 1, total_steps: 1, step_name: 'Voz', device: 'cuda' },
      { song: 'b', status: 'waiting', progress: 0 },
    ];

    const { app } = render({
      queueFiles,
      queueJobs,
      separating: true,
      hidePresetSelector: true,
      currentProgress: 0.25,
    });

    const rows = target.querySelectorAll('[data-testid="job-row"]');
    expect(rows.length).toBe(2);

    const names = Array.from(target.querySelectorAll('.job-name')).map((el) => el.textContent);
    expect(names).toEqual(['a', 'b']);

    expect(target.querySelector('.progress-count')?.textContent).toBe('0/2 canciones');

    unmount(app);
  });

  it('clicking the row remove button deletes the queue entry and its files', async () => {
    globalThis.fetch = vi.fn((url: RequestInfo | URL) => {
      const path = typeof url === 'string' ? url : url.toString();
      if (path.includes('/api/queue/song')) {
        return Promise.resolve({
          ok: true,
          json: () => Promise.resolve({ status: 'removed', song: 'song', deleted: [], missing: [] }),
        } as Response);
      }
      return Promise.resolve({ ok: true, json: () => Promise.resolve({}) } as Response);
    });
    vi.stubGlobal('confirm', vi.fn(() => true));

    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'song.wav'),
        id: 's1',
        status: 'waiting',
        checked: false,
        path: 'uploads/song.wav',
      },
    ];
    const onQueueChange = vi.fn();

    const { app } = render({ queueFiles, onQueueChange });
    await new Promise((r) => setTimeout(r, 50));

    const removeButton = target.querySelector('.btn-remove') as HTMLButtonElement;
    expect(removeButton).not.toBeNull();

    removeButton.click();
    await new Promise((r) => setTimeout(r, 50));

    const calls = (globalThis.fetch as ReturnType<typeof vi.fn>).mock.calls;
    const deleteCall = calls.find((call: any[]) =>
      typeof call[0] === 'string' && call[0].includes('/api/queue/song')
    );
    expect(deleteCall).toBeTruthy();
    const deleteUrl = new URL(deleteCall![0] as string, 'http://localhost');
    expect(deleteUrl.searchParams.get('delete_files')).toBe('1');
    expect(deleteUrl.searchParams.get('input')).toBe('song.wav');
    expect(deleteCall![1]).toMatchObject({ method: 'DELETE' });
    expect(onQueueChange).toHaveBeenCalled();

    unmount(app);
  });

  it('«Continuar de todos modos» launches the blocked job even when its row is unchecked', async () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'ui-test.wav'),
        id: '1',
        status: 'blocked_no_gpu',
        checked: false,
        path: '/app/data/input/ui-test.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      { song: 'ui-test', status: 'blocked_no_gpu', progress: 0 },
    ];

    getProcessesStatusMock.mockResolvedValue(
      makeProcessStatus({
        blocked: [{ message: 'insufficient VRAM: test', song: 'ui-test' }],
        queue_jobs: queueJobs,
      }),
    );

    const { app } = render({ presetName: '6 Stems', queueFiles, queueJobs });

    await vi.waitFor(() => {
      expect(target.querySelector('.btn-force')).not.toBeNull();
    });

    (target.querySelector('.btn-force') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(separateAudioMock).toHaveBeenCalledTimes(1);
    });

    expect(separateAudioMock).toHaveBeenCalledWith({
      preset: '6 Stems',
      input: '/app/data/input/ui-test.wav',
      force_vram: true,
      force_ram: true,
    });
    expect(target.textContent).not.toContain('Marca al menos un archivo en la cola');

    unmount(app);
  });

  it('does not cancel the queue when there is no blocked job to continue', async () => {
    const queueFiles: QueueFile[] = [
      {
        file: new File([], 'active.wav'),
        id: 'a1',
        status: 'processing',
        checked: false,
        path: '/app/data/input/active.wav',
      },
    ];
    const queueJobs: QueueJob[] = [
      { song: 'active', status: 'processing', progress: 10 },
    ];

    getProcessesStatusMock.mockResolvedValue(
      makeProcessStatus({
        blocked: [{ message: 'insufficient VRAM: test', song: 'active' }],
        queue_jobs: queueJobs,
      }),
    );

    const { app } = render({ presetName: '6 Stems', queueFiles, queueJobs });

    await vi.waitFor(() => {
      expect(target.querySelector('.btn-force')).not.toBeNull();
    });

    (target.querySelector('.btn-force') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(target.textContent).toContain('No hay ningún trabajo bloqueado que continuar');
    });

    expect(cancelQueueMock).not.toHaveBeenCalled();
    expect(separateAudioMock).not.toHaveBeenCalled();

    unmount(app);
  });
});
