<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { IconInfo, IconSave, IconCheck, IconTriangleAlert } from './icons';
  import Select from './Select.svelte';
  import {
    defaultLocalUrl,
    isTauri,
    loadRuntimeSettings,
    saveRuntimeSettings,
    type RuntimeSettings,
  } from './runtimeConfig';

  const LOCAL_URL = defaultLocalUrl();
  const isDev = import.meta.env.DEV;

  type Mode = 'local' | 'server';

  let serverUrl = $state(LOCAL_URL);
  let serverToken = $state('');
  let mode = $state<Mode>('local');
  // Se conserva para no borrar la carpeta de stems del DAW al guardar aquí.
  let stemsDir = $state<string | undefined>(undefined);
  let native = $state(false);
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state('');
  let savedTimer: ReturnType<typeof setTimeout> | null = null;

  function normalizeMode(value: unknown): Mode {
    return value === 'server' ? 'server' : 'local';
  }

  function applyLocalDefaults() {
    serverUrl = LOCAL_URL;
    serverToken = '';
  }

  onMount(async () => {
    native = isTauri();
    if (!native) {
      loading = false;
      return;
    }
    try {
      const settings = await loadRuntimeSettings();
      if (settings) {
        stemsDir = settings.stems_dir;
        mode = normalizeMode(settings.mode);
        if (mode === 'local') {
          applyLocalDefaults();
        } else {
          serverUrl = (settings.server_url ?? '').trim() || LOCAL_URL;
          serverToken = settings.server_token ?? '';
        }
      } else {
        mode = 'local';
        applyLocalDefaults();
      }
    } catch (e) {
      mode = 'local';
      applyLocalDefaults();
      error = e instanceof Error ? e.message : String(e);
    }
    loading = false;
  });

  function buildPayload(): RuntimeSettings {
    const base: RuntimeSettings =
      mode === 'local'
        ? { server_url: LOCAL_URL, server_token: '', mode: 'local' }
        : {
            server_url: serverUrl.trim() || LOCAL_URL,
            server_token: serverToken,
            mode: 'server',
          };
    return stemsDir ? { ...base, stems_dir: stemsDir } : base;
  }

  async function persist() {
    if (!native) return;
    saving = true;
    saved = false;
    error = '';
    try {
      await saveRuntimeSettings(buildPayload());
      saved = true;
      if (savedTimer) clearTimeout(savedTimer);
      savedTimer = setTimeout(() => {
        saved = false;
        savedTimer = null;
      }, 2000);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    saving = false;
  }

  function hideSaved() {
    saved = false;
    error = '';
  }

  onDestroy(() => {
    if (savedTimer) clearTimeout(savedTimer);
  });

  function handleModeChange(next: string) {
    mode = normalizeMode(next);
    if (mode === 'local') {
      applyLocalDefaults();
    } else if (!serverUrl.trim()) {
      serverUrl = LOCAL_URL;
    }
  }
</script>

<div class="app-settings">
  <div class="setting-group">
    <h3 class="group-title">Servidor de inferencia</h3>
    <p class="group-desc">Solo afecta a la separación de stems (inferencia).</p>

    {#if isDev}
      <div class="dev-notice" role="status">
        <span class="notice-icon">{@html IconInfo}</span>
        <span>
          Desarrollo: banco de pruebas <code>:3001</code>. Producción <code>:3000</code> no se toca.
        </span>
      </div>
    {/if}

    {#if !loading && !native}
      <div class="native-notice">
        <span class="notice-icon">{@html IconInfo}</span>
        <span>
          Estos ajustes solo están disponibles en la aplicación nativa de Onda.
          En el navegador se usa la configuración del propio servidor.
        </span>
      </div>
    {:else}
      <div class="form">
        <label class="field">
          <span class="field-label">Modo</span>
          <Select
            class="text-input"
            value={mode}
            options={[
              { value: 'local', label: 'Local' },
              { value: 'server', label: 'Servidor' },
            ]}
            onchange={(v) => handleModeChange(v)}
            disabled={saving || !native}
          />
        </label>

        <p class="mode-hint">
          {mode === 'local'
            ? 'La inferencia se ejecuta en este equipo.'
            : 'La inferencia se ejecuta en un servidor de la red.'}
        </p>

        <label class="field">
          <span class="field-label">URL del servidor</span>
          <input
            class="text-input"
            type="url"
            bind:value={serverUrl}
            oninput={hideSaved}
            placeholder={LOCAL_URL}
            disabled={saving || !native || mode === 'local'}
            spellcheck="false"
            autocomplete="off"
          />
        </label>

        <label class="field">
          <span class="field-label">Token</span>
          <input
            class="text-input"
            type="password"
            bind:value={serverToken}
            oninput={hideSaved}
            placeholder="Opcional"
            disabled={saving || !native || mode === 'local'}
            spellcheck="false"
            autocomplete="off"
          />
        </label>

        <div class="actions">
          <button class="btn-save" onclick={persist} disabled={saving || !native}>
            {@html IconSave}
            <span>{saving ? 'Guardando…' : 'Guardar'}</span>
          </button>
          {#if saved}
            <span class="save-ok">{@html IconCheck} Guardado</span>
          {/if}
          {#if error}
            <span class="save-error">{@html IconTriangleAlert} {error}</span>
          {/if}
        </div>
      </div>
    {/if}
  </div>
</div>

<style>
  .app-settings {
    display: flex;
    flex-direction: column;
    gap: 2rem;
  }

  .native-notice,
  .dev-notice {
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

  .dev-notice {
    font-size: 0.8rem;
  }

  .dev-notice code {
    font-family: inherit;
    font-weight: 600;
    color: var(--accent-light);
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

  .form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-width: 32rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .field-label {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--text-primary);
  }

  .mode-hint {
    margin: 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .text-input {
    background-color: var(--bg-surface);
    border: 1px solid var(--border-light);
    color: var(--text-primary);
    padding: 0.55rem 0.7rem;
    border-radius: 6px;
    font-size: 0.85rem;
    font-family: inherit;
  }

  .text-input:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .actions {
    display: flex;
    align-items: center;
    gap: 1rem;
  }

  .btn-save {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    background: var(--accent-bg);
    border: 1px solid var(--accent);
    color: var(--accent-light);
    padding: 0.5rem 1.1rem;
    border-radius: 6px;
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
    transition: all 0.15s ease;
  }

  .btn-save:hover:not(:disabled) {
    background: var(--accent-subtle);
  }

  .btn-save:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .btn-save :global(svg) {
    width: 1rem;
    height: 1rem;
  }

  .save-ok,
  .save-error {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.8rem;
  }

  .save-ok {
    color: var(--accent);
  }

  .save-error {
    color: #dc3545;
  }

  .save-ok :global(svg),
  .save-error :global(svg) {
    width: 0.95rem;
    height: 0.95rem;
  }
</style>
