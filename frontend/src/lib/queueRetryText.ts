/**
 * Texto del modal de VRAM. Los valores espejan las constantes del backend:
 * blockedAutoFailSeconds = 120 y maxBlockedRetries = 3 (backend/internal/api/server.go).
 */
export const MAX_BLOCKED_RETRIES = 3;
export const BLOCKED_RETRY_SECONDS = 120;

export function blockedRetryMessage(retries: number): string {
  const totalMinutes = Math.round(((MAX_BLOCKED_RETRIES + 1) * BLOCKED_RETRY_SECONDS) / 60);
  if (retries <= 0) {
    return (
      `Se reintentará automáticamente hasta ${MAX_BLOCKED_RETRIES} veces ` +
      `(una cada ${BLOCKED_RETRY_SECONDS} s). Si sigue faltando VRAM, se cancelará en unos ` +
      `${totalMinutes} minutos.`
    );
  }
  const left = Math.max(0, MAX_BLOCKED_RETRIES - retries);
  return (
    `Reintento ${retries} de ${MAX_BLOCKED_RETRIES}. Se volverá a intentar en ` +
    `~${BLOCKED_RETRY_SECONDS} s; si sigue faltando VRAM, se cancelará` +
    (left === 0 ? ' en el próximo intento.' : ` tras ${left} intento(s) más.`)
  );
}
