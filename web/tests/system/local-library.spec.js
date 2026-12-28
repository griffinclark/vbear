import { expect, test } from '@playwright/test';
import { contents, findFile, newFile, options, scope, source } from '../readability/workbench';
import AxeBuilder from '@axe-core/playwright';
import { execFileSync, spawn } from 'node:child_process';
import { mkdir, mkdtemp, readFile, realpath, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const fixture = {
  name: 'Project harness', version: '1.0', source: 'System test',
  files: [
    { path: 'AGENTS.md', content: '# Project rules\nRead the lifecycle.\n' },
    { path: 'lifecycle.md', content: '# Lifecycle\nVerify changes before recording the result.\n' },
    { path: 'skills/verify/SKILL.md', content: '---\r\nname: verify\r\ndescription: Verify the saved output.\r\n---\r\n# Verify\r\n\r\nReopen the saved output.  \r\n' },
    { path: 'tools/check.sh', content: '#!/bin/sh\nprintf "%s\\n" "receipt"\n', executable: true },
  ],
};

function startServer(binary, dir, cwd, env = {}) {
  const child = spawn(binary, ['harness', 'ui', '--no-open'], {
    cwd, env: { ...process.env, VBEAR_DATA_DIR: dir, ...env }, stdio: ['ignore', 'pipe', 'pipe'],
  });
  const url = new Promise((accept, reject) => {
    let output = '';
    child.once('error', reject);
    child.once('exit', (code) => reject(new Error('Local harness server exited with ' + code)));
    child.stdout.on('data', (data) => {
      output += data;
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+\/open\?session=[a-f0-9]+(?:#repo=[^\s]+)?\s/);
      if (match) accept(match[0].trim());
    });
  });
  return { child, url };
}

test('publish a first rule and install its exact release in a fresh checkout', async ({ page }) => {
  const temp = await mkdtemp(join(tmpdir(), 'vbear-first-rule-'));
  let server;
  try {
    const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    const repo = join(temp, 'Atlas');
    await mkdir(repo);
    execFileSync('git', ['init', '-q', '-b', 'main', repo]);
    server = startServer(binary, join(temp, 'data'));
    await page.goto(await server.url);
    await page.getByRole('button', { name: 'skip setup' }).click();
    await page.getByRole('button', { name: 'Create a harness' }).click();
    await page.getByLabel('Harness name').fill('Atlas');
    await page.getByLabel('First instruction').fill('Check spelling in every change.');
    await page.getByRole('button', { name: 'Publish and use as primary' }).click();
    await expect(page.getByRole('button', { name: 'Choose scope: Primary harness' })).toBeVisible();
    await expect(page.getByText('Check spelling in every change.')).toBeVisible();
    await page.getByRole('button', { name: 'Edit instructions' }).click();
    await page.getByText('Check spelling in every change.', { exact: true }).click();
    await page.getByRole('textbox', { name: 'Paragraph' }).fill('My unpublished revision.');
    await page.getByRole('button', { name: 'Review 1 edited file' }).click();
    const review = page.locator('.wb-review');
    await review.getByRole('button', { name: /Discard draft/ }).click();
    await expect(review.getByRole('heading', { name: 'Discard draft?' })).toBeVisible();
    await review.getByRole('button', { name: 'Keep draft' }).click();
    await expect(review.getByText('AGENTS.md', { exact: true })).toBeVisible();
    await review.getByRole('button', { name: /Discard draft/ }).click();
    await review.getByRole('button', { name: 'Discard draft', exact: true }).click();
    await page.reload();
    await options(page, 'Use in my repository');
    await page.getByLabel('Repository path').fill(repo);
    await page.getByRole('button', { name: 'Install release' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Installed harness' })).toBeVisible();
    await page.getByRole('button', { name: 'Verify', exact: true }).click();
    await page.getByRole('button', { name: 'Verify files' }).click();
    await expect(page.getByRole('status')).toContainText('Verified installed harness in ' + await realpath(repo));
    await expect(page.getByRole('listitem').filter({ hasText: await realpath(repo) })).toContainText('1.0.0');
    expect(await readFile(join(repo, '.agent-harness', 'AGENTS.md'), 'utf8')).toBe('Check spelling in every change.\n');
    expect(await readFile(join(repo, 'AGENTS.md'), 'utf8')).toContain('.agent-harness/AGENTS.md');
  } finally {
    if (server && server.child.exitCode === null && server.child.signalCode === null) {
      const exited = new Promise((done) => server.child.once('exit', done));
      server.child.kill();
      await exited;
    }
    await rm(temp, { recursive: true, force: true });
  }
});

// Stands in for Claude Code, so the test never touches the one on this computer.
const claude = `#!/bin/sh
case "$*" in
  "plugin list --json") if [ -f "$HOME/installed" ]; then echo '[{"id":"vbear@vbear-local","enabled":true}]'; else echo '[]'; fi ;;
  "plugin install "*) : > "$HOME/installed" ;;
esac
`;

test('set up Claude Code on a new computer', async ({ page, context }) => {
  const temp = await realpath(await mkdtemp(join(tmpdir(), 'vbear-setup-')));
  let server;
  try {
    const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    const home = join(temp, 'home');
    const repo = join(home, 'atlas');
    const bin = join(temp, 'bin');
    await mkdir(repo, { recursive: true });
    await mkdir(bin);
    await writeFile(join(bin, 'claude'), claude, { mode: 0o755 });
    execFileSync('git', ['init', '-q', '-b', 'main', repo]);
    server = startServer(binary, join(temp, 'data'), repo, {
      HOME: home, CLAUDE_CONFIG_DIR: join(home, '.claude'), CODEX_HOME: join(home, '.codex'), PATH: bin + ':/usr/bin:/bin',
    });
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);
    await page.goto(await server.url);
    await page.getByRole('button', { name: /^Claude Code/ }).click();
    await page.getByRole('button', { name: 'use the starter' }).click();
    await expect(page.getByRole('heading', { name: 'Connect Claude Code.' })).toBeVisible();
    await expect(stat(join(home, 'installed'))).rejects.toThrow();
    await page.getByRole('button', { name: 'connect Claude Code' }).click();
    await expect(page.getByRole('heading', { name: 'Now ask Claude Code.' })).toBeVisible();
    await stat(join(home, 'installed'));
    await stat(join(home, '.claude', 'skills', 'vbear-harness-update', 'SKILL.md'));
    // The server knows what is done, so a reload does not start over.
    await page.reload();
    await page.getByRole('button', { name: /^Claude Code/ }).click();
    await page.getByRole('button', { name: 'copy the question' }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('Which vbear harness is active here?');
    await page.getByRole('button', { name: 'open my harness' }).click();
    await expect(page.getByRole('button', { name: 'Choose scope: Primary harness' })).toBeVisible();
    await options(page, 'Set up an agent');
    await expect(page.getByRole('button', { name: /^Codex/ })).toContainText('not found on this computer');
  } finally {
    if (server && server.child.exitCode === null && server.child.signalCode === null) {
      const exited = new Promise((done) => server.child.once('exit', done));
      server.child.kill();
      await exited;
    }
    await rm(temp, { recursive: true, force: true });
  }
});

test('use a release through the browser, real CLI server and repository filesystem', async ({ page, browser }, info) => {
  const temp = await mkdtemp(join(tmpdir(), 'vbear-library-e2e-'));
  let server;
  try {
    const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    const repo = join(temp, 'sample checkout');
    const data = join(temp, 'data');
    await mkdir(repo);
    execFileSync('git', ['init', '-q', '-b', 'main', repo]);
    const projectRule = 'Keep this repository’s build instructions.\n';
    await writeFile(join(repo, 'AGENTS.md'), projectRule);
    const input = process.env.VBEAR_TEST_RELEASE || join(temp, 'release.json');
    if (!process.env.VBEAR_TEST_RELEASE) await writeFile(input, JSON.stringify(fixture));
    server = startServer(binary, data);
    const launch = await server.url;
    await page.goto(launch);
    await page.getByRole('button', { name: 'skip setup' }).click();
    await options(page, 'Import release');
    await page.getByLabel('Release file').setInputFiles(input);
    await page.getByRole('dialog').getByRole('button', { name: 'Import release' }).click();
    await expect(page.getByRole('heading', { name: 'Contents', exact:true })).toBeVisible();
    await expect(page.getByText('Release published.')).toBeVisible();
    await expect(page.getByRole('region', { name: 'File editor' }).getByText('AGENTS.md', { exact: true })).toBeVisible();
    const folder = process.env.VBEAR_TEST_SCREENSHOTS || info.outputDir;
    await mkdir(folder, { recursive: true });
    await page.screenshot({ path: join(folder, 'library-desktop.png') });
    const mobile = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true });
    try {
      await mobile.goto(launch);
      await expect(mobile.getByRole('button', { name: 'Agent instructions' })).toBeVisible();
      await mobile.evaluate(() => document.fonts.ready);
      await mobile.screenshot({ path: join(folder, 'library-mobile.png') });
    } finally {
      await mobile.close();
    }
    const library = join(data, 'harness-library');
    const catalog = async () => JSON.parse(await readFile(join(library, 'catalog.json'), 'utf8'));
    const releaseFile = (digest) => join(library, 'releases', digest + '.json');
    const before = await catalog();
    expect(before.current).toBe(before.primary);
    const immutable = await readFile(releaseFile(before.primary), 'utf8');
    const published = JSON.parse(immutable);
    const beforeByPath = new Map(published.files.map((file) => [file.path, file.content]));

    await scope(page, 'Primary harness');
    await findFile(page, 'lifecycle.md');
    await expect(page.getByRole('region', { name: 'File editor' }).getByText('lifecycle.md', { exact: true })).toBeVisible();
    const changes = new Map();
    if (process.env.VBEAR_TEST_RELEASE) {
      await page.getByRole('button', { name: 'Source', exact: true }).click();
      const content = beforeByPath.get('lifecycle.md') + '\nReopen the saved review.\n';
      await page.getByRole('textbox', { name: 'File source' }).fill(content);
      changes.set('lifecycle.md', content);
    } else {
      await page.getByRole('button', { name:'Edit instructions' }).click();
      await page.getByText('Verify changes before recording the result.', { exact: true }).click();
      await page.getByRole('textbox', { name: 'Paragraph' }).fill('Verify changes and reopen the result.');
      changes.set('lifecycle.md', beforeByPath.get('lifecycle.md').replace(
        'Verify changes before recording the result.', 'Verify changes and reopen the result.'));
    }

    await findFile(page, 'AGENTS.md');
    await page.getByRole('button', { name: 'Source', exact: true }).click();
    const path = 'AGENTS.md';
    const changed = beforeByPath.get(path) + '\nRecord the local verification receipt.\n';
    changes.set(path, changed);
    await page.getByRole('textbox', { name: 'File source' }).fill(changed);
    await options(page, 'Version history');
    await scope(page, 'Primary harness');
    await page.getByRole('button', { name: 'Review 2 edited files' }).click();
    const review = page.getByRole('region', { name: 'Review changes' });
    for (const changedPath of changes.keys()) {
      await expect(review.getByText(changedPath, { exact: true })).toBeVisible();
    }
    expect((await catalog()).current).toBe(before.current);
    await review.getByLabel('New version').fill('qa-1.1');
    await review.getByRole('checkbox', {name:'Use this version as my primary harness'}).uncheck();
    await review.getByRole('button', { name: 'Publish new release' }).click();
    await expect(page.getByText('Version qa-1.1 published.', { exact: true })).toBeVisible();
    const after = await catalog();
    expect(after.current).not.toBe(before.current);
    expect(after.primary).toBe(before.primary);
    expect(after.releases).toHaveLength(before.releases.length + 1);
    expect(await readFile(releaseFile(before.primary), 'utf8')).toBe(immutable);
    const expectedFiles = published.files.map((file) =>
      changes.has(file.path) ? { ...file, content: changes.get(file.path) } : file);
    expect(JSON.parse(await readFile(releaseFile(after.current), 'utf8')).files).toEqual(expectedFiles);

    await options(page, 'Installed releases');
    await page.getByRole('button', { name: 'Install in repository' }).click();
    await page.getByLabel('Repository path').fill(repo);
    await page.getByRole('button', { name: 'Install release' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Installed harness' })).toBeVisible();
    expect(await readFile(join(repo, '.agent-harness', path), 'utf8')).toBe(changed);
    expect(await readFile(join(repo, 'AGENTS.md'), 'utf8')).toContain(projectRule);
    await page.getByRole('button', { name: 'Verify', exact: true }).click();
    await page.getByRole('button', { name: 'Verify files' }).click();
    await expect(page.getByRole('status')).toContainText('Verified installed harness');
    await page.reload();
    await options(page, 'Version history');
    await page.getByRole('listitem').filter({hasText:'qa-1.1'}).getByRole('button', {name:'View files'}).click();
    await expect(page.getByText(/Project harness qa-1.1|qa-1.1/).first()).toBeVisible();
    const download = page.waitForEvent('download');
    await options(page, 'Export release');
    const downloaded = JSON.parse(await readFile(await (await download).path(), 'utf8'));
    expect(downloaded.version).toBe('qa-1.1');
    expect(downloaded.files).toEqual(expectedFiles);
    await options(page, 'Installed releases');
    await page.getByRole('button', { name: 'Roll back', exact: true }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Roll back', exact: true }).click();
    await expect(page.getByText('No repositories installed yet')).toBeVisible();
    expect(await readFile(join(repo, 'AGENTS.md'), 'utf8')).toBe(projectRule);
    await expect(stat(join(repo, '.agent-harness', path))).rejects.toThrow();
  } finally {
    if (server && server.child.exitCode === null && server.child.signalCode === null) {
      const exited = new Promise((done) => server.child.once('exit', done));
      server.child.kill();
      await exited;
    }
    await rm(temp, { recursive: true, force: true });
  }
});

test('scope a new skill to one checkout and reopen both repositories with the same primary', async ({ page }, info) => {
  const temp = await mkdtemp(join(tmpdir(), 'vbear-project-workspace-'));
  let server;
  try {
    const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear-cli');
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    const data = join(temp, 'data');
    const repos = [join(temp, 'Orchard'), join(temp, 'vbear')];
    for (const path of repos) execFileSync('git', ['init', '-q', path]);
    const input = join(temp, 'shared.json');
    await writeFile(input, JSON.stringify(fixture));
    execFileSync(binary, ['harness', 'import', input], { env: { ...process.env, VBEAR_DATA_DIR: data } });
    server = startServer(binary, data);
    await page.goto(await server.url);
    for (const path of repos) {
      await scope(page, 'Add repository');
      await page.getByLabel('Repository path').fill(path);
      await page.getByRole('button', { name: 'Use personal harness' }).click();
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(page.getByRole('button', { name:'Choose scope: ' + path.split('/').at(-1) })).toBeVisible();
    }
    await scope(page, 'Orchard');
    const file = await newFile(page, { name:'Update Orchard context', kind:'skill', description:'Update this repository’s saved context.' });
    const skillSource = await source(page);
    const savedSource = (await skillSource.innerText()) + '\n\nReview the source and record its context.\n';
    await skillSource.fill(savedSource);
    async function save(path) {
      await page.getByRole('button', { name:'Review edit · ' + path }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Save to Orchard' }).click();
      await expect(page.getByRole('status').filter({hasText:'Saved ' + path + ' to Orchard.'})).toBeVisible();
    }
    await save(file);
    await page.reload();
    await findFile(page, file);
    await expect(page.getByRole('region', { name:'File editor' })).toContainText('Review the source and record its context.');
    await findFile(page, 'skills/verify/SKILL.md');
    await expect(page.getByRole('button', { name: 'Open in primary harness' })).toBeVisible();
    const screenshots = process.env.VBEAR_TEST_SCREENSHOTS || info.outputDir;
    await mkdir(screenshots, { recursive: true });
    await page.screenshot({ path: join(screenshots, 'repository-workspace.png') });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations.map((item) => item.id)).toEqual([]);
    await page.screenshot({ path: join(screenshots, 'repository-workspace-mobile.png') });
    await findFile(page, file);
    await (await source(page)).fill(savedSource + '\nRead the updated rule.\n');
    await save(file);
    const relative = join('.agents', 'skills', 'update-orchard-context', 'SKILL.md');
    expect(await readFile(join(repos[0], relative), 'utf8')).toContain('Read the updated rule.');

    const role = await newFile(page, {name:'Draft reviewer', kind:'role'});
    await page.getByLabel('Purpose', {exact:true}).fill('Review a draft.');
    await page.getByLabel('When to delegate').fill('A draft is ready.');
    await page.getByLabel('Allowed actions').fill('Read the fixture.');
    await page.getByLabel('Expected handoff').fill('Return one finding.');
    await save(role);
    const template = await newFile(page, {name:'Review form',kind:'asset',path:'tools/templates/review.txt'});
    await (await source(page)).fill('Finding: {{finding}}\n');
    await save(template);
    await page.reload();
    await findFile(page, role);
    await expect(page.getByRole('region', {name:'File editor'})).toContainText('Return one finding.');
    await findFile(page, template);
    await expect(page.getByRole('region', {name:'File editor'})).toContainText('{{finding}}');
    expect(await readFile(join(repos[0], '.harness/extensions', role),'utf8')).toContain('Return one finding.');
    expect(await readFile(join(repos[0], '.harness/extensions', template),'utf8')).toBe('Finding: {{finding}}\n');
    await scope(page, 'vbear');
    await page.reload();
    await expect(page.getByRole('button', {name:'Choose scope: vbear'})).toBeVisible();
    await findFile(page,'skills/verify/SKILL.md');
    await expect(page.getByRole('button', { name: 'Open in primary harness' })).toBeVisible();
    await contents(page);
    await page.getByLabel('Find a file').fill(file);
    await expect(page.getByText('No files match')).toBeVisible();
    await expect(stat(join(repos[1], relative))).rejects.toThrow();
    await expect(stat(join(repos[1], '.harness/extensions', role))).rejects.toThrow();
    // Launch Studio from the second registered checkout in a fresh session.
    const stopped = new Promise((done) => server.child.once('exit', done));
    server.child.kill();
    await stopped;
    server = startServer(binary, data, repos[1]);
    await page.goto(await server.url);
    await expect(page.getByRole('button', {name:'Choose scope: Primary harness'})).toBeVisible();
    expect(new URL(page.url()).hash).toBe('');
    await scope(page, 'vbear');
    await page.reload();
    await expect(page.getByRole('button', {name:'Choose scope: vbear'})).toBeVisible();
    expect(new URL(page.url()).hash).toContain(encodeURIComponent(await realpath(repos[1])));

  } finally {
    if (server && server.child.exitCode === null && server.child.signalCode === null) {
      const exited = new Promise((done) => server.child.once('exit', done));
      server.child.kill();
      await exited;
    }
    await rm(temp, { recursive: true, force: true });
  }
});
