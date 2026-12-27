import { useLayoutEffect, useRef } from 'react';
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
import { markdown } from '@codemirror/lang-markdown';
import { EditorState, Transaction } from '@codemirror/state';
import { drawSelection, EditorView, keymap, lineNumbers } from '@codemirror/view';
import { applyTextChanges, normalizedText } from './lib/notebookText';

export default function NotebookSource({ file, onChange }) {
  const host = useRef(null);
  const editor = useRef(null);
  const source = useRef(file.content);
  const notify = useRef(onChange);

  useLayoutEffect(() => { notify.current = onChange; }, [onChange]);
  useLayoutEffect(() => {
    const extensions = [
      EditorView.darkTheme.of(true), lineNumbers(), drawSelection(), history(), keymap.of([...defaultKeymap, ...historyKeymap]),
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({ 'aria-label': 'File source', 'aria-multiline': 'true', spellcheck: 'false' }),
      EditorView.updateListener.of((update) => {
        if (!update.docChanged || update.transactions.some((tx) => tx.isUserEvent('external'))) return;
        const changes = [];
        update.changes.iterChanges((from, to, _fromB, _toB, inserted) => {
          changes.push({ from, to, insert: inserted.toString() });
        });
        source.current = applyTextChanges(source.current, changes);
        notify.current(source.current);
      }),
    ];
    if (/\.md$/i.test(file.path)) extensions.push(markdown());
    const view = new EditorView({ parent: host.current, state: EditorState.create({ doc: normalizedText(source.current), extensions }) });
    editor.current = view;
    return () => { view.destroy(); editor.current = null; };
  }, [file.path]);

  useLayoutEffect(() => {
    if (source.current === file.content) return;
    source.current = file.content;
    const view = editor.current;
    view.dispatch({
      changes: { from: 0, to: view.state.doc.length, insert: normalizedText(file.content) },
      annotations: [Transaction.userEvent.of('external'), Transaction.addToHistory.of(false)],
    });
  }, [file.content]);

  return <div ref={host} className="notebook-source" />;
}
