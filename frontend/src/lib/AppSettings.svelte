<script lang="ts">
  import { onMount } from 'svelte';
  import { IconInfo, IconSave, IconCheck, IconTriangleAlert } from './icons';
  import {
    isTauri,
    loadRuntimeSettings,
    saveRuntimeSettings,
    type RuntimeSettings,
  } from './runtimeConfig';

  let serverUrl = $state('http://192.168.1.87:3000');
  let serverToken = $state('');
  let mode = $state('server');
  let native = $state(false);
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  let error = $state('');

  onMount(async () => {
    native = isTauri();
    if (!native) {
      loading = false;
      return;
    }
    try {
      const settings = await loadRuntimeSettings();
      if (settings) {
        serverUrl = settings.server_url ?? '';
        serverToken = settings.server_token ?? '';
        mode = settings.mode ?? 'server';
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    loading = false;
  });

  async function save() {
    if (!native) return;
    saving = true;
    saved = false;
    error = '';
    const payload: RuntimeSettings = {
      server_url: serverUrl.trim(),
      server_token: serverToken,
      mode,
    };
    try {
      await saveRuntimeSettings(payload);
      saved = true;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    saving = false;
  }
</script>

<div class="settings-page">
  <div class="setting-group">
    <h3 class="group-title">Conexión</h3>
    <p class="group-desc">
      Servidor de Onda al que se conecta la aplicación. Puede ser el equipo local
      (por ejemplo <code>http://localhost:3000</code>) o un servidor de la red.
    </p>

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
          <span class="field-label">URL del servidor</span>
          <input
            class="text-input"
            type="url"
            bind:value={serverUrl}
            placeholder="http://192.168.1.87:3000"
            disabled={saving || !native}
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
            placeholder="Opcional"
            disabled={saving || !native}
            spellcheck="false"
            autocomplete="off"
          />
        </label>

        <label class="field">
          <span class="field-label">Modo</span>
          <select class="text-input" bind:value={mode} disabled={saving || !native}>
            <option value="local">Local</option>
            <option value="server">Servidor</option>
          </select>
        </label>

        <div class="actions">
          <button class="btn-save" onclick={save} disabled={saving || !native}>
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
  .native-notice {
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

  .text-input {
    background: var(--bg-secondary, #1e1e30);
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
