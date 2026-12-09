import { test, expect, type Browser, type Page } from '@playwright/test';

const BASE_URL = process.env.BASE_URL || 'http://127.0.0.1:3001';
const DISMISSED_KEY = 'onda.whatsnew.dismissed';

function modal(page: Page) {
  return page.getByRole('dialog');
}

async function openApp(page: Page): Promise<void> {
  await page.goto('/');
  await expect(page.locator('#pipeline-dropzone-input')).toBeAttached();
}

async function newDevice(browser: Browser): Promise<{ context: Awaited<ReturnType<Browser['newContext']>>; page: Page }> {
  const context = await browser.newContext({ baseURL: BASE_URL });
  const page = await context.newPage();
  return { context, page };
}

test.describe.configure({ mode: 'serial' });

test('aparece en un dispositivo nuevo con la version y el contenido del CHANGELOG', async ({ page }) => {
  await openApp(page);

  const dialog = modal(page);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText('Novedades de Onda')).toBeVisible();
  await expect(dialog.getByText('v3.5.19', { exact: false })).toBeVisible();
  await expect(dialog.getByText('PolarFormer ONNX', { exact: false })).toBeVisible();
});

test('la X cierra solo esa visita: al recargar vuelve a salir', async ({ page }) => {
  await openApp(page);
  await expect(modal(page)).toBeVisible();

  await page.getByRole('button', { name: 'Cerrar aviso' }).click();
  await expect(modal(page)).toHaveCount(0);

  // Navegar dentro de la SPA no lo reabre.
  await page.locator('.nav-item', { hasText: 'Ajustes' }).first().click();
  await page.locator('.nav-item', { hasText: 'Cambiar Tono' }).first().click();
  await expect(modal(page)).toHaveCount(0);

  // Recargar la pagina si lo vuelve a mostrar.
  await page.reload();
  await expect(modal(page)).toBeVisible();
});

test('la casilla lo silencia por dispositivo: A no lo ve, un dispositivo B si', async ({ browser }) => {
  const a = await newDevice(browser);
  try {
    await openApp(a.page);
    await expect(modal(a.page)).toBeVisible();

    await a.page.getByRole('checkbox').check();
    await a.page.getByRole('button', { name: 'Entendido' }).click();
    await expect(modal(a.page)).toHaveCount(0);

    // Mismo dispositivo: al recargar no vuelve.
    await a.page.reload();
    await expect(a.page.locator('#pipeline-dropzone-input')).toBeAttached();
    await expect(modal(a.page)).toHaveCount(0);
    expect(await a.page.evaluate((k) => localStorage.getItem(k), DISMISSED_KEY)).toBe('v3.5.19');

    // Otro dispositivo (contexto limpio): si aparece.
    const b = await newDevice(browser);
    try {
      await openApp(b.page);
      await expect(modal(b.page)).toBeVisible();
    } finally {
      await b.context.close();
    }
  } finally {
    await a.context.close();
  }
});

test('una version nueva vuelve a mostrar el aviso', async ({ page }) => {
  await openApp(page);
  await page.getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Entendido' }).click();
  await expect(modal(page)).toHaveCount(0);

  await page.evaluate((k) => localStorage.setItem(k, 'v0.0.0'), DISMISSED_KEY);
  await page.reload();
  await expect(modal(page)).toBeVisible();
});

test('sin secciones no muestra nada y la app arranca igual', async ({ page }) => {
  await page.route('**/api/whatsnew', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ version: 'v3.5.19', sections: [] }),
    }),
  );

  const response = page.waitForResponse((res) => res.url().includes('/api/whatsnew'));
  await page.goto('/');
  await response;
  await expect(page.locator('#pipeline-dropzone-input')).toBeAttached();
  await expect(modal(page)).toHaveCount(0);
});
