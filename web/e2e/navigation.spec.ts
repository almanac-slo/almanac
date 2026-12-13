import { expect, test } from '@playwright/test';

test('compact navigation keeps the active route and opens a labelled mobile drawer', async ({ page }, testInfo) => {
  await page.goto('/agents');
  const sidebar = page.locator('.app-sidebar');
  const navigation = sidebar.getByRole('navigation', { name: 'Primary navigation' });
  const toggle = sidebar.getByRole('button', { name: 'Toggle sidebar' });
  await expect(navigation.getByRole('link', { name: 'Agents' })).toHaveAttribute('aria-current', 'page');
  const brand = sidebar.getByRole('link', { name: 'Almanac' });
  await expect(brand).toHaveText('Almanac');
  await expect.poll(() => brand.evaluate(node => getComputedStyle(node, '::before').maskImage)).toContain('almanac.svg');
  await expect(sidebar.getByRole('button', { name: 'Sign out' })).toBeInViewport();
  await sidebar.screenshot({ path: testInfo.outputPath('expanded.png') });
  await toggle.click();
  await navigation.getByRole('link', { name: 'Settings' }).click();
  await expect(page.getByRole('heading', { name: 'Your account', exact: true })).toBeVisible();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(navigation.getByRole('link', { name: 'Settings' })).toHaveAttribute('aria-current', 'page');
  await expect(sidebar.getByRole('button', { name: 'Sign out' })).toBeVisible();
  await sidebar.screenshot({ path: testInfo.outputPath('compact.png') });

  await page.setViewportSize({ width: 360, height: 740 });
  const menu = page.getByRole('button', { name: 'Menu', exact: true });
  await menu.click();
  await expect(navigation.getByText('Settings', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await menu.click();
  await navigation.getByRole('link', { name: 'Agents' }).click();
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('heading', { name: 'Agents', exact: true })).toBeFocused();
  await expect(page.getByRole('heading', { name: 'Agents', exact: true })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Your account', exact: true })).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await toggle.click();
  await expect(navigation.getByText('Settings', { exact: true })).toBeVisible();
});
