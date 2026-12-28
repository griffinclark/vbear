import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { execFileSync, spawn } from 'node:child_process';
import { mkdir, mkdtemp, readFile, rename, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { contents, options, scope } from '../readability/workbench';

const repository = resolve(fileURLToPath(import.meta.url), '../../../..');
const files = [
  { path: 'AGENTS.md', content: '# Workshop\n\nStart here.\n' },
  { path: 'lifecycle.md', content: '# Lifecycle\n\nCheck the result.\n' },
  { path: 'guides/naming.md', content: '# Naming\n\nUse plain names.\n' },
];
const versions = [
  { version: '1.0', files },
  { version: '1.1', files: [...files, { path: 'guides/testing.md', content: '# Testing\n\nWrite the test first.\n' }] },
  { version: '1.2', files: [...files.slice(0, 2), { ...files[2], content: '# Naming\n\nUse plain, short names.\n' }] },
];

for (const [device, viewport] of [['desktop', { width: 1440, height: 900 }], ['phone', { width: 390, height: 844 }]]) {
  test('find the way back between files, projects and versions on a ' + device, async ({ browser }, info) => {
    const temp = await mkdtemp(join(tmpdir(), 'vbear-places-'));
    const env = { ...process.env, VBEAR_DATA_DIR: join(temp, 'data') };
    const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
    const shots = process.env.VBEAR_TEST_SCREENSHOTS || info.outputDir;
    const phone = device === 'phone';
    const context = await browser.newContext({ viewport, isMobile: phone, hasTouch: phone, reducedMotion: 'reduce' });
    let child;
    try {
      if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: repository });
      await mkdir(shots, { recursive: true });
      const vbear = (...args) => JSON.parse(execFileSync(binary, ['--json', 'harness', ...args], { env, cwd: temp, encoding: 'utf8' }));
      let digest;
      for (const version of versions) {
        const file = join(temp, version.version + '.json');
        await writeFile(file, JSON.stringify({ name: 'Workshop harness', source: 'System test', ...version }));
        ({ digest } = vbear('import', file));
      }
      vbear('primary', digest);
      for (const name of ['atlas', 'birch', 'cedar']) {
        const path = join(temp, name);
        await mkdir(path);
        execFileSync('git', ['init', '-q', '-b', 'main', path]);
        execFileSync('git', ['-C', path, 'remote', 'add', 'origin', `https://github.com/workshop/${name}.git`]);
        vbear('register', path);
      }
      await rm(join(temp, 'cedar'), { recursive: true });
      await rename(join(temp, 'birch'), join(temp, 'moved birch'));
      child = spawn(binary, ['harness', 'ui', '--no-open'], { env, cwd: temp, stdio: ['ignore', 'pipe', 'ignore'] });
      const url = await new Promise((accept, reject) => {
        let output = '';
        child.once('exit', (code) => reject(new Error('Local server exited with ' + code)));
        child.stdout.on('data', (data) => {
          output += data;
          const match = output.match(/http:\/\/127\.0\.0\.1:\d+\/open\?session=[a-f0-9]+\s/);
          if (match) accept(match[0].trim());
        });
      });
      const page = await context.newPage();
      const problems = [];
      page.on('pageerror', (error) => problems.push(error.message));
      const shot = (name) => page.screenshot({ path: join(shots, name + '-' + device + '.png') });
      const reader = page.getByRole('region', { name: 'File editor' });
      const open = async (name) => {
        await contents(page);
        await page.getByRole('button', { name, exact: true }).click();
      };
      const accessible = async () => {
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
        const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
        expect(violations.map((item) => ({ id: item.id, nodes: item.nodes.map((node) => node.target) }))).toEqual([]);
      };
      await page.goto(url);

      await test.step('Back keeps an edit that is not published', async () => {
        await open('Naming');
        await page.getByRole('button', { name: 'Edit guide' }).click();
        await reader.getByText('Use plain, short names.').click();
        const paragraph = page.getByRole('textbox', { name: 'Paragraph' });
        await paragraph.press('End');
        await paragraph.press('Enter');
        await paragraph.press('/');
        const menu = page.getByRole('listbox', { name: 'Insert a block' });
        await expect(menu.getByRole('option', { selected: true })).toHaveText('Heading');
        await accessible();
        await shot('block-menu');
        await paragraph.press('ArrowDown');
        await paragraph.press('Enter');
        await expect(menu).toHaveCount(0);
        await page.keyboard.type('Names');
        await expect(paragraph).toHaveValue('Use plain, short names.\n\n- Names');
        await open('Agent instructions');
        await expect(reader).toContainText('Start here.');
        await page.goBack();
        if (phone) await page.goBack();
        await expect(reader.getByRole('listitem')).toHaveText('Names');
        await expect(page.getByRole('button', { name: 'Review 1 edited file' })).toBeVisible();
      });

      await test.step('Version history says what changed and opens the file being read', async () => {
        await options(page, 'Version history');
        const rows = page.locator('.version-row');
        await expect(rows).toHaveText([/^1\.2\s*Naming and 1 more\s*in use$/, /^1\.1\s*Testing$/, /^1\.0\s*First version$/]);
        await accessible();
        await shot('versions');
        await rows.nth(1).click();
        await expect(page.getByRole('heading', { name: '1 file changed' })).toBeVisible();
        await accessible();
        await shot('version');
        await page.getByRole('button', { name: 'View files' }).click();
        await expect(reader).toContainText('Use plain names.');
        await page.goBack();
        await expect(page.getByRole('heading', { name: '1 file changed' })).toBeVisible();
      });

      await test.step('First rules open ready to write', async () => {
        await scope(page, 'atlas');
        await page.getByRole('button', { name: 'Write the first rules' }).click();
        await expect(reader.getByRole('heading', { name: 'Project rules' })).toBeVisible();
        await expect(reader.getByRole('button', { name: 'Add paragraph' })).toBeVisible();
        await shot('first-rules');
      });

      await test.step('A project whose folder is gone can be moved or removed', async () => {
        await scope(page, 'birch');
        await expect(page.getByRole('heading', { name: 'Can’t find birch' })).toBeVisible();
        await accessible();
        await shot('missing-folder');
        await page.getByLabel('New folder').fill(join(temp, 'nowhere'));
        await page.getByRole('button', { name: 'Use this folder' }).click();
        await expect(page.getByRole('alert')).toContainText('there is no folder at ' + join(temp, 'nowhere'));
        await page.getByLabel('New folder').fill(join(temp, 'moved birch'));
        await page.getByRole('button', { name: 'Use this folder' }).click();
        await expect(page.getByRole('button', { name: 'Choose scope: moved birch' })).toBeVisible();
        await expect(page.getByRole('button', { name: 'Write the first rules' })).toBeVisible();
        await scope(page, 'cedar');
        await page.getByRole('button', { name: 'Remove from the list' }).click();
        await expect(page.getByText('Removed cedar from the list.')).toBeVisible();
        const catalog = await readFile(join(temp, 'data/harness-library/catalog.json'), 'utf8');
        expect(catalog).toContain('moved birch');
        expect(catalog).not.toContain('cedar');
      });
      expect(problems).toEqual([]);
    } finally {
      await context.close();
      if (child && child.exitCode === null) {
        const exited = new Promise((done) => child.once('exit', done));
        child.kill();
        await exited;
      }
      await rm(temp, { recursive: true, force: true });
    }
  });
}
