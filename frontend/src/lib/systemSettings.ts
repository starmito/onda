// Pure helpers for the Ajustes → Sistema safety-margin controls. Kept free of
// Svelte/Fetch so they can be unit tested in isolation.

export const MIN_MARGIN_PCT = 0;
export const MAX_MARGIN_PCT = 30;
export const DEFAULT_VRAM_MARGIN_PCT = 10;
export const DEFAULT_RAM_MARGIN_PCT = 15;

export interface SystemMargins {
  vram_margin_pct: number;
  ram_margin_pct: number;
}

export function clampMarginPct(value: number): number {
  if (!Number.isFinite(value)) return MIN_MARGIN_PCT;
  const rounded = Math.round(value);
  if (rounded < MIN_MARGIN_PCT) return MIN_MARGIN_PCT;
  if (rounded > MAX_MARGIN_PCT) return MAX_MARGIN_PCT;
  return rounded;
}

// marginFactor is the multiplier applied to the model estimate, matching the
// backend (required = round(base * (1 + pct / 100))).
export function marginFactor(pct: number): number {
  return 1 + clampMarginPct(pct) / 100;
}

export function marginPayload(vramPct: number, ramPct: number): SystemMargins {
  return {
    vram_margin_pct: clampMarginPct(vramPct),
    ram_margin_pct: clampMarginPct(ramPct),
  };
}
