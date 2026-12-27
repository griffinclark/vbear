import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { execFileSync, spawn } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { scope, source } from '../readability/workbench';

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const skill = (name, body) => `---\nname: ${name}\ndescription: ${body}\n---\n# ${body}\n`;
const primary = {
  name: 'Workshop harness', version: '1.0', source: 'System test',
  files: [
    { path: 'AGENTS.md', content: '# Workshop rules\n\nMerge your own pull request once checks pass.\n' },
    { path: 'lifecycle.md', content: '# Lifecycle\n\nCheck the result.\n' },
    { path: 'skills/commit-and-push/SKILL.md', content: skill('commit-and-push', 'Push to the main repository') },
    ...Array.from({ length: 24 }, (_, i) => ({ path: `skills/task-${i + 1}/SKILL.md`, content: skill(`task-${i + 1}`, `Do task ${i + 1}`) })),
  ],
};
const shared = {
  'open-source': {
    'extension.json': JSON.stringify({ title: 'Open source best practices', description: 'Let maintainers merge.', suggest: [['LICENSE']] }),
    'rules.md': '# Open source rules\n\nLet a maintainer merge.\n',
    'skills/set-up-tests/SKILL.md': skill('set-up-tests', 'Set up tests the project’s way'),
  },
  python: {
    'extension.json': JSON.stringify({ title: 'Python services', description: 'Typed code and pinned packages.' }),
    'rules.md': '# Python rules\n\nPin packages.\n',
    'skills/set-up-tests/SKILL.md': skill('set-up-tests', 'Set up pytest'),
  },
};
const project = {
  'project.md': '# Atlas rules\n\nPush to your fork.\n',
  'skills/commit-and-push/SKILL.md': skill('commit-and-push', 'Push to your fork'),
};

test('switch, swap and edit what one project’s agents follow', async ({ page }, info) => {
  const temp = await mkdtemp(join(tmpdir(), 'vbear-layers-'));
  const env = { ...process.env, VBEAR_DATA_DIR: join(temp, 'data') };
  const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
  const shots = process.env.VBEAR_TEST_SCREENSHOTS || info.outputDir;
  let child;
  try {
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    await mkdir(shots, { recursive: true });
    const checkout = async (name) => {
      const path = join(temp, name);
      await mkdir(path);
      execFileSync('git', ['init', '-q', '-b', 'main', path]);
      execFileSync('git', ['-C', path, 'remote', 'add', 'origin', `https://github.com/workshop/${name}.git`]);
      await writeFile(join(path, 'LICENSE'), 'Fixture');
      return path;
    };
    const atlas = await checkout('atlas'), birch = await checkout('birch');
    const vbear = (...args) => execFileSync(binary, ['harness', ...args], { env, cwd: atlas, encoding: 'utf8' });
    const vbearJSON = (...args) => JSON.parse(execFileSync(binary, ['--json', 'harness', ...args], { env, cwd: atlas, encoding: 'utf8' }));
    const save = async (name, files) => {
      const folder = join(temp, 'source', name.replaceAll('/', '-'));
      for (const [path, content] of Object.entries(files)) {
        await mkdir(dirname(join(folder, path)), { recursive: true });
        await writeFile(join(folder, path), content);
      }
      vbear('subharness', 'save', name, folder);
    };
    await writeFile(join(temp, 'primary.json'), JSON.stringify(primary));
    vbear('import', join(temp, 'primary.json'));
    for (const [name, files] of Object.entries(shared)) await save(name, files);
    await save('project', project);
    vbear('config', '--on', 'python');
    vbear('config', birch, '--on', 'python', '--also', 'github.com/workshop/birch');
    for (const path of [atlas, birch]) vbear('register', path);
    const switches = () => Object.fromEntries(
      vbearJSON('config').extensions.map((item) => [item.name, item.on]),
    );
    // What an agent opening a chat in this checkout is told.
    const agentContext = () => execFileSync(binary, ['harness', 'hook'], { env, cwd: atlas, encoding: 'utf8', input: JSON.stringify({ cwd: atlas, hook_event_name: 'SessionStart' }) });

    child = spawn(binary, ['harness', 'ui', '--no-open'], { env, cwd: temp, stdio: ['ignore', 'pipe', 'pipe'] });
    const url = await new Promise((accept, reject) => {
      let output = '';
      child.once('exit', (code) => reject(new Error('Local server exited with ' + code)));
      child.stdout.on('data', (data) => {
        output += data;
        const match = output.match(/http:\/\/127\.0\.0\.1:\d+\/open\?session=[a-f0-9]+\s/);
        if (match) accept(match[0].trim());
      });
    });
    const problems = [];
    page.on('pageerror', (error) => problems.push(error.message));
    await page.goto(url);
    await scope(page, 'atlas');
    const side = page.getByRole('complementary', { name: 'Harness contents' });
    const reader = page.getByRole('region', { name: 'File editor' });
    const toggle = (name) => side.getByRole('switch', { name });
    await expect(side.getByRole('listitem').locator('.layer-name')).toHaveText(['atlas rules', 'Open source best practices', 'Python services', 'Primary harness']);
    await expect(toggle('Open source best practices')).toHaveAttribute('aria-checked', 'false');
    await expect(toggle('Python services')).toHaveAttribute('aria-checked', 'true');
    await expect(side.getByText('Suggested')).toBeVisible();
    await expect(reader).toContainText('Push to your fork.');
    await side.getByRole('button', { name: /Skills 1 replaced/ }).click();
    await expect(side.getByText('Replaced by atlas rules')).toBeVisible();
    await page.screenshot({ path: join(shots, 'layers-desktop.png') });

    await test.step('a clash is explained and swapped in one step', async () => {
      await toggle('Open source best practices').click();
      await expect(side.getByRole('alert')).toContainText('Open source best practices and Python services both have a skill named “set-up-tests”. Only one can be on.');
      expect(switches()).toEqual({ 'open-source': false, python: true, project: true });
      await page.screenshot({ path: join(shots, 'layers-clash.png') });
      await side.getByRole('button', { name: 'Use Open source best practices instead' }).click();
      await expect(side.getByRole('status')).toHaveText('Open source best practices replaced Python services in atlas for new chats.');
      await expect(toggle('Open source best practices')).toBeFocused();
      expect(switches()).toEqual({ 'open-source': true, python: false, project: true });
      expect(agentContext()).toContain('Open source best practices');
      expect(agentContext()).not.toContain('Python services');
    });

    await test.step('switching the project’s own rules off brings the primary skill back', async () => {
      await toggle('atlas rules').press('Space');
      await expect(side.getByRole('status')).toHaveText('Off in atlas for new chats.');
      await expect(side.getByText('Replaced by atlas rules')).toHaveCount(0);
      await expect(reader).toContainText('Off in atlas, so agents here do not get this file.');
      expect(switches().project).toBe(false);
      await toggle('atlas rules').press('Space');
      await expect(side.getByRole('status')).toHaveText('On in atlas for new chats.');
    });

    await test.step('a change made in a chat shows when the page is used again', async () => {
      vbear('config', '--off', 'open-source', '--on', 'python');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await expect(toggle('Python services')).toHaveAttribute('aria-checked', 'true');
      await expect(toggle('Open source best practices')).toHaveAttribute('aria-checked', 'false');
    });

    await test.step('an edit names every project it reaches', async () => {
      await side.getByRole('button', { name: 'Rules', exact: true }).last().click();
      await expect(reader.getByText('Instructions · On in atlas and birch')).toBeVisible();
      await (await source(page)).fill('# Python rules\n\nPin packages in the lock file.\n');
      await page.getByRole('button', { name: 'Review and save' }).click();
      const dialog = page.getByRole('dialog', { name: 'Review rules.md' });
      await expect(dialog).toContainText('Python services is on in atlas and birch. This changes both of them.');
      await page.screenshot({ path: join(shots, 'layers-save.png') });
      // Someone saves the same file first.
      vbear('subharness', 'export', 'python', join(temp, 'edit'));
      await writeFile(join(temp, 'edit', 'rules.md'), '# Python rules\n\nPin packages by hash.\n');
      const { digest } = vbearJSON('subharness', 'show', 'python');
      vbear('subharness', 'save', 'python', join(temp, 'edit'), '--base', digest, '--also', 'all');
      await dialog.getByRole('button', { name: 'Save for 2 projects' }).click();
      await expect(dialog.getByRole('alert')).toContainText('rules.md changed since you opened it');
      await expect(dialog).toContainText('Pin packages by hash.');
      await dialog.getByRole('button', { name: 'Compare my edit with this version' }).click();
      await dialog.getByRole('button', { name: 'Save for 2 projects' }).click();
      await expect(side.getByRole('status')).toHaveText('Saved rules.md. New chats use it.');
      await expect(reader).toContainText('Pin packages in the lock file.');
      await expect(reader).toBeFocused();
      expect(vbear('subharness', 'show', 'python')).toContain('birch');
    });

    await test.step('a project switched on behind the dialog is not changed without asking', async () => {
      const focus = () => page.evaluate(() => window.dispatchEvent(new Event('focus')));
      vbear('config', '--off', 'python');
      await focus();
      await expect(toggle('Python services')).toHaveAttribute('aria-checked', 'false');
      await (await source(page)).fill('# Python rules\n\nPin packages twice.\n');
      await page.getByRole('button', { name: 'Review and save' }).click();
      const dialog = page.getByRole('dialog', { name: 'Review rules.md' });
      const { digest } = vbearJSON('subharness', 'show', 'python');
      vbear('config', '--on', 'python');
      await dialog.getByRole('button', { name: 'Save for birch' }).click();
      await expect(dialog.getByRole('alert')).toContainText('Python services is now on in atlas and birch. Saving changes both.');
      await expect(dialog).not.toContainText('--also');
      await page.screenshot({ path: join(shots, 'layers-added.png') });
      expect(vbearJSON('subharness', 'show', 'python').digest).toBe(digest);
      await dialog.getByRole('button', { name: 'Include atlas' }).click();
      await dialog.getByRole('button', { name: 'Save for 2 projects' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(reader).toContainText('Pin packages twice.');
      expect(vbearJSON('subharness', 'show', 'python').digest).not.toBe(digest);
    });

    await test.step('losing the Git remote keeps the page and unsaved edits', async () => {
      await (await source(page)).fill('# Python rules\n\nAn unsaved edit.\n');
      execFileSync('git', ['-C', atlas, 'remote', 'rename', 'origin', 'elsewhere']);
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await expect(page.getByText(/add a Git remote named origin.*Your unsaved edits are kept/)).toBeVisible();
      await page.screenshot({ path: join(shots, 'layers-no-remote.png') });
      execFileSync('git', ['-C', atlas, 'remote', 'rename', 'elsewhere', 'origin']);
      await page.getByRole('button', { name: 'Refresh repository' }).click();
      await expect(reader).toContainText('An unsaved edit.');
      await page.getByRole('button', { name: 'Review and save' }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Discard edit' }).click();
      await expect(reader).toContainText('Pin packages twice.');
    });

    await test.step('a new project skill replaces the primary one', async () => {
      await side.getByRole('button', { name: 'New file' }).click();
      const dialog = page.getByRole('dialog', { name: 'New harness file' });
      await dialog.getByLabel('Add to').selectOption({ label: 'atlas rules' });
      await dialog.getByLabel('Type').selectOption('skill');
      await dialog.getByLabel('Name', { exact: true }).fill('Task 3');
      await dialog.getByLabel('Description').fill('Do task 3 the Atlas way.');
      await dialog.getByRole('button', { name: 'Create file' }).click();
      await page.getByRole('button', { name: 'Review and save' }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Save to atlas' }).click();
      await expect(side.getByRole('status')).toContainText('Saved skills/task-3/SKILL.md.');
      await expect(side.getByRole('button', { name: /Skills 2 replaced/ })).toBeVisible();
      await page.reload();
      await expect(reader.getByText('Skill · Only atlas')).toBeVisible();
    });

    await test.step('finding, small screens and accessibility', async () => {
      await page.getByLabel('Find a file or subharness').fill('task');
      await expect(side.getByRole('button', { name: /^task-/ })).toHaveCount(25);
      await page.getByLabel('Find a file or subharness').fill('task-1');
      await expect(side.getByText('task-12')).toBeVisible();
      await page.getByLabel('Find a file or subharness').fill('nothing here');
      await expect(side.getByText('No matching files or subharnesses.')).toBeVisible();
      await page.getByLabel('Find a file or subharness').fill('');
      await toggle('Open source best practices').click();
      for (const [name, width, height] of [['desktop', 1440, 960], ['mobile', 390, 844]]) {
        await page.setViewportSize({ width, height });
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
        const found = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
        expect(found.violations.map((item) => item.id + ' ' + item.nodes[0].html)).toEqual([]);
        await page.screenshot({ path: join(shots, `layers-final-${name}.png`), fullPage: name === 'mobile' });
      }
      // On a phone, the result of a switch stays in view above a long list.
      await side.getByRole('button', { name: /^Skills/ }).last().click();
      await toggle('atlas rules').click();
      await expect(side.getByRole('status')).toHaveText('Off in atlas for new chats.');
      await expect(side.getByRole('status')).toBeInViewport({ ratio: 1 });
      await page.screenshot({ path: join(shots, 'layers-mobile-switched.png') });
    });
    expect(problems).toEqual([]);
  } finally {
    if (child && child.exitCode === null && child.signalCode === null) {
      const exited = new Promise((done) => child.once('exit', done));
      child.kill();
      await exited;
    }
    await rm(temp, { recursive: true, force: true });
  }
});
