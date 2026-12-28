import { expect, test } from '@playwright/test';
import { findFile, options, scope, versionFiles } from './workbench';
import AxeBuilder from '@axe-core/playwright';

const base = '/api/v1/harness-library';
const original = {
  name: 'Workshop harness', version: '1.0', source: 'Local test release',
  files: [
    { path: 'skills/bugfix/SKILL.md', content: '---\nname: bugfix\ndescription: Verify a repair.\n---\n\n# Fix a bug\n\nFollow the [verification checklist](../../guides/verification.md).\n' },
    { path: 'guides/verification.md', content: '# Verification\n\nRecord the observed result.\n' },
    { path: 'AGENTS.md', content: '# Agent instructions\n\nRead the lifecycle guide before starting a feature.\n' },
    { path: 'lifecycle.md', content: '# Lifecycle\n\nReopen saved outputs.\n' },
  ],
};

async function fixture(page, { populated = true, stale = false } = {}) {
  const releases = populated ? { first: original } : {};
  const calls = [];
  let current = populated ? 'first' : '';
  const repositories = [];
  await page.route('**/api/v1/harness-library**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const body = request.method() === 'POST' ? request.postDataJSON() : null;
    calls.push({ path, body });
    const send = (json, status = 200) => route.fulfill({ status, json });
    if (path === base + '/runtime') return send({ local: true });
    if (path === base) return send({ local: true, current, repositories, releases: Object.entries(releases).reverse().map(([digest, release]) => ({
      digest, name: release.name, version: release.version, source: release.source, file_count: release.files.length,
      skill_count: release.files.filter((file) => file.path.endsWith('/SKILL.md')).length, created_at: '2026-10-02T10:00:00Z',
    })) });
    if (path === base + '/releases') {
      if (stale && current === 'first') {
        current = 'concurrent';
        releases[current] = { ...original, version: '1.0.1', files: original.files.map((file) =>
          file.path === 'AGENTS.md' || file.path === 'skills/bugfix/SKILL.md'
            ? { ...file, content: file.content + '\nA concurrent instruction.\n' }
            : file) };
      }
      if (body.base !== current) return send({ detail: 'Library changed' }, 409);
      current = 'edition-' + body.release.version;
      releases[current] = body.release;
      return send({ digest: current }, 201);
    }
    if (path === base + '/history') return send({ versions: Object.keys(releases).map((digest, i) => ({ digest, first: i === 0,
      changes: i === 0 ? [] : [{ path: 'guides/verification.md', title: 'Verification', how: 'changed' }] })) });
    if (path.startsWith(base + '/releases/')) return send(releases[path.split('/').at(-1)]);
    if (path.endsWith('/install')) repositories.push({ path: body.path, digest: body.digest });
    if (path.endsWith('/rollback')) repositories.length = 0;
    return send({ ok: true });
  });
  await page.goto('/');
  return calls;
}

async function openDoc(page) {
  await findFile(page, 'skills/bugfix/SKILL.md');
}

test('read a linked guide, search contents, publish an edit and reopen its release', async ({ page }) => {
  const calls = await fixture(page);
  await openDoc(page);
  await page.getByRole('link', { name: 'verification checklist' }).click();
  await expect(page.getByText('Record the observed result.')).toBeVisible();
  await findFile(page, 'guides/verification.md', 'observed');
  await page.getByRole('button', { name: 'Edit guide' }).click();
  await page.getByText('Record the observed result.', { exact: true }).click();
  await page.getByRole('textbox', { name: 'Paragraph' }).fill('Save the receipt.');
  await page.getByRole('button', { name: 'Review 1 edited file' }).click();
  await expect(page.getByRole('region', { name: 'Review changes' })).toContainText('guides/verification.md');
  await page.getByRole('textbox', { name: 'New version' }).fill('1.1');
  await page.getByRole('button', { name: 'Publish new release' }).click();
  await expect(page.getByText('Version 1.1 published.', { exact: true })).toBeVisible();
  await page.reload();
  await versionFiles(page, '1.1');
  const download = page.waitForEvent('download');
  await options(page, 'Export release');
  expect((await download).suggestedFilename()).toBe('vbear-harness-1.1.json');
  expect(calls.find((call) => call.path === base + '/releases').body).toMatchObject({
    base: 'first', release: { version: '1.1', files: [original.files[0], { ...original.files[1], content: '# Verification\n\nSave the receipt.\n' }, ...original.files.slice(2)] },
  });
});

test('import a release and manage a repository installation', async ({ page }) => {
  const calls = await fixture(page, { populated: false });
  await page.getByRole('button', { name: 'Import release' }).click();
  await page.getByLabel('Release file').setInputFiles({ name: 'harness.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(original)) });
  await page.getByRole('dialog').getByRole('button', { name: 'Import release' }).click();
  await expect(page.getByRole('button', { name: 'Agent instructions' })).toBeVisible();
  await options(page, 'Installed releases');
  await page.getByRole('button', { name: 'Install in repository' }).click();
  await page.getByLabel('Repository path').fill('/tmp/test checkout');
  await page.getByRole('button', { name: 'Install release' }).click();
  await page.getByText('Run agent').click();
  await expect(page.getByText("vbear harness run '/tmp/test checkout' codex")).toBeVisible();
  await page.getByRole('button', { name: 'Verify', exact: true }).click();
  await page.getByRole('button', { name: 'Verify files' }).click();
  await expect(page.getByRole('status')).toContainText('Verified installed harness');
  await page.getByRole('button', { name: 'Roll back', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Roll back', exact: true }).click();
  await expect(page.getByText('No repositories installed yet')).toBeVisible();
  expect(calls.filter((call) => call.path.includes('/repositories/')).map((call) => call.body)).toEqual(
    Array(3).fill({ path: '/tmp/test checkout', digest: 'edition-1.0' }),
  );
});

test('review a concurrent edit, keep my change, and retain unrelated updates from the latest release', async ({ page }) => {
  const calls = await fixture(page, { stale: true });
  await openDoc(page);
  await page.getByRole('button', { name: 'Source', exact: true }).click();
  const source = page.getByRole('textbox', { name: 'File source' });
  await source.click();
  await source.press('ControlOrMeta+a');
  const updatedSkill = original.files[0].content + '\nMy unsaved edit\n';
  await page.keyboard.insertText(updatedSkill);
  await page.getByRole('button', { name: 'Review 1 edited file' }).click();
  await page.getByLabel('New version').fill('1.1');
  await page.getByRole('button', { name: 'Publish new release' }).click();
  const review = page.getByRole('region', { name: 'Review changes' });
  await expect(review.getByRole('button', { name: 'Check latest release' })).toBeVisible();
  await review.getByRole('button', { name: 'Check latest release' }).click();
  await expect(review.getByRole('button', { name: 'Publish new release' })).toBeDisabled();
  await expect(review).toContainText('A concurrent instruction.');
  await review.getByRole('button', { name: 'Keep my draft' }).click();
  await review.getByRole('button', { name: 'Publish new release' }).click();
  await expect(review).toHaveCount(0);
  const writes = calls.filter((call) => call.path === base + '/releases');
  expect(writes.map(({ body }) => body.base)).toEqual(['first', 'concurrent']);
  const files = writes[1].body.release.files;
  expect(files.find((file) => file.path === 'skills/bugfix/SKILL.md').content).toBe(updatedSkill);
  expect(files.find((file) => file.path === 'AGENTS.md').content).toBe(original.files[2].content + '\nA concurrent instruction.\n');
});

test('library, releases and repositories fit the viewport and pass accessibility checks', async ({ page }) => {
  await fixture(page);
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark');
  await expect(page.locator('html')).toHaveCSS('background-color', 'rgb(41, 41, 43)');
  for (const name of ['Primary harness', 'Version history', 'Installed releases']) {
    if (name === 'Primary harness') await scope(page, name);
    else await options(page, name);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    const result = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
    expect(result.violations.map((item) => ({ id: item.id, nodes: item.nodes.map((node) => node.target) }))).toEqual([]);
  }
});
