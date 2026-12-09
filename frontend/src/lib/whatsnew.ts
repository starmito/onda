export const WHATSNEW_DISMISSED_KEY = 'onda.whatsnew.dismissed';

/** Normaliza una version a `vX.Y.Z`, quitando sufijos de desarrollo. */
export function normalizeReleaseVersion(v: string): string {
  return v.trim().replace(/^v?/, 'v').replace(/-(prueba|dev)$/, '');
}

/**
 * El aviso se muestra salvo que este dispositivo haya guardado esta misma
 * version. Es decir: si la clave no existe o es de una version anterior.
 */
export function shouldShowWhatsNew(
  version: string,
  local: Storage = localStorage,
): boolean {
  return local.getItem(WHATSNEW_DISMISSED_KEY) !== normalizeReleaseVersion(version);
}

/** Guarda la version actual para no volver a mostrar el aviso hasta la siguiente. */
export function dismissWhatsNewUntilNextVersion(
  version: string,
  local: Storage = localStorage,
): void {
  local.setItem(WHATSNEW_DISMISSED_KEY, normalizeReleaseVersion(version));
}
