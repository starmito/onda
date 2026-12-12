<script lang="ts">
  import { onMount } from 'svelte';

  type TrackInfo = {
    name: string;
    duration_secs: number;
    sample_rate: number;
    channels: number;
  };

  type TransportInfo = {
    state: string;
    position_secs: number;
    duration_secs: number;
  };

  interface Props {
    onError?: (message: string) => void;
  }

  let { onError }: Props = $props();

  let native = $state(false);
  let busy = $state(false);
  let error = $state('');
  let track = $state<TrackInfo | null>(null);
  let transport = $state<TransportInfo>({
    state: 'stopped',
    position_secs: 0,
    duration_secs: 0,
  });
  let dragging = $state(false);
  let scrub = $state(0);

  let pollTimer: ReturnType<typeof setInterval> | null = null;

  const position = $derived(dragging ? scrub : transport.position_secs);
  const duration = $derived(
    transport.duration_secs > 0 ? transport.duration_secs : (track?.duration_secs ?? 0),
  );
  const playing = $derived(transport.state === 'playing');

  function invoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
    const tauri = (window as { __TAURI__?: unknown }).__TAURI__ as
      | {
          core?: { invoke: <R>(cmd: string, args?: Record<string, unknown>) => Promise<R> };
          invoke?: <R>(cmd: string, args?: Record<string, unknown>) => Promise<R>;
        }
      | undefined;
    const call = tauri?.core?.invoke ?? tauri?.invoke;
    if (!call) return Promise.reject(new Error('solo disponible en la app nativa'));
    return call<T>(cmd, args);
  }

  function fail(err: unknown) {
    const message = err instanceof Error ? err.message : String(err);
    error = message;
    onError?.(message);
  }

  function formatTime(seconds: number): string {
    if (!Number.isFinite(seconds) || seconds < 0) seconds = 0;
    const minutes = Math.floor(seconds / 60);
    const rest = seconds - minutes * 60;
    return `${String(minutes).padStart(2, '0')}:${rest.toFixed(3).padStart(6, '0')}`;
  }

  async function refresh() {
    try {
      transport = await invoke<TransportInfo>('transport_state');
    } catch (err) {
      fail(err);
    }
  }

  async function openAudio() {
    error = '';
    busy = true;
    try {
      const path = await invoke<string | null>('open_audio_dialog');
      if (!path) return;
      track = await invoke<TrackInfo>('load_track', { path });
      await refresh();
    } catch (err) {
      fail(err);
    } finally {
      busy = false;
    }
  }

  async function send(cmd: string, args?: Record<string, unknown>) {
    error = '';
    try {
      await invoke(cmd, args);
      await refresh();
    } catch (err) {
      fail(err);
    }
  }

  function play() {
    void send('play');
  }

  function pause() {
    void send('pause');
  }

  function stop() {
    if (dragging) {
      dragging = false;
      scrub = 0;
    }
    void send('stop');
  }

  function seek(seconds: number) {
    void send('seek', { seconds });
  }

  function onScrubStart() {
    dragging = true;
    scrub = transport.position_secs;
  }

  function onScrubInput(event: Event) {
    const value = Number((event.currentTarget as HTMLInputElement).value);
    scrub = value;
  }

  function onScrubEnd() {
    // `change` y `pointerup` pueden dispararse ambos al soltar: deduplicamos.
    if (!dragging) return;
    dragging = false;
    seek(scrub);
    void refresh();
  }

  function togglePlay() {
    if (!track) return;
    if (playing) pause();
    else play();
  }

  function handleKeydown(event: KeyboardEvent) {
    if (!native) return;
    const target = event.target as HTMLElement | null;
    const tag = target?.tagName;
    const editable =
      target?.isContentEditable ||
      tag === 'TEXTAREA' ||
      tag === 'SELECT' ||
      (tag === 'INPUT' && (target as HTMLInputElement).type !== 'range');
    if (editable) return;

    if (event.code === 'Space') {
      event.preventDefault();
      togglePlay();
    } else if (event.key === 'Escape') {
      event.preventDefault();
      stop();
    } else if (event.key === 'ArrowLeft') {
      event.preventDefault();
      seek(position - 5);
    } else if (event.key === 'ArrowRight') {
      event.preventDefault();
      seek(position + 5);
    }
  }

  onMount(() => {
    native = typeof window !== 'undefined' && Boolean(window.__TAURI__);
    if (native) {
      void refresh();
      pollTimer = setInterval(() => {
        void refresh();
      }, 100);
    }
    window.addEventListener('keydown', handleKeydown);

    return () => {
      if (pollTimer) clearInterval(pollTimer);
      window.removeEventListener('keydown', handleKeydown);
    };
  });
</script>

<div class="daw-transport">
  <header class="transport-header">
    <div class="track-title">
      <h2>DAW</h2>
      {#if track}
        <span class="track-name" title={track.name}>{track.name}</span>
        <span class="track-meta">{track.sample_rate} Hz · {track.channels} canales</span>
      {:else}
        <span class="track-name empty">Sin pista cargada</span>
      {/if}
    </div>
    <button class="btn secondary" type="button" onclick={() => void openAudio()} disabled={!native || busy}>
      {busy ? 'Abriendo…' : 'Abrir audio'}
    </button>
  </header>

  {#if !native}
    <p class="notice" role="status">solo disponible en la app nativa</p>
  {/if}

  {#if error}
    <p class="error-banner" role="alert">{error}</p>
  {/if}

  <section class="surface">
    <div class="time-row">
      <span class="time">{formatTime(position)}</span>
      <span class="time-sep">/</span>
      <span class="time total">{formatTime(duration)}</span>
    </div>

    <input
      class="progress"
      type="range"
      min="0"
      max={duration > 0 ? duration : 0}
      step="0.001"
      value={position}
      disabled={duration <= 0}
      aria-label="Posición de reproducción"
      onpointerdown={onScrubStart}
      oninput={onScrubInput}
      onchange={onScrubEnd}
      onpointerup={onScrubEnd}
    />

    <div class="controls">
      <button
        class="btn control play"
        type="button"
        onclick={play}
        disabled={!native || !track || playing}
        title="Play (Espacio)"
      >
        Play
      </button>
      <button
        class="btn control pause"
        type="button"
        onclick={pause}
        disabled={!native || !track || !playing}
        title="Pause (Espacio)"
      >
        Pause
      </button>
      <button
        class="btn control stop"
        type="button"
        onclick={stop}
        disabled={!native || !track}
        title="Stop (Escape)"
      >
        Stop
      </button>
      <span class="state" aria-live="polite">{transport.state}</span>
    </div>

    <p class="hint">Espacio: play/pausa · Escape: stop · ←/→: ±5 s</p>
  </section>
</div>

<style>
  .daw-transport {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    width: 100%;
    height: 100%;
    min-height: 0;
  }

  .transport-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    flex-wrap: wrap;
  }

  .track-title {
    display: flex;
    align-items: baseline;
    gap: 0.75rem;
    flex-wrap: wrap;
    min-width: 0;
  }

  .track-title h2 {
    margin: 0;
    font-size: 1.2rem;
    color: var(--text-primary);
  }

  .track-name {
    font-weight: 600;
    color: var(--text-primary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 28rem;
  }

  .track-name.empty {
    color: var(--text-secondary);
    font-weight: 500;
  }

  .track-meta {
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .notice {
    margin: 0;
    padding: 0.6rem 0.9rem;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-secondary);
    font-size: 0.85rem;
  }

  .error-banner {
    margin: 0;
    padding: 0.7rem 0.9rem;
    border-radius: 8px;
    border: 1px solid var(--daw-error, #f44336);
    background: var(--daw-error-bg, rgba(244, 67, 54, 0.12));
    color: var(--daw-error, #f44336);
    font-size: 0.85rem;
    font-weight: 600;
    word-break: break-word;
  }

  .surface {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    padding: 1.5rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-surface);
    flex: 1;
    min-height: 0;
    justify-content: center;
  }

  .time-row {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-variant-numeric: tabular-nums;
  }

  .time {
    font-size: 1.6rem;
    font-weight: 700;
    color: var(--text-primary);
  }

  .time.total {
    font-size: 1.1rem;
    color: var(--text-secondary);
  }

  .time-sep {
    color: var(--text-muted);
    font-size: 1.1rem;
  }

  .progress {
    width: 100%;
    accent-color: var(--accent);
    cursor: pointer;
  }

  .progress:disabled {
    cursor: default;
    opacity: 0.5;
  }

  .controls {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }

  .btn {
    padding: 0.5rem 1rem;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--text-primary);
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
    transition: background 0.15s, border-color 0.15s;
  }

  .btn:hover:not(:disabled) {
    background: var(--bg-hover);
    border-color: var(--accent);
  }

  .btn:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }

  .btn.secondary {
    background: var(--bg-surface);
  }

  .btn.control.play {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--bg-primary);
  }

  .btn.control.play:hover:not(:disabled) {
    background: var(--accent-light);
    border-color: var(--accent-light);
  }

  .state {
    margin-left: auto;
    font-size: 0.8rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-secondary);
  }

  .hint {
    margin: 0;
    font-size: 0.75rem;
    color: var(--text-muted);
  }
</style>
