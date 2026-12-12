import { describe, it, expect } from 'vitest';
import {
  DEFAULT_RAM_MARGIN_PCT,
  DEFAULT_VRAM_MARGIN_PCT,
  clampMarginPct,
  marginFactor,
  marginPayload,
} from './systemSettings';

describe('marginFactor', () => {
  it('returns the documented defaults', () => {
    expect(DEFAULT_VRAM_MARGIN_PCT).toBe(10);
    expect(DEFAULT_RAM_MARGIN_PCT).toBe(15);
  });

  it('0 means no margin', () => {
    expect(marginFactor(0)).toBe(1);
  });

  it('10 and 20 percent match the backend multiplier', () => {
    expect(marginFactor(10)).toBeCloseTo(1.1, 10);
    expect(marginFactor(20)).toBeCloseTo(1.2, 10);
  });

  it('clamps out-of-range and rounds values', () => {
    expect(marginFactor(-5)).toBe(1);
    expect(marginFactor(31)).toBeCloseTo(1.3, 10);
    expect(marginFactor(9.6)).toBeCloseTo(1.1, 10);
  });
});

describe('clampMarginPct', () => {
  it('keeps valid values', () => {
    expect(clampMarginPct(0)).toBe(0);
    expect(clampMarginPct(10)).toBe(10);
    expect(clampMarginPct(30)).toBe(30);
  });

  it('clamps out-of-range values', () => {
    expect(clampMarginPct(-1)).toBe(0);
    expect(clampMarginPct(31)).toBe(30);
  });

  it('handles NaN', () => {
    expect(clampMarginPct(Number.NaN)).toBe(0);
  });
});

describe('marginPayload', () => {
  it('builds the payload sent to saveUISettings', () => {
    expect(marginPayload(10, 15)).toEqual({
      vram_margin_pct: 10,
      ram_margin_pct: 15,
    });
  });

  it('clamps both fields independently', () => {
    expect(marginPayload(-3, 99)).toEqual({
      vram_margin_pct: 0,
      ram_margin_pct: 30,
    });
  });
});
