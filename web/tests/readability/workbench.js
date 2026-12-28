import { expect } from '@playwright/test';

export async function options(page, name) {
  await page.getByRole('button', { name: 'Workbench options' }).click();
  await page.getByRole('dialog', { name: 'Workbench options' }).getByRole('button', { name, exact: true }).click();
}

export async function scope(page, name) {
  await page.getByRole('button', { name: /^Choose scope:/ }).click();
  await page.getByRole('dialog', { name: 'Choose scope' }).getByRole('button', { name, exact: true }).click();
}

/** Opens the files of one version from the version history. */
export async function versionFiles(page, version) {
  await options(page, 'Version history');
  await page.locator('.version-row').filter({ has: page.getByText(version, { exact: true }) }).click();
  await expect(page.getByRole('region', { name: 'Version' }).getByRole('heading', { name: version, exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'View files' }).click();
}

// A phone shows either the pads or one file.
export async function contents(page) {
  await expect(page.locator('.wb-reader, .wb-side').filter({ visible: true }).first()).toBeVisible();
  const back = page.getByRole('button', { name: 'Back to files', exact: true });
  if (await back.isVisible()) await back.click();
}

export async function findFile(page, path, query = path) {
  await contents(page);
  await page.getByLabel('Find a file').fill(query);
  const title = new RegExp('^' + path.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(\\s|$)');
  await page.getByRole('complementary', { name: 'Harness contents' }).getByTitle(title).click();
  await expect(page.getByRole('region', { name: 'File editor' }).getByText(path, { exact: true })).toBeVisible();
}

export async function newFile(page, { name, kind, description, path }) {
  await contents(page);
  await page.getByRole('banner').getByRole('button', { name: 'New file' }).click();
  const dialog = page.getByRole('dialog', { name: 'New harness file' });
  await dialog.getByLabel('Type').selectOption(kind);
  await dialog.getByLabel('Name', { exact: true }).fill(name);
  if (description) await dialog.getByLabel('When to use').fill(description);
  if (path) await dialog.getByLabel('File path').fill(path);
  const file = await dialog.getByLabel('File path').inputValue();
  await dialog.getByRole('button', { name: 'Create file' }).click();
  await expect(dialog).toHaveCount(0);
  return file;
}

export async function source(page) {
  await page.getByRole('button', { name: 'Source', exact: true }).click();
  return page.getByRole('textbox', { name: 'File source' });
}
