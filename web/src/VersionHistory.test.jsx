import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});
afterEach(() => vi.restoreAllMocks());

const at = (month, day, hour, year = new Date().getFullYear()) => new Date(year, month - 1, day, hour, 5).toISOString();
const release = (version, created_at, name = 'Workshop harness') => ({ name, version, digest: 'digest-' + version, created_at, source: 'vbear' });
const releases = [
  release('1.3', at(3, 9, 17)),
  release('1.2', at(3, 9, 9)),
  release('2026.1', at(3, 8, 12), 'Borrowed harness'),
  release('1.0', at(12, 30, 12, new Date().getFullYear() - 1)),
];
const versions = [
  { digest: 'digest-1.3', changes: [] },
  { digest: 'digest-1.2', changes: [
    { path: 'guides/old.md', title: 'Old guide', how: 'removed' },
    { path: 'skills/ship/SKILL.md', title: 'Ship a release', how: 'changed' },
    { path: 'skills/ship/skill-source.json', how: 'new' },
    { path: 'skills/ship/a-checklist.md', title: 'A checklist', how: 'new' },
    { path: 'AGENTS.md', title: 'Workshop', how: 'changed' },
  ] },
  { digest: 'digest-2026.1', first: true, changes: [] },
  { digest: 'digest-1.0', first: true, changes: [] },
];
const files = [
  { path: 'AGENTS.md', content: '# Workshop\n\nStart here.' },
  { path: 'skills/ship/SKILL.md', content: '---\nname: ship\ndescription: Ship.\n---\n# Ship a release\n\nTag it.' },
  { path: 'guides/new.md', content: '# New guide\n\nOnly in the newest.' },
];

function open(overrides = {}, address = '/?view=history') {
  window.history.replaceState(null, '', address);
  const client = {
    index: vi.fn(async () => ({ current: 'digest-1.3', primary: 'digest-1.2', releases, repositories: [] })),
    read: vi.fn(async (digest) => ({ ...releases.find((item) => item.digest === digest), files: digest === 'digest-1.0' ? files.slice(0, 1) : files })),
    history: vi.fn(async () => ({ versions })),
    ...overrides,
  };
  render(<Workspace client={client} />);
  return client;
}
const row = (version) => screen.findByRole('button', { name: (name) => name.startsWith(version) });
const detail = () => within(screen.getByRole('region', { name: 'Version' }));

it('says what each version changed and marks the one in use', async () => {
  open();
  await screen.findByText('First version');
  const rows = screen.getAllByRole('listitem').filter((item) => item.closest('ol'));
  expect(rows.map((item) => [...item.querySelectorAll('button > span')].map((part) => part.textContent))).toEqual([
    ['1.3', 'No files changed'],
    ['1.2', 'Agent instructions and 3 more', 'in use'],
    ['2026.1', 'Borrowed harness: First version'],
    ['1.0', 'First version'],
  ]);
  expect(screen.getAllByRole('heading', { level: 3 }).slice(0, 3).map((day) => day.textContent)).toEqual([
    'Mar 9', 'Mar 8', 'Dec 30, ' + (new Date().getFullYear() - 1),
  ]);
  // The version in use is the one on the screen until someone picks another.
  expect(await row('1.2')).toHaveAttribute('aria-current', 'true');
  expect(detail().getByRole('heading', { name: '1.2' })).toBeVisible();
  expect(detail().getByText(/, March 9 at 9:05/)).toHaveTextContent(/In use now\.$/);
  expect(detail().getByRole('heading', { name: '4 files changed' })).toBeVisible();
  expect(detail().getAllByRole('listitem').map((item) => item.textContent)).toEqual([
    'Agent instructions', 'Old guideremoved', 'Ship a release', 'A checklistnew',
  ]);
  // Neither the name on every row nor a digest.
  expect(document.body).not.toHaveTextContent('Workshop harness');
  expect(document.body).not.toHaveTextContent('digest-');
});

it('opens the file someone was reading, in the version they pick', async () => {
  open({}, '/?view=history&file=skills%2Fship%2FSKILL.md');
  fireEvent.click(await row('1.3'));
  expect(detail().getByRole('heading', { name: '1.3' })).toBeVisible();
  expect(detail().queryByText(/In use now/)).toBeNull();
  fireEvent.click(detail().getByRole('button', { name: 'View files' }));
  expect(await screen.findByText('Tag it.')).toBeVisible();
  expect(screen.getByText('Workshop harness 1.3')).toBeVisible();
});

it('opens the agent instructions when a version does not have that file', async () => {
  open({}, '/?view=history&file=guides%2Fnew.md');
  fireEvent.click(await row('1.0'));
  fireEvent.click(detail().getByRole('button', { name: 'View files' }));
  expect(await screen.findByText('Start here.')).toBeVisible();
  expect(screen.queryByText('File unavailable')).toBeNull();
});

it('opens the version in use where it can be edited', async () => {
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'Ship a release' }));
  expect(await screen.findByText('Tag it.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Choose scope: Primary harness' })).toBeVisible();
  expect(screen.getByRole('button', { name: 'Edit skill' })).toBeVisible();
});

it('still lists the versions when they can’t be compared', async () => {
  const history = vi.fn().mockRejectedValueOnce(new Error('The library is busy.')).mockResolvedValue({ versions: versions.slice(0, 1) });
  open({ history });
  expect(await screen.findByRole('alert')).toHaveTextContent('The library is busy.');
  expect(await row('1.0')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
  expect(await screen.findByText('No files changed')).toBeVisible();
  expect(screen.queryByRole('alert')).toBeNull();
  expect(await row('1.0')).toHaveTextContent('Can’t be read');
});

it('shows the versions or one of them on a phone', async () => {
  vi.spyOn(window, 'matchMedia').mockImplementation(() => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
  open();
  const reading = () => Boolean(document.querySelector('.wb-files-open'));
  await row('1.2');
  expect(reading()).toBe(false);
  fireEvent.click(await row('1.3'));
  expect(reading()).toBe(true);
  fireEvent.click(screen.getByText('Versions', { selector: 'button' }));
  expect(reading()).toBe(false);
  await waitFor(async () => expect(await row('1.3')).toHaveFocus());
  expect(await row('1.3')).toHaveAttribute('aria-current', 'true');
});
