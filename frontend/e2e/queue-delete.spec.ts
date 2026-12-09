import { test, expect, type Page } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { suppressWhatsNew } from './support/whatsnew';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const FIXTURES_DIR = path.join(__dirname, 'fixtures');
const BANK_DATA = process.env.ONDA_BANK_DATA || '/home/starmito/.docker/onda-prueba/data';

const ONE = 'e2e-tone-one.wav';
const TWO_A = 'e2e-tone-two.wav';
const TWO_B = 'e2e-tone-queue.wav';

function fixturePath(name: string): string {
  return path.join(FIXTURES_DIR, name);
}

function songFor(name: string): string {
  return name.replace(/\.[^.]+$/, '');
}

function inputPath(name: string): string {
  return path.join(BANK_DATA, 'input', name);
}

function outputPath(name: string): string {
  return path.join(BANK_DATA, 'output', songFor(name));
}

/** Generate a real short tone with ffmpeg when the committed fixture is missing. */
function ensureFixture(name: string, frequency: number): void {
  const target = fixturePath(name);
  if (fs.existsSync(target)) return;
  fs.mkdirSync(FIXTURES_DIR, { recursive: true });
  execFileSync('ffmpeg', [
    '-hide_banner', '-loglevel', 'error', '-y',
    '-f', 'lavfi', '-i', `sine=frequency=${frequency}:duration=1.5`,
    '-ac', '1', '-ar', '44100', target,
  ]);
}

function removeBankArtifacts(name: string): void {
  fs.rmSync(inputPath(name), { force: true });
  fs.rmSync(outputPath(name), { recursive: true, force: true });
}

function queueRow(page: Page, name: string) {
  return page.locator('.queue-row', { hasText: name }).first();
}

async function upload(page: Page, names: string[]): Promise<void> {
  await page.locator('#pipeline-dropzone-input').setInputFiles(names.map(fixturePath));
  for (const name of names) {
    const row = queueRow(page, name);
    await expect(row).toBeVisible();
    await expect(row.locator('.badge')).toHaveText('waiting');
  }
}

async function expectGoneFromDisk(name: string): Promise<void> {
  await expect.poll(() => fs.existsSync(inputPath(name))).toBe(false);
  await expect.poll(() => fs.existsSync(outputPath(name))).toBe(false);
}

async function deleteRow(page: Page, name: string): Promise<void> {
  const responsePromise = page.waitForResponse(
    (res) => res.request().method() === 'DELETE' && res.url().includes('/api/queue/'),
  );
  await queueRow(page, name).locator('.btn-remove').click();
  const response = await responsePromise;
  expect(response.status(), `DELETE ${name} should return 200`).toBe(200);
  await expect(queueRow(page, name)).toHaveCount(0);
}

test.describe.configure({ mode: 'serial' });

test.beforeEach(async ({ page }) => {
  ensureFixture(ONE, 440);
  ensureFixture(TWO_A, 523);
  ensureFixture(TWO_B, 659);
  removeBankArtifacts(ONE);
  removeBankArtifacts(TWO_A);
  removeBankArtifacts(TWO_B);
  page.on('dialog', (dialog) => dialog.accept());
  await suppressWhatsNew(page);
  await page.goto('/');
  await expect(page.locator('#pipeline-dropzone-input')).toBeAttached();
});

test.afterEach(() => {
  removeBankArtifacts(ONE);
  removeBankArtifacts(TWO_A);
  removeBankArtifacts(TWO_B);
});

test('sube un WAV, no lo encola y lo borra desde la UI (bug)', async ({ page }) => {
  await upload(page, [ONE]);
  await expect.poll(() => fs.existsSync(inputPath(ONE))).toBe(true);

  await deleteRow(page, ONE);

  await expectGoneFromDisk(ONE);
});

test('borra un job waiting desde la UI y cancela el que estaba procesando', async ({ page }) => {
  await upload(page, [TWO_A, TWO_B]);

  // The bank may already contain unrelated input files; keep only our two rows
  // checked so the queue does not enqueue them when we press Execute.
  const headerCheckbox = page.locator('.queue-columns-header input[type="checkbox"]');
  if (await headerCheckbox.isChecked()) {
    await headerCheckbox.click();
  }
  for (const name of [TWO_A, TWO_B]) {
    const rowCheckbox = queueRow(page, name).locator('input[type="checkbox"]');
    if (!(await rowCheckbox.isChecked())) {
      await rowCheckbox.click();
    }
  }

  const presetSelect = page.locator('.preset-select-large');
  await expect(presetSelect).toBeVisible();
  const presetValue = await presetSelect
    .locator('option')
    .evaluateAll((options) => options.map((o) => (o as HTMLOptionElement).value).find(Boolean));
  expect(presetValue, 'the bank must expose at least one preset').toBeTruthy();
  await presetSelect.selectOption(presetValue as string);
  await page.locator('.btn-execute-large').click();

  await expect.poll(() => fs.existsSync(inputPath(TWO_A))).toBe(true);

  // The worker takes TWO_A; TWO_B stays waiting behind it.
  await expect(queueRow(page, TWO_A).locator('.badge')).toHaveText('processing');
  await expect(queueRow(page, TWO_B).locator('.badge')).toHaveText('waiting');

  await deleteRow(page, TWO_B);
  await expectGoneFromDisk(TWO_B);

  // Cleanup: deleting the processing job cancels it and still returns 200.
  await deleteRow(page, TWO_A);
  await expectGoneFromDisk(TWO_A);
});

test('reproduce el caso exacto BURRITO SABANERO-con coros (0).flac', async ({ page }) => {
  const burrito = 'BURRITO SABANERO-con coros (0).flac';
  test.skip(!fs.existsSync(inputPath(burrito)), `falta ${burrito} en el banco de pruebas`);

  await page.reload();
  const row = queueRow(page, burrito);
  await expect(row).toBeVisible();

  await deleteRow(page, burrito);

  await expectGoneFromDisk(burrito);
});
