/**
 * Puente de configuración en tiempo de ejecución entre la UI Svelte y la app
 * nativa (Tauri 2).
 *
 * En el navegador `window.__TAURI__` no existe, así que `getApiBase()` devuelve
 * exactamente el mismo valor que antes (`VITE_API_BASE` o cadena vacía) y la web
 * se comporta igual que siempre.
 *
 * Dentro de Tauri, al arrancar se leen los ajustes persistidos con el comando
 * `load_settings` y la URL del servidor configurada pasa a ser la base de la API.
 */

export interface RuntimeSettings {
  server_url: string;
  server_token: string;
  mode: string;
}

/** Carpetas locales de la app. Todo es local: el servidor solo infiere. */
export interface LocalStorage {
  root_dir: string;
  input_dir: string;
  stems_dir: string;
  input_rubberband_dir: string;
  projects_dir: string;
  exports_dir: string;
  cache_dir: string;
  models_dir: string;
  logs_dir: string;
}

/** Uso local de una carpeta (ficheros y bytes). */
export interface FolderUsage {
  key: string;
  label: string;
  path: string;
  files: number;
  bytes: number;
}

interface TauriInvokeOptions {
  headers?: Record<string, string>;
}

type TauriArgs = Record<string, unknown> | Uint8Array | ArrayBuffer;

interface TauriInvoke {
  invoke: <T>(cmd: string, args?: TauriArgs, options?: TauriInvokeOptions) => Promise<T>;
}

interface TauriGlobal {
  core?: TauriInvoke & {
    convertFileSrc?: (path: string, protocol?: string) => string;
  };
  invoke?: <T>(cmd: string, args?: TauriArgs, options?: TauriInvokeOptions) => Promise<T>;
}

declare global {
  interface Window {
    __TAURI__?: TauriGlobal;
  }
}

const FALLBACK_BASE = (import.meta.env.VITE_API_BASE as string | undefined) ?? '';

let runtimeBase: string | null = null;
let runtimeMode: string | null = null;
let localStorageCache: LocalStorage | null = null;

/**
 * URL local por defecto según el modo de compilación.
 *
 * En desarrollo apunta al banco de pruebas (`:3001`) para no tocar nunca el
 * backend de producción. En producto apunta al servidor local (`:3000`).
 */
export function defaultLocalUrl(): string {
  return import.meta.env.DEV
    ? 'http://127.0.0.1:3001' // banco de pruebas
    : 'http://127.0.0.1:3000'; // producción / producto
}

const PRODUCTION_URL_PATTERN = /:3000(\/|$)/;

/** ¿Es una URL que en desarrollo apuntaría al backend de producción? */
function isProductionUrl(url: string | undefined): boolean {
  return PRODUCTION_URL_PATTERN.test(url ?? '');
}

/** Reescribe el puerto de producción (`:3000`) por el del banco (`:3001`). */
function toBenchUrl(url: string): string {
  return url.replace(/:3000(?=\/|$)/, ':3001');
}

/** ¿Estamos corriendo dentro de la app nativa Tauri? */
export function isTauri(): boolean {
  return typeof window !== 'undefined' && Boolean(window.__TAURI__);
}

function tauriInvoke<T>(
  cmd: string,
  args?: TauriArgs,
  options?: TauriInvokeOptions,
): Promise<T> {
  const tauri = typeof window !== 'undefined' ? window.__TAURI__ : undefined;
  const invoke = tauri?.core?.invoke ?? tauri?.invoke;
  if (!invoke) {
    return Promise.reject(new Error('Tauri no está disponible'));
  }
  return options ? invoke<T>(cmd, args, options) : invoke<T>(cmd, args);
}

/** Invoca un comando Tauri. Solo debe usarse dentro de la app nativa. */
export function invokeTauri<T>(
  cmd: string,
  args?: TauriArgs,
  options?: TauriInvokeOptions,
): Promise<T> {
  return tauriInvoke<T>(cmd, args, options);
}

/**
 * Convierte una ruta local absoluta en una URL que el webview puede cargar
 * (protocolo `asset`). Fuera de Tauri devuelve la ruta tal cual.
 */
export function convertFileSrc(path: string): string {
  const tauri = typeof window !== 'undefined' ? window.__TAURI__ : undefined;
  const convert = tauri?.core?.convertFileSrc;
  if (!convert) return path;
  return convert(path, 'asset');
}

function normalizeBase(url: string | undefined): string {
  return (url ?? '').trim().replace(/\/+$/, '');
}

/** Lee los ajustes de la app nativa. Devuelve `null` fuera de Tauri. */
export async function loadRuntimeSettings(): Promise<RuntimeSettings | null> {
  if (!isTauri()) return null;
  const settings = await tauriInvoke<RuntimeSettings>('load_settings');
  if (!settings) return settings;
  // Auto-sanación: en desarrollo, una URL de producción (`:3000`) se corrige
  // al banco (`:3001`) y se persiste para no volver a apuntar a producción.
  if (import.meta.env.DEV && isProductionUrl(settings.server_url)) {
    const corrected: RuntimeSettings = {
      ...settings,
      server_url: toBenchUrl(settings.server_url),
    };
    await tauriInvoke<void>('save_settings', { settings: corrected });
    return corrected;
  }
  return settings;
}

/** Guarda los ajustes en la app nativa y actualiza la base de la API al vuelo. */
export async function saveRuntimeSettings(settings: RuntimeSettings): Promise<void> {
  if (import.meta.env.DEV && isProductionUrl(settings.server_url)) {
    throw new Error(
      'En desarrollo usa el banco :3001. Producción :3000 no se toca.',
    );
  }
  await tauriInvoke<void>('save_settings', { settings });
  runtimeBase = normalizeBase(settings.server_url);
  runtimeMode = settings.mode;
}

/** Modo de inferencia configurado (`local` o `server`). `null` fuera de Tauri. */
export function getRuntimeMode(): string | null {
  return runtimeMode;
}

/** Lee las carpetas locales configuradas. Devuelve `null` fuera de Tauri. */
export async function loadLocalStorage(): Promise<LocalStorage | null> {
  if (!isTauri()) return null;
  const storage = await tauriInvoke<LocalStorage>('load_local_storage');
  localStorageCache = storage;
  return storage;
}

/** Carpetas locales ya cargadas en memoria (para rutas síncronas). */
export function getLocalStorageCached(): LocalStorage | null {
  return localStorageCache;
}

/** Guarda las carpetas locales sin tocar la configuración de inferencia. */
export async function saveLocalStorage(storage: LocalStorage): Promise<void> {
  await tauriInvoke<void>('save_local_storage', { storage });
  localStorageCache = storage;
}

/** Abre el diálogo nativo de carpetas. Devuelve `null` si se cancela. */
export async function pickFolder(initial: string): Promise<string | null> {
  if (!isTauri()) return null;
  return tauriInvoke<string | null>('pick_folder', { initial });
}

/** Uso local de las carpetas. Devuelve `null` fuera de Tauri o si falla. */
export async function loadLocalStorageUsage(): Promise<FolderUsage[] | null> {
  if (!isTauri()) return null;
  return tauriInvoke<FolderUsage[]>('local_storage_usage');
}

/**
 * Inicializa la configuración en tiempo de ejecución. Debe llamarse antes de
 * montar la aplicación. En el navegador no hace nada.
 */
export async function initRuntimeConfig(): Promise<void> {
  if (!isTauri()) {
    runtimeBase = null;
    runtimeMode = null;
    localStorageCache = null;
    return;
  }
  try {
    const settings = await loadRuntimeSettings();
    runtimeBase = normalizeBase(settings?.server_url);
    runtimeMode = settings?.mode ?? null;
  } catch {
    runtimeBase = null;
    runtimeMode = null;
  }
  try {
    localStorageCache = await tauriInvoke<LocalStorage>('load_local_storage');
  } catch {
    localStorageCache = null;
  }
}

/**
 * Base de la API. Fuera de Tauri, o si la app nativa aún no se ha inicializado,
 * devuelve el valor de `VITE_API_BASE` (o cadena vacía), igual que la web.
 */
export function getApiBase(): string {
  if (runtimeBase !== null) return runtimeBase;
  return FALLBACK_BASE;
}
