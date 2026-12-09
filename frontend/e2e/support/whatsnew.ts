import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import type { Page } from '@playwright/test';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

/**
 * Marca el aviso de novedades como visto para la version actual, antes de
 * navegar. Los specs que no prueban el modal lo usan para que no tape clics.
 */
export async function suppressWhatsNew(page: Page): Promise<void> {
  const version = fs.readFileSync(path.join(__dirname, '../../../VERSION'), 'utf8').trim();
  await page.addInitScript((v) => {
    const normalized = v.trim().replace(/^v?/, 'v').replace(/-(prueba|dev)$/, '');
    localStorage.setItem('onda.whatsnew.dismissed', normalized);
  }, version);
}
