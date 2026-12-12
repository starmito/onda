import { test, expect } from '@playwright/test';
import { suppressWhatsNew } from './support/whatsnew';

test('Ajustes → Sistema muestra el servidor de inferencia y avisa en el navegador', async ({ page }) => {
  await suppressWhatsNew(page);
  await page.goto('/');

  await page.getByRole('button', { name: 'Ajustes' }).click();
  await page.getByRole('button', { name: 'Sistema' }).click();

  await expect(page.getByText('Servidor de inferencia')).toBeVisible();

  await expect(
    page.getByText('solo están disponibles en la aplicación nativa'),
  ).toBeVisible();

  await expect(page.getByLabel('URL del servidor')).toHaveCount(0);
});
