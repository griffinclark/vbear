import { useState } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { WorkbenchFiles } from './WorkbenchFiles';

const skill = (name, words) => ({
  path: 'skills/' + name + '/SKILL.md',
  content: '---\nname: ' + name + '\ndescription: ' + words + '\n---\n# ' + name[0].toUpperCase() + name.slice(1) + '\n\n' + words + '\n',
});
const files = [
  { path: 'AGENTS.md', content: '# Rules\n\nStart here.\n' },
  skill('ship', 'Merge the branch and deploy the release.'),
  skill('bugfix', 'Repair the bug and find its cause.'),
  { path: 'skills/bugfix/references/cases.md', content: '# Cases\n\nA marmalade incident.\n' },
  { path: 'tools/deploy.sh', content: '#!/bin/sh\n# release\n', executable: true },
];

function Fixture({ first = new Map(), ...props }) {
  const [changes, setChanges] = useState(first);
  return (
    <WorkbenchFiles
      editable
      release={{ name: 'Harness', version: '1', files }}
      changes={changes}
      onChange={(path, text) => setChanges((old) => new Map(old).set(path, text))}
      {...props}
    />
  );
}
const pads = () => [...document.querySelectorAll('.pad')];
const names = () => pads().map((pad) => pad.querySelector('.pad-title').textContent);
const lit = () => pads().filter((pad) => !pad.classList.contains('pad-unlit')).map((pad) => pad.querySelector('.pad-title').textContent);
const reader = () => within(screen.getByRole('region', { name: 'File editor' }));
const find = (value) => fireEvent.change(screen.getByRole('textbox', { name: 'Find a file' }), { target: { value } });

it('lights matching pads and leaves every pad in its place', () => {
  render(<Fixture />);
  const all = ['Agent instructions', 'Bugfix', 'deploy.sh', 'Ship'];
  expect(names()).toEqual(all);
  expect(lit()).toEqual(all);
  fireEvent.click(screen.getByRole('button', { name: 'shipping' }));
  expect(lit()).toEqual(['deploy.sh', 'Ship']);
  expect(screen.getByRole('status')).toHaveTextContent('2 files');
  fireEvent.click(screen.getByRole('button', { name: 'Skills' }));
  expect(lit()).toEqual(['Ship']);
  expect(names()).toEqual(all);
  fireEvent.click(screen.getByRole('button', { name: 'fixing' }));
  expect(lit()).toEqual(['Bugfix']);
  fireEvent.click(screen.getByRole('button', { name: 'Show all' }));
  expect(lit()).toEqual(all);
  expect(screen.queryByRole('button', { name: 'Show all' })).toBeNull();
});

it('offers only file types that have files', () => {
  render(<Fixture />);
  const types = within(screen.getByRole('group', { name: 'Show file types' }));
  expect(types.getAllByRole('button').map((button) => button.textContent)).toEqual(['Instructions', 'Skills', 'Tools']);
});

it('opens the supporting file that holds the words, with a way back to its skill', () => {
  render(<Fixture />);
  find('marmalade');
  expect(lit()).toEqual(['Bugfix']);
  fireEvent.click(screen.getByRole('button', { name: 'Bugfix In cases.md' }));
  expect(reader().getByText('A marmalade incident.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Bugfix In cases.md' })).toHaveAttribute('aria-current', 'page');
  expect(screen.getByRole('textbox', { name: 'Find a file' })).toHaveValue('marmalade');
  fireEvent.click(reader().getByRole('button', { name: 'Bugfix' }));
  expect(reader().getByText('Repair the bug and find its cause.', { selector: '.wb-when p' })).toBeVisible();
});

it('opens the best match with Enter, marks it, and says when nothing matches', () => {
  const onSelectFile = vi.fn();
  render(<Fixture onSelectFile={onSelectFile} />);
  const box = screen.getByRole('textbox', { name: 'Find a file' });
  // deploy.sh comes first and mentions a release. Ship says it is for one.
  find('release');
  expect(lit()).toEqual(['deploy.sh', 'Ship']);
  expect([...document.querySelectorAll('.pad-best')].map((pad) => pad.textContent)).toEqual(['Ship']);
  fireEvent.keyDown(box, { key: 'Enter' });
  expect(onSelectFile).toHaveBeenLastCalledWith('skills/ship/SKILL.md');
  find('nothing like this');
  expect(screen.getByRole('status')).toHaveTextContent('No files match');
  fireEvent.keyDown(box, { key: 'Enter' });
  expect(onSelectFile).toHaveBeenCalledTimes(1);
  fireEvent.keyDown(box, { key: 'Escape' });
  expect(box).toHaveValue('');
  expect(lit()).toEqual(names());
});

it('starts editing from the keyboard at the top of the page, not past its fields', () => {
  render(<Fixture initialPath="skills/bugfix/SKILL.md" />);
  const button = reader().getByRole('button', { name: 'Edit skill' });
  button.focus();
  fireEvent.click(button);
  expect(document.activeElement).toHaveClass('wb-page');
  expect(document.activeElement).toContainElement(reader().getByRole('textbox', { name: 'When to use' }));
  const done = reader().getByRole('button', { name: 'Done editing' });
  done.focus();
  fireEvent.click(done);
  expect(reader().getByRole('button', { name: 'Edit skill' })).toHaveFocus();
});

it('marks edited and new files, and an edit neither moves nor recolors a pad', () => {
  const { rerender } = render(<Fixture key="saved" />);
  const color = () => pads()[1].getAttribute('style');
  const before = color();
  const added = 'skills/audit/SKILL.md';
  rerender(<Fixture key="draft" first={new Map([
    [files[2].path, files[2].content.replace('# Bugfix', '# Zebra')],
    [added, skill('audit', 'Check the work.').content],
  ])} />);
  expect(names()).toEqual(['Agent instructions', 'Audit', 'Bugfix', 'deploy.sh', 'Ship']);
  expect(screen.getByRole('button', { name: 'Audit New' })).toBeVisible();
  expect(screen.getByRole('button', { name: 'Bugfix Edited' })).toBeVisible();
  expect(pads()[2].getAttribute('style')).toBe(before);
});

it('keeps only the reviewed pads lit, and opening one leaves the review', async () => {
  const onLeaveReview = vi.fn();
  const changes = new Map([['skills/bugfix/references/cases.md', '# Cases\n\nNone.\n']]);
  render(<Fixture first={changes} reviewing={changes} onLeaveReview={onLeaveReview} />);
  expect(lit()).toEqual(['Bugfix']);
  expect(names()).toHaveLength(4);
  expect(screen.queryByRole('region', { name: 'File editor' })).toBeNull();
  expect(screen.queryByRole('textbox', { name: 'Find a file' })).toBeNull();
  expect(screen.getByRole('button', { name: 'Ship' })).toHaveAttribute('tabindex', '-1');
  // Only the supporting file was edited, so that is the file it opens.
  fireEvent.click(screen.getByRole('button', { name: 'Bugfix In cases.md' }));
  await waitFor(() => expect(onLeaveReview).toHaveBeenCalledTimes(1));
  expect(screen.getByText('skills/bugfix/references/cases.md', { selector: 'code' })).toBeInTheDocument();
});

it('keeps pads closed while a review is being published', () => {
  const changes = new Map([['AGENTS.md', '# Rules\n\nStart there.\n']]);
  render(<Fixture first={changes} reviewing={changes} busy />);
  for (const pad of pads()) expect(pad).toBeDisabled();
});
