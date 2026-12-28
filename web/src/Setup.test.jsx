import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Setup } from './Setup';
import { nextStep, setupSteps } from './lib/setup';

const agent = (command, extra) => ({
  command, name: command === 'claude' ? 'Claude Code' : 'Codex', found: true, connected: false, home: '~/.' + command, ...extra,
});
const harness = { name: 'My harness', version: '1.0.0', digest: 'first' };
const ready = { path: '/work/atlas', name: 'atlas', status: 'ready' };

function fresh(change = {}) {
  return {
    harness: null, starter: { rules: ['AGENTS.md', 'lifecycle.md'], skills: ['fix-a-bug', 'review-a-change', 'write-a-commit'] },
    agents: [agent('claude'), agent('codex')], project: ready, ...change,
  };
}

function open(state = fresh(), answers = {}) {
  const client = {
    setup: vi.fn(async () => state),
    setUp: vi.fn(async (part, body = {}) => {
      if (answers[part]) return answers[part](body);
      if (part === 'harness') return { harness: { ...harness, created: true } };
      if (part === 'agent') return { agent: agent(body.agent, { connected: true }) };
      return { project: { path: body.path || '/work/atlas', name: (body.path || 'atlas').split('/').at(-1), status: 'registered' } };
    }),
  };
  const props = { client, onChanged: vi.fn(async () => {}), onImport: vi.fn(), onClose: vi.fn() };
  const summary = { ...harness, file_count: 5, skill_count: 3 };
  render(<Setup {...props} primary={state.harness ? summary : undefined} />);
  return props;
}

const press = async (name) => fireEvent.click(await screen.findByRole('button', { name }));
const title = (name) => screen.findByRole('heading', { level: 1, name });
const rail = () => within(screen.getByRole('navigation', { name: 'Setup steps' })).getAllByRole('button').map((item) => item.getAttribute('aria-label'));

beforeEach(() => {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn(async () => {}) } });
});

describe('steps', () => {
  it('asks only Codex users about a project', () => {
    expect(setupSteps('claude')).toEqual(['tool', 'rules', 'claude', 'try']);
    expect(setupSteps('codex')).toEqual(['tool', 'rules', 'codex', 'project', 'try']);
    expect(setupSteps('both')).toEqual(['tool', 'rules', 'claude', 'codex', 'project', 'try']);
  });

  it('starts at the first part that is missing', () => {
    expect(nextStep('claude', fresh())).toBe('rules');
    expect(nextStep('claude', fresh({ harness }))).toBe('claude');
    expect(nextStep('both', fresh({ harness, agents: [agent('claude', { connected: true }), agent('codex')] }))).toBe('codex');
    expect(nextStep('codex', fresh({ harness, agents: [agent('claude'), agent('codex', { connected: true })] }), ['project'])).toBe('try');
  });
});

describe('setup page', () => {
  it('sets up Claude Code in four steps', async () => {
    const { client, onChanged, onClose } = open();
    await title('Which tool do you use?');
    await press(/^Claude Code/);
    await title('Start with five small files.');
    expect(rail()).toEqual(['Step 1, Claude Code, done', 'Step 2, your rules', 'Step 3, connect', 'Step 4, try it']);
    expect(screen.getByText(/Two are rules, and three are skills for common jobs/)).toBeVisible();
    expect(client.setUp).not.toHaveBeenCalled();
    await press('use the starter');
    await title('Connect Claude Code.');
    expect(onChanged).toHaveBeenCalled();
    await press('connect Claude Code');
    await title('Now ask Claude Code.');
    expect(client.setUp.mock.calls).toEqual([['harness'], ['agent', { agent: 'claude' }]]);
    expect(screen.getByText(/any project/)).toBeVisible();
    expect(screen.getByText(/My harness 1\.0\.0/)).toBeVisible();
    await press('copy the question');
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('Which vbear harness is active here?');
    await press('open my harness');
    expect(onClose).toHaveBeenCalled();
  });

  it('adds the project for Codex, and Codex to Claude Code later', async () => {
    const { client } = open(fresh({ harness, agents: [agent('claude', { connected: true }), agent('codex')] }));
    await press(/^Claude Code/);
    await title('Now ask Claude Code.');
    await press(/^also use Codex/);
    await title('Connect Codex.');
    await press('connect Codex');
    await title('Add this project.');
    await press('add atlas');
    await title('Now ask either one.');
    expect(client.setUp.mock.calls).toEqual([['agent', { agent: 'codex' }], ['project', {}]]);
  });

  it('keeps someone on a failed step and lets them go on without that tool', async () => {
    let tries = 0;
    open(fresh({ harness, agents: [agent('claude', { connected: true }), agent('codex')] }), {
      agent: async () => {
        tries += 1;
        throw Object.assign(new Error('codex app-server: no answer'), { status: 400 });
      },
    });
    await press(/^both/);
    await press('connect Codex');
    await title('Codex didn’t connect.');
    expect(screen.getByText('codex app-server: no answer')).toBeVisible();
    await press('try again');
    await waitFor(() => expect(tries).toBe(2));
    await press('go on without Codex');
    await title('Now ask Claude Code.');
  });

  it('says what to do when a tool is not installed', async () => {
    const state = fresh({ agents: [agent('claude'), agent('codex', { found: false })] });
    const { client } = open(state);
    expect(await screen.findByRole('button', { name: /^Codex/ })).toHaveTextContent('not found on this computer');
    expect(screen.queryByRole('button', { name: /^both/ })).toBeNull();
    await press(/^Codex/);
    await title('Codex isn’t here yet.');
    expect(screen.getByRole('link', { name: 'open its site' })).toHaveAttribute('href', 'https://openai.com/codex/');
    await press('check again');
    expect(await screen.findByText(/Still not found/)).toBeVisible();
    client.setup.mockResolvedValue(fresh());
    await press('check again');
    await title('Which tool do you use?');
    expect(screen.getByRole('button', { name: /^both/ })).toBeVisible();
  });

  it('says when neither tool is installed', async () => {
    open(fresh({ agents: [agent('claude', { found: false }), agent('codex', { found: false })] }));
    expect(await screen.findByText(/Neither one was found/)).toBeVisible();
  });

  const codex = { harness, agents: [agent('claude'), agent('codex', { connected: true })] };

  it('asks for a folder when vbear was opened outside a project', async () => {
    const { client } = open(fresh({ ...codex, project: { status: 'none' } }), {
      project: async ({ path }) => {
        if (path === 'orchard') throw Object.assign(new Error('type the full path of the folder'), { status: 400 });
        return { project: { path, name: 'orchard', status: 'registered' } };
      },
    });
    await press(/^Codex/);
    await title('Which project?');
    const field = screen.getByRole('textbox', { name: 'Project folder' });
    expect(field).toHaveFocus();
    fireEvent.change(field, { target: { value: 'orchard' } });
    await press('add this folder');
    await title('That folder wasn’t added.');
    expect(screen.getByText('type the full path of the folder')).toBeVisible();
    expect(field).toHaveValue('orchard');
    fireEvent.change(field, { target: { value: '/work/orchard' } });
    fireEvent.submit(field.closest('form'));
    await title('Now ask Codex.');
    expect(screen.getByText(/new chat in orchard/)).toBeVisible();
    expect(client.setUp).toHaveBeenLastCalledWith('project', { path: '/work/orchard' });
  });

  it('puts off the project when asked', async () => {
    const { client } = open(fresh(codex));
    await press(/^Codex/);
    await press('not now');
    await title('Now ask Codex.');
    expect(screen.getByText(/a project you’ve added/)).toBeVisible();
    expect(client.setUp).not.toHaveBeenCalled();
  });

  it('leaves a pinned project alone', async () => {
    const { client } = open(fresh({ ...codex, project: { ...ready, status: 'pinned', version: '3' } }));
    await press(/^Codex/);
    await title('atlas keeps its own version.');
    await press('next');
    await title('Now ask Codex.');
    expect(client.setUp).not.toHaveBeenCalled();
  });

  it('shows why a project was refused or could not be read', async () => {
    const clash = 'atlas was not registered, because your harness and the project both have a skill named:\n  fix-a-bug';
    open(fresh(codex), { project: async () => { throw Object.assign(new Error(clash), { status: 400 }); } });
    await press(/^Codex/);
    await press('add atlas');
    await title('atlas wasn’t added.');
    expect(screen.getByText(/both have a skill named/)).toBeVisible();
    expect(screen.getByRole('button', { name: 'try again' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'not now' })).toBeVisible();
  });

  it('keeps a harness that already exists', async () => {
    const { client } = open(fresh({ harness }));
    await press(/^Claude Code/);
    await title('Connect Claude Code.');
    await press('Step 2, your rules, done');
    await title('You already have rules.');
    expect(screen.getByText('five files, including three skills')).toBeVisible();
    await press('next');
    await title('Connect Claude Code.');
    expect(client.setUp).not.toHaveBeenCalled();
  });

  it('shows which starter skill the project keeps as its own', async () => {
    open(fresh(), { harness: async () => ({ harness: { ...harness, created: true, left_out: ['fix-a-bug'] } }) });
    await press(/^Claude Code/);
    await press('use the starter');
    await title('Connect Claude Code.');
    await press('Step 2, your rules, done');
    expect(await screen.findByText('Left out. This project has its own.')).toBeVisible();
  });

  it('ignores a second press while it works', async () => {
    let finish;
    const { client } = open(fresh({ harness }), { agent: () => new Promise((done) => { finish = done; }) });
    await press(/^Claude Code/);
    await press('connect Claude Code');
    await press('connecting…');
    expect(client.setUp).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: 'close setup' })).toBeDisabled();
    finish({ agent: agent('claude', { connected: true }) });
    await title('Now ask Claude Code.');
  });

  it('says when vbear has stopped', async () => {
    const { client } = open();
    await press(/^Claude Code/);
    client.setUp.mockRejectedValueOnce(new TypeError('Failed to fetch'));
    await press('use the starter');
    await title('Your rules weren’t saved.');
    expect(screen.getByText(/vbear stopped/)).toBeVisible();
  });

  it('selects the question when it cannot be copied', async () => {
    navigator.clipboard.writeText.mockRejectedValue(new Error('denied'));
    open(fresh({ harness, agents: [agent('claude', { connected: true }), agent('codex')] }));
    await press(/^Claude Code/);
    await press('copy the question');
    expect(await screen.findByText('select it to copy')).toBeVisible();
  });
});
