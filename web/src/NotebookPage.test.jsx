import { useState } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { EditorView } from '@codemirror/view';
import { NotebookPage } from './NotebookPage';
import { applyTextChanges, editedBlock } from './lib/notebookText';

function Fixture({ source, onEdit, editable = true, onOpenFile = () => {}, path = 'SKILL.md', raw = false }) {
  const [content, setContent] = useState(source);
  return <NotebookPage file={{ path, title: 'Review', content }} files={[{ path, content: source }, { path: 'other.md' }]} raw={raw}
    editable={editable} onChange={(next) => { setContent(next); onEdit?.(next); }} onOpenFile={onOpenFile} />;
}

describe('Notebook page editing', () => {
  it('reopens a renamed Markdown heading as the single page title', () => {
    render(<Fixture source={'---\nname: review\n---\n\n# Reviewing code changes\n\nCheck the diff.\n'} />);
    expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('Reviewing code changes');
    expect(screen.getAllByRole('heading')).toHaveLength(1);
  });

  it('changes only the selected block while preserving frontmatter, links, source markers, comments, and mixed line endings', () => {
    const original = '\uFEFF---\r\nname: review\r\n---\r\n# Review\r\n\r\n## Edit *this* ##\r\n\r\nKeep [a reference][file].\n\n[file]: other.md\n\n<!-- leave alone -->\r\n\r\n```sh\r\nx=1\r\n```\r\n';
    const onEdit = vi.fn();
    const onOpenFile = vi.fn();
    render(<Fixture source={original} onEdit={onEdit} onOpenFile={onOpenFile} />);
    expect(screen.getByRole('heading', { level: 2, name: 'Review' })).toBeVisible();
    fireEvent.click(screen.getByRole('heading', { name: 'Edit this' }));
    const input = screen.getByRole('textbox', { name: 'Heading' });
    expect(input).toHaveValue('Edit *this*');
    fireEvent.change(input, { target: { value: 'Edit *here*' } });
    expect(onEdit).toHaveBeenLastCalledWith(original.replace('Edit *this*', 'Edit *here*'));
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.getByRole('heading', { name: 'Edit here' })).toBeVisible();
    fireEvent.click(screen.getByRole('link', { name: 'a reference' }));
    expect(onOpenFile).toHaveBeenCalledWith('other.md');
  });

  it('edits the sole page heading after frontmatter, then edits the following paragraph at its new offset', () => {
    const original = '---\r\nname: review\r\n---\r\n\r\n# Review\r\n\r\nCheck this.\r\n';
    const onEdit = vi.fn();
    render(<Fixture source={original} onEdit={onEdit} />);
    fireEvent.click(screen.getByRole('heading', { name: 'Review', level: 2 }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Heading' }), { target: { value: 'Review the harness' } });
    fireEvent.click(screen.getByText('Check this.'));
    const paragraph = screen.getByRole('textbox', { name: 'Paragraph' });
    expect(paragraph).toHaveValue('Check this.');
    fireEvent.change(paragraph, { target: { value: 'Read this.' } });
    fireEvent.blur(paragraph);
    expect(screen.getByRole('heading', { name: 'Review the harness', level: 2 })).toBeVisible();
    expect(onEdit).toHaveBeenLastCalledWith(original.replace('# Review', '# Review the harness').replace('Check this.', 'Read this.'));
  });

  it('keeps the existing final newline when appending a paragraph', () => {
    const onEdit = vi.fn();
    render(<Fixture source={'First.\r\n'} onEdit={onEdit} />);
    fireEvent.click(screen.getByRole('button', { name: 'Add paragraph' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Paragraph' }), { target: { value: 'Next.' } });
    expect(onEdit).toHaveBeenCalledWith('First.\r\n\r\nNext.\r\n');
  });

  it('keeps a single focused field while the paragraph is restructured or cleared', () => {
    const original = 'First.\r\n\r\nSecond.\r\n\r\nLast.\r\n';
    const onEdit = vi.fn();
    render(<Fixture source={original} onEdit={onEdit} />);
    fireEvent.click(screen.getByText('Second.'));
    const input = screen.getByRole('textbox', { name: 'Paragraph' });
    fireEvent.change(input, { target: { value: 'Splithere' } });
    input.setSelectionRange(5, 5);
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByRole('textbox', { name: 'Paragraph' })).toBe(input);
    expect(onEdit).toHaveBeenLastCalledWith(original.replace('Second.', 'Split\r\n\r\nhere'));
    fireEvent.change(input, { target: { value: '' } });
    fireEvent.blur(input);
    expect(onEdit).toHaveBeenLastCalledWith(original.replace('Second.', ''));
    expect(screen.getByText('Last.')).toBeVisible();
  });

  it('can add the first block, choose a heading with the keyboard, and leave an untouched empty page alone', () => {
    const onEdit = vi.fn();
    render(<Fixture source="" onEdit={onEdit} />);
    fireEvent.click(screen.getByRole('button', { name: 'Add paragraph' }));
    let input = screen.getByRole('textbox', { name: 'Paragraph' });
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(onEdit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Add paragraph' }));
    input = screen.getByRole('textbox', { name: 'Paragraph' });
    fireEvent.change(input, { target: { value: '/' } });
    expect(screen.getByRole('option', { name: 'Heading' })).toHaveAttribute('aria-selected', 'true');
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(input).toHaveFocus();
    expect(input).toHaveValue('## ');
    fireEvent.change(input, { target: { value: '## Acceptance' } });
    fireEvent.blur(input);
    expect(screen.getByRole('heading', { name: 'Acceptance' })).toBeVisible();
    expect(onEdit).toHaveBeenLastCalledWith('## Acceptance');
  });

  // Types over the marked character, the way a browser reports it.
  function type(input, text) {
    const caret = text.indexOf('|');
    fireEvent.change(input, { target: { value: text.replace('|', '') } });
    input.setSelectionRange(caret, caret);
    fireEvent.select(input);
  }
  const chosen = () => screen.queryAllByRole('option', { selected: true }).map((item) => item.textContent);

  it('opens the block menu on any empty line and leaves no slash behind', () => {
    const onEdit = vi.fn();
    render(<Fixture source={'First.\r\n\r\nLast.\r\n'} onEdit={onEdit} />);
    fireEvent.click(screen.getByText('First.'));
    const input = screen.getByRole('textbox', { name: 'Paragraph' });
    input.setSelectionRange(6, 6);
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(input).toHaveValue('First.\n\n');
    type(input, 'First.\n\n/|');
    expect(chosen()).toEqual(['Heading']);
    expect(input).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: 'Heading' }).id);
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(chosen()).toEqual(['Bullet list']);
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    expect(chosen()).toEqual(['Code block']);
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(input).toHaveValue('First.\n\n- ');
    expect(input.selectionStart).toBe('First.\n\n- '.length);
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onEdit).toHaveBeenLastCalledWith('First.\r\n\r\n- \r\n\r\nLast.\r\n');
  });

  it('puts the new block between the lines around it', () => {
    render(<Fixture source={'One.\nThree.'} />);
    fireEvent.click(screen.getByText(/One\./));
    const input = screen.getByRole('textbox', { name: 'Paragraph' });
    type(input, 'One.\n/|\nThree.');
    fireEvent.click(screen.getByRole('option', { name: 'Code block' }));
    expect(input).toHaveValue('One.\n\n```\n\n```\n\nThree.');
    expect(input.selectionStart).toBe('One.\n\n```\n'.length);
    // A slash inside the code is only a slash, and Enter adds one line to it.
    type(input, 'One.\n\n```\n/|\n```\n\nThree.');
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(fireEvent.keyDown(input, { key: 'Enter' })).toBe(true);
    // Outside the code, the menu is back.
    type(input, 'One.\n\n```\nls\n```\n\n/|');
    expect(chosen()).toEqual(['Heading']);
  });

  it.each([
    ['in the middle of a sentence', 'Read and/|or write.'],
    ['at the start of a line with text', '/|usr/bin'],
    ['before the slash', '|/'],
    ['on another line', 'One|.\n\n/'],
  ])('keeps the block menu closed %s', (_where, text) => {
    render(<Fixture source="Text." />);
    fireEvent.click(screen.getByText('Text.'));
    type(screen.getByRole('textbox', { name: 'Paragraph' }), text);
    expect(screen.queryByRole('listbox')).toBeNull();
  });

  it('keeps the slash when someone closes the menu, and opens it after a heading or in a list', () => {
    render(<Fixture source={'## Steps\n\n- One'} />);
    fireEvent.click(screen.getByRole('heading', { name: 'Steps' }));
    const heading = screen.getByRole('textbox', { name: 'Heading' });
    type(heading, '/|');
    expect(screen.queryByRole('listbox')).toBeNull();
    type(heading, 'Steps\n/|');
    expect(chosen()).toEqual(['Heading']);
    fireEvent.keyDown(heading, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(heading).toHaveValue('Steps\n/');
    type(heading, 'Steps|');
    fireEvent.click(screen.getByText('One'));
    type(screen.getByRole('textbox', { name: 'List' }), '- One\n/|');
    fireEvent.click(screen.getByRole('option', { name: 'Heading' }));
    expect(screen.getByRole('textbox', { name: 'List' })).toHaveValue('- One\n\n## ');
  });

  it('keeps a historical Markdown page readable and links usable without any edit controls', () => {
    render(<Fixture source={'See [another page](other.md).'} editable={false} />);
    expect(screen.getByRole('link', { name: 'another page' })).toBeVisible();
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('opens non-Markdown files in the source editor with an accessible text surface', async () => {
    const onEdit = vi.fn();
    render(<Fixture path="tools/check.sh" source={'# shell\r\nprintf ok\n'} onEdit={onEdit} />);
    const source = await screen.findByRole('textbox', { name: 'File source' });
    expect(source).toHaveAttribute('contenteditable', 'true');
    expect(source).toHaveTextContent('printf ok');
    const editor = EditorView.findFromDOM(source);
    act(() => editor.dispatch({ changes: { from: 15, to: 17, insert: 'done' } }));
    expect(onEdit).toHaveBeenCalledExactlyOnceWith('# shell\r\nprintf done\n');
  });

  it('keeps the draft editable when the source-editor chunk cannot load', async () => {
    vi.resetModules();
    vi.doMock('./NotebookSource', () => { throw new Error('Asset unreachable'); });
    try {
      const { NotebookPage: OfflinePage } = await import('./NotebookPage');
      const onChange = vi.fn();
      render(<OfflinePage file={{ path: 'guide.md', content: 'a\r\nb\n', title: 'Guide' }} raw editable onChange={onChange} />);
      const field = await screen.findByRole('textbox', { name: 'File source' });
      expect(field.tagName).toBe('TEXTAREA');
      fireEvent.change(field, { target: { value: 'a\nB\n' } });
      expect(onChange).toHaveBeenCalledWith('a\r\nB\n');
    } finally { vi.doUnmock('./NotebookSource'); }
  });
});

describe('source text boundaries', () => {
  it('maps normalized document coordinates back to exact mixed-ending bytes for multiple edits', () => {
    expect(applyTextChanges('a\r\nb\nc\rd\r\ne', [
      { from: 2, to: 3, insert: 'B' }, { from: 6, to: 7, insert: 'D' }, { from: 9, to: 9, insert: '!' },
    ])).toBe('a\r\nB\nc\rD\r\ne!');
    expect(editedBlock('a\r\nb\nc', 'a\nb\nC', '\n')).toBe('a\r\nb\nC');
  });
});
