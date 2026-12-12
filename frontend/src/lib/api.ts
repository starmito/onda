import {
  convertFileSrc,
  getApiBase,
  getLocalStorageCached,
  getRuntimeMode,
  invokeTauri,
  isTauri,
  loadLocalStorage,
  type LocalStorage,
} from './runtimeConfig';

// Structured error returned by DAW audio endpoints when the source file is missing.
export interface DAWErrorResponse {
  error: string;
  code?: string;
  file?: string;
  help?: string;
}

// Error thrown when a DAW audio endpoint reports a missing file.
export class DAWAudioNotFoundError extends Error {
  public readonly code = 'file_not_found';
  public readonly fileName: string;
  constructor(fileName: string, help?: string) {
    super(help || `Archivo no encontrado: ${fileName}. Vuelve a subirlo para continuar.`);
    this.fileName = fileName;
  }
}

async function parseDAWError(response: Response): Promise<Error> {
  try {
    const data = (await response.json()) as DAWErrorResponse;
    if (response.status === 404 && data.code === 'file_not_found') {
      return new DAWAudioNotFoundError(data.file || 'archivo desconocido', data.help);
    }
    return new Error(data.error || `Request failed with status ${response.status}`);
  } catch {
    return new Error(`Request failed with status ${response.status}: ${response.statusText}`);
  }
}

async function dawFetch<T>(input: RequestInfo | URL, init?: RequestInit): Promise<T> {
  const res = await fetch(input, init);
  if (!res.ok) {
    throw await parseDAWError(res);
  }
  return (await res.json()) as T;
}

// ---- Local storage helpers (Tauri) ----

/** Carpetas locales configuradas o error claro si no están disponibles. */
async function requireLocalStorage(): Promise<LocalStorage> {
  const storage = await loadLocalStorage();
  if (!storage) {
    throw new Error('El almacenamiento local no está disponible');
  }
  return storage;
}

/** Une segmentos con el separador de la ruta base (respeta `\` en Windows). */
function joinLocalPath(base: string, ...segments: string[]): string {
  const sep = base.includes('\\') && !base.includes('/') ? '\\' : '/';
  const normalize = (part: string) => part.replace(/[\\/]+/g, sep).replace(/^[\\/]+/, '');
  let out = base.replace(/[\\/]+$/, '');
  for (const segment of segments) {
    out += sep + normalize(segment);
  }
  return out;
}

/** Nombre de fichero sin rutas (defensa ante nombres manipulados). */
function baseFileName(name: string): string {
  return name.split(/[\\/]/).pop() || name;
}

/** ¿Termina en una extensión de audio aceptada? */
function isAudioFileName(name: string): boolean {
  return /\.(wav|flac|mp3|ogg|m4a|aiff)$/i.test(name);
}

/**
 * Escribe bytes en disco dentro de la app nativa.
 *
 * Usa el comando `write_file` del plugin `fs` con el cuerpo **en binario** (no
 * como array JSON), de modo que un fichero de decenas de MB no infla el IPC.
 * Es el mismo camino que expone `writeFile` de `@tauri-apps/plugin-fs`.
 */
async function writeLocalFileBytes(path: string, data: Uint8Array): Promise<void> {
  await invokeTauri<void>('plugin:fs|write_file', data, {
    headers: {
      path: encodeURIComponent(path),
      options: '{}',
    },
  });
}

/** Lee los bytes de un fichero local (plugin `fs`). */
async function readLocalFileBytes(path: string): Promise<Uint8Array> {
  const result = await invokeTauri<ArrayBuffer | number[]>('plugin:fs|read_file', { path });
  return result instanceof ArrayBuffer ? new Uint8Array(result) : Uint8Array.from(result);
}

async function fileFromLocalPath(path: string): Promise<File> {
  const bytes = await readLocalFileBytes(path);
  const buffer = bytes.buffer.slice(
    bytes.byteOffset,
    bytes.byteOffset + bytes.byteLength,
  ) as ArrayBuffer;
  return new File([buffer], baseFileName(path));
}

/** ¿`path` está dentro de `dir`? (comparación normalizada, sin falsos prefijos). */
function pathIsInside(dir: string, path: string): boolean {
  if (!dir.trim() || !path.trim()) return false;
  const normalize = (value: string) => value.replace(/\\/g, '/').replace(/\/+$/, '');
  const base = normalize(dir);
  const target = normalize(path);
  return target === base || target.startsWith(`${base}/`);
}

/** Sube un fichero de audio al servidor de inferencia. */
async function uploadToServer(file: File): Promise<UploadResponse> {
  const formData = new FormData();
  formData.append('file', file);
  const res = await fetch(`${getApiBase()}/api/upload`, {
    method: 'POST',
    body: formData,
  });
  if (!res.ok) {
    throw new Error(`Upload failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as UploadResponse;
}

export interface HealthComponent {
  ok: boolean;
  detail?: string;
  version?: string;
  type?: 'cuda' | 'cpu';
  warning?: string;
  info?: string;
  usable_by_torch?: boolean;
  torch_info?: string;
  code?: string;
  total_mb?: number;
  used_mb?: number;
  free_mb?: number;
}

export interface VersionMismatchItem {
  component: string;
  expected: string;
  actual: string;
}

export interface VersionMismatch {
  ok: boolean;
  detail?: VersionMismatchItem[];
}

export interface HealthResponse {
  status: string;
  version: string;
  backend: HealthComponent;
  frontend: HealthComponent;
  pipeline: HealthComponent;
  gpu: HealthComponent;
  disk: HealthComponent;
  docker: HealthComponent;
  version_mismatch: VersionMismatch;
}

export interface BackendActionResponse {
  ok: boolean;
  detail: string;
}

export interface SeparateResponse {
  status: string;
  song: string;
}

export interface SeparateOptions {
  preset: string;
  input: string;
  pitch?: number;
  steps?: PipelineStep[];
  output?: string;
  force_vram?: boolean;
  force_ram?: boolean;
}

export interface StatusResponse {
  status: string;
  progress: number;
  step: string;
  song: string;
  elapsed: number;
  eta: number;
  files?: { name: string; path: string }[];
  error?: string;
  preset?: string;
  vocal_model?: string;
  stem_model?: string;
  drums_model?: string;
  bass_model?: string;
  pitch?: number;
}

export interface UploadResponse {
  path: string;
}

export interface ModelUploadResponse {
  name: string;
  display_name: string;
  category: string;
  type: string;
  path: string;
  size_mb: number;
  stems?: string[];
  num_stems?: number;
  manifest_missing?: boolean;
  inferred?: boolean;
}

export function downloadUrl(song: string, file: string): string {
  if (isTauri()) {
    const storage = getLocalStorageCached();
    if (storage) {
      return convertFileSrc(joinLocalPath(storage.stems_dir, song, file));
    }
  }
  return `${getApiBase()}/api/files/${encodeURIComponent(song)}/${encodeURIComponent(file)}`;
}

function pitchDirName(song: string, pitch: number): string {
  const base = baseFileName(song);
  return `${base}_pitch${pitch > 0 ? '+' : ''}${pitch}`;
}

export function pitchInputDownloadUrl(filename: string): string {
  if (isTauri()) {
    const storage = getLocalStorageCached();
    if (storage) {
      return convertFileSrc(joinLocalPath(storage.input_rubberband_dir, baseFileName(filename)));
    }
    return '';
  }
  return `${getApiBase()}/input_rubberband/${encodeURIComponent(filename)}`;
}

export function pitchDownloadUrl(song: string, pitch: number, file: string): string {
  if (isTauri()) {
    const storage = getLocalStorageCached();
    if (storage) {
      return convertFileSrc(
        joinLocalPath(storage.stems_dir, song, pitchDirName(song, pitch), baseFileName(file)),
      );
    }
    return '';
  }
  const pitchStr = pitch > 0 ? '+' + pitch : String(pitch);
  return `${getApiBase()}/api/pitch/files/${encodeURIComponent(song)}/${encodeURIComponent(pitchStr)}/${encodeURIComponent(file)}`;
}

export async function uploadAudio(file: File): Promise<UploadResponse> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    const name = baseFileName(file.name);
    if (!isAudioFileName(name)) {
      throw new Error('El fichero no tiene una extensión de audio válida');
    }
    const target = joinLocalPath(storage.input_dir, name);
    const bytes = new Uint8Array(await file.arrayBuffer());
    await writeLocalFileBytes(target, bytes);

    // En modo servidor la inferencia corre fuera: además hay que subir el
    // fichero. En modo local solo se guarda (la inferencia llegará en beta.3).
    if (getRuntimeMode() === 'server') {
      return uploadToServer(file);
    }
    return { path: target };
  }

  try {
    return await uploadToServer(file);
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during upload: ${String(err)}`);
  }
}

/**
 * Garantiza que el servidor de inferencia tenga el fichero y devuelve su ruta
 * en el servidor.
 *
 * En el navegador la ruta ya es del servidor. En la app nativa, si la ruta es
 * local (una entrada restaurada del disco) se lee y se sube. Si ya es una ruta
 * del servidor, se devuelve tal cual. En modo local no hay inferencia.
 */
export async function ensureServerUploaded(path: string, file?: File): Promise<string> {
  if (!isTauri() || getRuntimeMode() !== 'server') {
    return path;
  }
  const storage = await requireLocalStorage();
  const localPath = pathIsInside(storage.input_dir, path);
  // Ya está subido al servidor (p. ej. lo acaba de subir `uploadAudio`).
  if (path && !localPath) {
    return path;
  }

  // Si la ruta es local, el disco es la fuente de verdad: las filas
  // restauradas traen un `File` vacío de relleno, así que se lee del disco.
  let blob: File;
  if (localPath) {
    blob = await fileFromLocalPath(path);
  } else if (file) {
    blob = file;
  } else {
    return path;
  }

  const uploaded = await uploadToServer(blob);
  return uploaded.path;
}

/**
 * Descarga a `stems_dir` los resultados de un grupo recién inferido.
 *
 * Solo tiene sentido tras separar en modo servidor. Fuera de Tauri devuelve
 * una lista vacía.
 */
export async function downloadResultsToLocal(song: string): Promise<string[]> {
  if (!isTauri()) return [];
  const storage = await requireLocalStorage();
  return invokeTauri<string[]>('download_results_to_local', {
    baseUrl: getApiBase(),
    token: '',
    song,
    stemsDir: storage.stems_dir,
  });
}

export async function uploadPitchAudio(file: File): Promise<UploadResponse> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    const name = baseFileName(file.name);
    if (!isAudioFileName(name)) {
      throw new Error('El fichero no tiene una extensión de audio válida');
    }
    const target = joinLocalPath(storage.input_rubberband_dir, name);
    const bytes = new Uint8Array(await file.arrayBuffer());
    await writeLocalFileBytes(target, bytes);
    return { path: target };
  }
  try {
    const formData = new FormData();
    formData.append('file', file);
    const res = await fetch(`${getApiBase()}/api/upload/pitch`, {
      method: 'POST',
      body: formData,
    });
    if (!res.ok) {
      throw new Error(`Pitch upload failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as UploadResponse;
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during pitch upload: ${String(err)}`);
  }
}

export async function getHealth(): Promise<HealthResponse> {
  try {
    const res = await fetch(`${getApiBase()}/api/health`);
    if (!res.ok) {
      throw new Error(`Health check failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as HealthResponse;
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during health check: ${String(err)}`);
  }
}

export interface WhatsNewSection {
  title: string;
  items: string[];
}

export interface WhatsNewResponse {
  version: string;
  date?: string;
  sections: WhatsNewSection[];
}

export async function getWhatsNew(): Promise<WhatsNewResponse> {
  const res = await fetch(`${getApiBase()}/api/whatsnew`);
  if (!res.ok) {
    throw new Error(`WhatsNew request failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as WhatsNewResponse;
}

export async function separateAudio(opts: SeparateOptions): Promise<SeparateResponse> {
  if (isTauri() && getRuntimeMode() === 'local') {
    throw new Error('La inferencia local llegará en beta.3');
  }
  try {
    const body: Record<string, any> = {
      preset: opts.preset,
      input: opts.input,
    };
    if (opts.output) body.output = opts.output;
    if (opts.pitch !== undefined && opts.pitch !== 0) {
      body.pitch = opts.pitch;
    }
    if (opts.steps && opts.steps.length > 0) {
      body.steps = opts.steps;
    }
    if (opts.force_vram) {
      body.force_vram = true;
    }
    if (opts.force_ram) {
      body.force_ram = true;
    }
    const res = await fetch(`${getApiBase()}/api/separate`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      throw new Error(`Separation failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as SeparateResponse;
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during separation: ${String(err)}`);
  }
}

export async function getStatus(): Promise<StatusResponse> {
  try {
    const res = await fetch(`${getApiBase()}/api/status`);
    if (!res.ok) {
      throw new Error(`Status check failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as StatusResponse;
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during status check: ${String(err)}`);
  }
}

export async function deleteSong(song: string): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_group', {
      stemsDir: storage.stems_dir,
      group: song,
    });
    return;
  }
  const res = await fetch(`${getApiBase()}/api/files/${encodeURIComponent(song)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Delete failed with status ${res.status}: ${res.statusText}`);
  }
}

export async function deleteStem(song: string, name: string): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_stem', {
      stemsDir: storage.stems_dir,
      song,
      file: baseFileName(name),
    });
    return;
  }
  const res = await fetch(
    `${getApiBase()}/api/delete?file=${encodeURIComponent(song + '/' + name)}`,
    { method: 'DELETE' },
  );
  if (!res.ok) {
    throw new Error(`Delete failed with status ${res.status}: ${res.statusText}`);
  }
}

// ---- ModelLoader ---- 
export interface LocalModel {
  name: string;
  installed_name?: string;
  display_name?: string;
  category: string;
  type: string;
  size_mb: number;
  vram_estimate_mb?: number;
  path: string;
  stems?: string[];
  num_stems?: number;
  target?: string | null;
  manifest_missing?: boolean;
  inferred?: boolean;
  origin?: string;
}

export interface LocalModelsResponse {
  models: LocalModel[];
  categories?: string[];
}

// Returns the canonical backend identifier for a model. The pipeline and the
// VRAM calculator key measurements by the installed model name (directory
// name); the bare file name is not enough.
export function modelIdentifier(model: LocalModel): string {
  return model.installed_name || model.display_name || model.name;
}

export async function getLocalModels(): Promise<LocalModelsResponse> {
  const res = await fetch(`${getApiBase()}/api/models/list`);
  if (!res.ok) {
    throw new Error(`Model list failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as LocalModelsResponse;
}

export interface DownloadModelRequest {
  source: 'huggingface' | 'direct';
  repo?: string;
  url?: string;
  filename?: string;  // optional specific file to download
  category?: string;
  name?: string;
  target_dir?: string;
  extra_files?: string[];
}

export interface DownloadModelResponse {
  status: string;
  message?: string;
}

export interface DownloadStatusResponse {
  status: string;
  progress: string;
  percentage: number;
  total_bytes: number;
  downloaded_bytes: number;
  repo: string;
  target: string;
  error?: string;
  warning?: string;
  filename?: string;
  source: string;
}

export async function downloadModel(
  repo: string,
  filename?: string,
  options: { targetDir?: string; extraFiles?: string[] } = {},
): Promise<DownloadModelResponse> {
  const body: DownloadModelRequest = { source: 'huggingface', repo };
  if (filename) body.filename = filename;
  if (options.targetDir) body.target_dir = options.targetDir;
  if (options.extraFiles && options.extraFiles.length > 0) body.extra_files = options.extraFiles;
  const res = await fetch(`${getApiBase()}/api/models/download`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    throw new Error(`Model download failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DownloadModelResponse;
}

export async function downloadModelDirect(
  url: string,
  filename?: string,
  category?: string,
): Promise<DownloadModelResponse> {
  const body: DownloadModelRequest = { source: 'direct', url, filename, category };
  const res = await fetch(`${getApiBase()}/api/models/download`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    throw new Error(`Model download failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DownloadModelResponse;
}

export async function getDownloadStatus(
  key: string,
  opts: { byUrl?: boolean } = {},
): Promise<DownloadStatusResponse> {
  const param = opts.byUrl ? 'url' : 'repo';
  const res = await fetch(`${getApiBase()}/api/models/download/status?${param}=${encodeURIComponent(key)}`);
  if (!res.ok) {
    throw new Error(`Download status fetch failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DownloadStatusResponse;
}

export async function cancelDownload(
  key: string,
  opts: { byUrl?: boolean } = {},
): Promise<DownloadStatusResponse> {
  const param = opts.byUrl ? 'url' : 'repo';
  const res = await fetch(`${getApiBase()}/api/models/download?${param}=${encodeURIComponent(key)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Cancel download failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DownloadStatusResponse;
}

export async function uploadModel(files: File[]): Promise<ModelUploadResponse> {
  const formData = new FormData();
  for (const file of files) {
    formData.append('files', file);
  }
  const res = await fetch(`${getApiBase()}/api/models/upload`, {
    method: 'POST',
    body: formData,
  });
  if (!res.ok) {
    const body = await res.text();
    throw new Error(`Model upload failed (${res.status}): ${body || res.statusText}`);
  }
  return (await res.json()) as ModelUploadResponse;
}

export async function getUploadedModels(): Promise<LocalModelsResponse> {
  const res = await fetch(`${getApiBase()}/api/models/uploads`);
  if (!res.ok) {
    throw new Error(`Uploaded models fetch failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as LocalModelsResponse;
}

// ---- GPU monitor ----
export interface GpuInfo {
  name: string;
  vram_total_mb: number;
  vram_used_mb: number;
  vram_free_mb: number;
  temperature_c: number;
  runtime: string;
  ok: boolean;
  usable_by_torch: boolean;
  torch_info?: string;
  error?: string;
}

export async function getGpuInfo(): Promise<GpuInfo> {
  const res = await fetch(`${getApiBase()}/api/gpu/info`);
  if (!res.ok) {
    throw new Error(`Failed to fetch GPU info (status ${res.status}): ${res.statusText}`);
  }
  return (await res.json()) as GpuInfo;
}

export async function startBackend(): Promise<BackendActionResponse> {
  const res = await fetch(`${getApiBase()}/api/backend/start`, { method: 'POST' });
  if (!res.ok) {
    throw new Error(`Backend start failed (${res.status}): ${res.statusText}`);
  }
  return (await res.json()) as BackendActionResponse;
}

export async function restartBackend(): Promise<BackendActionResponse> {
  const res = await fetch(`${getApiBase()}/api/backend/restart`, { method: 'POST' });
  if (!res.ok) {
    throw new Error(`Backend restart failed (${res.status}): ${res.statusText}`);
  }
  return (await res.json()) as BackendActionResponse;
}

export async function stopBackend(): Promise<BackendActionResponse> {
  const res = await fetch(`${getApiBase()}/api/backend/stop`, { method: 'POST' });
  if (!res.ok) {
    throw new Error(`Backend stop failed (${res.status}): ${res.statusText}`);
  }
  return (await res.json()) as BackendActionResponse;
}

// ---- Queue (cola secuencial) ----
export interface FailureDetails {
  step: string;
  exit_code: number;
  error: string;
  stderr: string;
  failed_dir: string;
}

export interface QueueJobStep {
  id: string;
  name: string;
  status: 'queued' | 'running' | 'done' | 'failed';
  progress: number;
  eta?: number;
  elapsed?: number;
}

export interface QueueJob {
  song: string;
  status: 'waiting' | 'processing' | 'done' | 'error' | 'blocked_no_gpu';
  progress: number;
  current_step?: number;
  total_steps?: number;
  step_name?: string;
  eta?: number;
  device?: string;
  gpu_type?: string;
  ran_on_cpu?: boolean;
  current_model?: string;
  current_flags?: string;
  blocked_reason?: string;
  blocked_reason_msg?: string;
  blocked_retries?: number;
  error?: string;
  failure_details?: FailureDetails;
  files?: { name: string; path: string }[];
  steps?: QueueJobStep[];
}

export interface QueueStatusResponse {
  jobs: QueueJob[];
  overall_progress?: number;
}

export async function getQueueStatus(): Promise<QueueStatusResponse> {
  try {
    const res = await fetch(`${getApiBase()}/api/queue/status`);
    if (!res.ok) {
      throw new Error(`Queue status failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as QueueStatusResponse;
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error during queue status check: ${String(err)}`);
  }
}

export async function clearQueue(): Promise<void> {
  const res = await fetch(`${getApiBase()}/api/queue`, { method: 'DELETE' });
  if (!res.ok) {
    throw new Error(`Queue clear failed with status ${res.status}: ${res.statusText}`);
  }
}

export interface DeleteQueueSongResult {
  status: string;
  song: string;
  deleted?: string[];
  missing?: string[];
}

export async function deleteQueueSong(song: string, inputName?: string): Promise<DeleteQueueSongResult> {
  const params = new URLSearchParams();
  params.set('delete_files', '1');
  if (inputName) params.set('input', inputName);
  const res = await fetch(`${getApiBase()}/api/queue/${encodeURIComponent(song)}?${params.toString()}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Queue remove failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DeleteQueueSongResult;
}

export async function cancelQueue(): Promise<{ status: string }> {
  const res = await fetch(`${getApiBase()}/api/queue/cancel`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({}),
  });
  if (!res.ok) {
    throw new Error(`Queue cancel failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as { status: string };
}

export interface ProcessStatus {
  queue_jobs: any[];
  gpu: {
    total_mb: number;
    used_mb: number;
    free_mb: number;
    runtime: string;
    name: string;
  };
  pipeline_process: {
    alive: boolean;
    pid: number;
    cmd: string;
    elapsed_sec: number;
  };
  blocked: { song: string; message: string }[];
}

export async function getProcessesStatus(): Promise<ProcessStatus> {
  const res = await fetch(`${getApiBase()}/api/processes/status`);
  if (!res.ok) {
    throw new Error(`Processes status failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as ProcessStatus;
}

// ---- Results (file system persistence) ----
export interface ResultsGroup {
  song: string;
  files: { name: string; path: string }[];
}

export async function getResults(): Promise<ResultsGroup[]> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    return invokeTauri<ResultsGroup[]>('list_local_results', { stemsDir: storage.stems_dir });
  }
  try {
    const res = await fetch(`${getApiBase()}/api/results`);
    if (!res.ok) {
      throw new Error(`Results fetch failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as ResultsGroup[];
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error fetching results: ${String(err)}`);
  }
}

// ---- Inputs (file system persistence) ----
export interface InputEntry {
  name: string;
  path: string;
  source?: string;
  processed?: boolean;
  song?: string;
}

export async function getInputs(include?: 'input' | 'daw-data' | 'all'): Promise<InputEntry[]> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    return invokeTauri<InputEntry[]>('list_local_inputs', {
      inputDir: storage.input_dir,
      include,
    });
  }
  try {
    const qs = include ? `?include=${encodeURIComponent(include)}` : '';
    const res = await fetch(`${getApiBase()}/api/inputs${qs}`);
    if (!res.ok) {
      throw new Error(`Inputs fetch failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as InputEntry[];
  } catch (err) {
    if (err instanceof Error) {
      throw err;
    }
    throw new Error(`Unexpected error fetching inputs: ${String(err)}`);
  }
}

export async function deleteInput(name: string): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_input', {
      inputDir: storage.input_dir,
      name: baseFileName(name),
    });
    return;
  }
  const res = await fetch(`${getApiBase()}/api/inputs/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Delete input failed with status ${res.status}: ${res.statusText}`);
  }
}

export async function deletePitchUpload(name: string): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_pitch_upload', {
      inputRubberbandDir: storage.input_rubberband_dir,
      name: baseFileName(name),
    });
    return;
  }
  const res = await fetch(`${getApiBase()}/api/uploads/pitch/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Delete pitch upload failed with status ${res.status}: ${res.statusText}`);
  }
}

// ---- ModelConfig ----
export interface FlagImpact {
  quality: number;
  vram: number;
  measured: boolean;
}

export interface ModelFlag {
  name: string;
  value: number | string;
  default: number | string;
  min?: number;
  max?: number;
  step?: number;
  editable: boolean;
  type?: 'int' | 'float' | 'choice';
  choices?: string[];
  description?: string;
  affects?: ('quality' | 'vram' | 'speed')[];
  better_side?: 'quality' | 'vram' | 'speed' | '';
  impact?: FlagImpact | null;
}

export interface ModelFlagsResponse {
  model: string;
  flags: ModelFlag[];
  stems?: string[];
  num_stems?: number;
  target?: string;
}

export async function getModelConfig(modelName: string): Promise<ModelFlagsResponse> {
  const res = await fetch(`${getApiBase()}/api/models/${encodeURIComponent(modelName)}/config`);
  if (!res.ok) {
    throw new Error(`Failed to fetch model config (${res.status}): ${res.statusText}`);
  }
  return (await res.json()) as ModelFlagsResponse;
}

export async function setModelConfig(
  flags: Record<string, number | string>,
  modelName: string,
): Promise<{ ok: string; detail: string }> {
  const res = await fetch(`${getApiBase()}/api/models/${encodeURIComponent(modelName)}/config`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ flags }),
  });
  if (!res.ok) {
    let detail = `Failed to save model config (${res.status}): ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string; detail?: string };
      if (data.error) detail = data.error;
      if (data.detail) detail += `: ${data.detail}`;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as { ok: string; detail: string };
}

// ---- Model Catalog (UVR) ----
export interface UVRModelEntry {
  name: string;
  display_name?: string;
  category: string;
  download_url?: string;
  huggingface_repo?: string;
  filename: string;
  size_mb: number;
  description?: string;
  downloaded: boolean;
}

export interface HFModelEntry {
  name: string;
  filename: string;
  hf_path: string;
  size_mb: number;
  category: string;
  repo?: string;
  target_dir?: string;
  extra_files?: string[];
  downloaded: boolean;
}

export interface HfCatalogResponse {
  categories: Record<string, { repo?: string; target_dir?: string; models: HFModelEntry[] }>;
}

export async function getModelCatalog(): Promise<UVRModelEntry[]> {
  try {
    const res = await fetch(`${getApiBase()}/api/models/catalog`);
    if (!res.ok) {
      throw new Error(`Catalog fetch failed with status ${res.status}: ${res.statusText}`);
    }
    return (await res.json()) as UVRModelEntry[];
  } catch (err) {
    if (err instanceof Error) throw err;
    throw new Error(`Unexpected error fetching model catalog: ${String(err)}`);
  }
}

export async function getHfCatalog(): Promise<HfCatalogResponse> {
  const res = await fetch(`${getApiBase()}/api/models/catalog/hf`);
  if (!res.ok) {
    throw new Error(`HF catalog fetch failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as HfCatalogResponse;
}

// ---- Model Catalog (Official Demucs) ----
export interface DemucsCatalogEntry {
  name: string;
  display_name: string;
  repo: string;
  downloaded: boolean;
  downloads: number;
  likes: number;
  source: string;
}

export async function getDemucsCatalog(): Promise<DemucsCatalogEntry[]> {
  const res = await fetch(`${getApiBase()}/api/models/catalog/demucs`);
  if (!res.ok) {
    throw new Error(`Demucs catalog fetch failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DemucsCatalogEntry[];
}

export interface DeleteModelResponse {
  ok: boolean;
  detail: string;
}

export async function deleteModel(name: string): Promise<DeleteModelResponse> {
  const res = await fetch(`${getApiBase()}/api/models/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw new Error(`Model delete failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DeleteModelResponse;
}

// ---- Presets API ---- 
export interface StemRoute {
  action: string;    // 'save' | 'route' | 'discard'
  target?: string;   // 'result' o step id
}

export interface PipelineStep {
  id: string;
  model: string;
  type: string;      // 'vocal' | 'demucs'
  enabled: boolean;
  stems: Record<string, StemRoute>;
}

export interface PresetData {
  name: string;
  steps: PipelineStep[];
  pitch?: number;
  description?: string;
  locked?: boolean;
}

export async function getPresets(): Promise<Record<string, PresetData>> {
  const res = await fetch(`${getApiBase()}/api/presets`);
  if (!res.ok) throw new Error(`Failed to fetch presets: ${res.status}`);
  return res.json();
}

export async function savePreset(preset: PresetData): Promise<void> {
  const res = await fetch(`${getApiBase()}/api/presets`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(preset),
  });
  if (!res.ok) throw new Error(`Failed to save preset: ${res.status}`);
}

export async function deletePreset(name: string): Promise<void> {
  const res = await fetch(`${getApiBase()}/api/presets/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  });
  if (!res.ok) throw new Error(`Failed to delete preset: ${res.status}`);
}

export async function getDefaultPreset(): Promise<{name: string} | null> {
  const res = await fetch(`${getApiBase()}/api/presets/default`);
  if (!res.ok) return null;
  return res.json();
}

export async function setDefaultPreset(name: string): Promise<void> {
  await fetch(`${getApiBase()}/api/presets/default`, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({name}),
  });
}

export async function restoreDefaultPresets(): Promise<void> {
  const res = await fetch(`${getApiBase()}/api/presets/restore-defaults`, {
    method: 'POST',
  });
  if (!res.ok) throw new Error(`Failed to restore default presets: ${res.status}`);
}

export interface PitchResponse {
  song: string;
  pitch: number;
  files: Array<{ name: string; path: string }>;
}

export async function pitchStems(song: string, pitch: number): Promise<PitchResponse> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    const paths = await invokeTauri<string[]>('pitch_local_group', {
      stemsDir: storage.stems_dir,
      song,
      pitch,
    });
    return {
      song,
      pitch,
      files: paths.map((path) => ({ name: baseFileName(path), path })),
    };
  }
  const res = await fetch(`${getApiBase()}/api/pitch`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ song, pitch }),
  });
  if (!res.ok) throw new Error(`Pitch shift failed: ${res.status}`);
  return res.json();
}

export async function pitchFile(file: string, pitch: number): Promise<PitchResponse> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    const path = await invokeTauri<string>('pitch_local_file', {
      inputRubberbandDir: storage.input_rubberband_dir,
      file: baseFileName(file),
      pitch,
    });
    const name = baseFileName(path);
    return {
      song: baseFileName(file).replace(/\.[^.]+$/, ''),
      pitch,
      files: [{ name, path }],
    };
  }
  const res = await fetch(`${getApiBase()}/api/pitch/file`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ file, pitch }),
  });
  if (!res.ok) throw new Error(`Pitch file failed: ${res.status}`);
  return res.json();
}

export interface PitchUpload {
  name: string;
  path: string;
  subgroups: PitchSubgroup[];
}

export async function getPitchUploads(): Promise<PitchUpload[]> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    return invokeTauri<PitchUpload[]>('list_local_pitch_uploads', {
      inputRubberbandDir: storage.input_rubberband_dir,
      stemsDir: storage.stems_dir,
    });
  }
  const res = await fetch(`${getApiBase()}/api/uploads/pitch`);
  if (!res.ok) return [];
  return res.json();
}

export interface PitchSubgroup {
  pitch: number;
  files: Array<{ name: string; path: string }>;
}

export async function getPitchSubgroups(song: string, signal?: AbortSignal): Promise<PitchSubgroup[]> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    return invokeTauri<PitchSubgroup[]>('list_local_pitch_subgroups', {
      stemsDir: storage.stems_dir,
      song,
    });
  }
  const res = await fetch(`${getApiBase()}/api/pitch/${encodeURIComponent(song)}`, { signal });
  if (!res.ok) return [];
  return res.json();
}

export async function deletePitchSubgroup(song: string, pitch: number): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_pitch_subgroup', {
      stemsDir: storage.stems_dir,
      song,
      pitch,
    });
    return;
  }
  const pitchStr = pitch > 0 ? '+' + pitch : String(pitch);
  const res = await fetch(`${getApiBase()}/api/pitch/${encodeURIComponent(song)}/${encodeURIComponent(pitchStr)}`, {
    method: 'DELETE',
  });
  if (!res.ok) throw new Error(`Failed to delete pitch subgroup: ${res.status}`);
}

export async function deletePitchStem(song: string, pitch: number, fileName: string): Promise<void> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    await invokeTauri<void>('delete_local_pitch_stem', {
      stemsDir: storage.stems_dir,
      song,
      pitch,
      file: baseFileName(fileName),
    });
    return;
  }
  const pitchStr = pitch > 0 ? '+' + pitch : String(pitch);
  const res = await fetch(`${getApiBase()}/api/pitch/${encodeURIComponent(song)}/${encodeURIComponent(pitchStr)}/${encodeURIComponent(fileName)}`, {
    method: 'DELETE',
  });
  if (!res.ok) throw new Error(`Failed to delete pitch stem: ${res.status}`);
}

export interface KeyAlternative {
  key: string;
  scale: string;
  strength: number;
}

export interface KeyResponse {
  key: string;
  scale: string;
  strength: number;
  alternatives: KeyAlternative[];
  dubious: boolean;
}

export async function detectKey(file: File): Promise<KeyResponse> {
  const formData = new FormData();
  formData.append('file', file);
  const res = await fetch(`${getApiBase()}/api/key`, {
    method: 'POST',
    body: formData,
  });
  if (!res.ok) {
    let detail = `Key detection failed with status ${res.status}: ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string; detail?: string };
      if (data.error) detail = data.error;
      if (data.detail) detail += `: ${data.detail}`;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as KeyResponse;
}

export interface TempoGridBar {
  bar: number;
  start: number;
  end: number;
}

export interface TempoGridResponse {
  bpm: number;
  beats: number[];
  bars: TempoGridBar[];
  duration: number;
}

export async function getTempoGrid(file: string): Promise<TempoGridResponse> {
  return dawFetch(
    `${getApiBase()}/api/audio/tempo-grid?file=${encodeURIComponent(file)}`,
  );
}

export interface TempoResponse {
  bpm: number;
  beats: number[];
  duration: number;
}

export async function detectBpm(file: string): Promise<TempoResponse> {
  return dawFetch(
    `${getApiBase()}/api/audio/tempo?file=${encodeURIComponent(file)}`,
  );
}

// ---- DAW audio operations ----
export interface TrimResponse {
  file: string;
  path: string;
  url: string;
  name: string;
}

export async function trimAudio(file: string, start: number, end: number): Promise<TrimResponse> {
  return dawFetch(`${getApiBase()}/api/audio/trim`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ file, start, end }),
  });
}

export interface FadeResponse {
  file: string;
  path: string;
  url: string;
  name: string;
}

export async function fadeAudio(
  file: string,
  type: 'in' | 'out',
  start: number,
  duration: number,
): Promise<FadeResponse> {
  return dawFetch(`${getApiBase()}/api/audio/fade`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ file, type, start, duration }),
  });
}

export interface ExportResponse {
  file: string;
  path: string;
  url: string;
  name: string;
  format: string;
  size: number;
}

export async function exportAudio(
  file: string,
  format: string,
  bitrate?: string,
): Promise<ExportResponse> {
  const body: Record<string, string> = { file, format };
  if (bitrate) {
    body.bitrate = bitrate;
  }
  return dawFetch(`${getApiBase()}/api/audio/export`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

// ---- Stem merge / mixdown export ----
export interface MergeResponse {
  file: string;
  path?: string;
  url?: string;
  format: string;
  size: number;
}

export interface FormatProfile {
  bitDepth?: string;
  sampleRate?: string;
  compression?: number;
  bitrate?: string;
  mode?: string;
}

export interface AudioExportProfiles {
  defaultFormat: string;
  nameTemplate?: string;
  formats: Record<string, FormatProfile>;
}

export async function mergeStems(
  song: string,
  stems: string[],
  format: string,
  outputName?: string,
): Promise<MergeResponse> {
  const body: Record<string, unknown> = { song, stems, format };
  if (outputName) {
    body.outputName = outputName;
  }
  const res = await fetch(`${getApiBase()}/api/stems/merge`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    throw new Error(`Merge failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as MergeResponse;
}

export async function getExportProfiles(): Promise<AudioExportProfiles> {
  const res = await fetch(`${getApiBase()}/api/export/profiles`);
  if (!res.ok) {
    throw new Error(`Get export profiles failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as AudioExportProfiles;
}

export async function saveExportProfiles(
  profiles: AudioExportProfiles,
): Promise<{ status: string }> {
  const res = await fetch(`${getApiBase()}/api/export/profiles`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(profiles),
  });
  if (!res.ok) {
    throw new Error(`Save export profiles failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as { status: string };
}

// ---- DAW stem import ----
export interface PitchStemEntry {
  song: string;
  pitch: string;
  stem: string;
}

export interface StemsResponse {
  output: Record<string, string[]>;
  pitch: PitchStemEntry[];
}

export interface DAWImportResponse {
  file: string;
  path: string;
  url: string;
  name: string;
  size: number;
}

export async function listStems(): Promise<StemsResponse> {
  if (isTauri()) {
    const storage = await requireLocalStorage();
    return invokeTauri<StemsResponse>('list_local_stems', { stemsDir: storage.stems_dir });
  }
  const res = await fetch(`${getApiBase()}/api/daw/stems`);
  if (!res.ok) {
    throw new Error(`List stems failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as StemsResponse;
}

export async function importStem(
  source: string,
  song?: string,
  stem?: string,
  pitch?: string,
  file?: string,
): Promise<DAWImportResponse> {
  const body: Record<string, unknown> = { source };
  if (song !== undefined) body.song = song;
  if (stem !== undefined) body.stem = stem;
  if (pitch !== undefined) body.pitch = pitch;
  if (file !== undefined) body.file = file;
  const res = await fetch(`${getApiBase()}/api/daw/import`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    throw await parseDAWError(res);
  }
  return (await res.json()) as DAWImportResponse;
}

export async function uploadAudioDAW(file: File): Promise<DAWImportResponse> {
  const formData = new FormData();
  formData.append('file', file);
  const res = await fetch(`${getApiBase()}/api/daw/upload`, {
    method: 'POST',
    body: formData,
  });
  if (!res.ok) {
    throw new Error(`DAW upload failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as DAWImportResponse;
}

export interface DAWSongDeleteResult {
  deleted: boolean;
  song: string;
  files: number;
  bytes: number;
}

export async function deleteDawSong(song: string): Promise<DAWSongDeleteResult> {
  const res = await fetch(`${getApiBase()}/api/daw/songs/${encodeURIComponent(song)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    throw await parseDAWError(res);
  }
  return (await res.json()) as DAWSongDeleteResult;
}

// ---- VRAM Calculator ----
export interface VRAMModelEntry {
  name: string;
  type: string;
  vram_mb: number;
  source?: 'measured' | 'estimated';
  measured_mb?: number;
  measured_n?: number;
  measured_ts?: string;
  measured_flags?: string;
  estimated_mb?: number;
  fallback_reason?: string;
}

export interface VRAMCalculatorResponse {
  models: VRAMModelEntry[];
  total_vram_mb: number;
  available_vram_mb: number;
  baseline_mb: number;
  free_after_mb: number;
  fits: boolean;
  reliable: boolean;
  warning?: string;
}

export interface VRAMCalculatorParams {
  models: string;
  chunk_size?: number;
  shifts?: number;
  segment_size?: number;
  overlap?: number;
  batch_size?: number;
  demucs_segment?: number;
  jobs?: number;
}

// Build VRAM calculator params from a model name and its effective flag values.
// Mirrors the logic used by ModelManager so the launch preview and the model
// settings page agree on the numbers sent to the backend.
export function buildVRAMCalculatorParams(
  model: string,
  values: Record<string, number | string>,
): VRAMCalculatorParams {
  const params: VRAMCalculatorParams = { models: model };

  if ('segment_size' in values) {
    const v = Number(values['segment_size']);
    if (v > 0) params.segment_size = v;
  }
  if ('num_overlap' in values) {
    const v = Number(values['num_overlap']);
    if (v > 0) params.overlap = v;
  }
  if ('chunk_size' in values) {
    const v = Number(values['chunk_size']);
    if (v >= 0) params.chunk_size = v;
  }
  if ('batch_size' in values) {
    const v = Number(values['batch_size']);
    if (v > 0) params.batch_size = v;
  }
  if ('shifts' in values) {
    const v = Number(values['shifts']);
    if (v > 0) params.shifts = v;
  }
  if ('segment' in values) {
    const v = Number(values['segment']);
    params.demucs_segment = v;
  }
  if ('jobs' in values) {
    const v = Number(values['jobs']);
    if (v > 0) params.jobs = v;
  }
  return params;
}

export async function getVRAMCalculator(params: VRAMCalculatorParams): Promise<VRAMCalculatorResponse> {
  const qs = new URLSearchParams();
  qs.set('models', params.models);
  if (params.chunk_size !== undefined && params.chunk_size >= 0) {
    qs.set('chunk_size', String(params.chunk_size));
  }
  if (params.shifts !== undefined && params.shifts > 0) {
    qs.set('shifts', String(params.shifts));
  }
  if (params.segment_size !== undefined && params.segment_size > 0) {
    qs.set('segment_size', String(params.segment_size));
  }
  if (params.overlap !== undefined && params.overlap > 0) {
    qs.set('num_overlap', String(params.overlap));
  }
  if (params.batch_size !== undefined && params.batch_size > 0) {
    qs.set('batch_size', String(params.batch_size));
  }
  if (params.demucs_segment !== undefined) {
    qs.set('demucs_segment', String(params.demucs_segment));
  }
  if (params.jobs !== undefined && params.jobs > 0) {
    qs.set('jobs', String(params.jobs));
  }
  const res = await fetch(`${getApiBase()}/api/gpu/vram-calculator?${qs.toString()}`);
  if (!res.ok) {
    throw new Error(`VRAM calculator failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as VRAMCalculatorResponse;
}

// ---- UI Settings (accent, theme, fontSize, scale, safety margins) ----
export interface UISettings {
  accent: string;
  theme: string;    // 'light' | 'dark'
  fontSize: string; // 'small' | 'medium' | 'large'
  scale: number;    // 75-150
  vram_margin_pct: number; // 0-30, safety margin on the VRAM estimate
  ram_margin_pct: number;  // 0-30, safety margin on the RAM estimate
}

export async function loadUISettings(): Promise<UISettings | null> {
  try {
    const res = await fetch(`${getApiBase()}/api/settings/ui`);
    if (!res.ok) return null;
    return (await res.json()) as UISettings;
  } catch {
    return null;
  }
}

// saveUISettings sends a partial payload: the backend merges it with the
// stored settings, so callers can update only the fields they own.
export async function saveUISettings(settings: Partial<UISettings>): Promise<void> {
  try {
    await fetch(`${getApiBase()}/api/settings/ui`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(settings),
    });
  } catch {
    // Silently fail — localStorage is the fallback
  }
}

// ---- MIDI Types ----
export interface MidiNote {
  track: number;
  channel: number;
  key: number;
  velocity: number;
  start_ms: number;
  end_ms: number;
}

export interface MidiTrack {
  index: number;
  name: string;
  notes: MidiNote[];
}

export interface MidiParseResponse {
  tracks: MidiTrack[];
  bpm: number;
}

export interface MidiDevice {
  name: string;
  port: number;
  is_output: boolean;
}

export async function midiParse(file: string): Promise<MidiParseResponse> {
  const res = await fetch(`${getApiBase()}/api/daw/midi/parse`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ file }),
  });
  if (!res.ok) throw new Error(`MIDI parse failed: ${res.status} ${res.statusText}`);
  return (await res.json()) as MidiParseResponse;
}

export async function midiExport(tracks: MidiTrack[], bpm: number): Promise<Blob> {
  const res = await fetch(`${getApiBase()}/api/daw/midi/export`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ tracks, bpm }),
  });
  if (!res.ok) throw new Error(`MIDI export failed: ${res.status} ${res.statusText}`);
  return await res.blob();
}

export async function midiDevices(): Promise<MidiDevice[]> {
  const res = await fetch(`${getApiBase()}/api/daw/midi/devices`);
  if (!res.ok) return [];
  return (await res.json()) as MidiDevice[];
}

// ---- DAW Effects ----
export interface EffectResponse {
  file: string;
  path: string;
  url: string;
  name: string;
  parameters?: Record<string, number>;
}

export interface CompressorRequest {
  file: string;
  threshold: number;
  ratio: number;
  attack: number;
  release: number;
  makeup: number;
}

export interface ReverbRequest {
  file: string;
  room_size: number;
  decay: number;
  wet_dry: number;
}

export interface DelayRequest {
  file: string;
  delay_time: number;
  feedback: number;
  wet_dry: number;
}

export interface ChorusRequest {
  file: string;
  depth: number;
  rate: number;
  delay_ms: number;
  wet_dry: number;
}

export interface FlangerRequest {
  file: string;
  depth: number;
  rate: number;
  wet_dry: number;
}

export interface PhaserRequest {
  file: string;
  depth: number;
  rate: number;
  wet_dry: number;
}

export interface TremoloRequest {
  file: string;
  speed: number;
  depth: number;
}

export interface NoiseGateRequest {
  file: string;
  threshold: number;
  attack: number;
  release: number;
}

export async function applyCompressor(req: CompressorRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/compressor`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyReverb(req: ReverbRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/reverb`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyDelay(req: DelayRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/delay`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyChorus(req: ChorusRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/chorus`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyFlanger(req: FlangerRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/flanger`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyPhaser(req: PhaserRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/phaser`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyTremolo(req: TremoloRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/tremolo`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

export async function applyNoiseGate(req: NoiseGateRequest): Promise<EffectResponse> {
  return dawFetch(`${getApiBase()}/api/daw/noisegate`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

// ---- Storage config ----
export interface StorageFolder {
  exists: boolean;
  files: number;
  bytes: number;
}

export interface StorageConfig {
  current_root: string;
  source: 'env' | 'settings' | 'default';
  exists: boolean;
  writable: boolean;
  folders: Record<string, StorageFolder>;
  mode: 'container' | 'standalone';
  candidates: string[];
  note: string;
  export_dir: string;
  export_source: 'env' | 'settings' | 'default';
  export_exists: boolean;
  export_writable: boolean;
  config_dir: string;
  config_source: 'env' | 'settings' | 'default';
  config_exists: boolean;
  config_writable: boolean;
}

export async function getStorageConfig(): Promise<StorageConfig> {
  const res = await fetch(`${getApiBase()}/api/storage/config`);
  if (!res.ok) {
    throw new Error(`Storage config fetch failed with status ${res.status}: ${res.statusText}`);
  }
  return (await res.json()) as StorageConfig;
}

export async function setStorageConfig(root: string): Promise<StorageConfig> {
  const res = await fetch(`${getApiBase()}/api/storage/config`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ root }),
  });
  if (!res.ok) {
    let detail = `Request failed with status ${res.status}: ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) detail = data.error;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as StorageConfig;
}

export async function setExportDir(exportDir: string): Promise<StorageConfig> {
  const res = await fetch(`${getApiBase()}/api/storage/config`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ export_dir: exportDir }),
  });
  if (!res.ok) {
    let detail = `Request failed with status ${res.status}: ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) detail = data.error;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as StorageConfig;
}

export interface CleanResponse {
  action: string;
  files: number;
  bytes: number;
}

export async function setConfigDir(configDir: string): Promise<StorageConfig> {
  const res = await fetch(`${getApiBase()}/api/storage/config`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ config_dir: configDir }),
  });
  if (!res.ok) {
    let detail = `Request failed with status ${res.status}: ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) detail = data.error;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as StorageConfig;
}

export async function cleanExports(): Promise<CleanResponse> {
  const res = await fetch(`${getApiBase()}/api/storage/exports/clean`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({}),
  });
  if (!res.ok) {
    let detail = `Request failed with status ${res.status}: ${res.statusText}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) detail = data.error;
    } catch {
      // keep default detail
    }
    throw new Error(detail);
  }
  return (await res.json()) as CleanResponse;
}

// ---- DAW EQ ----
export interface EqFilter {
  type: 'peak' | 'lowshelf' | 'highshelf' | 'lowpass' | 'highpass';
  freq: number;
  gain: number;
  q: number;
}

export interface EqRequest {
  file: string;
  filters: EqFilter[];
}

export interface EqResponse {
  file: string;
  path: string;
  url: string;
  name: string;
  filters_applied: number;
}

export async function applyEQ(req: EqRequest): Promise<EqResponse> {
  return dawFetch(`${getApiBase()}/api/daw/eq`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
}

// ---- VRAM Test button ----

export interface VRAMTestStatus {
  id?: string;
  running: boolean;
  model?: string;
  step_type?: string;
  progress: number;
  status: 'running' | 'success' | 'oom' | 'error';
  peak_mb: number;
  n: number;
  error?: string;
}

export async function startVRAMTest(model: string, flags: Record<string, number | string>): Promise<{ id: string }> {
  const res = await fetch(`${getApiBase()}/api/models/${encodeURIComponent(model)}/vram-test`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ flags }),
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `VRAM test failed with status ${res.status}`);
  }
  const data = (await res.json()) as { id?: string; status?: string };
  if (!data.id) {
    throw new Error('VRAM test started but did not return an id');
  }
  return { id: data.id };
}

export async function getVRAMTestStatus(): Promise<VRAMTestStatus> {
  const res = await fetch(`${getApiBase()}/api/models/vram-test/status`);
  if (!res.ok) {
    throw new Error(`VRAM test status failed with status ${res.status}`);
  }
  return (await res.json()) as VRAMTestStatus;
}
