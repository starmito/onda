import { describe, expect, it } from 'vitest';
import {
  WHATSNEW_DISMISSED_KEY,
  dismissWhatsNewUntilNextVersion,
  normalizeReleaseVersion,
  shouldShowWhatsNew,
} from './whatsnew';

class FakeStorage implements Storage {
  private data = new Map<string, string>();

  get length(): number {
    return this.data.size;
  }

  clear(): void {
    this.data.clear();
  }

  getItem(key: string): string | null {
    return this.data.has(key) ? (this.data.get(key) as string) : null;
  }

  key(index: number): string | null {
    return Array.from(this.data.keys())[index] ?? null;
  }

  removeItem(key: string): void {
    this.data.delete(key);
  }

  setItem(key: string, value: string): void {
    this.data.set(key, value);
  }
}

describe('normalizeReleaseVersion', () => {
  it('quita el sufijo -prueba', () => {
    expect(normalizeReleaseVersion('v3.5.19-prueba')).toBe('v3.5.19');
  });

  it('quita el sufijo -dev', () => {
    expect(normalizeReleaseVersion('v3.5.19-dev')).toBe('v3.5.19');
  });

  it('anade la v si falta y recorta espacios', () => {
    expect(normalizeReleaseVersion('  3.5.19  ')).toBe('v3.5.19');
  });
});

describe('shouldShowWhatsNew', () => {
  it('sin clave guardada, muestra el aviso', () => {
    const local = new FakeStorage();
    expect(shouldShowWhatsNew('v3.5.19', local)).toBe(true);
  });

  it('con la misma version guardada, no lo muestra', () => {
    const local = new FakeStorage();
    local.setItem(WHATSNEW_DISMISSED_KEY, 'v3.5.19');
    expect(shouldShowWhatsNew('v3.5.19', local)).toBe(false);
  });

  it('con una version anterior guardada, lo vuelve a mostrar', () => {
    const local = new FakeStorage();
    local.setItem(WHATSNEW_DISMISSED_KEY, 'v3.5.18');
    expect(shouldShowWhatsNew('v3.5.19', local)).toBe(true);
  });

  it('compara versiones normalizadas (-prueba)', () => {
    const local = new FakeStorage();
    local.setItem(WHATSNEW_DISMISSED_KEY, 'v3.5.19');
    expect(shouldShowWhatsNew('v3.5.19-prueba', local)).toBe(false);
  });

  it('la X (solo ocultar en memoria) no deja rastro persistente', () => {
    const local = new FakeStorage();
    expect(shouldShowWhatsNew('v3.5.19', local)).toBe(true);
    expect(local.getItem(WHATSNEW_DISMISSED_KEY)).toBeNull();
  });
});

describe('dismissWhatsNewUntilNextVersion', () => {
  it('guarda la version normalizada', () => {
    const local = new FakeStorage();
    dismissWhatsNewUntilNextVersion('v3.5.19-prueba', local);
    expect(local.getItem(WHATSNEW_DISMISSED_KEY)).toBe('v3.5.19');
    expect(shouldShowWhatsNew('v3.5.19', local)).toBe(false);
  });
});
