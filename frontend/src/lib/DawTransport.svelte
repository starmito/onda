<script lang="ts">
  import { onMount } from 'svelte';
  import Select from './Select.svelte';

  type TrackInfo = {
    name: string;
    duration_secs: number;
    sample_rate: number;
    channels: number;
  };

  type TrackRow = TrackInfo & {
    id: number;
    gain_db: number;
    pan: number;
    mute: boolean;
    solo: boolean;
    level: number;
  };

  type TransportInfo = {
    state: string;
    position_secs: number;
    duration_secs: number;
  };

  type StemGroup = {
    name: string;
    files: string[];
  };

  type ImportResult = {
    tracks: TrackInfo[];
    warning?: string | null;
  };

  type Levels = {
    tracks: number[];
    master: number;
    clipping: boolean;
  };

  interface Props {
    onError?: (message: string) => void;
    onOpenStorage?: () => void;
  }

  let { onError, onOpenStorage }: Props = $props();

  let native = $state(false);
  let busy = $state(false);
  let error = $state('');
  let warning = $state('');
  let tracks = $state<TrackRow[]>([]);
  let stemsDir = $state('');
  let groups = $state<StemGroup[]>([]);
  let selectedGroup = $state('');
  let loadedGroup = $state('');
  let scanned = $state(false);
  let scanning = $state(false);
  let masterGain = $state(0);
  let masterLevel = $state(0);
  let clipping = $state(false);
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
    transport.duration_secs > 0
      ? transport.duration_secs
      : tracks.reduce((max, item) => Math.max(max, item.duration_secs), 0),
  );
  const playing = $derived(transport.state === 'playing');
  const hasTrack = $derived(tracks.length > 0 || duration > 0);
  const headerName = $derived(
    tracks.length === 0 ? '' : tracks.length === 1 ? tracks[0].name : `${tracks.length} pistas`,
  );
  const headerMeta = $derived(
    tracks.length === 1 ? `${tracks[0].sample_rate} Hz · ${tracks[0].channels} canales` : '',
  );

  const groupSections = $derived.by(() => {
    if (groups.length === 0) return [];
    return [
      {
        label: 'Grupos locales',
        options: groups.map((group) => ({ value: group.name, label: group.name })),
      },
    ];
  });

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

  function displayName(name: string): string {
    return name.replace(/\.[^.]+$/, '');
  }

  function toRow(info: TrackInfo, id: number): TrackRow {
    return {
      ...info,
      id,
      gain_db: 0,
      pan: 0,
      mute: false,
      solo: false,
      level: 0,
    };
  }

  function applyLevels(levels: Levels) {
    masterLevel = levels.master ?? 0;
    clipping = Boolean(levels.clipping);
    const list = levels.tracks ?? [];
    tracks.forEach((row, index) => {
      row.level = list[index] ?? 0;
    });
  }

  async function refresh() {
    try {
      transport = await invoke<TransportInfo>('transport_state');
      const levels = await invoke<Levels>('track_levels').catch(() => null);
      if (levels) applyLevels(levels);
    } catch (err) {
      fail(err);
    }
  }

  async function scanGroups() {
    if (!native || !stemsDir) return;
    scanning = true;
    try {
      const result = await invoke<StemGroup[]>('list_local_stem_groups', {
        stemsDir,
      });
      groups = result ?? [];
      scanned = true;
      if (!groups.some((group) => group.name === selectedGroup)) {
        selectedGroup = '';
      }
    } catch (err) {
      groups = [];
      scanned = true;
      fail(err);
    } finally {
      scanning = false;
    }
  }

  async function loadStorage() {
    if (!native) return;
    try {
      const storage = await invoke<{ stems_dir?: string }>('load_local_storage');
      stemsDir = storage?.stems_dir ?? '';
      await scanGroups();
    } catch (err) {
      fail(err);
    }
  }

  function openStorage() {
    onOpenStorage?.();
  }

  async function openAudio() {
    error = '';
    busy = true;
    try {
      const path = await invoke<string | null>('open_audio_dialog');
      if (!path) return;
      const info = await invoke<TrackInfo>('load_track', { path });
      tracks = [toRow(info, 0)];
      loadedGroup = '';
      warning = '';
      await refresh();
    } catch (err) {
      fail(err);
    } finally {
      busy = false;
    }
  }

  async function importGroup() {
    if (!selectedGroup) return;
    const group = selectedGroup;
    error = '';
    warning = '';
    busy = true;
    try {
      const result = await invoke<ImportResult>('import_local_stem_group', {
        stemsDir,
        group,
      });
      const infos = result?.tracks ?? [];
      tracks = infos.map((info, index) => toRow(info, index));
      loadedGroup = group;
      warning = result?.warning ?? '';
      await refresh();
    } catch (err) {
      fail(err);
    } finally {
      busy = false;
    }
  }

  async function deleteGroup() {
    if (!selectedGroup) return;
    const group = selectedGroup;
    const loaded = loadedGroup === group;
    const message = loaded
      ? `¿Borrar el grupo "${group}" y sus ficheros del disco? El mezclador se vaciará.`
      : `¿Borrar el grupo "${group}" y sus ficheros del disco?`;
    if (!confirm(message)) return;

    error = '';
    warning = '';
    busy = true;
    try {
      await invoke('delete_local_group', { stemsDir, group });
      if (loaded) {
        await invoke('clear_tracks');
        tracks = [];
        masterLevel = 0;
        clipping = false;
        loadedGroup = '';
        await refresh();
      }
      selectedGroup = '';
      await scanGroups();
    } catch (err) {
      fail(err);
    } finally {
      busy = false;
    }
  }

  async function clearMixer() {
    error = '';
    warning = '';
    try {
      await invoke('clear_tracks');
      tracks = [];
      masterLevel = 0;
      clipping = false;
      loadedGroup = '';
      await refresh();
    } catch (err) {
      fail(err);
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

  function setGain(row: TrackRow, value: number) {
    row.gain_db = value;
    void invoke('set_track_gain', { id: row.id, db: value }).catch(fail);
  }

  function setPan(row: TrackRow, value: number) {
    row.pan = value;
    void invoke('set_track_pan', { id: row.id, pan: value }).catch(fail);
  }

  function toggleMute(row: TrackRow) {
    row.mute = !row.mute;
    void invoke('set_track_mute', { id: row.id, mute: row.mute }).catch(fail);
  }

  function toggleSolo(row: TrackRow) {
    row.solo = !row.solo;
    void invoke('set_track_solo', { id: row.id, solo: row.solo }).catch(fail);
  }

  function setMaster(value: number) {
    masterGain = value;
    void invoke('set_master_gain', { db: value }).catch(fail);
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
    if (!hasTrack) return;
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
      void loadStorage();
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
      {#if headerName}
        <span class="track-name" title={headerName}>{headerName}</span>
        {#if headerMeta}
          <span class="track-meta">{headerMeta}</span>
        {/if}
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

  {#if warning}
    <p class="warning-banner" role="status">{warning}</p>
  {/if}

  <section class="import-bar">
    <div class="folder-row">
      <span class="folder-label">Carpeta de stems</span>
      <span class="folder-path" title={stemsDir}>{stemsDir || 'Sin carpeta configurada'}</span>
      <button
        class="btn secondary"
        type="button"
        onclick={openStorage}
        disabled={!native}
      >
        Cambiar en Ajustes → Almacenamiento
      </button>
      <button
        class="btn secondary"
        type="button"
        onclick={() => void scanGroups()}
        disabled={!native || scanning || !stemsDir}
      >
        {scanning ? 'Escaneando…' : 'Escanear'}
      </button>
    </div>

    <div class="group-row">
      <Select
        bind:value={selectedGroup}
        groups={groupSections}
        placeholder="Elige un grupo de stems"
        ariaLabel="Grupo de stems"
        disabled={!native || groupSections.length === 0}
        class="group-select"
      />
      <button
        class="btn"
        type="button"
        onclick={() => void importGroup()}
        disabled={!native || busy || !selectedGroup}
      >
        Importar grupo
      </button>
      <button
        class="btn danger"
        type="button"
        onclick={() => void deleteGroup()}
        disabled={!native || busy || !selectedGroup}
        title="Borra la carpeta del grupo en el disco, no solo la sesión"
      >
        Borrar grupo
      </button>
      {#if tracks.length > 0}
        <button
          class="btn secondary clear"
          type="button"
          onclick={() => void clearMixer()}
          disabled={!native || busy}
          title="Quita las pistas del mezclador; no borra los ficheros"
        >
          Vaciar mezclador
        </button>
        <span class="clear-hint">Solo sesión: no borra los ficheros</span>
      {/if}
    </div>
  </section>

  {#if scanned && groups.length === 0 && !error}
    <p class="notice" role="status">
      No se encontraron grupos de audio en la carpeta configurada. Revisa que
      contenga stems (.wav, .flac, .mp3…) o
      <button class="link-button" type="button" onclick={openStorage}>
        cámbiala en Ajustes → Almacenamiento
      </button>.
    </p>
  {/if}

  {#if tracks.length > 0}
    <section class="mixer" aria-label="Mesa de mezclas">
      <div class="mixer-head">
        <span class="col-name">Pista</span>
        <span class="col-toggles">M/S</span>
        <span class="col-gain">Gain (dB)</span>
        <span class="col-pan">Pan</span>
        <span class="col-meter">Nivel</span>
      </div>
      {#each tracks as row (row.id)}
        <div class="mixer-track" data-index={row.id}>
          <span class="mixer-name" title={row.name}>{displayName(row.name)}</span>
          <span class="mixer-toggles">
            <button
              type="button"
              class="toggle mute"
              class:active={row.mute}
              aria-pressed={row.mute}
              title="Mute"
              onclick={() => toggleMute(row)}
            >
              M
            </button>
            <button
              type="button"
              class="toggle solo"
              class:active={row.solo}
              aria-pressed={row.solo}
              title="Solo"
              onclick={() => toggleSolo(row)}
            >
              S
            </button>
          </span>
          <span class="mixer-gain">
            <input
              class="gain-slider"
              type="range"
              min="-60"
              max="12"
              step="0.5"
              value={row.gain_db}
              aria-label={`Ganancia de ${displayName(row.name)}`}
              oninput={(event) => setGain(row, Number((event.currentTarget as HTMLInputElement).value))}
            />
            <span class="value">{row.gain_db.toFixed(1)}</span>
          </span>
          <span class="mixer-pan">
            <input
              class="pan-slider"
              type="range"
              min="-1"
              max="1"
              step="0.01"
              value={row.pan}
              aria-label={`Pan de ${displayName(row.name)}`}
              oninput={(event) => setPan(row, Number((event.currentTarget as HTMLInputElement).value))}
            />
            <span class="value">{row.pan.toFixed(2)}</span>
          </span>
          <span class="mixer-meter" aria-hidden="true">
            <span
              class="meter-fill"
              class:hot={row.level >= 0.99}
              style={`width: ${Math.min(100, Math.max(0, row.level * 100))}%`}
            ></span>
          </span>
        </div>
      {/each}

      <div class="mixer-master">
        <span class="col-name">Master</span>
        <span class="col-toggles">
          {#if clipping}
            <span class="clip-badge" role="status">CLIP</span>
          {/if}
        </span>
        <span class="mixer-gain">
          <input
            class="master-gain"
            type="range"
            min="-60"
            max="12"
            step="0.5"
            value={masterGain}
            aria-label="Ganancia master"
            oninput={(event) => setMaster(Number((event.currentTarget as HTMLInputElement).value))}
          />
          <span class="value">{masterGain.toFixed(1)}</span>
        </span>
        <span class="col-pan"></span>
        <span class="mixer-meter master-meter" aria-hidden="true">
          <span
            class="meter-fill"
            class:hot={masterLevel >= 0.99}
            style={`width: ${Math.min(100, Math.max(0, masterLevel * 100))}%`}
          ></span>
        </span>
      </div>
    </section>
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
        disabled={!native || !hasTrack || playing}
        title="Play (Espacio)"
      >
        Play
      </button>
      <button
        class="btn control pause"
        type="button"
        onclick={pause}
        disabled={!native || !hasTrack || !playing}
        title="Pause (Espacio)"
      >
        Pause
      </button>
      <button
        class="btn control stop"
        type="button"
        onclick={stop}
        disabled={!native || !hasTrack}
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
    overflow: auto;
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

  .link-button {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent-light, var(--accent));
    font: inherit;
    cursor: pointer;
    text-decoration: underline;
  }

  .link-button:hover {
    color: var(--accent);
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

  .warning-banner {
    margin: 0;
    padding: 0.7rem 0.9rem;
    border-radius: 8px;
    border: 1px solid var(--warning, #f0ad4e);
    background: color-mix(in srgb, var(--warning, #f0ad4e) 12%, transparent);
    color: var(--warning, #f0ad4e);
    font-size: 0.85rem;
    font-weight: 600;
  }

  .import-bar {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .folder-row,
  .group-row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }

  .folder-label {
    font-size: 0.72rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-secondary);
  }

  .folder-path {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 0.78rem;
    color: var(--text-primary);
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 0.3rem 0.55rem;
    max-width: 40rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .import-bar :global(.group-select) {
    min-width: 16rem;
  }

  .mixer {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.9rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-surface);
    overflow-x: auto;
  }

  .mixer-head,
  .mixer-track,
  .mixer-master {
    display: grid;
    grid-template-columns: minmax(8rem, 1.4fr) 4.5rem minmax(9rem, 1.6fr) minmax(9rem, 1.6fr) minmax(6rem, 1fr);
    align-items: center;
    gap: 0.75rem;
    min-width: 40rem;
  }

  .mixer-head {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-secondary);
    padding-bottom: 0.25rem;
    border-bottom: 1px solid var(--border);
  }

  .mixer-track,
  .mixer-master {
    padding: 0.45rem 0.35rem;
    border-radius: 8px;
  }

  .mixer-track:nth-child(odd) {
    background: var(--bg-card);
  }

  .mixer-master {
    margin-top: 0.25rem;
    border-top: 1px solid var(--border);
    background: var(--bg-card);
  }

  .mixer-name {
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mixer-toggles {
    display: flex;
    gap: 0.3rem;
  }

  .toggle {
    width: 2rem;
    height: 2rem;
    border-radius: 6px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-secondary);
    font-weight: 700;
    font-size: 0.8rem;
    cursor: pointer;
  }

  .toggle:hover {
    border-color: var(--accent);
  }

  .toggle.mute.active {
    background: var(--daw-error, #f44336);
    border-color: var(--daw-error, #f44336);
    color: var(--bg-primary);
  }

  .toggle.solo.active {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--bg-primary);
  }

  .mixer-gain,
  .mixer-pan {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .mixer-gain input,
  .mixer-pan input {
    flex: 1;
    accent-color: var(--accent);
    min-width: 4rem;
  }

  .value {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-variant-numeric: tabular-nums;
    font-size: 0.72rem;
    color: var(--text-secondary);
    min-width: 3.1rem;
    text-align: right;
  }

  .mixer-meter {
    display: block;
    height: 0.9rem;
    border-radius: 4px;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    overflow: hidden;
    min-width: 4rem;
  }

  .meter-fill {
    display: block;
    height: 100%;
    width: 0;
    background: var(--accent);
    transition: width 80ms linear;
  }

  .meter-fill.hot {
    background: var(--daw-error, #f44336);
  }

  .master-meter .meter-fill {
    background: var(--accent-light, var(--accent));
  }

  .clip-badge {
    padding: 0.15rem 0.45rem;
    border-radius: 4px;
    background: var(--daw-error, #f44336);
    color: var(--bg-primary);
    font-size: 0.65rem;
    font-weight: 700;
    letter-spacing: 0.04em;
  }

  .surface {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    padding: 1.5rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-surface);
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

  .btn.danger {
    border-color: #e5484d;
    color: #ff8a8f;
  }

  .btn.danger:hover:not(:disabled) {
    background: rgba(229, 72, 77, 0.18);
    border-color: #ff6369;
  }

  .clear-hint {
    font-size: 0.72rem;
    color: var(--text-muted);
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
