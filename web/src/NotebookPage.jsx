import { createContext, lazy, memo, Suspense, useContext, useId, useLayoutEffect, useRef, useState } from 'react';
import { Code2, Heading2, List, Pencil, Plus } from 'lucide-react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { fileLink, markdownText } from './lib/harness';
import { editedBlock, normalizedText } from './lib/notebookText';
import './notebook-editor.css';

// An offline tab or an expired asset URL must not unmount the workspace and
// its draft when someone opens Source. The plain field uses the same text rules.
const Source = lazy(() => import('./NotebookSource').catch(() => ({
  default: function PlainSource({ file, onChange }) {
    return <textarea className="notebook-plain-source" aria-label="File source" spellCheck={false}
      value={normalizedText(file.content)} onChange={(event) => onChange(editedBlock(file.content, event.target.value, '\n'))} />;
  },
})));
const Page = createContext(null);
const labels = { p: 'Paragraph', ul: 'List', ol: 'List', blockquote: 'Quote', pre: 'Code block' };
const blockTags = [...Object.keys(labels), 'h1', 'h2', 'h3', 'h4', 'h5', 'h6'];
const blockCommands = [
  { label: 'Heading', kind: 'Heading', icon: Heading2, text: '## ', caret: 3 },
  { label: 'Bullet list', kind: 'List', icon: List, text: '- ', caret: 2 },
  { label: 'Code block', kind: 'Code block', icon: Code2, text: '```\n\n```', caret: 4 },
];

// Only top-level blocks own an edit range. A paragraph inside a quote or list
// can have indentation and markers outside its text positions.
function markTopLevel() {
  return (tree) => {
    for (const node of tree.children) {
      if (blockTags.includes(node.tagName) && node.position) node.properties.notebookRoot = true;
    }
    const first = tree.children.find((node) => node.type === 'element');
    if (first?.tagName === 'h1') {
      first.properties.pageTitle = true;
    } else {
      tree.children.unshift({ type: 'element', tagName: 'notebook-title', properties: {}, children: [] });
    }
  };
}

const lineStart = (value, caret) => value.slice(0, caret).lastIndexOf('\n') + 1;
const inCode = (value, caret) => (value.slice(0, caret).match(/^ {0,3}(?:```|~~~)/gm)?.length ?? 0) % 2 === 1;

/** Where the line starts that holds only the slash someone just typed, or -1. */
function slashLine(value, caret) {
  const start = lineStart(value, caret);
  const alone = caret === start + 1 && value[start] === '/' && (value[caret] ?? '\n') === '\n';
  return alone && !inCode(value, start) ? start : -1;
}

function InlineInput({ session, update, close, returnFocus }) {
  const field = useRef(null);
  const menu = useRef(null);
  const nextCaret = useRef(null);
  const id = useId();
  const [hideCommands, setHideCommands] = useState(false);
  const [chosen, setChosen] = useState(0);
  const value = normalizedText(session.value);
  const [caret, setCaret] = useState(session.caret ?? value.length);
  const slash = slashLine(value, caret);
  // The markers of a heading are outside its field, so its own line stays a heading.
  const commands = slash >= (session.inner ? 1 : 0) && !hideCommands;

  useLayoutEffect(() => {
    const input = field.current;
    input.focus({ preventScroll: true });
    const caret = session.caret ?? value.length;
    input.setSelectionRange(caret, caret);
  }, []); // The same block keeps its caret as the parent draft changes.
  useLayoutEffect(() => {
    field.current.style.height = 'auto';
    field.current.style.height = field.current.scrollHeight + 'px';
    if (nextCaret.current !== null) {
      field.current.setSelectionRange(nextCaret.current, nextCaret.current);
      nextCaret.current = null;
    }
  }, [value]);
  useLayoutEffect(() => {
    if (commands) menu.current.scrollIntoView?.({ block: 'nearest' });
  }, [commands]);

  function selectCommand(command) {
    const before = value.slice(0, slash);
    const after = value.slice(slash + 1);
    // An empty line on both sides keeps the new block out of the text around it.
    const lead = !before || before.endsWith('\n\n') ? '' : '\n';
    const trail = !after || after.startsWith('\n\n') ? '' : '\n';
    nextCaret.current = before.length + lead.length + command.caret;
    update(before + lead + command.text + trail + after, (before + after).trim() ? session.label : command.kind);
    field.current.focus();
  }
  function commandKeys(event) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step) setChosen((chosen + step + blockCommands.length) % blockCommands.length);
    else if (event.key === 'Enter' && !event.nativeEvent.isComposing) selectCommand(blockCommands[chosen]);
    else return false;
    event.preventDefault();
    return true;
  }
  return <div className="notebook-inline" onBlur={(event) => {
    if (!event.currentTarget.contains(event.relatedTarget)) close();
  }} onKeyDown={(event) => {
    if (event.key === 'Escape') {
      event.preventDefault(); event.stopPropagation();
      if (commands) { setHideCommands(true); field.current.focus(); }
      else { close(); returnFocus(); }
    }
  }}>
    <textarea ref={field} rows={1} aria-label={session.label} className={'notebook-input' + (session.label === 'Heading' ? ' heading-input' : '')}
      placeholder={session.label === 'Paragraph' ? 'Write a paragraph, or type /' : session.label} value={value}
      aria-controls={commands ? id : undefined} aria-activedescendant={commands ? id + chosen : undefined}
      onChange={(event) => {
        setHideCommands(false);
        setChosen(0);
        setCaret(event.target.selectionStart);
        update(event.target.value);
      }}
      onSelect={(event) => setCaret(event.currentTarget.selectionStart)}
      onKeyDown={(event) => {
        if (commands && commandKeys(event)) return;
        if (event.key === 'Enter' && session.label === 'Paragraph' && !event.shiftKey && !event.altKey &&
            !event.ctrlKey && !event.metaKey && !event.nativeEvent.isComposing) {
          const { selectionStart, selectionEnd } = event.currentTarget;
          // In a list, a quote or code, the next line belongs to the same block.
          const line = value.slice(lineStart(value, selectionStart), selectionStart);
          if (/^\s*(?:[-*+]|\d+[.)]|>)(?:\s|$)/.test(line) || inCode(value, selectionStart)) return;
          event.preventDefault();
          nextCaret.current = selectionStart + 2;
          update(value.slice(0, selectionStart) + '\n\n' + value.slice(selectionEnd));
        }
      }} />
    {commands && <div className="notebook-insert" id={id} ref={menu} role="listbox" aria-label="Insert a block">
      {blockCommands.map((command, index) => <button type="button" key={command.label} id={id + index} role="option"
        aria-selected={index === chosen} tabIndex={-1} onMouseDown={(event) => event.preventDefault()}
        onPointerMove={() => setChosen(index)} onClick={() => selectCommand(command)}><command.icon size={15} aria-hidden="true" />{command.label}</button>)}
    </div>}
  </div>;
}

function PageBlock({ node, notebookRoot, pageTitle, children, ...props }) {
  const { editable, session, open, inputProps, lead } = useContext(Page);
  const tag = node.tagName;
  const Element = pageTitle ? 'h2' : tag === 'h1' || tag === 'h2' ? 'h3' : tag;
  const content = <Element {...props} className={pageTitle ? 'doc-title' : undefined}>{children}</Element>;
  if (!editable || !notebookRoot) return pageTitle ? <>{content}{lead}</> : content;

  const position = node.position.start.offset;
  const label = labels[tag] || 'Heading';
  function activate(event) {
    // For headings, leave the original ATX markers or Setext underline outside
    // the editable slice. Inline links/emphasis remain exactly as authored.
    const first = node.children[0]?.position;
    const last = node.children.at(-1)?.position;
    const heading = label === 'Heading' && first && last;
    let pointer;
    if (event.detail && event.currentTarget.classList.contains('notebook-block-content')) {
      const point = document.caretPositionFromPoint?.(event.clientX, event.clientY);
      if (point && event.currentTarget.contains(point.offsetNode)) {
        const range = document.createRange();
        range.selectNodeContents(event.currentTarget);
        range.setEnd(point.offsetNode, point.offset);
        pointer = { caret: range.toString().length, text: event.currentTarget.textContent };
      }
    }
    open(position, heading ? first.start.offset : position, heading ? last.end.offset : node.position.end.offset, label, pointer);
  }
  const block = <div className={'notebook-block block-' + tag + (pageTitle ? ' notebook-title-block' : '')} data-block-start={position}>
    {session?.position === position ? <InlineInput {...inputProps} /> : <>
      <button type="button" className="block-pencil" aria-label={'Edit ' + label.toLowerCase()} onClick={activate}>
        <Pencil size={14} aria-hidden="true" />
      </button>
      <div className="notebook-block-content" onClick={(event) => {
        if (event.target.closest('a') || window.getSelection()?.isCollapsed === false) return;
        activate(event);
      }}>{content}</div>
    </>}
  </div>;
  return pageTitle ? <>{block}{lead}</> : block;
}

function PageLink({ href, children }) {
  const { file, files, onOpenFile } = useContext(Page);
  const path = fileLink(file.path, href, files);
  if (path) return <a href={'#file=' + encodeURIComponent(path)} onClick={(event) => {
    event.preventDefault(); onOpenFile(path);
  }}>{children}</a>;
  return /^https?:\/\//i.test(href || '') ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span>;
}

const components = Object.fromEntries(blockTags.map((tag) => [tag, PageBlock]));
components.a = PageLink;
components.img = ({ alt }) => <span>{alt}</span>;
components['notebook-title'] = function FileTitle() {
  const { file, lead } = useContext(Page);
  return <><h2 className="doc-title">{file.title}</h2>{lead}</>;
};
const plugins = [markTopLevel];
const markdownPlugins = [remarkGfm];
const Rendered = memo(function Rendered({ body }) {
  return <Markdown skipHtml remarkPlugins={markdownPlugins} rehypePlugins={plugins} components={components}>{body}</Markdown>;
});

function bodyOf(source) {
  // The Markdown parser consumes a leading byte-order mark without counting
  // it in node offsets. Keep it with the protected prefix in the source.
  return markdownText(source.replace(/^\uFEFF/, ''));
}

// `lead` is shown right under the title.
function NotebookDocument({ file, files, editable, lead, onChange, onOpenFile }) {
  const [active, setActive] = useState(null);
  const article = useRef(null);
  const add = useRef(null);
  const source = file.content;
  const session = editable && active?.expected === source ? active : null;
  const renderedSource = session?.original ?? source;
  const body = bodyOf(renderedSource);
  const bodyStart = renderedSource.length - body.length;
  const eol = renderedSource.match(/\r\n?|\n/)?.[0] ?? '\n';
  function open(position, from, to, label, pointer) {
    // A click/assistive activation can reach a second block before the first
    // field's blur renders its changes. Map the still-visible range forward.
    const shift = session && bodyStart + position >= session.end ? source.length - renderedSource.length : 0;
    const start = bodyStart + from + shift;
    const end = bodyStart + to + shift;
    const value = source.slice(start, end);
    const caret = pointer?.text === normalizedText(value) ? pointer.caret : undefined;
    setActive({ position: position + shift, start, end, label, caret, inner: label === 'Heading', original: source, value, expected: source });
  }
  function append() {
    setActive({ position: 'append', start: source.length, end: source.length, label: 'Paragraph', original: source, value: '', expected: source });
  }
  function update(next, label = session.label) {
    const value = editedBlock(session.value, next, eol);
    const { original, start, end } = session;
    let gap = '';
    if (session.position === 'append' && original && value) {
      const last = normalizedText(original);
      gap = last.endsWith('\n\n') ? '' : last.endsWith('\n') ? eol : eol + eol;
    }
    const trailing = session.position === 'append' && value && /[\r\n]$/.test(original) && !/[\r\n]$/.test(value) ? eol : '';
    const expected = original.slice(0, start) + gap + value + trailing + original.slice(end);
    setActive({ ...session, label, value, expected });
    onChange(expected);
  }
  const inputProps = { session, update, close: () => setActive(null), returnFocus: () => {
    requestAnimationFrame(() => {
      const pencil = article.current?.querySelector('[data-block-start="' + session.position + '"] .block-pencil');
      (pencil ?? add.current)?.focus();
    });
  } };
  return <Page.Provider value={{ file, files, editable, lead, onOpenFile, session, open, inputProps }}>
    <article className="prose notebook-prose" ref={article}>
      <Rendered body={body} />
      {editable && (session?.position === 'append' ? <InlineInput {...inputProps} /> :
        <button type="button" ref={add} className="notebook-add" onClick={append}><Plus size={16} aria-hidden="true" />Add paragraph</button>)}
    </article>
  </Page.Provider>;
}

export function NotebookPage({ file, files, editable, raw, lead, onChange, onOpenFile }) {
  if (raw || !/\.md$/i.test(file.path)) {
    return <><h2 className="doc-title">{file.title}</h2>{editable ? <Suspense fallback={<p role="status">Opening source…</p>}>
      <Source key={file.path} file={file} onChange={onChange} />
    </Suspense> : <pre className="source">{file.content}</pre>}</>;
  }
  return <NotebookDocument key={file.path} file={file} files={files} editable={editable} lead={lead} onChange={onChange} onOpenFile={onOpenFile} />;
}
