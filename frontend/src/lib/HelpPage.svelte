<script lang="ts">
  import { onMount } from 'svelte';
  import { IconOnda, IconModel, IconUpload, IconLogs, IconHelp, IconSettings, IconCheck, IconClose } from './icons';
  import { getApiBase } from './runtimeConfig';

  interface ServiceInfo {
    name: string;
    version: string;
    status: 'ok' | 'error' | 'loading';
    icon: string;
  }

  let version = $state(import.meta.env.VITE_ONDA_VERSION || '');
  let services = $state<ServiceInfo[]>([
    { name: 'Backend', version: '', status: 'loading', icon: IconSettings },
    { name: 'Frontend', version: '', status: 'loading', icon: IconUpload },
    { name: 'Pipeline', version: '', status: 'loading', icon: IconLogs },
    { name: 'GPU', version: '', status: 'loading', icon: IconModel },
    { name: 'Disco', version: '', status: 'loading', icon: IconHelp },
    { name: 'Runtime', version: '', status: 'loading', icon: IconSettings },
  ]);

  let starting = $state(false);
  let stopping = $state(false);
  let restarting = $state(false);

  function formatGB(mb: number): string {
    return (mb / 1024).toFixed(1).replace('.', ',');
  }

  onMount(() => {
    fetch(`${getApiBase()}/api/health`)
      .then(r => r.json())
      .then(d => {
        // Hero shows the frontend's own build-time version; service rows show backend-reported versions.
        const gpuDetail = d.gpu?.detail || '';
        const gpuName = (typeof d.gpu?.name === 'string' ? d.gpu.name.trim() : '') || gpuDetail.split(',')[0] || '—';
        const gpuTotalMb = d.gpu?.total_mb;
        const gpuFreeMb = d.gpu?.free_mb;
        const gpuVersion =
          typeof gpuTotalMb === 'number' && typeof gpuFreeMb === 'number' && gpuTotalMb > 0
            ? `${gpuName} · ${formatGB(gpuTotalMb)} GB · ${formatGB(gpuFreeMb)} GB libres`
            : gpuName;
        const diskDetail = d.disk?.detail || '?';
        const runtime = d.gpu?.type === 'cuda' ? 'CUDA (NVIDIA)' : d.gpu?.ok ? 'CUDA (NVIDIA)' : 'CPU';
        
        services = services.map(s => {
          if (s.name === 'Backend') 
            return { ...s, version: d.backend?.version || '', status: d.backend?.ok ? 'ok' : 'error' };
          if (s.name === 'Frontend') 
            return { ...s, version: d.frontend?.version || '', status: d.frontend?.ok ? 'ok' : 'error' };
          if (s.name === 'Pipeline') 
            return { ...s, version: d.pipeline?.version || '', status: d.pipeline?.ok ? 'ok' : 'error' };
          if (s.name === 'GPU') 
            return { ...s, version: gpuVersion, status: d.gpu?.ok ? 'ok' : 'error' };
          if (s.name === 'Disco') 
            return { ...s, version: diskDetail, status: d.disk?.ok ? 'ok' : 'error' };
          if (s.name === 'Runtime') 
            return { ...s, version: runtime, status: 'ok' };
          return s;
        });
      })
      .catch(() => {
        version = '?';
        services = services.map(s => ({ ...s, status: 'error' }));
      });
  });

  async function handleStart() {
    starting = true;
    try {
      await fetch(`${getApiBase()}/api/backend/start`, { method: 'POST' });
    } catch {}
    setTimeout(() => { starting = false; window.location.reload(); }, 1500);
  }

  async function handleStop() {
    stopping = true;
    try {
      await fetch(`${getApiBase()}/api/backend/stop`, { method: 'POST' });
    } catch {}
    setTimeout(() => { stopping = false; window.location.reload(); }, 1500);
  }

  async function handleRestart() {
    restarting = true;
    try {
      await fetch(`${getApiBase()}/api/backend/restart`, { method: 'POST' });
      setTimeout(() => window.location.reload(), 2000);
    } catch {
      restarting = false;
    }
  }
</script>

<div class="help-page">
  <!-- Hero section -->
  <div class="hero">
    <div class="hero-icon">{@html IconOnda}</div>
    <h1 class="hero-title">Onda</h1>
    <span class="hero-version">{version}</span>
  </div>

  <!-- Services section -->
  <div class="services">
    <h2 class="section-title">Estado de servicios</h2>
    {#each services as svc}
      <div class="service-row">
        <span class="service-icon">{@html svc.icon}</span>
        <span class="service-name">{svc.name}</span>
        <span class="service-version">{svc.version || '—'}</span>
        <span class="service-status" class:status-ok={svc.status === 'ok'} class:status-error={svc.status === 'error'} class:status-loading={svc.status === 'loading'}>
          {@html svc.status === 'ok' ? IconCheck : svc.status === 'error' ? IconClose : '⋯'}
        </span>
      </div>
    {/each}
  </div>

  <!-- Control buttons -->
  <div class="controls">
    <h2 class="section-title">Control del servicio</h2>
    <div class="control-buttons">
      <button class="ctrl-btn ctrl-start" onclick={handleStart}>
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><polygon points="5,3 19,12 5,21"/></svg>
        Iniciar
      </button>
      <button class="ctrl-btn ctrl-stop" onclick={handleStop}>
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2"><rect x="6" y="6" width="12" height="12" rx="1"/></svg>
        Detener
      </button>
      <button class="ctrl-btn ctrl-restart" onclick={handleRestart} disabled={restarting}>
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><polyline points="23,4 23,10 17,10"/><polyline points="1,20 1,14 7,14"/><path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/></svg>
        Reiniciar
      </button>
    </div>
  </div>

  <!-- About section -->
  <div class="about">
    <h2 class="section-title">Acerca de</h2>
    <p class="about-text">
      Onda es software libre bajo licencia MIT. El código, las incidencias y las notas de cada versión
      están en el repositorio.
    </p>
    <a class="about-link" href="https://github.com/starmito/onda" target="_blank" rel="noopener noreferrer">
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true" fill="currentColor"><path d="M12 .5C5.65.5.5 5.65.5 12c0 5.08 3.29 9.39 7.86 10.91.58.1.79-.25.79-.56 0-.28-.01-1.02-.02-2-3.2.7-3.88-1.54-3.88-1.54-.52-1.33-1.28-1.68-1.28-1.68-1.05-.72.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.77 2.7 1.26 3.36.96.1-.75.4-1.26.73-1.55-2.55-.29-5.23-1.28-5.23-5.7 0-1.26.45-2.29 1.19-3.1-.12-.29-.52-1.46.11-3.05 0 0 .97-.31 3.18 1.18a11.1 11.1 0 0 1 5.8 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.59.23 2.76.11 3.05.74.81 1.19 1.84 1.19 3.1 0 4.43-2.69 5.41-5.25 5.69.41.35.78 1.05.78 2.12 0 1.53-.01 2.76-.01 3.14 0 .31.21.67.8.56A10.52 10.52 0 0 0 23.5 12C23.5 5.65 18.35.5 12 .5z"/></svg>
      <span>github.com/starmito/onda</span>
    </a>
  </div>
</div>

<style>
  .help-page {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2rem;
    padding: 2rem;
    width: 100%;
    max-width: 100%;
    margin: 0 auto;
    box-sizing: border-box;
  }

  .hero {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
  }

  .hero-icon :global(svg) {
    width: 80px;
    height: 80px;
    stroke: var(--accent);
    opacity: 0.8;
  }

  .hero-title {
    margin: 0;
    font-size: 2rem;
    font-weight: 700;
    color: var(--text-primary);
  }

  .hero-version {
    font-size: 0.9rem;
    color: var(--text-secondary);
    font-weight: 500;
  }

  .services {
    width: 100%;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(22rem, 1fr));
    gap: 0.75rem;
  }

  .services > .section-title {
    grid-column: 1 / -1;
    margin-bottom: 0;
  }

  .controls {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .section-title {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--text-secondary);
    text-transform: uppercase;
    letter-spacing: 1px;
  }

  .service-row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 8px;
  }

  .service-icon :global(svg) {
    width: 20px;
    height: 20px;
    stroke: var(--text-secondary);
  }

  .service-name {
    flex: 0 0 80px;
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .service-version {
    flex: 1;
    font-size: 0.8rem;
    color: var(--text-secondary);
    text-align: right;
    font-family: monospace;
  }

  .service-status {
    width: 24px;
    height: 24px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 0.85rem;
    font-weight: bold;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .status-ok { background: rgba(76, 175, 80, 0.15); color: #4caf50; }
  .status-error { background: rgba(244, 67, 54, 0.15); color: #f44336; }
  .status-loading { background: rgba(255, 152, 0, 0.15); color: #ff9800; }

  /* Control buttons */
  .control-buttons {
    display: flex;
    gap: 10px;
  }

  .ctrl-btn {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 20px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
    transition: all 0.15s ease;
  }

  .ctrl-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    border-color: var(--accent);
  }

  .ctrl-start:hover:not(:disabled) {
    background: rgba(76, 175, 80, 0.15);
    border-color: #4caf50;
  }
  .ctrl-start :global(svg) { stroke: #4caf50; }

  .ctrl-stop:hover:not(:disabled) {
    background: rgba(244, 67, 54, 0.15);
    border-color: #f44336;
  }
  .ctrl-stop :global(svg) { stroke: #f44336; }

  .ctrl-btn:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .ctrl-btn :global(svg) {
    stroke: var(--accent);
  }

  /* About section */
  .about {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    text-align: center;
    max-width: 40rem;
  }

  .about-text {
    margin: 0;
    font-size: 0.9rem;
    line-height: 1.55;
    color: var(--text-secondary, var(--text-primary));
    opacity: 0.9;
  }

  .about-link {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.6rem 1rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 0.85rem;
    font-weight: 600;
    text-decoration: none;
    transition: all 0.15s ease;
  }

  .about-link:hover {
    background: var(--bg-hover);
    border-color: var(--accent);
  }

  .about-link :global(svg) {
    color: var(--accent);
    flex: 0 0 auto;
  }
</style>
