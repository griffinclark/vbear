import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});
afterEach(() => vi.restoreAllMocks());

const files = [
  { path: 'AGENTS.md', content: '# Workshop\n\nStart here.' },
  { path: 'guides/naming.md', content: '# Naming\n\nUse plain names.' },
  { path: 'guides/testing.md', content: '# Testing\n\nWrite the test first.' },
];
const older = files.slice(0, 2).map((file) => ({ ...file, content: file.content.replace(/\.$/, ' in the first version.') }));
const releases = [
  { name: 'Workshop', version: '1.1', digest: 'b', created_at: '2026-12-27T10:00:00' },
  { name: 'Workshop', version: '1.0', digest: 'a', created_at: '2026-12-26T10:00:00' },
];

function workshop(overrides = {}) {
  const path = '/work/birch';
  const layers = [
    { id: 'project', title: 'birch rules', on: true, files: [
      { path: 'project.md', source: 'project', revision: '1', title: 'Birch rules' },
      { path: 'documents/kiln.md', source: 'project', revision: '1', title: 'The kiln' },
    ] },
    { id: 'release', title: 'Primary harness', on: true, files: files.map((file) => ({ path: file.path, source: 'release', revision: '1' })) },
  ];
  return {
    index: vi.fn(async () => ({ current: 'b', primary: 'b', releases, repositories: [{ path, mode: 'personal' }] })),
    read: vi.fn(async (digest) => ({ ...releases.find((item) => item.digest === digest), files: digest === 'b' ? files : older })),
    history: vi.fn(async () => ({ versions: [
      { digest: 'b', changes: [{ path: 'guides/testing.md', title: 'Testing', how: 'new' }] },
      { digest: 'a', first: true, changes: [] },
    ] })),
    projectLayers: vi.fn(async () => ({ path, repository: 'github.com/workshop/birch', mode: 'personal', layers })),
    readLayerFile: vi.fn(async (_path, layer, name) => ({
      path: name, source: layer, revision: '1',
      content: { 'project.md': '# Birch rules\n\nAsk before firing.', 'documents/kiln.md': '# The kiln\n\nLet it cool.' }[name] ?? files.find((file) => file.path === name).content,
    })),
    ...overrides,
  };
}

const pad = async (name) => fireEvent.click(await screen.findByRole('button', { name }));
async function scope(name) {
  fireEvent.click(await screen.findByRole('button', { name: /Choose scope:/ }));
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }));
}
async function option(name) {
  fireEvent.click(await screen.findByRole('button', { name: 'Workbench options' }));
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }));
}
const travel = (step) =>
  act(async () => {
    const arrived = new Promise((done) => window.addEventListener('popstate', done, { once: true }));
    window.history[step]();
    await arrived;
  });
const back = () => travel('back');
const forward = () => travel('forward');
async function edit(from, to) {
  fireEvent.click(await screen.findByRole('button', { name: /^Edit (guide|instructions)$/ }));
  fireEvent.click(await screen.findByText(from));
  const paragraph = screen.getByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: to } });
  fireEvent.blur(paragraph);
}

it('goes back and forward between the files someone opened', async () => {
  render(<Workspace client={workshop()} />);
  expect(await screen.findByText('Start here.')).toBeVisible();
  const before = window.history.length;
  // The file that is already open adds nothing to go back through.
  await pad('Agent instructions');
  expect(window.history.length).toBe(before);
  await pad('Naming');
  await pad('Testing');
  expect(await screen.findByText('Write the test first.')).toBeVisible();
  await back();
  expect(await screen.findByText('Use plain names.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Naming' })).toHaveAttribute('aria-current', 'page');
  await back();
  expect(await screen.findByText('Start here.')).toBeVisible();
  await forward();
  await forward();
  expect(await screen.findByText('Write the test first.')).toBeVisible();
});

it('goes back through projects and versions', async () => {
  render(<Workspace client={workshop()} />);
  await pad('Naming');
  await scope('birch');
  expect(await screen.findByText('Ask before firing.')).toBeVisible();
  await pad('The kiln');
  expect(await screen.findByText('Let it cool.')).toBeVisible();
  await option('Version history');
  fireEvent.click(await screen.findByRole('button', { name: /^1\.0/ }));
  fireEvent.click(screen.getByRole('button', { name: 'View files' }));
  expect(await screen.findByText('Start here in the first version.')).toBeVisible();
  await back();
  expect(await screen.findByRole('heading', { name: '1.0' })).toBeVisible();
  await back();
  expect(await screen.findByRole('heading', { name: '1.1' })).toBeVisible();
  await back();
  expect(await screen.findByText('Let it cool.')).toBeVisible();
  await back();
  expect(await screen.findByText('Ask before firing.')).toBeVisible();
  await back();
  expect(await screen.findByText('Use plain names.')).toBeVisible();
  await forward();
  await forward();
  expect(await screen.findByText('Let it cool.')).toBeVisible();
});

it('keeps an edit through Back and Forward', async () => {
  render(<Workspace client={workshop()} />);
  await pad('Naming');
  await edit('Use plain names.', 'Use short names.');
  const here = window.history.length;
  await pad('Testing');
  await back();
  expect(await screen.findByText('Use short names.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Review 1 edited file' })).toBeVisible();
  expect(window.history.length).toBe(here + 1);
  // Back closes the review and stays on the file.
  fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
  expect(await screen.findByRole('region', { name: 'Review changes' })).toBeVisible();
  await back();
  expect(screen.queryByRole('region', { name: 'Review changes' })).toBeNull();
  expect(screen.getByText('Use short names.')).toBeVisible();
  await back();
  expect(await screen.findByText('Start here.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Review 1 edited file' })).toBeVisible();
});

it('keeps an edit to a project through Back and Forward', async () => {
  render(<Workspace client={workshop()} />);
  await scope('birch');
  await screen.findByText('Ask before firing.');
  await pad('The kiln');
  await edit('Let it cool.', 'Let it cool for a day.');
  await back();
  expect(await screen.findByText('Ask before firing.')).toBeVisible();
  await back();
  expect(await screen.findByText('Start here.')).toBeVisible();
  await forward();
  await forward();
  expect(await screen.findByText('Let it cool for a day.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Review and save' })).toBeVisible();
});

it('stays where it is while something is being published', async () => {
  let publish;
  const client = workshop({ publish: vi.fn(() => new Promise((done) => { publish = done; })) });
  render(<Workspace client={client} />);
  await pad('Naming');
  await edit('Use plain names.', 'Use short names.');
  fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
  const review = within(await screen.findByRole('region', { name: 'Review changes' }));
  fireEvent.click(review.getByRole('button', { name: /^Publish/ }));
  await waitFor(() => expect(client.publish).toHaveBeenCalled());
  const settled = () => act(async () => new Promise((done) => setTimeout(done, 50)));
  await back();
  await settled();
  expect(screen.getByRole('region', { name: 'Review changes' })).toBeVisible();
  await act(async () => publish({ digest: 'b' }));
  await settled();
  expect(screen.queryByRole('region', { name: 'Review changes' })).toBeNull();
  expect(screen.getByText(/^Version .* published as your primary harness\.$/)).toBeVisible();
  expect(screen.getByRole('button', { name: 'Naming' })).toHaveAttribute('aria-current', 'page');
  // The review is no place to go back to.
  await back();
  expect(await screen.findByText('Start here.')).toBeVisible();
});

it('does not take the skip link for another place', async () => {
  window.history.replaceState(null, '', '/#repo=%2Fwork%2Fbirch');
  render(<Workspace client={workshop()} />);
  await screen.findByText('Ask before firing.');
  fireEvent.click(screen.getByRole('link', { name: 'Skip to editor' }));
  expect(window.location.hash).toBe('#repo=%2Fwork%2Fbirch');
  expect(screen.getByRole('main')).toHaveFocus();
});

it('goes back to the pads on a phone', async () => {
  vi.spyOn(window, 'matchMedia').mockImplementation(() => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
  const { container } = render(<Workspace client={workshop()} />);
  const reading = () => Boolean(container.querySelector('.wb-files-open'));
  await screen.findByText('Start here.');
  expect(reading()).toBe(false);
  await pad('Agent instructions');
  expect(reading()).toBe(true);
  await back();
  await waitFor(() => expect(reading()).toBe(false));
  await pad('Naming');
  fireEvent.click(screen.getByText('Back to files'));
  expect(reading()).toBe(false);
  // The pad of the file someone just left is still the current one.
  expect(screen.getByRole('button', { name: 'Naming' })).toHaveAttribute('aria-current', 'page');
  await back();
  await waitFor(() => expect(reading()).toBe(true));
  expect(screen.getByText('Use plain names.')).toBeVisible();

  await scope('birch');
  await screen.findByRole('button', { name: 'The kiln' });
  expect(reading()).toBe(false);
  await pad('The kiln');
  expect(reading()).toBe(true);
  await back();
  await waitFor(() => expect(reading()).toBe(false));
});

it('goes back from setup to the file someone was reading', async () => {
  const agents = ['claude', 'codex'].map((command) => ({ command, name: command, found: true, connected: false, home: '~/.' + command }));
  render(<Workspace client={workshop({
    setup: vi.fn(async () => ({
      harness: { name: 'Workshop', version: '1.1', digest: 'b' }, starter: { rules: [], skills: [] }, agents, project: { status: 'none' },
    })),
  })} />);
  await pad('Naming');
  await option('Set up an agent');
  expect(await screen.findByRole('heading', { name: 'Which tool do you use?' })).toBeVisible();
  expect(window.location.search).toBe('?view=setup');
  await back();
  expect(await screen.findByText('Use plain names.')).toBeVisible();
  await forward();
  expect(await screen.findByRole('heading', { name: 'Which tool do you use?' })).toBeVisible();
  // Closing setup is no reason to see it again.
  const before = window.history.length;
  fireEvent.click(screen.getByRole('button', { name: 'close setup' }));
  expect(await screen.findByText('Start here.')).toBeVisible();
  expect(window.history.length).toBe(before);
  await back();
  expect(await screen.findByText('Use plain names.')).toBeVisible();
});
