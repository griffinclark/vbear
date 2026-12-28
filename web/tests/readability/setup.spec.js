import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

const base = '/api/v1/harness-library';
const harness = { name: 'My harness', version: '1.0.0', digest: 'first' };

async function fixture(page) {
  const agent = (command, name) => ({ command, name, found: true, connected: false, home: '~/.' + command });
  const state = {
    harness: null, starter: { rules: ['AGENTS.md', 'lifecycle.md'], skills: ['fix-a-bug', 'review-a-change', 'write-a-commit'] },
    agents: [agent('claude', 'Claude Code'), agent('codex', 'Codex')],
    project: { path: '/Users/sam/code/a-project-with-a-long-name/atlas', name: 'atlas', status: 'ready' },
  };
  await page.route('**' + base + '**', async (route) => {
    const path = new URL(route.request().url()).pathname.slice(base.length);
    const body = route.request().method() === 'POST' ? route.request().postDataJSON() : null;
    const send = (json, status = 200) => route.fulfill({ status, json });
    if (path === '/runtime') return send({ local: true });
    if (path === '/setup') return send(state);
    if (path === '/setup/harness') state.harness = harness;
    if (path === '/setup/agent') {
      const row = state.agents.find((item) => item.command === body.agent);
      if (body.agent === 'codex' && !state.tried) {
        state.tried = true;
        return send({ detail: 'read Codex initialize: no answer within 10s' }, 400);
      }
      row.connected = true;
      return send({ agent: row });
    }
    if (path === '/setup/project') state.project.status = 'registered';
    if (path.startsWith('/setup/')) return send({ harness: { ...harness, created: true }, project: state.project });
    const digest = state.harness ? 'first' : '';
    return send({
      current: digest, primary: digest, repositories: [],
      releases: digest ? [{ ...harness, source: 'vbear', file_count: 5, skill_count: 3, created_at: '2026-10-02T10:00:00Z' }] : [],
    });
  });
  await page.goto('/');
}

test('every setup step fits, reads clearly and offers one next press', async ({ page }) => {
  // A pad that is still fading has no settled contrast to check.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await fixture(page);
  const press = (name) => page.getByRole('button', { name, exact: typeof name === 'string' }).click();
  async function step(title) {
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    expect(await page.locator('.setup-press').count()).toBeLessThanOrEqual(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    const clipped = await page.locator('.setup-pad, .setup-ask').evaluateAll((pads) =>
      pads.filter((pad) => pad.scrollWidth > pad.clientWidth + 1 || pad.scrollHeight > pad.clientHeight + 1).map((pad) => pad.innerText));
    expect(clipped).toEqual([]);
    const { violations } = await new AxeBuilder({ page }).analyze();
    expect(violations.flatMap((item) => item.nodes.map((node) => node.target + ' ' + node.failureSummary))).toEqual([]);
  }
  await step('Which tool do you use?');
  await press(/^both/);
  await step('Start with five small files.');
  await press('use the starter');
  await step('Connect Claude Code.');
  await press('connect Claude Code');
  await step('Connect Codex.');
  await press('connect Codex');
  await step('Codex didn’t connect.');
  await press('try again');
  await step('Add this project.');
  await press('choose another folder');
  await step('Which project?');
  await expect(page.getByRole('textbox', { name: 'Project folder' })).toBeFocused();
  await press('back');
  await press('add atlas');
  await step('Now ask either one.');
});
