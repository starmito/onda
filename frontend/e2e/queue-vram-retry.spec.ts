/**
 * E2E del auto-fallo por VRAM con 3 reintentos.
 *
 * No corre en la suite normal: necesita la GPU del banco (:3001) ocupada con
 * ~4,5 GiB para que el guard de VRAM bloquee el trabajo. Antes de lanzarlo,
 * ocupa la VRAM del contenedor del banco de pruebas:
 *
 *   docker exec -d -e PYTHONPATH=/opt/pytorch-backends/cuda onda-prueba python3 -c \
 *     'import torch,time; x=torch.empty(1207959552, dtype=torch.float32, device="cuda"); x.fill_(1.0); torch.cuda.synchronize(); time.sleep(1200)'
 *
 * Después:
 *
 *   cd frontend && ONDA_E2E_VRAM_RETRY=1 npx playwright test e2e/queue-vram-retry.spec.ts
 *
 * La prueba tarda ~8,6 min (3 reintentos de 120 s + margen). Al terminar,
 * libera la VRAM matando SOLO el PID exacto:
 *
 *   docker exec onda-prueba pgrep -af 'torch.empty(1207959552'
 *   docker exec onda-prueba kill <PID>
 */
import { test, expect, type Page } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const FIXTURES_DIR = path.join(__dirname, 'fixtures');
const BANK_DATA = process.env.ONDA_BANK_DATA || '/home/starmito/.docker/onda-prueba/data';

const FILE = 'e2e-vram-retry.wav';
const SONG = 'e2e-vram-retry';

function inputPath(): string {
  return path.join(BANK_DATA, 'input', FILE);
}

function outputPath(): string {
  return path.join(BANK_DATA, 'output', SONG);
}

function queueRow(page: Page, name: string) {
  return page.locator('.queue-row', { hasText: name }).first();
}

function removeBankArtifacts(): void {
  fs.rmSync(inputPath(), { force: true });
  fs.rmSync(outputPath(), { recursive: true, force: true });
}

test.describe.configure({ mode: 'serial' });

test.beforeEach(async ({ page }) => {
  removeBankArtifacts();
  page.on('dialog', (dialog) => dialog.accept());
  await page.goto('/');
  await expect(page.locator('#pipeline-dropzone-input')).toBeAttached();
});

test.afterEach(() => {
  removeBankArtifacts();
});

test('auto-fallo por VRAM: fila error y modal con reintentos reales', async ({ page }) => {
  test.skip(
    !process.env.ONDA_E2E_VRAM_RETRY,
    'Ocupa ~4,5 GiB de VRAM y ejecuta con ONDA_E2E_VRAM_RETRY=1 (ver comentario del spec).',
  );
  test.setTimeout(900_000);

  // 1. Subir el WAV renombrado con el dropzone.
  await page.locator('#pipeline-dropzone-input').setInputFiles(path.join(FIXTURES_DIR, FILE));
  const row = queueRow(page, FILE);
  await expect(row).toBeVisible();
  await expect(row.locator('.badge')).toHaveText('waiting');

  // 2. Marcar solo esa fila, elegir el preset del banco y ejecutar.
  const headerCheckbox = page.locator('.queue-columns-header input[type="checkbox"]');
  if (await headerCheckbox.isChecked()) {
    await headerCheckbox.click();
  }
  const rowCheckbox = row.locator('input[type="checkbox"]');
  if (!(await rowCheckbox.isChecked())) {
    await rowCheckbox.click();
  }

  const presetSelect = page.locator('.preset-select-large');
  await expect(presetSelect).toBeVisible();
  const presetValue = await presetSelect
    .locator('option')
    .evaluateAll((options) => options.map((o) => (o as HTMLOptionElement).value).find(Boolean));
  expect(presetValue, 'el banco debe ofrecer al menos un preset').toBeTruthy();
  await presetSelect.selectOption(presetValue as string);
  await page.locator('.btn-execute-large').click();

  // 3. Primer bloqueo: modal con el motivo real y el texto honesto del tiempo.
  await expect(page.locator('.vram-modal-panel')).toBeVisible({ timeout: 60_000 });
  await expect(page.locator('.vram-modal-reason')).toContainText('insufficient VRAM');
  const info = page.locator('.vram-modal-info');
  await expect(info).toContainText('hasta 3 veces');
  await expect(info).toContainText('8 minutos');

  // 4. El contador sube en cada ventana de reintento (120 s cada una).
  for (const n of [1, 2, 3]) {
    await expect(info).toContainText(`Reintento ${n} de 3`, { timeout: 200_000 });
  }

  // 5. Auto-fallo: la fila dice error y el aviso global explica el motivo.
  await expect(row.locator('.badge')).toHaveText('error', { timeout: 200_000 });
  await expect(page.locator('.error-banner-text')).toContainText(
    'Cancelado automáticamente: VRAM insuficiente',
    { timeout: 30_000 },
  );

  // 6. No debe haber resultados en disco.
  expect(fs.existsSync(outputPath())).toBe(false);

  // 7. Borrar la fila desde la UI: 200, desaparece y el WAV sale de input/.
  const responsePromise = page.waitForResponse(
    (res) => res.request().method() === 'DELETE' && res.url().includes('/api/queue/'),
  );
  await row.locator('.btn-remove').click();
  const response = await responsePromise;
  expect(response.status(), `DELETE ${FILE} debe devolver 200`).toBe(200);
  await expect(queueRow(page, FILE)).toHaveCount(0);
  await expect.poll(() => fs.existsSync(inputPath())).toBe(false);
});
