import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { execFileSync, spawn } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { scope } from '../readability/workbench';

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const skill = (version, step) => `---
name: write-spec
description: Use when someone wants to spec out a feature.
license: MIT
metadata:
  source: https://skills.example/write-spec
  version: "${version}"
---

# Write a spec

Help them decide what to build.

${step}

Compare it with [the plan](references/plan.md).
`;
const files = {
  primary: { name: 'Workshop harness', version: '1.0', source: 'System test', files: [
    { path: 'AGENTS.md', content: '# Workshop rules\n\nRun the tests.\n' }, { path: 'lifecycle.md', content: '# Lifecycle\n\nCheck the result.\n' },
  ] },
  subharness: (title, own) => ({
    'extension.json': JSON.stringify({ title, description: title + ' rules.' }), 'rules.md': `# ${title}\n\nBe careful.\n`,
    ...(own && { 'skills/write-spec/SKILL.md': '---\nname: write-spec\ndescription: Mine.\n---\n\n# My spec\n\nOne page.\n' }),
  }),
};

test('add, edit, update, move and remove a published skill', async ({ page }, info) => {
  const temp = await mkdtemp(join(tmpdir(), 'vbear-skills-'));
  const binary = process.env.VBEAR_TEST_CLI || join(temp, 'vbear');
  const shots = process.env.VBEAR_TEST_SCREENSHOTS || info.outputDir;
  const home = (name) => ({ ...process.env, VBEAR_DATA_DIR: join(temp, name), CLAUDE_CONFIG_DIR: join(temp, name, 'claude'), CODEX_HOME: join(temp, name, 'codex') });
  const env = home('reader');
  const running = [];
  try {
    if (!process.env.VBEAR_TEST_CLI) execFileSync('go', ['build', '-o', binary, './cmd/vbear'], { cwd: resolve(webRoot, '..') });
    await mkdir(shots, { recursive: true });
    const checkout = async (name) => {
      const path = join(temp, name);
      await mkdir(path);
      execFileSync('git', ['init', '-q', '-b', 'main', path]);
      execFileSync('git', ['-C', path, 'remote', 'add', 'origin', `https://github.com/workshop/${name}.git`]);
      return path;
    };
    const [atlas, birch, press] = [await checkout('atlas'), await checkout('birch'), await checkout('press')];
    const vbear = (cwd, args, as = env) => execFileSync(binary, args, { env: as, cwd, encoding: 'utf8' });
    const skills = () => JSON.parse(vbear(atlas, ['--json', 'skill', 'list']));
    const save = async (cwd, name, content, as) => {
      const folder = await mkdtemp(join(temp, 'source-'));
      for (const [path, text] of Object.entries(content)) {
        await mkdir(dirname(join(folder, path)), { recursive: true });
        await writeFile(join(folder, path), text);
      }
      vbear(cwd, ['harness', 'subharness', 'save', name, folder], as);
    };
    await writeFile(join(temp, 'primary.json'), JSON.stringify(files.primary));

    // Someone publishes two versions of a skill from a harness of their own.
    const publisher = home('publisher');
    vbear(press, ['harness', 'import', join(temp, 'primary.json')], publisher);
    const publish = async (version, step) => {
      const file = join(temp, `write-spec-${version}.zip`);
      const content = { 'skills/write-spec/SKILL.md': skill(version, step), 'skills/write-spec/references/plan.md': '# Plan\n\nName what ships first.\n' };
      const place = 'version-' + version.replace('.', '-');
      await save(press, place, { ...files.subharness('Published ' + version), ...content }, publisher);
      vbear(press, ['skill', 'export', 'write-spec', file, '--from', place], publisher);
      return file;
    };
    const first = await publish('1.0', 'List what you will not build.');
    const second = await publish('1.1', 'List what you will not build, and why.');

    vbear(atlas, ['harness', 'import', join(temp, 'primary.json')]);
    await save(atlas, 'client-work', files.subharness('Client work'));
    await save(atlas, 'secure-code', files.subharness('Secure code'));
    await save(atlas, 'open-source', files.subharness('Open source', true));
    vbear(atlas, ['harness', 'config', '--on', 'client-work,secure-code']);
    vbear(birch, ['harness', 'config', '--on', 'open-source']);
    for (const path of [atlas, birch]) vbear(atlas, ['harness', 'register', path]);
    // What an agent opening a chat in this checkout is told.
    const agentContext = (cwd) => vbear(cwd, ['harness', 'context']);

    const open = (cwd, args) => {
      const child = spawn(binary, args, { env, cwd, stdio: ['ignore', 'pipe', 'pipe'] });
      running.push(child);
      const run = { output: '' };
      run.ended = new Promise((accept) => child.once('exit', () => accept(run.output)));
      run.url = new Promise((accept, reject) => {
        child.once('exit', (code) => reject(new Error(`vbear exited with ${code}: ${run.output}`)));
        for (const stream of [child.stdout, child.stderr])
          stream.on('data', (data) => {
            run.output += data;
            const match = run.output.match(/http:\/\/127\.0\.0\.1:\d+\/open\?session=[a-f0-9]+\s/);
            if (match) accept(match[0].trim());
          });
      });
      return run;
    };
    const problems = [];
    page.on('pageerror', (error) => problems.push(error.message));
    page.on('request', (request) => { if (!/^(http:\/\/127\.0\.0\.1:|data:|blob:)/.test(request.url())) problems.push(request.url()); });
    const accessible = async () => expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
    const side = page.getByRole('complementary', { name: 'Your decision' });
    const origin = page.getByRole('group', { name: 'Where write-spec came from' });

    await test.step('a command opens the review and waits for the answer', async () => {
      const run = open(atlas, ['skill', 'add', first, '--to', 'client-work', '--no-open']);
      await page.goto(await run.url);
      await expect(side.getByRole('heading', { name: 'Add write-spec' })).toBeFocused();
      await expect(side).toContainText('Version 1.0, from skills.example according to the file. 2 text files, no scripts. MIT license.');
      await expect(side.getByRole('checkbox', { name: /Client work/ })).toBeChecked();
      await accessible();
      // From the keyboard: also Secure code, which atlas uses too.
      await side.getByRole('checkbox', { name: /Secure code/ }).focus();
      await page.keyboard.press('Space');
      await expect(side.getByText('New chats in atlas can use it.')).toBeVisible();
      await page.screenshot({ path: join(shots, 'skill-add.png') });
      expect(skills()).toEqual([]);
      await side.getByRole('button', { name: 'Add to 2 subharnesses' }).press('Enter');
      await expect(side.getByRole('heading', { name: 'Added to Client work and Secure code' })).toBeFocused();
      await accessible();
      await side.getByRole('button', { name: 'Done' }).click();
      await expect(page.getByRole('heading', { name: 'All done' })).toBeVisible();
      expect(await run.ended).toContain('Added write-spec 1.0 to Client work');
      expect(agentContext(atlas)).toContain('- write-spec: Use when someone wants to spec out a feature.');
      expect(agentContext(birch)).toContain('- write-spec: Mine.');
    });

    await page.goto(await open(atlas, ['harness', 'ui', '--no-open']).url);
    await scope(page, 'atlas');
    await page.getByRole('button', { name: /^(My|Write a) spec/ }).first().click();

    await test.step('an edit changes both copies, and an update asks before replacing it', async () => {
      await expect(origin).toContainText('version 1.0');
      await page.getByRole('button', { name: 'Edit skill' }).click();
      await page.locator('.notebook-block-content', { hasText: 'Help them decide' }).click();
      await page.getByRole('textbox', { name: 'Paragraph' }).fill('Help them decide what to build this month.');
      await page.getByRole('button', { name: 'Done editing' }).click();
      await page.getByRole('button', { name: 'Review and save' }).click();
      await expect(page.getByRole('dialog')).toContainText('Client work and Secure code have the same write-spec, so this changes both.');
      await page.getByRole('button', { name: 'Save for atlas' }).click();
      await expect(origin).toContainText('with your edits');
      expect(skills().map((item) => item.edited)).toEqual([['SKILL.md'], ['SKILL.md']]);

      await origin.getByRole('button', { name: 'Update from a file' }).click();
      await page.getByLabel('Skill file').setInputFiles(second);
      await expect(side.getByRole('heading', { name: 'Update write-spec to version 1.1?' })).toBeVisible();
      await expect(page.getByText('Your edit is replaced')).toBeVisible();
      await accessible();
      await page.screenshot({ path: join(shots, 'skill-update.png') });
      await side.getByRole('button', { name: 'Replace my edit and update' }).click();
      await expect(side.getByRole('heading', { name: 'Updated in Client work and Secure code' })).toBeVisible();
      expect(skills().map((item) => item.version)).toEqual(['1.1', '1.1']);
      await side.getByRole('button', { name: 'Undo' }).click();
      await expect(side.getByText(/^Undone\./)).toBeVisible();
      expect(skills().map((item) => [item.version, item.edited])).toEqual([['1.0', ['SKILL.md']], ['1.0', ['SKILL.md']]]);
      await side.getByRole('button', { name: 'Keep my version' }).click();
      await expect(origin).toContainText('with your edits');
    });

    await test.step('a choice that would leave two different copies in one project is explained', async () => {
      await origin.getByRole('button', { name: 'Update from a file' }).click();
      await page.getByLabel('Skill file').setInputFiles(second);
      await side.getByRole('button', { name: 'Add it somewhere else' }).click();
      await side.getByRole('checkbox', { name: /Client work/ }).check();
      await expect(side.getByText('Secure code has a different write-spec, and atlas uses both.')).toBeVisible();
      await expect(side.getByRole('button', { name: 'Add to Client work' })).toBeDisabled();
      await accessible();
      await side.getByRole('button', { name: 'Add it to Secure code too' }).click();
      await expect(side.getByRole('button', { name: 'Add to 2 subharnesses' })).toBeEnabled();
      await page.getByRole('button', { name: 'Close' }).click();
      await expect(origin).toBeVisible();
    });

    await test.step('it moves to every project, and comes out again', async () => {
      await origin.getByRole('button', { name: 'Change where it applies' }).click();
      await side.getByRole('radio', { name: /In every project/ }).check();
      await expect(side.getByText(/Where Open source is on, agents keep using the write-spec there. It is removed from Client work and Secure code./)).toBeVisible();
      await side.getByRole('button', { name: 'Save change' }).click();
      await side.getByRole('button', { name: 'See it in the harness' }).click();
      await expect(origin).toContainText('In Primary harness');
      expect(skills().map((item) => item.target)).toEqual(['primary']);
      await origin.getByRole('button', { name: 'Remove' }).click();
      await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
      await expect(page.getByText('Removed write-spec from Primary harness.')).toBeVisible();
      expect(skills()).toEqual([]);
      await page.getByRole('button', { name: 'Undo' }).click();
      await expect(page.getByText('write-spec is back.')).toBeVisible();
      expect(skills().map((item) => item.target)).toEqual(['primary']);
    });

    await test.step('it works on a narrow screen', async () => {
      await page.setViewportSize({ width: 390, height: 844 });
      await page.getByRole('button', { name: 'Workbench options' }).click();
      await page.getByRole('button', { name: 'Add a skill' }).click();
      await page.getByLabel('Skill file').setInputFiles(second);
      await expect(side.getByRole('button', { name: 'Replace my edit and update' })).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBe(0);
      await accessible();
      await page.screenshot({ path: join(shots, 'skill-mobile.png'), fullPage: true });
    });
    expect(problems).toEqual([]);
  } finally {
    for (const child of running) child.kill();
    await rm(temp, { recursive: true, force: true });
  }
});
