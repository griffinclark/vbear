import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});

const cedar = '/work/cedar';
const birch = '/work/birch';
const files = [{ path: 'AGENTS.md', content: '# Workshop\n\nStart here.' }];
const gone = () => Object.assign(new Error('vbear can’t find the folder of this project. It may have been moved or deleted.'), { status: 404, gone: true });

function open(overrides = {}) {
  window.history.replaceState(null, '', '/#repo=' + encodeURIComponent(cedar));
  let repositories = [{ path: birch, mode: 'personal' }, { path: cedar, mode: 'personal' }];
  const client = {
    index: vi.fn(async () => ({ current: 'a', primary: 'a', releases: [{ name: 'Workshop', version: '1', digest: 'a' }], repositories })),
    read: vi.fn(async () => ({ name: 'Workshop', version: '1', files })),
    projectLayers: vi.fn(async (path) => {
      if (path === cedar) throw gone();
      return {
        path, repository: 'github.com/workshop/cedar', mode: 'personal',
        layers: [
          { id: 'project', title: 'cedar rules', on: true, files: [{ path: 'project.md', source: 'project', revision: '1', title: 'Cedar rules' }] },
          { id: 'release', title: 'Primary harness', on: true, files: [] },
        ],
      };
    }),
    readLayerFile: vi.fn(async (_path, layer, path) => ({ path, source: layer, revision: '1', content: '# Cedar rules\n\nAsk first.' })),
    removeMissing: vi.fn(async (path) => { repositories = repositories.filter((row) => row.path !== path); return { ok: true }; }),
    moveMissing: vi.fn(async (path, to) => {
      const row = { path: to, mode: 'personal' };
      repositories = repositories.map((item) => (item.path === path ? row : item));
      return row;
    }),
    ...overrides,
  };
  render(<Workspace client={client} />);
  return client;
}

it('says that the folder is gone, where it was, and takes the project off the list', async () => {
  const client = open();
  expect(await screen.findByRole('heading', { name: 'Can’t find cedar' })).toBeVisible();
  expect(screen.getByText(/may have been moved or deleted/)).toBeVisible();
  expect(screen.getByText(cedar)).toBeVisible();
  expect(screen.queryByText(/lstat/)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Remove from the list' }));
  expect(await screen.findByText('Removed cedar from the list.')).toBeVisible();
  expect(await screen.findByText('Start here.')).toBeVisible();
  expect(client.removeMissing).toHaveBeenCalledWith(cedar);
  fireEvent.click(screen.getByRole('button', { name: /Choose scope:/ }));
  const scopes = within(screen.getByRole('dialog'));
  expect(scopes.getByRole('button', { name: 'birch' })).toBeVisible();
  expect(scopes.queryByRole('button', { name: 'cedar' })).toBeNull();
});

it('opens the project at its new folder', async () => {
  const client = open();
  const folder = await screen.findByRole('textbox', { name: 'New folder' });
  expect(screen.getByRole('button', { name: 'Use this folder' })).toBeDisabled();
  client.moveMissing.mockRejectedValueOnce(Object.assign(new Error('there is no folder at /work/typo'), { status: 404 }));
  fireEvent.change(folder, { target: { value: '/work/typo' } });
  fireEvent.click(screen.getByRole('button', { name: 'Use this folder' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('there is no folder at /work/typo');
  fireEvent.change(folder, { target: { value: ' /work/moved/cedar ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Use this folder' }));
  expect(await screen.findByText('Ask first.')).toBeVisible();
  expect(client.moveMissing).toHaveBeenLastCalledWith(cedar, '/work/moved/cedar');
  expect(window.location.hash).toBe('#repo=%2Fwork%2Fmoved%2Fcedar');
  await waitFor(() => expect(client.index).toHaveBeenCalledTimes(2));
});

it('looks again when the folder may be back', async () => {
  let there = false;
  const layers = [{ id: 'project', title: 'cedar rules', on: true, files: [{ path: 'project.md', source: 'project', revision: '1' }] }];
  open({ projectLayers: vi.fn(async (path) => {
    if (!there) throw gone();
    return { path, repository: 'github.com/workshop/cedar', mode: 'personal', layers };
  }) });
  await screen.findByRole('heading', { name: 'Can’t find cedar' });
  there = true;
  fireEvent.click(screen.getByRole('button', { name: 'Look again' }));
  expect(await screen.findByText('Ask first.')).toBeVisible();
});

it('says the same in a vbear without project layers', async () => {
  open({ projectLayers: undefined, repositoryView: vi.fn(async () => { throw gone(); }), readRepositoryFile: vi.fn(), saveRepositoryFile: vi.fn() });
  expect(await screen.findByRole('heading', { name: 'Can’t find cedar' })).toBeVisible();
});

it('says that the list was saved when an agent could not load it', async () => {
  open({ removeMissing: vi.fn(async () => { throw Object.assign(new Error('saved, but an agent still has the earlier setup'), { status: 502 }); }) });
  fireEvent.click(await screen.findByRole('button', { name: 'Remove from the list' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('an agent still has the earlier setup');
  expect(await screen.findByText('Start here.')).toBeVisible();
});
