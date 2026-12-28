import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});

async function option(name) {
  fireEvent.click(await screen.findByRole('button', { name: 'Workbench options' }));
  const menu = within(await screen.findByRole('dialog', { name: 'Workbench options' }));
  fireEvent.click(await menu.findByRole('button', { name }));
}

async function openRepository(name) {
  fireEvent.click(await screen.findByRole('button', { name: /Choose scope:/ }));
  fireEvent.click(await within(screen.getByRole('dialog')).findByRole('button', { name }));
}

async function viewVersion(version) {
  await option('Version history');
  fireEvent.click(await screen.findByRole('button', { name: (name) => name.startsWith(version) }));
  fireEvent.click(screen.getByRole('button', { name: 'View files' }));
}

async function openFile(path) {
  fireEvent.change(await screen.findByRole('textbox', { name: 'Find a file' }), { target: { value: path } });
  const contents = within(screen.getByRole('complementary', { name: 'Harness contents' }));
  fireEvent.click(contents.getByTitle((title) => title.split(' ')[0] === path));
}

async function chooseRelease(digest) {
  const dialog = within(await screen.findByRole('dialog'));
  fireEvent.change(dialog.getByRole('combobox'), { target: { value: digest } });
  fireEvent.click(dialog.getByRole('button', { name: /Replace current release|Set as my primary/ }));
}

it('reads the primary and preserves the observed selection on conflict', async () => {
  const first = { name: 'Personal baseline', version: '1', digest: 'first' };
  const candidate = { name: 'Shared work', version: '2', digest: 'next' };
  let primary = first;
  const client = {
    index: vi.fn(async () => ({ current: candidate.digest, primary: primary.digest, releases: [candidate, primary] })),
    read: vi.fn(async (digest) => ({ ...primary, files: [{ path: 'AGENTS.md', content: 'Instructions for ' + digest }] })),
    selectPrimary: vi.fn(async (base) => {
      if (base === 'first') {
        primary = { ...first, version: '3', digest: 'concurrent' };
        throw Object.assign(new Error('Selection changed'), { status: 409 });
      }
      primary = candidate;
    }),
  };
  render(<Workspace client={client} />);
  expect(await screen.findByText('Instructions for first')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Choose scope: Primary harness' })).toBeVisible();
  expect(client.read).toHaveBeenCalledWith('first');
  await option('Change primary release');
  await chooseRelease(candidate.digest);
  expect(await screen.findByRole('alert')).toHaveTextContent(/primary changed/i);
  const dialog = within(screen.getByRole('dialog'));
  expect(dialog.getByRole('combobox')).toHaveValue(candidate.digest);
  expect(screen.getByRole('dialog')).toHaveTextContent('Personal baseline · Version 3');
  fireEvent.click(dialog.getByRole('button', { name: 'Replace current release' }));
  expect(await screen.findByText('Instructions for next')).toBeVisible();
  await waitFor(() => expect(client.read).toHaveBeenCalledWith(candidate.digest));
  expect(client.selectPrimary.mock.calls).toEqual([['first', 'next'], ['concurrent', 'next']]);
});

it('says when the primary was saved but an agent could not load it', async () => {
  const first = { name: 'Personal baseline', version: '1', digest: 'first' };
  const candidate = { name: 'Shared work', version: '2', digest: 'next' };
  let primary = first;
  const client = {
    index: vi.fn(async () => ({ current: candidate.digest, primary: primary.digest, releases: [candidate, first] })),
    read: vi.fn(async (digest) => ({ ...primary, files: [{ path: 'AGENTS.md', content: 'Instructions for ' + digest }] })),
    selectPrimary: vi.fn(async () => {
      primary = candidate;
      throw Object.assign(new Error('saved, but an agent still has the earlier setup; run vbear init to refresh it'), { status: 502 });
    }),
  };
  render(<Workspace client={client} />);
  expect(await screen.findByText('Instructions for first')).toBeVisible();
  await option('Change primary release');
  await chooseRelease(candidate.digest);
  expect(await screen.findByText('Instructions for next')).toBeVisible();
  expect(await screen.findByRole('alert')).toHaveTextContent(/run vbear init/);
});

it('preserves a repository draft across a conflicting write until the saved version has been reviewed', async () => {
  const path = '/work/Orchard';
  const skill = { name: 'edit-guide', source: 'repository', content: 'Original instructions', revision: 'first' };
  let saved = skill;
  const view = () => ({ path, primary: 'base', skills: [saved] });
  const client = {
    index: async () => ({ current: 'base', primary: 'base', releases: [], repositories: [{ path, mode: 'personal' }] }),
    read: async () => ({files:[]}),
    repositoryView: vi.fn(async () => view()),
    saveSkill: vi.fn(async (_path, _name, content, base) => {
      if (base === 'first') {
        saved = { ...skill, content: 'Someone else edited the guide.', revision: 'second' };
        throw Object.assign(new Error('The skill changed.'), { status: 409 });
      }
      saved = { ...skill, content, revision: 'third' };
      return view();
    }),
  };
  render(<Workspace client={client} />);
  await openRepository('Orchard');
  fireEvent.click(await screen.findByRole('button', { name: 'Edit guide' }));
  fireEvent.click(screen.getByRole('button', { name: 'Edit skill' }));
  const source = screen.getByRole('textbox', { name: 'Skill source' });
  fireEvent.change(source, { target: { value: 'My draft.' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save to Orchard' }));
  expect(await screen.findByText('Someone else edited the guide.')).toBeVisible();
  expect(source).toHaveValue('My draft.');
  expect(screen.getByRole('button', { name: 'Save to Orchard' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Continue with my draft' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save to Orchard' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(client.saveSkill.mock.calls).toEqual([[path, skill.name, 'My draft.', 'first'], [path, skill.name, 'My draft.', 'second']]);
});

it.each([true, false])('derives new versions explicitly from the selected primary when a later version changed or removed its file (present=%s)', async (present) => {
  const original = { name: 'Workshop', digest: 'first', version: '1.0' };
  const latest = { ...original, digest: 'second', version: '2.0' };
  const path = 'guides/review.md';
  const source = { path, content: 'The selected primary edition.' };
  const current = { path, content: 'The current library edition.' };
  const client = {
    index: async () => ({ primary: original.digest, releases: [latest, original], current: latest.digest }),
    read: async (digest) => digest === original.digest ? { ...original, files: [source] }
      : { ...latest, files: present ? [current] : [{ path: 'AGENTS.md', content: 'Different file.' }] },
    history: async () => ({ versions: [] }),
    selectPrimary: vi.fn(), publish: vi.fn(),
  };
  render(<Workspace client={client} />);
  await openFile(path);
  expect(await screen.findByText(source.content)).toBeVisible();
  expect(screen.queryByText(current.content)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Edit guide' }));
  fireEvent.click(screen.getByText(source.content));
  const paragraph = screen.getByRole('textbox', { name:'Paragraph' });
  fireEvent.change(paragraph, {target:{value:'Derived from the selected edition.'}});
  fireEvent.blur(paragraph);
  fireEvent.click(screen.getByRole('button', {name:'Review 1 edited file'}));
  const review = within(await screen.findByRole('region', { name: 'Review changes' }));
  expect(review.getByText(/Your latest version/)).toHaveTextContent('Workshop 2.0');
  expect(review.getByText(/all files from Workshop 1.0/)).toBeVisible();
  expect(review.getByText(/The selected primary edition\./)).toBeVisible();
  expect(review.getByText(/Derived from the selected edition\./)).toBeVisible();
  fireEvent.click(review.getByRole('button', {name:'Back to editing'}));
  await viewVersion('2.0');
  expect(await screen.findByText(present ? current.content : 'Different file.')).toBeVisible();
  expect(client.selectPrimary).not.toHaveBeenCalled();
  expect(client.publish).not.toHaveBeenCalled();
});

it('edits a discovered skill with its original provider name and revision', async () => {
  const path = '/work/Orchard';
  const name = 'Review Changes';
  const original = '---\nname: Review Changes\ndescription: Check the work.\n---\n# Review changes\nOriginal instructions.';
  const updated = original.replace('Original instructions.', 'Reopen the saved work.');
  const file = 'skills/old-directory/SKILL.md';
  let saved = { path:file, source:'repository', revision:'first', executable:false, content:original };
  const client = {
    index: async () => ({current:'base',primary:'base',releases:[],repositories:[{path,mode:'personal'}]}),
    read: async () => ({files:[]}),
    repositoryView: async () => ({path,primary:'base',skills:[],documents:[{path:file,source:saved.source,revision:saved.revision,executable:false}]}),
    readRepositoryFile: vi.fn(async () => saved),
    saveRepositoryFile: vi.fn(async (_path,_file,content) => { saved = {...saved,content,revision:'second'}; }),
  };
  render(<Workspace client={client} />);
  await openRepository('Orchard');
  await openFile(file);
  fireEvent.click(await screen.findByRole('button', {name:'Edit skill'}));
  expect(screen.getByLabelText('Skill name')).toHaveValue(name);
  fireEvent.click(screen.getByText('Original instructions.'));
  const paragraph = screen.getByRole('textbox', {name:'Paragraph'});
  fireEvent.change(paragraph, {target:{value:'Reopen the saved work.'}});
  fireEvent.blur(paragraph);
  fireEvent.click(screen.getByRole('button', {name:'Review edit · '+file}));
  const review = within(await screen.findByRole('dialog'));
  fireEvent.click(review.getByRole('button', {name:'Save to Orchard'}));
  await waitFor(() => expect(client.saveRepositoryFile).toHaveBeenCalledWith(path,file,updated,'first',false));
  expect(await screen.findByText('Reopen the saved work.')).toBeVisible();

});

it('opens first setup and reads the chosen release only after saving', async () => {
  const candidate = { name: 'Workshop guide', version: '2', digest: 'target' };
  let selected = false;
  const client = {
    index: async () => ({
      current: candidate.digest, releases: [candidate], primary: selected ? candidate.digest : '',
    }),
    read: vi.fn(async () => ({ ...candidate, files: [{ path: 'AGENTS.md', content: 'Read the shared instructions.' }] })),
    selectPrimary: vi.fn(async () => { selected = true; }),
  };
  render(<Workspace client={client} />);
  expect(screen.queryByRole('heading', { name: candidate.name })).toBeNull();
  fireEvent.click(await screen.findByRole('button', { name: 'Choose a release' }));
  expect(client.read).not.toHaveBeenCalled();
  await chooseRelease(candidate.digest);
  expect(await screen.findByText('Read the shared instructions.')).toBeVisible();
  expect(client.selectPrimary.mock.calls).toEqual([['', candidate.digest]]);
  expect(client.read).toHaveBeenCalledWith(candidate.digest);
});

it.each(['saved', 'concurrent primary', 'readback interrupted'])('finishes first publication with its exact receipt (%s)', async (mode) => {
  const newer = { name: 'Another release', version: '2.0.0', digest: 'another-digest' };
  let published = null;
  let primary = null;
  let interruptReadback = mode === 'readback interrupted';
  const client = {
    index: async () => {
      if (interruptReadback && published) {
        interruptReadback = false;
        throw new Error('Connection interrupted.');
      }
      return {
        primary: primary?.digest || '', current: published ? newer.digest : '',
        releases: published ? [newer, published] : [],
      };
    },
    read: async (digest) => ({ files: [{ path: 'AGENTS.md', content: 'Saved content for ' + digest }] }),
    publish: vi.fn(async (_base, data) => {
      published = { ...data, digest: 'published-digest' };
      primary = mode === 'concurrent primary' ? newer : published;
      return { digest: published.digest };
    }),
    selectPrimary: vi.fn(),
  };
  render(<Workspace client={client} />);
  fireEvent.click(await screen.findByRole('button', { name: 'skip setup' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Create a harness' }));
  const dialog = within(screen.getByRole('dialog'));
  fireEvent.change(dialog.getByLabelText('Harness name'), { target: { value: 'Initial baseline' } });
  fireEvent.change(dialog.getByLabelText('First instruction'), { target: { value: 'Check the saved result.' } });
  fireEvent.click(dialog.getByRole('button', { name: 'Publish and use as primary' }));
  if (mode === 'readback interrupted') {
    const feedback = await screen.findByRole('alert');
    expect(feedback).toHaveTextContent(/refresh/i);
    expect(screen.queryByRole('button', { name: 'Create a harness' })).toBeNull();
    fireEvent.click(within(feedback).getByRole('button', { name: 'Refresh' }));
  }
  const expectedDigest = mode === 'concurrent primary' ? newer.digest : 'published-digest';
  expect(await screen.findByText('Saved content for ' + expectedDigest)).toBeVisible();
  expect(client.publish).toHaveBeenCalledTimes(1);
  expect(client.selectPrimary).not.toHaveBeenCalled();
  if (mode === 'concurrent primary') {
    expect(screen.getByRole('alert')).toHaveTextContent(/published/);
    expect(screen.queryByRole('dialog')).toBeNull();
  }
});

it('keeps the first-time picker open when another session chooses a primary first', async () => {
  const mine = { name: 'Review guide', version: '1', digest: 'mine' };
  const other = { name: 'Testing guide', version: '2', digest: 'other' };
  let saved = null;
  const client = {
    index: async () => ({
      primary: saved?.digest || '',
      releases: [mine, other], current: mine.digest,
    }),
    read: async (digest) => ({ files: [{ path: 'AGENTS.md', content: 'Instructions for ' + digest }] }),
    selectPrimary: vi.fn(async (base) => {
      if (!base) {
        saved = other;
        throw Object.assign(new Error('Selection conflict.'), { status: 409 });
      }
      saved = mine;
    }),
  };
  render(<Workspace client={client} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Choose a release' }));
  await chooseRelease(mine.digest);
  expect(await screen.findByRole('alert')).toHaveTextContent(/primary changed/i);
  const picker = within(screen.getByRole('dialog'));
  expect(picker.getByRole('combobox')).toHaveValue(mine.digest);
  expect(screen.getByRole('dialog')).toHaveTextContent(other.name);
  fireEvent.click(picker.getByRole('button', { name: 'Replace current release' }));
  expect(await screen.findByText('Instructions for mine')).toBeVisible();
  expect(client.selectPrimary.mock.calls).toEqual([['', mine.digest], [other.digest, mine.digest]]);
});

it('reopens a bookmarked Library release and exact file read-only after the primary changes', async () => {
  const path = 'guides/release.md';
  history.replaceState(null, '', '/?view=library&release=first&file=' + encodeURIComponent(path));
  const client = {
    index: async () => ({current:'second',primary:'second',releases:[{digest:'first',version:'1'},{digest:'second',version:'2'}]}),
    read: vi.fn(async digest => ({name:'Guide',version:'1',files:[{path:'AGENTS.md',content:'First instructions.'},{path,content:'Exact file from '+digest}]})),
  };
  render(<Workspace client={client} />);
  expect(await screen.findByText('Exact file from first')).toBeVisible();
  expect(screen.getByText(/This earlier version is read-only/)).toBeVisible();
  expect(screen.queryByRole('button', {name:'Edit guide'})).toBeNull();
  expect(client.read).toHaveBeenCalledWith('first');
});

it.each([false, true])('publishes the edited version and only changes primary when selected (adopt=%s)', async (adopt) => {
  const original = {name:'Atlas',version:'1.0',digest:'first',files:[{path:'AGENTS.md',content:'Check the proposed change.'}]};
  let current = original;
  let primary = original;
  let finishSelection;
  const selection = new Promise((resolve) => { finishSelection = resolve; });
  const client = {
    index: async () => ({current:current.digest,primary:primary.digest,releases:current===original ? [original] : [current,original]}),
    read: vi.fn(async digest => digest === original.digest ? original : current),
    publish: vi.fn(async (_base,next) => { current={...next,digest:'saved-digest'}; return {digest:current.digest}; }),
    selectPrimary:vi.fn(async () => { await selection; primary=current; }),
  };
  render(<Workspace client={client} />);
  fireEvent.click(await screen.findByRole('button', {name:'Edit instructions'}));
  fireEvent.click(screen.getByText('Check the proposed change.'));
  const paragraph = screen.getByRole('textbox', {name:'Paragraph'});
  fireEvent.change(paragraph,{target:{value:'Read the saved result.'}});
  fireEvent.blur(paragraph);
  fireEvent.click(screen.getByRole('button', {name:'Review 1 edited file'}));
  const review = within(await screen.findByRole('region', { name: 'Review changes' }));
  const adoption = review.getByRole('checkbox',{name:'Use this version as my primary harness'});
  if (adoption.checked !== adopt) fireEvent.click(adoption);
  fireEvent.click(review.getByRole('button', {name:adopt ? 'Publish and use as primary' : 'Publish new release'}));
  await waitFor(() => expect(client.publish).toHaveBeenCalledTimes(1));
  expect(client.publish.mock.calls[0][0]).toBe(original.digest);
  expect(client.publish.mock.calls[0][1].files).toEqual([{path:'AGENTS.md',content:'Read the saved result.'}]);
  if (adopt) {
    await waitFor(() => expect(client.selectPrimary).toHaveBeenCalledTimes(1));
    expect(review.getByRole('button', { name: 'Publishing…' })).toBeDisabled();
    expect(new URL(location.href).searchParams.has('release')).toBe(false);
    finishSelection();
  }
  await waitFor(() => expect(client.read).toHaveBeenCalledWith('saved-digest'));
  expect(await screen.findByText('Read the saved result.')).toBeVisible();
  expect(client.selectPrimary.mock.calls).toEqual(adopt ? [['first','saved-digest']] : []);
  expect(primary.digest).toBe(adopt ? 'saved-digest' : original.digest);
  expect(original.files[0].content).toBe('Check the proposed change.');
});

it('colors a repository without letting its reads overlap, so the open file always loads', async () => {
  const path = '/work/Orchard';
  const documents = Array.from({ length: 6 }, (_, i) => ({ path: 'guides/part-' + i + '.md', source: 'repository', revision: 'r' + i, executable: false }));
  let reading = 0;
  let refused = 0;
  const client = {
    index: async () => ({ current: 'base', primary: 'base', releases: [], repositories: [{ path, mode: 'personal' }] }),
    read: async () => ({ files: [] }),
    repositoryView: async () => ({ path, primary: 'base', skills: [], documents }),
    // The app refuses a request for a checkout that another request has locked.
    readRepositoryFile: vi.fn(async (_path, name) => {
      if (reading) { refused++; throw new Error('workspace is locked by another vbear process'); }
      reading++;
      await new Promise((done) => setTimeout(done, 2));
      reading--;
      const found = documents.find((item) => item.path === name);
      return { ...found, content: '# ' + name + '\n\nRepair the bug and find its cause.' };
    }),
  };
  render(<Workspace client={client} />);
  await openRepository('Orchard');
  const pad = await screen.findByRole('button', { name: 'part 5' });
  fireEvent.click(pad);
  expect(await screen.findByText('Repair the bug and find its cause.')).toBeVisible();
  await waitFor(() => expect(pad.title).toBe('guides/part-5.md\nAbout fixing'));
  expect(refused).toBe(0);
});

function editions() {
  const original = { name: 'Workshop', digest: 'first', version: '1.0', files: [{ path: 'AGENTS.md', content: 'The first edition.' }] };
  const latest = { ...original, digest: 'second', version: '2.0', files: [{ path: 'AGENTS.md', content: 'The second edition.' }] };
  return {
    index: async () => ({ primary: 'first', current: 'second', releases: [latest, original] }),
    read: async (digest) => (digest === 'first' ? original : latest),
    history: async () => ({ versions: [] }),
    selectPrimary: vi.fn(),
    publish: vi.fn(),
  };
}
async function editParagraph(from, to) {
  fireEvent.click(await screen.findByRole('button', { name: 'Edit instructions' }));
  fireEvent.click(await screen.findByText(from));
  const paragraph = screen.getByRole('textbox', { name: 'Paragraph' });
  fireEvent.change(paragraph, { target: { value: to } });
  fireEvent.blur(paragraph);
}

it('reviews a draft beside its own files, even from another release', async () => {
  render(<Workspace client={editions()} />);
  await editParagraph('The first edition.', 'My edit.');
  await viewVersion('2');
  expect(await screen.findByText('The second edition.')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
  expect(await screen.findByRole('region', { name: 'Review changes' })).toBeVisible();
  expect(screen.getByRole('button', { name: 'Choose scope: Primary harness' })).toBeVisible();
  fireEvent.click(await screen.findByRole('button', { name: 'Agent instructions Edited' }));
  expect(await screen.findByText('My edit.')).toBeVisible();
  expect(screen.queryByRole('region', { name: 'Review changes' })).toBeNull();
});

it('stays on the review until a publish answers, and shows why it failed', async () => {
  window.history.replaceState(null, '', '/?view=release');
  let fail;
  const client = editions();
  client.publish = vi.fn(() => new Promise((_, reject) => { fail = reject; }));
  render(<Workspace client={client} />);
  await editParagraph('The second edition.', 'My edit.');
  fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
  const review = within(await screen.findByRole('region', { name: 'Review changes' }));
  fireEvent.click(review.getByRole('button', { name: /^Publish/ }));
  await waitFor(() => expect(client.publish).toHaveBeenCalled());
  expect(screen.getByRole('button', { name: 'Back to primary' })).toBeDisabled();
  fail(Object.assign(new Error('The library disk is full.'), { status: 400 }));
  expect(await review.findByRole('alert')).toHaveTextContent('The library disk is full.');
  expect(screen.getByRole('button', { name: 'Back to primary' })).toBeEnabled();
});

it('says what was saved in the header, not above the pads, and then clears it', async () => {
  const client = editions();
  client.publish = vi.fn(async () => ({ digest: 'second' }));
  client.selectPrimary = vi.fn(async () => { client.index = async () => ({ primary: 'second', current: 'second', releases: [] }); });
  render(<Workspace client={client} />);
  await editParagraph('The first edition.', 'My edit.');
  fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
  const review = within(await screen.findByRole('region', { name: 'Review changes' }));
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    fireEvent.click(review.getByRole('button', { name: /^Publish/ }));
    const said = await screen.findByText(/^Version .+ published as your primary harness\.$/);
    expect(screen.getByRole('banner')).toContainElement(said);
    await act(() => vi.advanceTimersByTimeAsync(8500));
    expect(screen.queryByText(/published as your primary harness/)).toBeNull();
  } finally {
    vi.useRealTimers();
  }
});
