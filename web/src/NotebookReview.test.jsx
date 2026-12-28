import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import { NotebookReview } from './NotebookReview';

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
});

function example(extra) {
  const file = 'skills/build/SKILL.md';
  return {
    release: { name: 'Build team', version: '2026.11.27.9', files: [
      { path: file, content: '---\nname: build\n---\n\n# Instructions\nRead the change.\n' },
      { path: 'tool.js', content: 'one\n' },
    ] },
    changes: new Map([[file, '---\nname: build\n---\n\n# Instructions\nRead the caller.\n']]),
    primaryVersion: '2.1', onClose: vi.fn(), onPublish: vi.fn(),
    onDiscard: vi.fn(), onReconcile: vi.fn(), onResolve: vi.fn(), ...extra,
  };
}

it('reviews changed files against the published text and accepts a freeform version', async () => {
  const props = example();
  render(<NotebookReview {...props} />);
  expect(screen.getByRole('region', { name: 'Review changes' })).toBeVisible();
  expect(screen.getByText(/Your primary stays on 2.1/)).toBeVisible();
  expect(screen.getByText('skills/build/SKILL.md')).toBeVisible();
  expect(screen.queryByText('tool.js')).toBeNull();
  expect(screen.getByText('Read the change.')).toBeVisible();
  expect(screen.getByText('Read the caller.')).toBeVisible();
  const version = screen.getByLabelText('New version');
  expect(version).toHaveValue('2026.11.27.10');
  fireEvent.change(version, { target: { value: 'release-candidate' } });
  fireEvent.click(screen.getByRole('button', { name: 'Publish new release' }));
  await waitFor(() => expect(props.onPublish).toHaveBeenCalledWith('release-candidate'));
});

it('keeps edits available after a rejected version and prevents duplicate in-flight submission', async () => {
  let finish;
  const props = example({ onPublish: vi.fn()
    .mockRejectedValueOnce(new Error('This version already exists.'))
    .mockImplementation(() => new Promise((resolve) => { finish = resolve; })) });
  render(<NotebookReview {...props} />);
  fireEvent.click(screen.getByRole('button', { name: 'Publish new release' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('already exists');
  expect(screen.getByText('Read the caller.')).toBeVisible();
  fireEvent.change(screen.getByLabelText('New version'), { target: { value: '2.5' } });
  fireEvent.click(screen.getByRole('button', { name: 'Publish new release' }));
  expect(screen.getByRole('button', { name: 'Publishing…' })).toBeDisabled();
  fireEvent.submit(screen.getByLabelText('New version').closest('form'));
  expect(props.onPublish).toHaveBeenCalledTimes(2);
  finish();
  await screen.findByRole('button', { name: 'Publish new release' });
});

it('requires explicit discard and lets the author return to their draft', () => {
  const props = example();
  render(<NotebookReview {...props} />);
  fireEvent.click(screen.getByRole('button', { name: 'Discard draft…' }));
  expect(screen.getByRole('button', { name: 'Keep draft' })).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Keep draft' }));
  fireEvent.click(screen.getByRole('button', { name: 'Back to editing' }));
  expect(props.onClose).toHaveBeenCalledOnce();
  expect(props.onDiscard).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Discard draft…' }));
  fireEvent.click(screen.getByRole('button', { name: 'Discard draft' }));
  expect(props.onDiscard).toHaveBeenCalledOnce();
});

it('compares a conflict with the latest library text and protects files deleted upstream', async () => {
  const path = 'skills/build/SKILL.md';
  const props = example({ stale: true });
  props.changes.set('tool.js', 'two\n');
  const { rerender } = render(<NotebookReview {...props} />);
  expect(screen.getByRole('button', { name: 'Publish new release' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Check latest release' }));
  await waitFor(() => expect(props.onReconcile).toHaveBeenCalledOnce());
  rerender(<NotebookReview {...props} conflicts={[{ path, latest: 'Published by another author.\n' }, { path: 'tool.js', latest: null }]} />);
  expect(screen.getByText('Published by another author.')).toBeVisible();
  expect(screen.getByText('The latest release removed this file.')).toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Keep my draft' }));
  await waitFor(() => expect(props.onResolve).toHaveBeenCalledWith(path, true));
  const deleted = screen.getByText('tool.js').closest('.review-file');
  expect(within(deleted).queryByRole('button', { name: 'Keep my draft' })).toBeNull();
  fireEvent.click(within(deleted).getByRole('button', { name: 'Use latest' }));
  await waitFor(() => expect(props.onResolve).toHaveBeenCalledWith('tool.js', false));
});

it('locates a one-line change beyond a large unchanged prefix and shows a changed line ending', () => {
  const prefix = 'unchanged instruction\n'.repeat(60000);
  const props = example({
    release: { name: 'Guide', version: '1', files: [{ path: 'guide.md', content: prefix + 'last\r\n' }] },
    changes: new Map([['guide.md', prefix + 'last\n']]),
  });
  render(<NotebookReview {...props} />);
  expect(screen.getByText('Line 60001')).toBeVisible();
  expect(screen.getByText('last␍')).toBeVisible();
  expect(screen.getByText('last')).toBeVisible();
  expect(screen.queryByText('unchanged instruction')).toBeNull();
});

it('leaves with Escape from anywhere, one step at a time, and never while publishing', async () => {
  let finish;
  const props = example({ onPublish: vi.fn(() => new Promise((resolve) => { finish = resolve; })) });
  render(<NotebookReview {...props} />);
  const escape = () => fireEvent.keyDown(document.body, { key: 'Escape' });
  fireEvent.click(screen.getByRole('button', { name: 'Discard draft…' }));
  escape();
  expect(screen.getByRole('heading', { name: 'Review changes' })).toBeVisible();
  expect(props.onClose).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Publish new release' }));
  escape();
  expect(props.onClose).not.toHaveBeenCalled();
  finish();
  await screen.findByRole('button', { name: 'Publish new release' });
  escape();
  expect(props.onClose).toHaveBeenCalledTimes(1);
});
