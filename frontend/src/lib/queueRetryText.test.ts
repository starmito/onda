import { describe, it, expect } from 'vitest';
import { blockedRetryMessage } from './queueRetryText';

describe('blockedRetryMessage', () => {
  it('explains the retry window before the first retry', () => {
    const text = blockedRetryMessage(0);
    expect(text).toContain('hasta 3 veces');
    expect(text).toContain('8 minutos');
  });

  it('shows the attempt number and what is left', () => {
    expect(blockedRetryMessage(2)).toContain('Reintento 2 de 3');
    expect(blockedRetryMessage(3)).toContain('en el próximo intento');
  });
});
