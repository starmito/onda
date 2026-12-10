<script lang="ts">
  import PresetsPanel from './PresetsPanel.svelte';
  import ProgressPanel from './ProgressPanel.svelte';
  import VramLaunchInfo from './VramLaunchInfo.svelte';
  import { validateExecutePreset } from './executeValidation';
  import { blockedRetryMessage } from './queueRetryText';
  import { uploadAudio, clearQueue, separateAudio, cancelQueue, getProcessesStatus, deleteQueueSong } from './api';
  import type { ProcessStatus, QueueJob, PipelineStep } from './api';
  import { IconUpload, IconCheck, IconClose, IconPlay, IconSquare, IconBan } from './icons';
  import { getDefaultChecked, withToggledCheck, withToggledAll } from './queueDefaults';
  import type { QueueFile } from './queueDefaults';

  let {
    presetName = '',
    displayName = '',
    queueFiles = [] as QueueFile[],
    savedPresets = [] as {name: string, config: any}[],
    queueJobs = [] as QueueJob[],
    separating = false,
    pipelineStatus = 'idle',
    currentProgress = 0,
    pipelineStep = '',
    pipelineSong = '',
    pipelineEta = '',
    inferenceDevice = '',
    pipelineModel = '',
    pipelineFlags = '',
    hidePresetSelector = false,
    onPresetChange = (name: string) => {},
    onError = (msg: string) => {},
    onQueueChange = (files: QueueFile[]) => {},
    onStart = (config: any) => {},
    onCancel = () => {},
    onRemoveFile = (id: string) => {},
    onViewResult = () => {},
  }: {
    presetName?: string;
    displayName?: string;
    queueFiles?: QueueFile[];
    savedPresets?: {name: string, config: any}[];
    queueJobs?: QueueJob[];
    separating?: boolean;
    pipelineStatus?: string;
    currentProgress?: number;
    pipelineStep?: string;
    pipelineSong?: string;
    pipelineEta?: string;
    inferenceDevice?: string;
    pipelineModel?: string;
    pipelineFlags?: string;
    hidePresetSelector?: boolean;
    onPresetChange?: (name: string) => void;
    onError?: (msg: string) => void;
    onQueueChange?: (files: QueueFile[]) => void;
    onStart?: (config: any) => void;
    onCancel?: () => void;
    onRemoveFile?: (id: string) => void;
    onViewResult?: () => void;
  } = $props();

  // ---- Real-time process / VRAM status ----
  let processStatus = $state<ProcessStatus | null>(null);
  let blockedMsg = $state<string | null>(null);
  let blockedRetries = $state(0);
  let vramDismissed = $state(false);

  // ---- Per-step progress derived from the active backend job ----
  let processingJob = $derived(queueJobs.find((j: QueueJob) => j.status === 'processing'));
  let processingSteps = $derived(processingJob?.steps);

  // ---- Local toast (supports info/warning without touching App.svelte) ----
  let toastMessage = $state('');
  let toastType = $state<'success' | 'error' | 'info' | 'warning'>('success');
  let toastTimer = $state<ReturnType<typeof setTimeout> | null>(null);

  // ---- VRAM preview for the selected preset ----
  let selectedSteps = $derived<PipelineStep[]>(
    savedPresets.find(p => p.name === presetName)?.config?.steps ?? []
  );

  // ---- Inline execute validation message ----
  let executeError = $state('');

  function showToast(message: string, type: 'success' | 'error' | 'info' | 'warning') {
    toastMessage = message;
    toastType = type;
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toastMessage = '';
    }, 3000);
  }

  async function pollProcessesStatus() {
    try {
      const status = await getProcessesStatus();
      processStatus = status;
      const blockedJob = status.queue_jobs?.find((j: any) => j.status === 'blocked_no_gpu');
      if (status.blocked && status.blocked.length > 0) {
        blockedMsg = status.blocked[0].message;
        blockedRetries = blockedJob?.blocked_retries ?? 0;
      } else if (blockedJob) {
        blockedMsg = blockedJob.blocked_reason_msg || blockedJob.blocked_reason || 'Memoria GPU insuficiente';
        blockedRetries = blockedJob.blocked_retries ?? 0;
      } else {
        blockedMsg = null;
        blockedRetries = 0;
      }
    } catch {
      // Silently ignore polling errors so the UI keeps working
    }
  }

  $effect(() => {
    const hasUnfinishedJobs = queueJobs.some(j => j.status !== 'done' && j.status !== 'error');
    if (!hasUnfinishedJobs) {
      blockedMsg = null;
      blockedRetries = 0;
      processStatus = null;
      return;
    }
    pollProcessesStatus();
    const interval = setInterval(pollProcessesStatus, 1000);
    return () => clearInterval(interval);
  });

  $effect(() => {
    if (!blockedMsg) {
      vramDismissed = false;
    }
  });

  $effect(() => {
    // Clear the inline error as soon as the user picks a real preset.
    if (presetName) {
      executeError = '';
    }
  });

  async function handleCancel() {
    try {
      await cancelQueue();
    } catch (err: any) {
      showToast(`Error al cancelar: ${err.message || 'unknown'}`, 'error');
      return;
    }
    blockedMsg = null;
    if (onCancel) onCancel();
    showToast('Tarea cancelada', 'info');
  }

  async function handleForce() {
    try {
      await cancelQueue();
    } catch (err: any) {
      showToast(`Error al cancelar: ${err.message || 'unknown'}`, 'error');
      return;
    }

    const selected = savedPresets.find(p => p.name === presetName);
    const preset = selected ? selected.name : presetName || '';
    const filesToForce = queueFiles.filter(qf => qf.checked && qf.path);

    if (filesToForce.length === 0) {
      showToast('Marca al menos un archivo en la cola', 'error');
      return;
    }

    for (const qf of filesToForce) {
      try {
        await separateAudio({ preset, input: qf.path!, force_vram: true, force_ram: true });
      } catch (err: any) {
        showToast(`Error al forzar: ${err.message || 'unknown'}`, 'error');
        return;
      }
    }

    blockedMsg = null;
    showToast('Continuando sin comprobar VRAM', 'warning');
  }

  // ---- Drag & Drop state ----
  let dragCounter = $state(0);

  // ---- File handlers ----
  async function handleFilesAdded(newFiles: File[]) {
    const updated = [...queueFiles];
    for (const f of newFiles) {
      const id = crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`;
      const qf: QueueFile = {
        file: f,
        id,
        status: 'uploading',
        checked: getDefaultChecked('uploading'),
        userTouched: false,
      };
      updated.push(qf);
      onQueueChange([...updated]);
      try {
        const res = await uploadAudio(f);
        const idx = updated.findIndex(q => q.id === id);
        if (idx !== -1) {
          const q = updated[idx];
          const checked = q.userTouched ? q.checked : getDefaultChecked('waiting');
          updated[idx] = { ...q, status: 'waiting', path: res.path, checked };
          onQueueChange([...updated]);
        }
      } catch (err: any) {
        const idx = updated.findIndex(q => q.id === id);
        if (idx !== -1) {
          const q = updated[idx];
          const checked = q.userTouched ? q.checked : getDefaultChecked('error');
          updated[idx] = { ...q, status: 'error', errorMsg: err.message || 'Upload failed', checked };
          onQueueChange([...updated]);
        }
      }
    }
  }

  function handleDropZoneFile(f: File) {
    handleFilesAdded([f]);
  }

  function handleDropZoneDragOver(e: DragEvent) {
    e.preventDefault();
  }

  function handleDropZoneDrop(e: DragEvent) {
    e.preventDefault();
    const files = e.dataTransfer?.files;
    if (files && files.length > 0) {
      for (let i = 0; i < files.length; i++) {
        handleDropZoneFile(files[i]);
      }
    }
  }

  function handleDropZoneClick() {
    const input = document.getElementById('pipeline-dropzone-input') as HTMLInputElement;
    input?.click();
  }

  function handleDropZoneInput(e: Event) {
    const input = e.target as HTMLInputElement;
    if (input.files) {
      handleFilesAdded(Array.from(input.files));
      input.value = '';
    }
  }

  function handleToggleQueueFile(id: string) {
    onQueueChange(withToggledCheck(queueFiles, id));
  }

  function handleToggleAll() {
    onQueueChange(withToggledAll(queueFiles));
  }

  async function handleClearQueue() {
    try {
      await clearQueue();
    } catch {
      // ignore — backend will sync on next poll
    }
    onQueueChange([]);
  }

  async function handleRemoveQueueFile(id: string) {
    const qf = queueFiles.find((q) => q.id === id);
    if (!qf) return;

    const song = songNameForQueueFile(qf);
    const confirmed = window.confirm(`¿Eliminar "${qf.file.name}" de la cola? Se borrará el archivo original y los stems generados. Esta acción no se puede deshacer.`);
    if (!confirmed) return;

    if (song) {
      const inputName = qf.path?.split('/').pop() || qf.file.name;
      try {
        await deleteQueueSong(song, inputName);
      } catch (err: any) {
        showToast(`Error al quitar de la cola: ${err.message || 'unknown'}`, 'error');
        return;
      }
    }

    onQueueChange(queueFiles.filter((q) => q.id !== id));
  }

  function statusBadgeClass(status: string): string {
    switch (status) {
      case 'done': return 'badge badge-green';
      case 'error': return 'badge badge-red';
      case 'processing': return 'badge badge-yellow';
      case 'uploading': return 'badge badge-blue';
      default: return 'badge';
    }
  }

  function songNameForQueueFile(qf: QueueFile): string {
    const raw = qf.path?.split('/').pop() || qf.file.name;
    return raw.replace(/\.[^.]+$/, '');
  }

  function getJobForQueueFile(qf: QueueFile): QueueJob | undefined {
    const song = songNameForQueueFile(qf);
    return queueJobs.find(j => j.song === song || j.song.startsWith(song));
  }

  // ---- Execute handler ----
  function handleExecute() {
    const validation = validateExecutePreset(presetName, savedPresets);
    if (!validation.ok) {
      executeError = validation.message;
      console.warn('[PipelineView] Ejecutar bloqueado:', validation.message);
      onError(validation.message);
      return;
    }
    executeError = '';
    const selected = savedPresets.find(p => p.name === presetName)!;
    const config = selected.config;
    config.preset = presetName || undefined;
    onStart(config);
  }
</script>

<section class="pipeline-view">
  <h2 class="pipeline-title">{displayName || presetName || 'Pipeline'}</h2>

  <!-- DropZone -->
  <section class="dropzone-section">
    <div
      class="dropzone"
      ondragover={handleDropZoneDragOver}
      ondrop={handleDropZoneDrop}
      onclick={handleDropZoneClick}
      onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleDropZoneClick(); } }}
      role="button"
      tabindex="0"
    >
      <span class="dropzone-icon">{@html IconUpload}</span>
      <span class="dropzone-text">Arrastra archivos aquí o haz clic</span>
      <span class="dropzone-hint">WAV, MP3, FLAC, OGG, M4A</span>
    </div>
    <input
      id="pipeline-dropzone-input"
      type="file"
      hidden
      accept="audio/*"
      multiple
      onchange={handleDropZoneInput}
    />
  </section>

  <!-- FileQueue -->
  {#if queueFiles.length > 0}
    <section class="queue-section">
      <div class="queue-header">
        <span class="queue-title">Preparación ({queueFiles.length})</span>
        <button class="btn-clear" onclick={handleClearQueue}>Limpiar</button>
      </div>
      <div class="queue-columns-header">
        <input
          type="checkbox"
          checked={queueFiles.length > 0 && queueFiles.every(qf => qf.checked)}
          onchange={handleToggleAll}
          title="Seleccionar / Deseleccionar todas"
        />
        <span class="col-title">Título</span>
        <span class="col-progress">Progreso</span>
        <span class="col-status">Estado</span>
        <span class="col-action"></span>
      </div>
      <div class="queue-list">
        {#snippet queueRow(qf: QueueFile)}
          <input
            type="checkbox"
            checked={qf.checked}
            onclick={(e) => { e.stopPropagation(); }}
            onchange={(e) => { e.stopPropagation(); handleToggleQueueFile(qf.id); }}
            title={qf.status === 'done' ? 'Marcar para reprocesar' : 'Seleccionar archivo'}
          />
          <span
            class="queue-name"
            title={qf.file.name}
          >
            {qf.file.name}
            {#if getJobForQueueFile(qf)?.ran_on_cpu || getJobForQueueFile(qf)?.device === 'cpu'}
              <span class="cpu-row-badge" title="Este trabajo se ejecutó en CPU">CPU</span>
            {/if}
          </span>
          <span class="queue-progress">
            {#if qf.status === 'processing' && qf.current_step != null && qf.total_steps != null}
              <span class="step-label">Paso {qf.current_step}/{qf.total_steps}{#if qf.step_name}: {qf.step_name}{/if}</span>
              <div class="mini-progress-bar">
                <div class="mini-progress-fill" style="width: {qf.progress ?? 0}%"></div>
              </div>
            {:else if qf.status === 'done'}
              <span class="step-label done">{@html IconCheck} Completado</span>
              <div class="mini-progress-bar">
                <div class="mini-progress-fill done" style="width:100%"></div>
              </div>
            {:else if qf.status === 'error'}
              <span class="step-label error">Error</span>
              {#if qf.errorMsg}
                <span class="queue-error-msg" title={qf.errorMsg}>{qf.errorMsg}</span>
              {/if}
              <div class="mini-progress-bar">
                <div class="mini-progress-fill error" style="width:100%"></div>
              </div>
            {/if}
          </span>
          <span class={statusBadgeClass(qf.status)}>{qf.status}</span>
          <button class="btn-remove" onclick={(e) => { e.stopPropagation(); handleRemoveQueueFile(qf.id); }}>{@html IconClose}</button>
        {/snippet}
        {#each queueFiles as qf (qf.id)}
          {#if qf.status === 'done'}
            <div
              class="queue-row done-row"
              role="button"
              tabindex="0"
              onclick={() => onViewResult()}
              onkeydown={(e) => { if (e.key === 'Enter') onViewResult(); }}
            >
              {@render queueRow(qf)}
            </div>
          {:else}
            <div class="queue-row">
              {@render queueRow(qf)}
            </div>
          {/if}
        {/each}
      </div>
    </section>
  {/if}

  <!-- PresetsPanel (locked to presetName, no preset selector) -->
  {#if queueFiles.length > 0}
    {#if hidePresetSelector}
      <!-- Built-in preset: no selector, direct execute button -->
      <section class="direct-execute-section">
        {#if !separating && selectedSteps.length > 0}
          <VramLaunchInfo steps={selectedSteps} />
        {/if}

        <button class="btn-execute-direct" onclick={handleExecute} disabled={separating || queueFiles.filter(q => q.checked).length === 0}>
          {@html IconPlay} Ejecutar {displayName || presetName}
        </button>

        {#if separating}
          <button
            class="btn-stop"
            onclick={onCancel}
            title="Cancela el proceso en curso y limpia la cola de espera"
            aria-label="Cancela el proceso en curso y limpia la cola de espera"
          >
            {@html IconSquare} Detener
          </button>
          <span class="stop-hint">Cancela el proceso en curso y limpia la cola de espera</span>

          <div class="progress-card">
            <ProgressPanel
              status={pipelineStatus}
              step={pipelineStep}
              song={pipelineSong}
              eta={pipelineEta}
              device={inferenceDevice}
              model={pipelineModel}
              flags={pipelineFlags}
              progress={currentProgress}
              steps={processingSteps}
              jobs={queueJobs}
              gpuInfo={processStatus?.gpu}
            />
          </div>
        {/if}
      </section>
    {:else}
      {#if !separating && selectedSteps.length > 0}
        <div class="vram-launch-wrap">
          <VramLaunchInfo steps={selectedSteps} />
        </div>
      {/if}
      <PresetsPanel
        presets={savedPresets}
        selectedPreset={presetName}
        onSelectPreset={(name) => onPresetChange(name)}
        hasFiles={queueFiles.some(qf => qf.checked)}
        disabled={separating}
        onExecute={handleExecute}
        onCancel={handleCancel}
        onForce={handleForce}
        errorMessage={executeError}

        progress={currentProgress}
        status={pipelineStatus}
        step={pipelineStep}
        song={pipelineSong}
        eta={pipelineEta}
        device={inferenceDevice}
        model={pipelineModel}
        flags={pipelineFlags}
        steps={processingSteps}
        jobs={queueJobs}
      />
    {/if}
  {/if}

  <!-- Progress panel for jobs started outside this client (e.g. API) when
       there are no local queue files to host it. -->
  {#if queueFiles.length === 0 && (separating || pipelineStatus === 'running' || processingJob)}
    <section class="direct-execute-section">
      <button
        class="btn-stop"
        onclick={onCancel}
        title="Cancela el proceso en curso y limpia la cola de espera"
        aria-label="Cancela el proceso en curso y limpia la cola de espera"
      >
        {@html IconSquare} Detener
      </button>
      <span class="stop-hint">Cancela el proceso en curso y limpia la cola de espera</span>

          <div class="progress-card">
            <ProgressPanel
              status={pipelineStatus}
              step={pipelineStep}
              song={pipelineSong}
              eta={pipelineEta}
              device={inferenceDevice}
              model={pipelineModel}
              flags={pipelineFlags}
              progress={currentProgress}
              steps={processingSteps}
              jobs={queueJobs}
              gpuInfo={processStatus?.gpu}
            />
          </div>
        </section>
      {/if}
    </section>

{#if blockedMsg && !vramDismissed}
  <div class="vram-modal-overlay" role="dialog" aria-modal="true">
    <div class="vram-modal-panel">
      <div class="vram-modal-header">
        <h3>{@html IconBan} No hay memoria GPU suficiente</h3>
        <button class="vram-modal-close" onclick={() => vramDismissed = true} aria-label="Cerrar aviso">{@html IconClose}</button>
      </div>
      <p class="vram-modal-reason">{blockedMsg}</p>
      <p class="vram-modal-info">{blockedRetryMessage(blockedRetries)}</p>
      <div class="vram-modal-actions">
        <button class="btn-stop" onclick={handleCancel}>Detener</button>
        <button class="btn-force" onclick={handleForce}>Continuar de todos modos</button>
      </div>
    </div>
  </div>
{/if}

{#if toastMessage}
  <div class="toast {toastType}">{toastMessage}</div>
{/if}

<style>
  .pipeline-view {
    width: 100%;
    margin: 0 auto;
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 1.5rem;
    box-sizing: border-box;
    padding: 0 1rem;
  }

  /* Workbench: en pantallas anchas el ancho se llena con ESTRUCTURA, no estirando
     una sola columna. Trabajo (dropzone + cola) a la izquierda, panel de acciones
     (VRAM + presets) a la derecha. */
  @media (min-width: 1400px) {
    .pipeline-view {
      display: grid;
      grid-template-columns: minmax(0, 1.7fr) minmax(24rem, 1fr);
      align-items: start;
    }
    .pipeline-view > .pipeline-title {
      grid-column: 1 / -1;
      max-width: none;
      text-align: left;
    }
    .pipeline-view > .dropzone-section,
    .pipeline-view > .queue-section {
      grid-column: 1;
    }
    .pipeline-view > .vram-launch-wrap,
    .pipeline-view > :global(.presets-section) {
      grid-column: 2;
    }
  }

  .pipeline-title {
    margin: 0;
    font-size: 1.2rem;
    font-weight: 700;
    color: var(--text-primary);
    text-align: center;
    padding: 0.5rem 1rem;
    border-bottom: 2px solid transparent;
    border-image: linear-gradient(90deg, var(--accent-glow), var(--accent-subtle)) 1;
    width: 100%;
    max-width: 500px;
  }

  /* DropZone */
  .dropzone-section {
    width: 100%;
  }

  .dropzone {
    width: 100%;
    box-sizing: border-box;
    border: 2px dashed var(--border);
    border-radius: 12px;
    padding: 2rem 1rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
    transition: border-color 0.2s, background 0.2s;
    background: var(--bg-primary);
  }
  .dropzone:hover {
    border-color: var(--accent);
    background: var(--bg-hover);
  }
  .dropzone-icon {
    font-size: 2rem;
  }
  .dropzone-text {
    font-size: 0.95rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .dropzone-hint {
    font-size: 0.75rem;
    color: var(--text-muted);
  }

  /* FileQueue */
  .queue-section {
    width: 100%;
  }
  .queue-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.5rem;
  }
  .queue-title {
    font-size: 0.9rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .btn-clear {
    padding: 0.3rem 0.8rem;
    background: #2a1a1a;
    border: 1px solid #4a2a2a;
    border-radius: 6px;
    color: #e57373;
    font-size: 0.75rem;
    font-weight: 600;
    cursor: pointer;
  }
  .btn-clear:hover {
    background: #3a1a1a;
  }
  .queue-list {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .queue-columns-header {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 12px;
    background: rgba(128,128,128,0.08);
    border-bottom: 1px solid var(--border);
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    color: var(--text-secondary);
  }
  .queue-columns-header input[type="checkbox"] {
    flex-shrink: 0;
    width: 16px;
    height: 16px;
    cursor: pointer;
    accent-color: var(--accent);
  }
  .col-title { flex: 1; }
  .col-progress { width: 11.25rem; text-align: center; }
  .col-status { width: 5.625rem; text-align: center; }
  .col-action { width: 2rem; }
  .queue-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 0.75rem;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 8px;
    font-size: 0.85rem;
  }
  .queue-row input[type="checkbox"] {
    accent-color: var(--accent);
    flex-shrink: 0;
    cursor: default;
  }
  .queue-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    color: var(--text-primary);
  }
  .badge {
    padding: 0.15rem 0.5rem;
    border-radius: 10px;
    font-size: 0.65rem;
    font-weight: 700;
    text-transform: uppercase;
    flex-shrink: 0;
    background: #2a2a4a;
    color: var(--text-secondary);
  }
  .badge-green { background: #1b3a1b; color: #81c784; }
  .badge-red { background: #3a1b1b; color: #e57373; }
  .badge-yellow { background: #3a3a1b; color: #ffd54f; }
  .badge-blue { background: #1b2a3a; color: #64b5f6; }
  .cpu-row-badge {
    display: inline-flex;
    align-items: center;
    margin-left: 0.4rem;
    padding: 0.1rem 0.4rem;
    background: rgba(255, 152, 0, 0.15);
    border: 1px solid rgba(255, 152, 0, 0.35);
    border-radius: 10px;
    color: #ffb74d;
    font-size: 0.6rem;
    font-weight: 700;
    text-transform: uppercase;
    vertical-align: middle;
  }
  .btn-remove {
    background: none;
    border: none;
    color: var(--text-muted);
    font-size: 0.8rem;
    cursor: pointer;
    padding: 0.1rem 0.3rem;
  }
  .btn-remove:hover {
    color: #e57373;
  }

  /* Animation */
  .pipeline-view {
    animation: fadeIn 0.3s ease;
  }

  @keyframes fadeIn {
    from { opacity: 0; }
    to { opacity: 1; }
  }

  /* Direct execute section (hidePresetSelector mode) */
  .direct-execute-section {
    width: 100%;
    box-sizing: border-box;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 20px;
    margin: 12px 0;
  }

  .btn-execute-direct {
    width: 100%;
    padding: 14px;
    background: var(--accent);
    color: #fff;
    border: none;
    border-radius: 8px;
    font-size: 17px;
    font-weight: bold;
    cursor: pointer;
    margin-bottom: 12px;
    transition: background 0.2s;
  }
  .btn-execute-direct:hover {
    background: var(--accent-light);
  }
  .btn-execute-direct:disabled {
    opacity: 0.3;
    cursor: not-allowed;
  }

  .progress-card {
    background: var(--bg-primary);
    border-radius: 8px;
    padding: 14px;
  }
  .progress-header {
    display: flex;
    gap: 12px;
    align-items: center;
    margin-bottom: 8px;
  }
  .progress-status {
    font-weight: bold;
    color: var(--accent-light);
    text-transform: uppercase;
    font-size: 13px;
  }
  .progress-step {
    color: var(--text-secondary);
    font-size: 13px;
  }
  .progress-bar-wrap {
    height: 8px;
    background: var(--bg-surface);
    border-radius: 4px;
    margin-bottom: 8px;
    overflow: hidden;
  }
  .progress-bar-fill {
    height: 100%;
    background: linear-gradient(90deg, var(--accent), #4caf50);
    border-radius: 4px;
    transition: width 0.3s ease;
  }
  .progress-meta {
    display: flex;
    gap: 16px;
    flex-wrap: wrap;
    align-items: center;
    font-size: 12px;
  }
  .progress-pct {
    font-weight: bold;
    color: #4caf50;
    font-size: 16px;
  }
  .progress-song {
    color: var(--text-secondary);
  }
  .progress-eta {
    color: #ff9800;
  }
  .progress-device {
    color: var(--text-secondary);
    font-size: 11px;
    background: rgba(128,128,128,0.1);
    padding: 2px 8px;
    border-radius: 4px;
  }
  .progress-device.cpu {
    color: #ffb74d;
    background: rgba(255, 152, 0, 0.12);
    border: 1px solid rgba(255, 152, 0, 0.25);
  }
  .progress-model {
    color: var(--accent-light);
    font-size: 11px;
    background: rgba(128,128,128,0.1);
    padding: 2px 8px;
    border-radius: 4px;
  }
  .progress-flags {
    color: var(--text-secondary);
    font-size: 11px;
    background: rgba(128,128,128,0.1);
    padding: 2px 8px;
    border-radius: 4px;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .btn-stop {
    width: 100%;
    padding: 12px;
    background: #4a1a1a;
    color: #e57373;
    border: 1px solid #6a2a2a;
    border-radius: 8px;
    font-size: 15px;
    font-weight: bold;
    cursor: pointer;
    margin-bottom: 12px;
    transition: background 0.2s;
  }
  .btn-stop:hover {
    background: #5a2a2a;
  }
  .stop-hint {
    display: block;
    font-size: 0.75rem;
    color: var(--text-muted);
    margin-top: -8px;
    margin-bottom: 12px;
    text-align: center;
  }

  /* Mini progress bar inside queue rows */
  .queue-progress {
    width: 11.25rem;
    display: flex;
    flex-direction: column;
    gap: 3px;
    align-items: center;
  }
  .step-label {
    font-size: 0.7rem;
    color: var(--text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 100%;
    text-align: center;
  }
  .step-label.done { color: #81c784; }
  .step-label.error { color: #e57373; }
  .mini-progress-bar {
    width: 100%;
    max-width: 120px;
    height: 4px;
    background: var(--bg-hover);
    border-radius: 2px;
    overflow: hidden;
  }
  .mini-progress-fill {
    height: 100%;
    background: linear-gradient(90deg, var(--accent), #4caf50);
    border-radius: 2px;
    transition: width 0.3s ease;
  }
  .mini-progress-fill.done { background: #4caf50; }
  .mini-progress-fill.error { background: #e57373; }
  .queue-error-msg {
    font-size: 0.7rem;
    color: #e57373;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: center;
  }
  .done-row {
    cursor: pointer;
    border-color: var(--accent-border);
    transition: background 0.2s, border-color 0.2s;
  }
  .done-row:hover {
    background: var(--accent-subtle);
    border-color: var(--accent);
  }

  .btn-force {
    padding: 12px;
    background: #4a3a1a;
    color: #ffd54f;
    border: 1px solid #6a5a2a;
    border-radius: 8px;
    font-size: 15px;
    font-weight: bold;
    cursor: pointer;
    transition: background 0.2s;
  }
  .btn-force:hover {
    background: #5a4a2a;
  }

  .vram-launch-wrap {
    width: 100%;
    box-sizing: border-box;
  }

  .progress-gpu {
    color: var(--text-secondary);
    font-size: 11px;
    background: rgba(128,128,128,0.1);
    padding: 2px 8px;
    border-radius: 4px;
  }
  .progress-gpu.vram-low {
    background: rgba(244, 67, 54, 0.15);
    color: #ef5350;
  }

  /* Local toast */
  .toast {
    position: fixed;
    bottom: 24px;
    right: 24px;
    padding: 12px 18px;
    border-radius: 8px;
    color: #fff;
    font-weight: 600;
    z-index: 1000;
    box-shadow: 0 4px 12px rgba(0,0,0,0.3);
    animation: slideIn 0.2s ease;
  }
  .toast.success { background: #4caf50; }
  .toast.error { background: #f44336; }
  .toast.info { background: #2196f3; }
  .toast.warning { background: #ff9800; }

  @keyframes slideIn {
    from { transform: translateY(12px); opacity: 0; }
    to { transform: translateY(0); opacity: 1; }
  }

  /* VRAM warning modal */
  .vram-modal-overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.7);
    z-index: 1100;
    display: flex;
    align-items: center;
    justify-content: center;
    animation: fadeIn 0.15s ease;
  }
  .vram-modal-panel {
    background: var(--bg-surface, #1e1e2e);
    border: 1px solid var(--border, #333);
    border-radius: 12px;
    width: 90vw;
    max-width: 460px;
    padding: 20px;
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.5);
    color: var(--text-primary);
  }
  .vram-modal-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 12px;
    gap: 12px;
  }
  .vram-modal-header h3 {
    margin: 0;
    font-size: 1rem;
    color: #ff9800;
  }
  .vram-modal-close {
    background: transparent;
    border: none;
    color: var(--text-muted);
    font-size: 1.1rem;
    cursor: pointer;
    padding: 4px 8px;
    line-height: 1;
  }
  .vram-modal-close:hover {
    color: var(--text-primary);
  }
  .vram-modal-reason {
    margin: 0 0 10px;
    font-size: 0.9rem;
    color: var(--text-secondary);
    word-break: break-word;
  }
  .vram-modal-info {
    margin: 0 0 16px;
    font-size: 0.8rem;
    color: var(--text-muted);
  }
  .vram-modal-actions {
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
  }
  .vram-modal-actions .btn-stop,
  .vram-modal-actions .btn-force {
    flex: 1;
    min-width: 140px;
    margin-bottom: 0;
  }

  /* Móvil: la cola deja de ser una tabla de 4 columnas y pasa a filas apiladas. */
  @media (max-width: 700px) {
    .queue-columns-header {
      display: none;
    }
    .queue-row {
      flex-wrap: wrap;
      row-gap: 0.35rem;
    }
    .queue-name {
      flex: 1 1 calc(100% - 3.5rem);
    }
    .queue-progress {
      width: 100%;
      align-items: flex-start;
    }
  }
</style>
