<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    isTauri,
    loadLocalStorage,
    saveLocalStorage,
    pickFolder,
    loadLocalStorageUsage,
    type LocalStorage,
    type FolderUsage,
  } from './runtimeConfig';
  import {
    IconFolder,
    IconRefresh,
    IconSave,
    IconCheck,
    IconTriangleAlert,
    IconInfo,
  } from './icons';

  type FolderKey = keyof LocalStorage;

  interface FolderRow {
    key: FolderKey;
    label: string;
    hint?: string;
  }

  const FOLDERS: FolderRow[] = [
    { key: 'root_dir', label: 'Carpeta raíz', hint: 'Base de las carpetas de la app. Al cambiarla se actualizan las subcarpetas que sigan el valor por defecto.' },
    { key: 'input_dir', label: 'Entradas' },
    { key: 'stems_dir', label: 'Resultados / stems', hint: 'Es la carpeta que usa el DAW para escanear e importar grupos.' },
    { key: 'input_rubberband_dir', label: 'Subidas de tono', hint: 'Ficheros sueltos de Cambiar Tono.' },
    { key: 'projects_dir', label: 'Proyectos' },
    { key: 'exports_dir', label: 'Exportaciones' },
    { key: 'cache_dir', label: 'Caché' },
    { key: 'models_dir', label: 'Modelos' },
    { key: 'logs_dir', label: 'Registros' },
  ];

  const SUBFOLDERS: Partial<Record<FolderKey, string>> = {
    input_dir: 'input',
    stems_dir: 'stems',
    input_rubberband_dir: 'input_rubberband',
    projects_dir: 'projects',
    exports_dir: 'exports',
    cache_dir: 'cache',
    models_dir: 'models',
    logs_dir: 'logs',
  };

  let native = $state(false);
  let storage = $state<LocalStorage | null>(null);
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state('');
  let usage = $state<FolderUsage[] | null>(null);
  let savedTimer: ReturnType<typeof setTimeout> | null = null;

  const usageByKey = $derived.by(() => {
    const map: Record<string, FolderUsage> = {};
    for (const entry of usage ?? []) map[entry.key] = entry;
    return map;
  });

  function joinPath(root: string, sub: string): string {
    const base = root.trim().replace(/[\\/]+$/, '');
    return base ? `${base}/${sub}` : sub;
  }

  function handleRootInput(value: string) {
    if (!storage) return;
    const oldRoot = storage.root_dir;
    if (value !== oldRoot) {
      for (const key of Object.keys(SUBFOLDERS) as FolderKey[]) {
        const sub = SUBFOLDERS[key]!;
        const oldDefault = oldRoot.trim() ? joinPath(oldRoot, sub) : '';
        const current = storage[key];
        if (!current.trim() || current === oldDefault) {
          storage[key] = joinPath(value, sub);
        }
      }
    }
    storage.root_dir = value;
  }

  function handleFieldInput(key: FolderKey, value: string) {
    if (!storage) return;
    if (key === 'root_dir') {
      handleRootInput(value);
    } else {
      storage[key] = value;
    }
    saved = false;
    error = '';
  }

  async function load() {
    loading = true;
    error = '';
    try {
      storage = await loadLocalStorage();
    } catch (e) {
      storage = null;
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
    if (storage) void loadUsage();
  }

  async function loadUsage() {
    try {
      usage = await loadLocalStorageUsage();
    } catch {
      usage = null;
    }
  }

  async function choose(key: FolderKey) {
    if (!storage) return;
    error = '';
    try {
      const picked = await pickFolder(storage[key]);
      if (!picked) return;
      handleFieldInput(key, picked);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function save() {
    if (!storage) return;
    const empty = FOLDERS.find((row) => !storage![row.key].trim());
    if (empty) {
      error = `La carpeta «${empty.label}» no puede estar vacía.`;
      return;
    }
    saving = true;
    saved = false;
    error = '';
    try {
      await saveLocalStorage($state.snapshot(storage));
      saved = true;
      if (savedTimer) clearTimeout(savedTimer);
      savedTimer = setTimeout(() => {
        saved = false;
        savedTimer = null;
      }, 2000);
      void loadUsage();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  function formatBytes(n: number): string {
    if (!n) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0;
    let size = n;
    while (size >= 1024 && i < units.length - 1) {
      size /= 1024;
      i++;
    }
    return `${size.toFixed(2)} ${units[i]}`;
  }

  onMount(() => {
    native = isTauri();
    if (!native) {
      loading = false;
      return;
    }
    void load();
  });

  onDestroy(() => {
    if (savedTimer) clearTimeout(savedTimer);
  });
</script>

<div class="storage-panel settings-page">
  <div class="storage-header">
    <h2>{@html IconFolder} Almacenamiento local</h2>
    <button class="btn-refresh" onclick={() => void load()} disabled={loading || !native} title="Refrescar">
      {@html IconRefresh}
    </button>
  </div>

  <p class="storage-hint">
    Todo es local: el servidor solo se usa para inferencia. El DAW no tiene selector propio de
    carpeta: lee la carpeta <strong>Resultados / stems</strong> configurada aquí.
  </p>

  {#if !native}
    <div class="storage-notice" role="status">
      <span class="notice-icon">{@html IconInfo}</span>
      <span>El almacenamiento local solo está disponible en la aplicación nativa de Onda.</span>
    </div>
  {:else if loading}
    <p class="storage-empty">Cargando carpetas locales…</p>
  {:else if storage}
    <div class="storage-rows">
      {#each FOLDERS as row}
        <div class="storage-row">
          <div class="row-head">
            <label class="row-label" for={`path-${row.key}`}>{row.label}</label>
            {#if row.key === 'stems_dir'}
              <span class="row-badge">DAW</span>
            {/if}
          </div>
          <div class="row-controls">
            <input
              id={`path-${row.key}`}
              class="path-input"
              type="text"
              value={storage[row.key]}
              oninput={(event) => handleFieldInput(row.key, event.currentTarget.value)}
              disabled={saving}
              spellcheck="false"
              autocomplete="off"
            />
            <button
              class="btn-secondary"
              type="button"
              onclick={() => void choose(row.key)}
              disabled={saving}
            >
              {@html IconFolder} Elegir carpeta
            </button>
          </div>
          {#if row.hint}
            <p class="row-hint">{row.hint}</p>
          {/if}
          {#if usageByKey[row.key]}
            <p class="row-usage">
              {usageByKey[row.key].files} archivo(s) · {formatBytes(usageByKey[row.key].bytes)}
            </p>
          {/if}
        </div>
      {/each}
    </div>

    <div class="storage-actions-row">
      <button class="btn-primary" onclick={() => void save()} disabled={saving}>
        {@html IconSave} {saving ? 'Guardando…' : 'Guardar'}
      </button>
      {#if saved}
        <span class="save-ok">{@html IconCheck} Guardado</span>
      {/if}
      {#if error}
        <span class="save-error">{@html IconTriangleAlert} {error}</span>
      {/if}
    </div>
  {:else}
    {#if error}
      <p class="storage-error">{error}</p>
    {/if}
    <p class="storage-empty">No se pudieron cargar las carpetas locales.</p>
  {/if}
</div>

<style>
  .storage-panel {
    color: var(--text-primary);
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .storage-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .storage-header h2 {
    margin: 0;
    font-size: 1rem;
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .storage-hint {
    color: var(--text-secondary);
    font-size: 12px;
    margin: 0;
    line-height: 1.5;
    max-width: 720px;
  }

  .storage-hint strong {
    color: var(--text-primary);
  }

  .storage-notice {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    padding: 0.85rem 1rem;
    border: 1px solid var(--border-light);
    border-radius: 8px;
    background: var(--accent-subtle);
    color: var(--text-secondary);
    font-size: 0.85rem;
    line-height: 1.4;
  }

  .notice-icon {
    display: inline-flex;
    flex-shrink: 0;
    color: var(--accent-light);
  }

  .notice-icon :global(svg) {
    width: 1.1rem;
    height: 1.1rem;
  }

  .storage-rows {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .storage-row {
    background: var(--surface, var(--bg-surface));
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .row-head {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .row-label {
    font-size: 13px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .row-badge {
    font-size: 10px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--accent-light);
    background: var(--accent-bg);
    border: 1px solid var(--accent);
    border-radius: 4px;
    padding: 1px 6px;
  }

  .row-controls {
    display: flex;
    gap: 10px;
    align-items: center;
  }

  .path-input {
    flex: 1;
    background: var(--bg);
    border: 1px solid var(--border-light);
    color: var(--text-primary);
    padding: 8px 10px;
    border-radius: 6px;
    font-size: 13px;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  }

  .path-input:disabled {
    opacity: 0.6;
  }

  .row-hint,
  .row-usage {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .storage-actions-row {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }

  .btn-primary {
    background: var(--accent);
    border: 1px solid var(--accent);
    color: #fff;
    padding: 8px 16px;
    border-radius: 6px;
    cursor: pointer;
    font-size: 13px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    transition: all 0.15s ease;
  }

  .btn-primary:hover:not(:disabled) {
    filter: brightness(1.1);
  }

  .btn-primary:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .btn-secondary {
    background: transparent;
    border: 1px solid var(--accent);
    color: var(--accent-light);
    padding: 8px 16px;
    border-radius: 6px;
    cursor: pointer;
    font-size: 13px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    transition: all 0.15s ease;
  }

  .btn-secondary:hover:not(:disabled) {
    background: var(--accent-bg);
  }

  .btn-secondary:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .save-ok,
  .save-error {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 13px;
  }

  .save-ok {
    color: #51cf66;
  }

  .save-error,
  .storage-error {
    color: #ff6b6b;
  }

  .storage-empty {
    color: var(--text-secondary);
    padding: 20px 0;
  }

  .btn-refresh {
    background: transparent;
    border: 1px solid var(--border-light);
    color: var(--text-secondary);
    padding: 4px 10px;
    border-radius: 4px;
    cursor: pointer;
    font-size: 14px;
    transition: all 0.15s ease;
  }

  .btn-refresh:hover:not(:disabled) {
    background: #333;
    color: #fff;
  }

  .btn-refresh:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
</style>
