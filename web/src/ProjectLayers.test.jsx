import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';
import { WorkbenchFiles } from './WorkbenchFiles';
import { layerPlace, parseKey, projectNames } from './lib/layers';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});
beforeEach(() => window.history.replaceState(null, '', '/#repo=%2Fwork%2Fatlas'));

const path = '/work/atlas';
const contents = {
  'project:project.md': '# Atlas rules\n\nPush to your fork.',
  'shared/python:rules.md': '# Python rules\n\nPin packages.',
  'release:AGENTS.md': '# Workshop rules\n\nMerge when checks pass.',
};
const file = (layer, name, extra) => ({ path: name, source: layer, revision: layer + name, executable: false, ...extra });

function fixture() {
  return {
    path, repository: 'github.com/workshop/atlas', mode: 'personal',
    layers: [
      { id: 'project', title: 'atlas rules', on: true, version: '1', files: [file('project', 'project.md')] },
      { id: 'shared/python', title: 'Python services', on: false, version: '1', projects: ['github.com/workshop/birch'], files: [file('shared/python', 'rules.md')] },
      { id: 'release', title: 'Primary harness', on: true, version: '1', files: [file('release', 'AGENTS.md')] },
    ],
  };
}

function setup(overrides = {}, first = fixture()) {
  let view = first;
  const client = {
    index: async () => ({ current: 'base', primary: 'base', releases: [], repositories: [{ path, mode: 'personal' }] }),
    read: async () => ({ files: [] }),
    repositoryView: vi.fn(async () => ({ path, primary: 'base', documents: [] })),
    projectLayers: vi.fn(async () => view),
    readLayerFile: vi.fn(async (_path, layer, name) => ({ ...file(layer, name), content: contents[layer + ':' + name] })),
    switchLayers: vi.fn(async (_path, _repository, on, off) => {
      view = { ...view, layers: view.layers.map((layer) => {
        const name = layer.id.replace('shared/', '');
        return on.includes(name) ? { ...layer, on: true } : off.includes(name) ? { ...layer, on: false } : layer;
      }) };
      return view;
    }),
    saveLayerFile: vi.fn(),
    ...overrides,
  };
  render(<Workspace client={client} />);
  return { client, setView: (next) => { view = next; } };
}

const python = () => screen.findByRole('switch', { name: 'Python services' });

it('switches one layer for this project and keeps its place in the order', async () => {
  const { client } = setup();
  expect(await screen.findByText('Push to your fork.')).toBeVisible();
  const order = () => screen.getAllByRole('listitem').map((row) => row.querySelector('.layer-name')?.textContent).filter(Boolean);
  const before = order();
  expect(before).toEqual(['atlas rules', 'Python services', 'Primary harness']);
  fireEvent.click(await python());
  await waitFor(async () => expect(await python()).toHaveAttribute('aria-checked', 'true'));
  expect(client.switchLayers).toHaveBeenCalledWith(path, 'github.com/workshop/atlas', ['python'], []);
  expect(screen.getByText('On in atlas for new chats.')).toHaveAttribute('role', 'status');
  expect(order()).toEqual(before);
  expect(screen.queryByRole('switch', { name: 'Primary harness' })).toBeNull();
});

it('leaves a switch where it was when the change fails, and says so', async () => {
  const { client } = setup({ switchLayers: vi.fn(async () => { throw new Error('The library is busy.'); }) });
  fireEvent.click(await python());
  expect(await screen.findByRole('alert')).toHaveTextContent('Python services was not changed. The library is busy.');
  expect(await python()).toHaveAttribute('aria-checked', 'false');
  expect(screen.queryByText(/for new chats/)).toBeNull();
  await waitFor(() => expect(client.projectLayers).toHaveBeenCalledTimes(2));
});

it('names every identical copy that one edit changes', async () => {
  const first = fixture();
  const birch = 'github.com/workshop/birch';
  const skill = { ...file('shared/python', 'skills/tests/SKILL.md'), same_in: [{ name: 'secure', title: 'Secure code', projects: [birch] }] };
  first.layers[1] = { ...first.layers[1], on: true, projects: [first.repository], files: [skill] };
  contents['shared/python:skills/tests/SKILL.md'] = '---\nname: tests\ndescription: Set up tests.\n---\n# Set up tests\n\nUse pytest.';
  const { client } = setup({ saveLayerFile: vi.fn(async () => first) }, first);
  fireEvent.click(await screen.findByRole('button', { name: 'tests' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Edit skill' }));
  fireEvent.click(screen.getByRole('button', { name: 'Edit paragraph' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Paragraph' }), { target: { value: 'Use unittest.' } });
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  expect(dialog.getByText(/Python services and Secure code have the same tests, so this changes both/)).toHaveTextContent('They are on in atlas and birch.');
  fireEvent.click(dialog.getByRole('button', { name: 'Save for 2 projects' }));
  await waitFor(() => expect(client.saveLayerFile).toHaveBeenCalled());
  expect(client.saveLayerFile.mock.lastCall[2].projects).toEqual([first.repository, birch]);
});

it('ignores an older reading that arrives after a switch', async () => {
  const { client } = setup();
  await python();
  let finish;
  client.projectLayers.mockImplementationOnce(() => new Promise((done) => { finish = () => done(fixture()); }));
  fireEvent.focus(window);
  fireEvent.click(await python());
  await screen.findByText('On in atlas for new chats.');
  finish();
  await new Promise((done) => setTimeout(done));
  expect(await python()).toHaveAttribute('aria-checked', 'true');
});

it('sends only the projects the save dialog listed', async () => {
  const { client } = setup();
  client.saveLayerFile.mockRejectedValueOnce(new Error('The library is busy.'));
  fireEvent.click(await screen.findByRole('button', { name: 'Python services' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Rules' }));
  await waitFor(() => expect(screen.getByRole('region', { name: 'File editor' })).toHaveFocus());
  expect(await screen.findByText('Off in atlas, so agents here do not get this file.')).toBeVisible();
  expect(screen.getByText('Instructions · On in birch')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Edit instructions' }));
  fireEvent.click(screen.getByText('Pin packages.'));
  const paragraph = await screen.findByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: 'Pin every package.' } });
  fireEvent.blur(paragraph);
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  expect(screen.getByRole('dialog')).toHaveTextContent('Python services is on in birch.');
  fireEvent.click(dialog.getByRole('button', { name: 'Save for birch' }));
  expect(await dialog.findByRole('alert')).toHaveTextContent('The library is busy.');
  expect(client.saveLayerFile).toHaveBeenCalledWith(path, 'github.com/workshop/atlas', {
    layer: 'shared/python', file: 'rules.md', content: '# Python rules\n\nPin every package.',
    base: 'shared/pythonrules.md', executable: false, projects: ['github.com/workshop/birch'],
  });
  // The edit survives closing the dialog.
  fireEvent.click(dialog.getByRole('button', { name: 'Back' }));
  expect(screen.getByRole('button', { name: 'Review and save' })).toBeVisible();
});

it('offers to discard an edit whose subharness was deleted', async () => {
  const { setView } = setup();
  fireEvent.click(await screen.findByRole('button', { name: 'Python services' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Rules' }));
  await waitFor(() => expect(screen.getByRole('region', { name: 'File editor' })).toHaveFocus());
  fireEvent.click(await screen.findByRole('button', { name: 'Edit instructions' }));
  fireEvent.click(screen.getByText('Pin packages.'));
  const paragraph = await screen.findByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: 'Changed.' } });
  fireEvent.blur(paragraph);
  const view = fixture();
  setView({ ...view, layers: view.layers.filter((layer) => layer.id !== 'shared/python') });
  fireEvent.focus(window);
  expect(await screen.findByRole('alert')).toHaveTextContent('The subharness for your edit to rules.md was deleted.');
  fireEvent.click(screen.getByRole('button', { name: 'Show edit' }));
  expect(screen.getByRole('dialog')).toHaveTextContent('Changed.');
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Back' }));
  expect(await screen.findByText('Push to your fork.')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Discard edit' }));
  expect(screen.queryByRole('alert')).toBeNull();
});

it('keeps the earlier project page for older apps and for checkouts with no remote', async () => {
  const { client } = setup({ projectLayers: vi.fn(async () => null) });
  expect(await screen.findByRole('button', { name: 'Refresh repository' })).toBeVisible();
  expect(client.repositoryView).toHaveBeenCalledWith(path);
  expect(screen.queryByText(/Add a Git remote|add a Git remote/)).toBeNull();
});

it('explains why a checkout with no remote has no switches', async () => {
  setup({ projectLayers: vi.fn(async () => ({ path, repository: '', mode: 'personal', layers: [] })) });
  expect(await screen.findByText(/add a Git remote named origin/)).toBeVisible();
});

const reader = () => screen.getByRole('region', { name: 'File editor' });
async function openRules(layer = 'Python services', name = 'Rules') {
  const row = await screen.findByRole('button', { name: layer });
  if (row.getAttribute('aria-expanded') === 'false') fireEvent.click(row);
  fireEvent.click(await within(screen.getByRole('group', { name: layer + ' files' })).findByRole('button', { name }));
  await waitFor(() => expect(reader()).toHaveFocus());
}
async function editRules(from, to) {
  fireEvent.click(await screen.findByRole('button', { name: 'Edit instructions' }));
  fireEvent.click(screen.getByText(from));
  const paragraph = await screen.findByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: to } });
  fireEvent.blur(paragraph);
}
const change = (view, id, fields) => ({ ...view, layers: view.layers.map((layer) => (layer.id === id ? { ...layer, ...fields } : layer)) });

it('explains a clash and swaps both switches in one request', async () => {
  const view = fixture();
  view.layers.splice(1, 0, { id: 'shared/open-source', title: 'Open source', on: false, version: '1', files: [file('shared/open-source', 'rules.md')],
    clashes: [{ name: 'python', title: 'Python services', item: 'skills/set-up-tests' }] });
  const { client } = setup({}, change(view, 'shared/python', { on: true }));
  fireEvent.click(await screen.findByRole('switch', { name: 'Open source' }));
  expect(screen.getByRole('alert')).toHaveTextContent('Open source and Python services both have a skill named “set-up-tests”. Only one can be on.');
  expect(client.switchLayers).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Use Open source instead' }));
  await waitFor(() => expect(screen.getByRole('switch', { name: 'Open source' })).toHaveAttribute('aria-checked', 'true'));
  expect(client.switchLayers.mock.calls).toEqual([[path, 'github.com/workshop/atlas', ['open-source'], ['python']]]);
  expect(await python()).toHaveAttribute('aria-checked', 'false');
  expect(screen.getByRole('switch', { name: 'Open source' })).toHaveFocus();
});

it('keeps the page and every edit when the checkout loses its remote', async () => {
  const { client, setView } = setup();
  await openRules('atlas rules', 'Project rules');
  await editRules('Push to your fork.', 'Keep this edit.');
  setView({ path, repository: '', mode: 'personal', layers: [] });
  fireEvent.focus(window);
  expect(await screen.findByText(/add a Git remote named origin/)).toHaveTextContent('Your unsaved edits are kept');
  await screen.findByRole('button', { name: 'Refresh repository' });
  expect(screen.queryByText('File unavailable')).toBeNull();
  setView(fixture());
  fireEvent.click(screen.getByRole('button', { name: 'Refresh repository' }));
  expect(await screen.findByText('Keep this edit.')).toBeVisible();
  expect(client.projectLayers).toHaveBeenCalledTimes(3);
});

it('asks again when a shared subharness reaches more projects than the dialog listed', async () => {
  const { client, setView } = setup();
  await openRules();
  await editRules('Pin packages.', 'Pin every package.');
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  setView(change(fixture(), 'shared/python', { on: true, projects: ['github.com/workshop/atlas', 'github.com/workshop/birch'] }));
  fireEvent.focus(window);
  expect(await dialog.findByRole('alert')).toHaveTextContent('Python services is now on in atlas and birch.');
  expect(dialog.getByRole('button', { name: 'Save for birch' })).toBeDisabled();
  fireEvent.click(dialog.getByRole('button', { name: 'Include atlas' }));
  client.saveLayerFile.mockResolvedValueOnce(fixture());
  fireEvent.click(dialog.getByRole('button', { name: 'Save for 2 projects' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(client.saveLayerFile.mock.calls[0][2].projects).toEqual(['github.com/workshop/atlas', 'github.com/workshop/birch']);
  await waitFor(() => expect(reader()).toHaveFocus());
});

it('replaces the server’s refusal with the projects that changed', async () => {
  const { client, setView } = setup();
  await openRules();
  await editRules('Pin packages.', 'Pin every package.');
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  client.saveLayerFile.mockImplementationOnce(async () => {
    setView(change(fixture(), 'shared/python', { projects: ['github.com/workshop/birch', 'github.com/workshop/cedar'] }));
    throw Object.assign(new Error('changing python would also change it. Repeat with --also'), { status: 400 });
  });
  fireEvent.click(dialog.getByRole('button', { name: 'Save for birch' }));
  expect(await dialog.findByText(/now on in birch and cedar/)).toBeVisible();
  expect(screen.getByRole('dialog')).not.toHaveTextContent('--also');
});

it('shows the current version when someone else saved the file first', async () => {
  const { client } = setup();
  await screen.findByText('Push to your fork.');
  await editRules('Push to your fork.', 'Push to my fork.');
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  client.saveLayerFile.mockRejectedValueOnce(Object.assign(new Error('project.md changed since you opened it'), { status: 409 }));
  client.readLayerFile.mockResolvedValueOnce({ ...file('project', 'project.md'), revision: 'newer', content: '# Atlas rules\n\nTheir version.' });
  fireEvent.click(dialog.getByRole('button', { name: 'Save to atlas' }));
  expect(await dialog.findByText(/Their version/)).toBeVisible();
  expect(dialog.getByRole('button', { name: 'Save to atlas' })).toBeDisabled();
  fireEvent.click(dialog.getByRole('button', { name: 'Compare my edit with this version' }));
  client.saveLayerFile.mockResolvedValueOnce(fixture());
  fireEvent.click(dialog.getByRole('button', { name: 'Save to atlas' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(client.saveLayerFile.mock.calls[1][2]).toMatchObject({ base: 'newer', content: '# Atlas rules\n\nPush to my fork.' });
});

it('trusts the answer to a switch over a page reread that started later', async () => {
  let finish;
  const { client } = setup();
  const reply = client.switchLayers.getMockImplementation();
  client.switchLayers.mockImplementation((...args) => new Promise((done) => { finish = () => done(reply(...args)); }));
  fireEvent.click(await python());
  client.projectLayers.mockResolvedValueOnce(fixture());
  fireEvent.focus(window);
  await new Promise((done) => setTimeout(done));
  finish();
  await screen.findByText('On in atlas for new chats.');
  expect(await python()).toHaveAttribute('aria-checked', 'true');
});

it('carries an edit from the earlier page over and shows the text of a stranded one', async () => {
  const documents = [{ path: 'documents/local.md', source: 'repository', revision: 'r1', executable: false }];
  const { client, setView } = setup({
    repositoryView: vi.fn(async () => ({ path, primary: 'base', documents })),
    readRepositoryFile: vi.fn(async () => ({ ...documents[0], content: 'Kept in Git.' })),
  }, { path, repository: '', mode: 'personal', layers: [] });
  fireEvent.click(await screen.findByRole('button', { name: 'Edit guide' }));
  fireEvent.click(screen.getByText('Kept in Git.'));
  const paragraph = await screen.findByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: 'My local edit.' } });
  fireEvent.blur(paragraph);
  setView(fixture());
  fireEvent.click(screen.getByRole('button', { name: 'Refresh repository' }));
  fireEvent.click(await screen.findByRole('button', { name: /^local/ }));
  expect(await screen.findByText('My local edit.')).toBeVisible();
  expect(screen.queryByRole('alert')).toBeNull();
  client.saveLayerFile.mockResolvedValueOnce(fixture());
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save in this checkout' }));
  await waitFor(() => expect(client.saveLayerFile.mock.calls[0]?.[2]).toMatchObject({ layer: 'checkout', file: 'documents/local.md', base: 'r1' }));
});

it('keeps the newest of two edits made to one file around a lost remote', async () => {
  const documents = [{ path: 'documents/local.md', source: 'repository', revision: 'r1', executable: false }];
  const view = fixture();
  view.layers.push({ id: 'checkout', title: 'Files in this checkout', on: true, files: [file('checkout', 'documents/local.md', { revision: 'r1' })] });
  const { setView } = setup({
    repositoryView: vi.fn(async () => ({ path, primary: 'base', documents })),
    readRepositoryFile: vi.fn(async () => ({ ...documents[0], content: 'Kept in Git.' })),
    readLayerFile: vi.fn(async (_path, layer, name) => ({ ...file(layer, name, layer === 'checkout' ? { revision: 'r1' } : {}), content: layer === 'checkout' ? 'Kept in Git.' : contents[layer + ':' + name] })),
  }, view);
  const type = async (from, to) => {
    fireEvent.click(await screen.findByRole('button', { name: 'Edit guide' }));
    fireEvent.click(screen.getByText(from));
    const paragraph = await screen.findByRole('textbox', { name: 'Paragraph' });
    fireEvent.change(paragraph, { target: { value: to } });
    fireEvent.blur(paragraph);
  };
  await openRules('Files in this checkout', 'local');
  await type('Kept in Git.', 'First edit.');
  setView({ path, repository: '', mode: 'personal', layers: [] });
  fireEvent.focus(window);
  // The page with no remote continues the same edit.
  await type('First edit.', 'Second edit.');
  setView(view);
  fireEvent.click(screen.getByRole('button', { name: 'Refresh repository' }));
  await screen.findByText('What agents follow here');
  fireEvent.click(await screen.findByRole('button', { name: /^local/ }));
  expect(await screen.findByText('Second edit.')).toBeVisible();
  expect(screen.queryByText('First edit.')).toBeNull();
});

it('keeps the page for a checkout with no remote when a refresh fails', async () => {
  const { client } = setup({}, { path, repository: '', mode: 'personal', layers: [] });
  const again = await screen.findByRole('button', { name: 'Refresh repository' });
  client.projectLayers.mockRejectedValueOnce(new Error('The library is busy.'));
  fireEvent.click(again);
  expect(await screen.findByText(/The library is busy\./)).toBeVisible();
  expect(await screen.findByRole('button', { name: 'Refresh repository' })).toBeVisible();
});

it('asks again when the checkout moves to another project before its rules are saved', async () => {
  const { client, setView } = setup();
  await openRules('atlas rules', 'Project rules');
  await editRules('Push to your fork.', 'Push to my fork.');
  fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
  const dialog = within(screen.getByRole('dialog'));
  setView({ ...fixture(), repository: 'github.com/upstream/atlas' });
  fireEvent.focus(window);
  expect(await dialog.findByRole('alert')).toHaveTextContent('This checkout now belongs to upstream/atlas. You wrote this for workshop/atlas.');
  expect(dialog.getByRole('button', { name: 'Save to atlas' })).toBeDisabled();
  expect(client.saveLayerFile).not.toHaveBeenCalled();
  fireEvent.click(dialog.getByRole('button', { name: 'Use it for upstream/atlas' }));
  client.saveLayerFile.mockResolvedValueOnce({ ...fixture(), repository: 'github.com/upstream/atlas' });
  fireEvent.click(dialog.getByRole('button', { name: 'Save to atlas' }));
  await waitFor(() => expect(client.saveLayerFile.mock.calls[0]?.[1]).toBe('github.com/upstream/atlas'));
});

it('explains a damaged subharness and lets it be switched off', async () => {
  const { client } = setup({}, change(fixture(), 'shared/python', { on: true, files: [], problem: 'This subharness is damaged.' }));
  expect(await screen.findByText('This subharness is damaged.')).toBeVisible();
  fireEvent.click(await python());
  await waitFor(() => expect(client.switchLayers).toHaveBeenCalledWith(path, 'github.com/workshop/atlas', [], ['python']));
});

it('follows a link into another layer', async () => {
  const view = fixture();
  view.layers.push({ id: 'checkout', title: 'Files in this checkout', on: true, files: [file('checkout', 'documents/local.md')] });
  setup({ readLayerFile: vi.fn(async (_path, layer, name) => ({ ...file(layer, name), content: layer === 'checkout' ? 'Kept in Git.' : '[Local notes](documents/local.md)' })) }, view);
  fireEvent.click(await screen.findByText('Local notes'));
  expect(await screen.findByText('Kept in Git.')).toBeVisible();
  expect(window.location.search).toContain('checkout%3Adocuments%2Flocal.md');
});

it('rereads the project after it moves to the personal harness', async () => {
  let mode = 'pinned';
  const { client, setView } = setup({
    index: async () => ({ current: 'base', primary: 'base', releases: [], repositories: [{ path, mode }] }),
    registerRepository: vi.fn(async () => { mode = 'personal'; setView(fixture()); return { path }; }),
  }, change({ ...fixture(), mode: 'project' }, 'release', { title: 'Pinned release' }));
  await openRules('Pinned release', 'Agent instructions');
  expect(await screen.findByText('Merge when checks pass.')).toBeVisible();
  expect(document.querySelector('.wb-note')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Use personal harness' }));
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Use personal harness' }));
  expect(await screen.findByRole('button', { name: 'Primary harness' })).toBeVisible();
  expect(client.registerRepository).toHaveBeenCalled();
});

it('lists every match, however many there are', async () => {
  const many = Array.from({ length: 24 }, (_, i) => file('release', 'skills/task-' + (i + 1) + '/SKILL.md'));
  setup({}, change(fixture(), 'release', { files: [file('release', 'AGENTS.md'), ...many] }));
  fireEvent.change(await screen.findByLabelText('Find a file or subharness'), { target: { value: 'task' } });
  expect(screen.getAllByRole('button', { name: /^task-/ })).toHaveLength(24);
});

it('opens a new supporting file in the layer it was added to', async () => {
  const main = 'skills/setup/SKILL.md', extra = 'skills/setup/references/notes.md';
  let view = change(fixture(), 'shared/python', { files: [file('shared/python', main)] });
  view = change(view, 'release', { files: [file('release', 'AGENTS.md'), file('release', main), file('release', extra)] });
  setup({ readLayerFile: vi.fn(async (_path, layer, name) => ({ ...file(layer, name), content: '---\nname: setup\ndescription: From ' + layer + '\n---\n# Setup\n' })) }, view);
  await openRules('Python services', 'setup');
  fireEvent.click(await screen.findByRole('button', { name: 'Add supporting file' }));
  const dialog = within(screen.getByRole('dialog'));
  fireEvent.change(dialog.getByLabelText('Name'), { target: { value: 'Notes' } });
  fireEvent.click(dialog.getByRole('button', { name: 'Create file' }));
  expect(await screen.findByRole('button', { name: 'Review and save' })).toBeVisible();
  expect(window.location.search).toContain('shared%2Fpython%3A' + encodeURIComponent(extra));
});

it('offers only places agents read when the open file is gone', async () => {
  window.history.replaceState(null, '', '/?file=project%3Agone.md#repo=%2Fwork%2Fatlas');
  setup();
  fireEvent.click(within(await screen.findByRole('region', { name: 'File editor' })).getByRole('button', { name: 'New file' }));
  expect(screen.getByLabelText('Add to')).toHaveValue('project');
});

it('leaves hosted files classified as they were', () => {
  render(<WorkbenchFiles release={{ files: [{ path: 'rules.md', content: '# Rules' }] }} editable />);
  expect(screen.getByRole('button', { name: 'Edit guide' })).toBeVisible();
});

it('names projects, file keys and new file paths', () => {
  expect(projectNames(['github.com/a/web', 'github.com/b/web', 'github.com/a/api'])).toEqual(['a/web', 'b/web', 'api']);
  expect(projectNames(['github.com/a/web', 'gitlab.com/a/web'])).toEqual(['github.com/a/web', 'gitlab.com/a/web']);
  expect(parseKey('shared/python:skills/a/SKILL.md')).toEqual({ layer: 'shared/python', path: 'skills/a/SKILL.md' });
  expect(parseKey('AGENTS.md')).toEqual({ layer: '', path: 'AGENTS.md' });
  const place = layerPlace({ id: 'project', title: 'atlas rules' }, []);
  expect(place.kinds[0]).toBe('instructions');
  expect(place.path('instructions', 'Anything')).toBe('project.md');
  expect(place.issue('project.md')).toBe('');
  expect(place.issue('guides/x.md')).toMatch(/skills\/, documents\/ or tools\//);
  expect(layerPlace({ id: 'project', title: 'atlas rules' }, [{ path: 'project.md' }]).kinds).not.toContain('instructions');
});

it('colors pads by what the files say, and finds files in a closed layer by topic', async () => {
  const release = { files: [
    { path: 'AGENTS.md', content: contents['release:AGENTS.md'] },
    { path: 'guides/plain.md', content: '# Plain\n\nRepair the bug, find its cause and log the incident.' },
  ] };
  const first = change(fixture(), 'release', { files: release.files.map((item) => file('release', item.path)) });
  const { client } = setup({ read: vi.fn(async () => release) }, first);
  const plain = await screen.findByRole('button', { name: 'plain' });
  await waitFor(() => expect(plain.title).toBe('guides/plain.md\nAbout fixing'));
  // The release is one read, and a closed layer is not read until a topic asks.
  expect(client.readLayerFile.mock.calls.filter(([, layer]) => layer === 'release')).toHaveLength(0);
  expect(client.readLayerFile.mock.calls.filter(([, layer]) => layer === 'shared/python')).toHaveLength(0);
  fireEvent.click(screen.getByRole('button', { name: 'fixing' }));
  await waitFor(() => expect(client.readLayerFile).toHaveBeenCalledWith(path, 'shared/python', 'rules.md'));
  expect(plain).not.toHaveClass('pad-unlit');
  expect(screen.getByRole('button', { name: 'Agent instructions' })).toHaveClass('pad-unlit');
});

it('leaves pads gray when the files cannot be read', async () => {
  setup({ read: vi.fn(async () => { throw new Error('The library is busy.'); }) });
  expect(await screen.findByRole('button', { name: 'Agent instructions' })).toBeVisible();
  expect(screen.queryByRole('alert')).toBeNull();
});

const padNames = (group) =>
  within(screen.getByRole('group', { name: group })).getAllByRole('button').map((pad) => pad.querySelector('.pad-title').textContent);

it('names and sorts files by their titles before anyone opens them', async () => {
  const view = fixture();
  view.layers[0].files = [
    file('project', 'project.md', { title: 'Atlas rules' }),
    file('project', 'documents/a-guide.md', { title: 'Zebra crossing' }),
    file('project', 'documents/z-guide.md', { title: 'Apple picking' }),
    file('project', 'skills/ship/SKILL.md', { title: 'Ship a release' }),
  ];
  setup({}, view);
  await screen.findByRole('group', { name: 'atlas rules files' });
  expect(padNames('atlas rules files')).toEqual(['Apple picking', 'Atlas rules', 'Ship a release', 'Zebra crossing']);
});

it('starts the first rules in project.md, ready to edit, with one title', async () => {
  const view = fixture();
  view.layers[0] = { ...view.layers[0], files: [] };
  const { client } = setup(
    {
      saveLayerFile: vi.fn(async (_path, _repository, edit) => {
        contents['project:project.md'] = edit.content;
        const title = /^# (.+)$/m.exec(edit.content)[1];
        return { ...view, layers: view.layers.map((layer) => (layer.id === 'project' ? { ...layer, files: [file('project', 'project.md', { title })] } : layer)) };
      }),
    },
    view,
  );
  const before = contents['project:project.md'];
  try {
    fireEvent.click(await screen.findByRole('button', { name: 'Write the first rules' }));
    // Nothing asks for a name, because the file always has the same one.
    expect(screen.queryByRole('dialog')).toBeNull();
    const reader = within(screen.getByRole('region', { name: 'File editor' }));
    expect(reader.getByText('project.md')).toBeVisible();
    fireEvent.click(await reader.findByRole('button', { name: 'Add paragraph' }));
    const paragraph = screen.getByRole('textbox', { name: 'Paragraph' });
    fireEvent.change(paragraph, { target: { value: 'Push to your fork.' } });
    fireEvent.blur(paragraph);
    expect(reader.getByRole('heading', { name: 'Project rules' })).toBeVisible();
    expect(padNames('atlas rules files')).toEqual(['Project rules']);
    fireEvent.click(screen.getByRole('button', { name: 'Review and save' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save to atlas' }));
    expect(await screen.findByText('Saved project.md. New chats use it.')).toBeVisible();
    expect(client.saveLayerFile.mock.calls[0][2].content).toBe('# Project rules\n\nPush to your fork.\n');
    expect(padNames('atlas rules files')).toEqual(['Project rules']);
    expect(await within(screen.getByRole('region', { name: 'File editor' })).findByRole('heading', { name: 'Project rules' })).toBeVisible();
    // The saved file opens for reading.
    expect(screen.queryByRole('button', { name: 'Add paragraph' })).toBeNull();
  } finally {
    contents['project:project.md'] = before;
  }
});

it('keeps the title someone gives new rules after they are saved', async () => {
  const view = fixture();
  view.layers[1].files = [file('shared/python', 'rules.md', { title: 'House style' })];
  setup({}, view);
  fireEvent.click(await screen.findByRole('button', { name: 'Python services' }));
  expect(padNames('Python services files')).toEqual(['House style']);
});
