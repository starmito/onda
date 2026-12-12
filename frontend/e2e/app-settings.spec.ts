import { test, expect } from '@playwright/test';

test('Ajustes → Aplicación avisa de que solo está disponible en la app nativa', async ({ page }) => {
  await page.goto('/');

  await page.getByRole('button', { name: 'Ajustes' }).click();
  await page.getByRole('button', { name: 'Aplicación' }).click();

  await expect(
    page.getByText('solo están disponibles en la aplicación nativa'),
  ).toBeVisible();

  await expect(page.getByLabel('URL del servidor')).toHaveCount(0);
});
