import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ManagedRoleFields, WorkbenchFiles } from './WorkbenchFiles';
import {
  appendBlock,
  checklistSteps,
  createRoleDocument,
  fileInfo,
  frontmatter,
  structuredFields,
  validateNewPath,
  validateWorkbenchFile,
  writeScalar,
} from './lib/workbenchFiles';

const skill = {
  path: 'skills/prepare/SKILL.md',
  content:
    '---\r\nname: prepare\r\ndescription: "Old summary" # preserve\nmetadata: {owner: alpha}\r\n---\r\n# Prepare\r\n\r\nKeep the raw text.\r\n',
};
const resource = {
  path: 'skills/prepare/agents/openai.yaml',
  content: 'interface:\r\n  display_name: Prepare # keep\r\n  short_description: Ready\n',
};
const guide = {
  path: 'guides/check.md',
  content: '# Check\r\n\r\nBefore.\n\n- [x] First\r\n- [ ] Second\n\n## Handoff\n\nAfter.\n',
};
const config = { path: 'schema.json', content: '{ "one" : 1, "list": ["before", "keep"] }\r\n' };
function Fixture({ files = [skill, resource, guide, config], onEdit = () => {}, ...props }) {
  const [changes, setChanges] = useState(new Map());
  return (
    <WorkbenchFiles
      editable
      release={{ name: 'Harness', version: '1', files }}
      changes={changes}
      onChange={(p, s, base) => {
        onEdit(p, s, base);
        setChanges((old) => new Map(old).set(p, s));
      }}
      {...props}
    />
  );
}
function edit(kind) {
  fireEvent.click(screen.getByRole('button', { name: 'Edit ' + kind }));
}
function type(name, value) {
  fireEvent.change(screen.getByRole('textbox', { name, exact: true }), { target: { value } });
}
function modal() {
  return within(screen.getByRole('dialog'));
}
function mockDialog() {
  HTMLDialogElement.prototype.showModal = function () {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function () {
    this.removeAttribute('open');
  };
}

describe('workbench editing paths', () => {
  it('uses structured fields for a JSON context file', () => {
    const file = { path: 'context/package.json', content: '{ "team" : "Delivery" }\n' };
    const onEdit = vi.fn();
    render(<Fixture files={[file]} initialPath={file.path} onEdit={onEdit} />);
    edit('context');
    type('team', 'Build');
    expect(onEdit).toHaveBeenCalledWith(file.path, '{ "team" : "Build" }\n', file);
  });

  it('edits one skill metadata span, finds and edits its nested companion', () => {
    const onEdit = vi.fn();
    render(<Fixture initialPath={skill.path} onEdit={onEdit} />);
    edit('skill');
    type('Description', 'Updated summary');
    expect(onEdit).toHaveBeenLastCalledWith(
      skill.path,
      skill.content.replace('Old summary', 'Updated summary'),
      skill
    );
    fireEvent.click(screen.getAllByRole('button', { name: 'agents/openai.yaml' })[0]);
    edit('configuration');
    type('interface.display_name', 'Publish');
    expect(onEdit).toHaveBeenLastCalledWith(
      resource.path,
      resource.content.replace('Prepare', 'Publish'),
      resource
    );
  });
  it('searches loaded contents independently of titles, edits Markdown, and inserts a checklist step without disturbing surrounding prose', () => {
    const onEdit = vi.fn();
    render(<Fixture onEdit={onEdit} />);
    type('Find a file', 'Before.');
    fireEvent.click(screen.getByRole('button', { name: /Check guides\/check.md/ }));
    edit('checklist');
    type('Step 1', 'Earlier');
    fireEvent.click(screen.getByRole('button', { name: 'Add step' }));
    type('New step', 'Third');
    fireEvent.click(screen.getByRole('button', { name: 'Insert step' }));
    expect(onEdit).toHaveBeenLastCalledWith(
      guide.path,
      guide.content.replace('First', 'Earlier').replace('Second\n', 'Second\r\n- [ ] Third\n'),
      guide
    );
    fireEvent.click(screen.getByRole('button', { name: 'Add section' }));
    type('Section heading', 'Decision');
    fireEvent.click(screen.getByRole('button', { name: 'Insert section' }));
    expect(onEdit.mock.lastCall[1]).toContain('## Decision\r\n');
  });
  it('edits genuine table checklist cells, preserves Markdown escapes, and adds a gate in place', () => {
    const file = {
      path: 'tools/templates/feature/CHECKLIST.md',
      content:
        '# Feature checklist\r\n\r\n| Gate | Required proof |\r\n| --- | --- |\r\n| ci | Read \\| compare. |\r\n\r\nKeep the notes.\n',
    };
    const onEdit = vi.fn();
    render(<Fixture files={[file]} onEdit={onEdit} />);
    expect(screen.getByRole('table')).toBeVisible();
    edit('checklist');
    type('Required proof · row 1', 'Read | check.');
    expect(onEdit.mock.lastCall[1]).toBe(file.content.replace('compare.', 'check.'));
    fireEvent.click(screen.getByRole('button', { name: 'Add row' }));
    type('Gate · new row', 'review');
    type('Required proof · new row', 'Read both.');
    fireEvent.click(screen.getByRole('button', { name: 'Insert row' }));
    expect(onEdit.mock.lastCall[1]).toContain('| review | Read both. |\r\n\r\nKeep the notes.');
    fireEvent.click(screen.getByRole('button', { name: 'Remove table row 2' }));
    expect(onEdit.mock.lastCall[1]).toBe(file.content.replace('compare.', 'check.'));
  });
  it('moves and removes checklist steps without consuming surrounding prose', () => {
    const onEdit = vi.fn();
    render(<Fixture files={[guide]} onEdit={onEdit} />);
    edit('checklist');
    fireEvent.click(screen.getByRole('button', { name: 'Move step 2 up' }));
    expect(onEdit.mock.lastCall[1]).toBe(
      guide.content.replace('- [x] First\r\n- [ ] Second', '- [ ] Second\r\n- [x] First')
    );
    fireEvent.click(screen.getByRole('button', { name: 'Remove step 1' }));
    expect(onEdit.mock.lastCall[1]).toBe(guide.content.replace('- [x] First\r\n- [ ] Second', '- [x] First'));
  });
  it('edits and extends JSON without reserializing unmodified values', () => {
    const onEdit = vi.fn();
    render(<Fixture initialPath={config.path} onEdit={onEdit} />);
    edit('configuration');
    type('list[0]', 'after');
    expect(onEdit).toHaveBeenLastCalledWith(config.path, config.content.replace('before', 'after'), config);
    fireEvent.click(screen.getByRole('button', { name: 'Add field' }));
    type('New field name', 'owner');
    fireEvent.click(screen.getByRole('button', { name: 'Add field' }));
    expect(JSON.parse(onEdit.mock.lastCall[1])).toEqual({ one: 1, list: ['after', 'keep'], owner: '' });
  });
  it('creates a managed role from an empty scope and records edits against its new path', () => {
    mockDialog();
    const onEdit = vi.fn();
    render(<Fixture files={[]} onEdit={onEdit} />);
    fireEvent.click(screen.getAllByRole('button', { name: 'New file' })[0]);
    fireEvent.change(modal().getByRole('combobox', { name: 'Type' }), { target: { value: 'role' } });
    type('Name', 'Release reviewer');
    fireEvent.click(modal().getByRole('button', { name: 'Create file' }));
    const path = 'managed-subagents/release-reviewer/role.md';
    expect(onEdit).toHaveBeenCalledWith(path, createRoleDocument('Release reviewer'), undefined);
    for (const [k, v] of [
      ['Role name', 'Reviewer'],
      ['Purpose', 'Read the supplied evidence.'],
      ['When to delegate', 'After verification.'],
      ['Allowed actions', 'Read the receipt.'],
      ['Expected handoff', 'Written findings.'],
    ])
      type(k, v);
    const source = onEdit.mock.lastCall[1];
    expect(validateWorkbenchFile(path, source)).toBe('');
    expect(source).toContain('## Handoff\n\nWritten findings.');
  });
  it.each([
    ['instructions', 'instructions/build.md'],
    ['context', 'context/build.md'],
    ['guide', 'guides/build.md'],
    ['checklist', 'guides/build-checklist.md'],
    ['tool', 'tools/build.py'],
    ['hook', 'tools/templates/hooks/build'],
    ['config', 'config/build.json'],
    ['asset', 'assets/build.txt'],
    ['other', 'build.txt'],
  ])('creates %s in its own path', (kind, path) => {
    mockDialog();
    const onEdit = vi.fn();
    render(<Fixture files={[]} onEdit={onEdit} />);
    fireEvent.click(screen.getAllByRole('button', { name: 'New file' })[0]);
    fireEvent.change(modal().getByRole('combobox', { name: 'Type' }), { target: { value: kind } });
    type('Name', 'Build');
    fireEvent.click(modal().getByRole('button', { name: 'Create file' }));
    expect(onEdit.mock.lastCall[0]).toBe(path);
    expect(screen.getByRole('button', { name: 'Done editing' })).toBeVisible();
  });
  it('loads only the selected repository file, retains its revision, and protects inherited source', async () => {
    const loadFile = vi.fn(async (path) => ({
      ...[skill, resource].find((f) => f.path === path),
      revision: 'r1',
    }));
    const onEdit = vi.fn();
    render(
      <Fixture
        files={[
          { path: skill.path, source: 'primary', revision: 'r1' },
          { path: resource.path, source: 'repository', revision: 'r1' },
        ]}
        initialPath={skill.path}
        loadFile={loadFile}
        onEdit={onEdit}
        canEditFile={(p) => p === resource.path}
      />
    );
    await screen.findByRole('heading', { name: 'Prepare' });
    expect(loadFile).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: 'Edit skill' })).not.toBeInTheDocument();
    fireEvent.click(screen.getAllByRole('button', { name: 'agents/openai.yaml' })[0]);
    await screen.findByRole('button', { name: 'Edit configuration' });
    edit('configuration');
    type('interface.display_name', 'Edited');
    expect(onEdit.mock.lastCall[2]).toMatchObject({
      content: resource.content,
      revision: 'r1',
      source: 'repository',
    });
  });
  it('keeps executable source bytes while editing the interpreter and reports a recoverable load error', async () => {
    const path = 'tools/run';
    const file = { path, content: '#!/bin/sh\r\n# keep\n', executable: true, revision: 'r2' };
    const loadFile = vi.fn().mockRejectedValueOnce(new Error('Unavailable')).mockResolvedValue(file);
    const onEdit = vi.fn();
    render(
      <Fixture files={[{ path, executable: true, revision: 'r2' }]} loadFile={loadFile} onEdit={onEdit} />
    );
    await screen.findByText('Unavailable');
    fireEvent.click(screen.getByRole('button', { name: 'Retry file' }));
    await screen.findByRole('button', { name: 'Edit tool' });
    edit('tool');
    type('Interpreter', '/bin/bash');
    expect(onEdit).toHaveBeenLastCalledWith(path, '#!/bin/bash\r\n# keep\n', file);
  });
  it('supports a reusable role form with unknown sections and mixed line endings', () => {
    const content =
      '# Reviewer\r\n\r\nPurpose.\n\n## Assignment\r\n\r\nInspect.\r\n\r\n## Other\n\nKeep me.\n\n## Allowed actions\n\nRead.\n\n## Handoff\n\nVerdict.\n';
    const onChange = vi.fn();
    render(<ManagedRoleFields content={content} onChange={onChange} />);
    type('When to delegate', 'After checks.');
    expect(onChange).toHaveBeenLastCalledWith(content.replace('Inspect.', 'After checks.'));
  });
});

describe('portable file source ranges', () => {
  it('preserves YAML block comments and valid JSON text as fields change', () => {
    const content =
      '---\r\nname: sample\r\ndescription: | # editorial note\r\n  First\r\nother: true\r\n---\n# Skill\r\n';
    const header = frontmatter(content);
    const f = structuredFields(header.yaml).fields.find((f) => f.parts[0] === 'description');
    const changed = writeScalar(content, f, 'Next line', false, header.offset);
    expect(changed).toBe(
      content.replace('| # editorial note\r\n  First\r\n', '"Next line" # editorial note\r\n')
    );
    expect(validateWorkbenchFile('skills/sample/SKILL.md', changed)).toBe('');
  });
  it('retains source outside checklist item text and ignores fenced checkbox examples', () => {
    const text = '~~~md\n- [ ] Example\n~~~\n\n* [x] Actual\n  nested body\n';
    const list = checklistSteps(text);
    expect(list).toHaveLength(1);
    expect(text.slice(list[0][0].start, list[0][0].end)).toBe('Actual');
    expect(appendBlock('# A\r\n', '## B')).toBe('# A\r\n\r\n## B\r\n');
  });
  it('keeps established discovered skill names usable, and requires slugs for new or renamed identities', () => {
    const legacy = skill.content.replace('name: prepare', 'name: Release Notes');
    const revised = legacy.replace('Old summary', 'Updated');
    expect(validateWorkbenchFile(skill.path, revised, legacy)).toBe('');
    expect(validateWorkbenchFile(skill.path, revised)).toBeTruthy();
    expect(
      validateWorkbenchFile(skill.path, revised.replace('Release Notes', 'Other Name'), legacy)
    ).toBeTruthy();
  });
  it('recognizes canonical role heading order and keeps unknown subsections isolated', () => {
    const path = 'managed-subagents/verify/role.md';
    const good =
      '# Verify\r\n\r\nRead evidence.\n\n## Assignment  \n\nAfter tests.\n\n~~~md\n## Handoff\n~~~\n\n## Extra\n\nPreserve.\n\n## Allowed actions\n\nRead only.\n\n## Handoff\n\nFindings.\n';
    expect(validateWorkbenchFile(path, good)).toBe('');
    expect(validateWorkbenchFile(path, good.replaceAll('~~~', '    ~~~'))).toBe('');
    expect(validateWorkbenchFile(path, good.replace('Read only.', '## Notes\nRead only.'))).toContain(
      'Allowed actions'
    );
    expect(validateWorkbenchFile(path, good.replace('## Assignment  ', '## Handoff'))).toBeTruthy();
    expect(validateWorkbenchFile(path, 'Prologue\n' + good)).toBeTruthy();
  });
  it('rejects ambiguous paths and classifies provider metadata separately from roles', () => {
    const files = [{ path: 'Dir/file.txt' }];
    for (const path of [
      'dir/more.txt',
      'Dir/file.txt/sub',
      'DIR',
      'Dir/FILE.txt',
      'state/local',
      'x/../y',
      'bad/priv.key',
      'docs/NUL.txt',
    ])
      expect(validateNewPath(path, files)).toBeTruthy();
    expect(validateNewPath('Dir/more.txt', files)).toBe('');
    expect(fileInfo(resource).kind).toBe('config');
    expect(fileInfo({ path: 'tools/templates/hooks/pre-commit' }).kind).toBe('hook');
    expect(validateWorkbenchFile('schema.json', '{malformed')).toBeTruthy();
  });
});
