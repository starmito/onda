<script lang="ts">
  import { onMount } from 'svelte';
  import AppSettings from './AppSettings.svelte';
  import { IconInfo } from './icons';
  import { getHealth, loadUISettings, saveUISettings } from './api';
  import { isTauri, loadRuntimeSettings } from './runtimeConfig';
  import {
    DEFAULT_RAM_MARGIN_PCT,
    DEFAULT_VRAM_MARGIN_PCT,
    MAX_MARGIN_PCT,
    MIN_MARGIN_PCT,
    marginPayload,
  } from './systemSettings';

  let vramMargin = $state(DEFAULT_VRAM_MARGIN_PCT);
  let ramMargin = $state(DEFAULT_RAM_MARGIN_PCT);
  let gpuFreeMb = $state<number | null>(null);
  let gpuTotalMb = $state<number | null>(null);
  let localMode = $state(false);
  let loaded = $state(false);
  let saved = $state(false);

  onMount(async () => {
    // Los márgenes y el health son del servidor de inferencia. En modo local
    // no se llama al servidor.
    if (isTauri()) {
      try {
        const settings = await loadRuntimeSettings();
        localMode = settings?.mode === 'local';
      } catch {
        localMode = false;
      }
    }
    if (localMode) {
      loaded = true;
      return;
    }

    try {
      const settings = await loadUISettings();
      if (settings) {
        if (typeof settings.vram_margin_pct === 'number') {
          vramMargin = settings.vram_margin_pct;
        }
        if (typeof settings.ram_margin_pct === 'number') {
          ramMargin = settings.ram_margin_pct;
        }
      }
    } catch {
      // Keep the defaults; the values will be saved on the next change.
    }
    loaded = true;

    try {
      const health = await getHealth();
      if (health?.gpu?.ok && typeof health.gpu.free_mb === 'number' && typeof health.gpu.total_mb === 'number') {
        gpuFreeMb = health.gpu.free_mb;
        gpuTotalMb = health.gpu.total_mb;
      }
    } catch {
      // Preview is optional; the sliders still work without it.
    }
  });

  async function persist() {
    if (localMode) return;
    saved = false;
    await saveUISettings(marginPayload(vramMargin, ramMargin));
    saved = true;
  }

  function handleVramInput(value: number) {
    vramMargin = value;
    saved = false;
  }

  function handleRamInput(value: number) {
    ramMargin = value;
    saved = false;
  }
</script>

<div class="settings-page">
  <AppSettings />

  <hr class="settings-separator" />

  {#if localMode}
    <div class="server-only-notice" role="status">
      <span class="notice-icon">{@html IconInfo}</span>
      <span>
        Estos ajustes solo aplican cuando la inferencia se ejecuta en un servidor.
        En modo local no se usan.
      </span>
    </div>
  {:else}
  <div class="setting-group">
    <h3 class="group-title">Margen de seguridad de VRAM</h3>
    <p class="group-desc">
      Colchón que se suma a la estimación del modelo antes de decidir si un trabajo cabe en la GPU.
      Bajarlo permite que arranquen más trabajos; subirlo es más conservador y evita quedarse sin
      memoria (OOM). Por defecto 10 %.
    </p>
    <div class="slider-row">
      <input
        type="range"
        min={MIN_MARGIN_PCT}
        max={MAX_MARGIN_PCT}
        step="1"
        value={vramMargin}
        oninput={(e) => handleVramInput(parseInt((e.target as HTMLInputElement).value))}
        onchange={persist}
        class="margin-slider"
        aria-label="Margen de VRAM"
      />
      <span class="margin-value">{vramMargin} %</span>
    </div>
    <div class="margin-labels">
      <span>0 % (sin margen)</span><span>30 %</span>
    </div>
    {#if gpuFreeMb !== null && gpuTotalMb !== null}
      <p class="gpu-preview">VRAM libre ahora: {gpuFreeMb} MiB de {gpuTotalMb} MiB</p>
    {/if}
  </div>

  <div class="setting-group">
    <h3 class="group-title">Margen de seguridad de RAM</h3>
    <p class="group-desc">
      Colchón que se suma a la estimación de memoria del sistema. Es un aviso: si no se cumple, el
      trabajo continúa igualmente. Por defecto 15 %.
    </p>
    <div class="slider-row">
      <input
        type="range"
        min={MIN_MARGIN_PCT}
        max={MAX_MARGIN_PCT}
        step="1"
        value={ramMargin}
        oninput={(e) => handleRamInput(parseInt((e.target as HTMLInputElement).value))}
        onchange={persist}
        class="margin-slider"
        aria-label="Margen de RAM"
      />
      <span class="margin-value">{ramMargin} %</span>
    </div>
    <div class="margin-labels">
      <span>0 % (sin margen)</span><span>30 %</span>
    </div>
  </div>

  {#if loaded}
    <p class="save-state" class:saved>{saved ? 'Guardado' : 'Los cambios se guardan al soltar el control'}</p>
  {/if}
  {/if}
</div>

<style>
  .settings-separator {
    width: 100%;
    margin: 0;
    border: none;
    border-top: 1px solid var(--border-light);
  }

  .server-only-notice {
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

  .slider-row {
    display: flex;
    align-items: center;
    gap: 1rem;
  }

  .margin-slider {
    flex: 1;
    width: 100%;
    height: 6px;
    -webkit-appearance: none;
    appearance: none;
    background: var(--border);
    border-radius: 3px;
    outline: none;
    cursor: pointer;
  }

  .margin-slider::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    background: var(--accent);
    border: 2px solid var(--bg-primary);
    cursor: pointer;
  }

  .margin-value {
    min-width: 3.5rem;
    text-align: right;
    font-size: 0.9rem;
    font-weight: 600;
    color: var(--text-primary);
    font-variant-numeric: tabular-nums;
  }

  .margin-labels {
    display: flex;
    justify-content: space-between;
    font-size: 0.75rem;
    color: var(--text-muted);
  }

  .gpu-preview {
    margin: 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .save-state {
    margin: 0;
    font-size: 0.78rem;
    color: var(--text-muted);
  }

  .save-state.saved {
    color: var(--accent);
  }
</style>
