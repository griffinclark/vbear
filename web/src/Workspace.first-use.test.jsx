import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { Workspace } from './Workspace';

const first = 'b'.repeat(64);
const release = {
  name: 'Atlas', version: '1.0.0', source: 'Created in vbear',
  files: [{ path: 'AGENTS.md', content: 'Check spelling.\n' }, { path: 'lifecycle.md', content: 'Read AGENTS.md.\n' }],
};

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});
async function option(name) {
  fireEvent.click(await screen.findByRole('button', { name: 'Workbench options' }));
  const menu = within(await screen.findByRole('dialog', { name: 'Workbench options' }));
  fireEvent.click(await menu.findByRole('button', { name }));
}

function openWorkspace({ populated = false } = {}) {
  let saved = populated ? release : null;
  const repos = [];
  const client = {
    index: vi.fn(async () => ({
      current: saved ? first : '', repositories: [...repos],
      releases: saved ? [{ digest: first, name: saved.name, version: saved.version, source: saved.source, file_count: saved.files.length, skill_count: 0 }] : [],
    })),
    read: vi.fn(async () => saved),
    publish: vi.fn(async (_base, next) => { saved = next; return { digest: first }; }),
    repo: vi.fn(async (action, path, digest) => { if (action === 'install') repos.push({ path, digest }); return { ok: true }; }),
  };
  render(<Workspace client={client} />);
  return client;
}

describe('first release and repository handoff', () => {
  it('creates a portable release from one instruction', async () => {
    const client = openWorkspace();
    fireEvent.click(await screen.findByRole('button', { name: 'Create a harness' }));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.change(dialog.getByLabelText('Harness name'), { target: { value: 'Atlas' } });
    const instruction = 'Check spelling.\n\n    Keep this example indented.  \n';
    fireEvent.change(dialog.getByLabelText('First instruction'), { target: { value: instruction } });
    fireEvent.click(dialog.getByRole('button', { name: 'Publish first release' }));
    await screen.findByText('Check spelling.');
    expect(client.publish).toHaveBeenCalledWith('', expect.objectContaining({
      name: 'Atlas', version: '1.0.0', files: [
        { path: 'AGENTS.md', content: instruction },
        { path: 'lifecycle.md', content: expect.stringContaining('AGENTS.md') },
      ],
    }));
    expect(await screen.findByText('Check spelling.')).toBeVisible();
  });

  it('returns from review to the unpublished paragraph and requires confirmation before discarding it', async () => {
    const client = openWorkspace({ populated: true });
    fireEvent.click(await screen.findByRole('button', { name: 'Edit instructions' }));
    fireEvent.click(screen.getByText('Check spelling.'));
    fireEvent.change(screen.getByRole('textbox', { name: 'Paragraph' }), { target: { value: 'Preserve my changes.' } });
    fireEvent.blur(screen.getByRole('textbox', { name: 'Paragraph' }));
    const review = () => fireEvent.click(screen.getByRole('button', { name: 'Review 1 edited file' }));
    review();
    let page = within(await screen.findByRole('region', { name: 'Review changes' }));
    expect(page.getByText('AGENTS.md', { exact: true })).toBeVisible();
    expect(screen.queryByRole('region', { name: 'File editor' })).toBeNull();
    fireEvent.click(page.getByRole('button', { name: 'Back to editing' }));
    expect(screen.getByText('Preserve my changes.')).toBeVisible();
    review();
    page = within(await screen.findByRole('region', { name: 'Review changes' }));
    fireEvent.click(page.getByRole('button', { name: /Discard draft/ }));
    expect(page.getByRole('heading', { name: 'Discard draft?' })).toBeVisible();
    fireEvent.click(page.getByRole('button', { name: 'Discard draft', exact: true }));
    expect(await screen.findByText('Check spelling.')).toBeVisible();
    expect(screen.queryByText('Preserve my changes.')).toBeNull();
    fireEvent.click(screen.getByText('Check spelling.'));
    fireEvent.change(screen.getByRole('textbox', { name: 'Paragraph' }), { target: { value: 'A separate draft.' } });
    expect(screen.queryByRole('region', { name: 'Review changes' })).toBeNull();
    expect(client.publish).not.toHaveBeenCalled();
  });

  it('installs the release selected in the local library', async () => {
    const client = openWorkspace({ populated: true });
    await screen.findByText('Check spelling.');
    await option('Use in my repository');
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.change(dialog.getByLabelText('Repository path'), { target: { value: '/work/atlas' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Install release' }));
    await screen.findByText('/work/atlas');
    expect(client.repo).toHaveBeenCalledWith('install', '/work/atlas', first);
  });
});
