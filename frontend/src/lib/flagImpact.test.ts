import { describe, it, expect } from 'vitest';
import { impactArrows, impactLabel } from './flagImpact';

describe('impactArrows', () => {
  it('pinta tres flechas arriba para +3', () => {
    expect(impactArrows(3)).toBe('↑↑↑');
  });

  it('pinta dos flechas abajo para -2', () => {
    expect(impactArrows(-2)).toBe('↓↓');
  });

  it('devuelve cadena vacía para 0', () => {
    expect(impactArrows(0)).toBe('');
  });
});

describe('impactLabel', () => {
  it('añade est. cuando no está medido', () => {
    expect(impactLabel('quality', 2, false)).toBe('Más calidad (est.)');
  });

  it('no añade est. cuando está medido', () => {
    expect(impactLabel('vram', 3, true)).toBe('Más VRAM');
  });

  it('describe el descenso de VRAM', () => {
    expect(impactLabel('vram', -2, true)).toBe('Menos VRAM');
  });

  it('describe el valor nulo como sin efecto', () => {
    expect(impactLabel('quality', 0, false)).toBe('Sin efecto');
  });
});
