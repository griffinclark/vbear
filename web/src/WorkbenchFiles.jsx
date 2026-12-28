import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown, ArrowUp, ChevronLeft, File, Plus, Trash2 } from 'lucide-react';
import { isMap } from 'yaml';
import { Dialog } from './Dialog';
import { NotebookPage } from './NotebookPage';
import { FileTools, foundFiles, PadBoard, Pads, usePadFilters } from './Pads';
import { bestMatch, matchPad, newFileName, owningSkill, padList } from './lib/pads';
import { topicsFor } from './lib/topics';
import { editedBlock, normalizedText } from './lib/notebookText';
import {
  appendBlock,
  checklistSteps,
  createDocument,
  creationPath,
  fileInfo,
  fileKinds,
  frontmatter,
  markdownTables,
  replaceRange,
  roleFields,
  slugify,
  structuredFields,
  validateNewPath,
  validateWorkbenchFile,
  writeRoleField,
  writeScalar,
} from './lib/workbenchFiles';
import { oneColumn } from './lib/places';
import { isSkillSource } from './lib/skills';
import './workbench-files.css';

const emptyChanges = new Map();
const noFiles = [];
const labels = { Assignment: 'When to delegate', Handoff: 'Expected handoff' };

// `named` marks a label that comes from the file, which keeps its own case.
function TextField({ label, value, onChange, lines = 1, named = false, ...props }) {
  const shared = { value: normalizedText(value), onChange: (e) => onChange(e.target.value), ...props };
  return (
    <label className="wb-field">
      <span className={named ? 'name' : undefined}>{label}</span>
      {lines === 1 ? (
        <input {...shared} />
      ) : (
        // Where a browser cannot size the box to its text, this is a close guess.
        <textarea {...shared} rows={Math.min(16, Math.max(lines, Math.ceil(value.length / 64)))} />
      )}
    </label>
  );
}

export function ManagedRoleFields({ content, onChange, editable = true }) {
  const fields = useMemo(() => roleFields(content), [content]);
  return (
    <div className="wb-fields">
      {Object.entries(fields).map(([name, range]) => (
        <TextField
          key={name}
          label={labels[name] || name}
          value={range ? content.slice(range.start, range.end) : ''}
          lines={name === 'Role name' ? 1 : 3}
          readOnly={!editable}
          onChange={(value) => onChange(writeRoleField(content, fields, name, value))}
        />
      ))}
      <p className="wb-note">The host controls tool access. Claude Code gives these subagents Read, Glob, and Grep.</p>
    </div>
  );
}

// `places` offers several destinations, each with its own files, types and paths.
export function NewFile({ files: scopeFiles, onCreate, onClose, companion, places, initialPlace }) {
  const [placeId, setPlaceId] = useState(initialPlace);
  const place = places?.find((item) => item.id === placeId);
  const files = place ? place.files : scopeFiles;
  const kinds = place ? place.kinds : Object.keys(fileKinds);
  const pathFor = place ? place.path : creationPath;
  const [chosenKind, setKind] = useState(companion ? 'other' : kinds[0] === 'instructions' && place ? 'instructions' : 'skill');
  const kind = companion || kinds.includes(chosenKind) ? chosenKind : kinds[0];
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [customPath, setCustomPath] = useState(null);
  const [attempted, setAttempted] = useState(false);
  const slug = slugify(name);
  const path =
    customPath ?? (companion && slug ? companion + '/references/' + slug + '.md' : pathFor(kind, name));
  let problem = place ? place.issue(path) : validateNewPath(path, files);
  if (!name.trim()) problem = 'Enter a name.';
  else if (kind === 'skill' || kind === 'role') {
    if (!slug || slug.length > 64 || path !== pathFor(kind, name))
      problem = 'Use a name that produces a lowercase slug of up to 64 characters.';
    if (kind === 'skill' && !description.trim()) problem = 'Describe when this skill should be used.';
  }
  if (
    !problem &&
    kind === 'skill' &&
    files.some((file) => {
      if (file.kind !== 'skill' || typeof file.content !== 'string') return false;
      const header = frontmatter(file.content);
      return (
        header &&
        structuredFields(header.yaml).fields.some(
          (field) => field.parts.length === 1 && field.parts[0] === 'name' && field.value === slug
        )
      );
    })
  )
    problem = 'A skill already uses this name.';
  if (
    !problem &&
    !companion &&
    !place &&
    ['config', 'context', 'hook', 'instructions', 'tool', 'checklist', 'guide'].includes(kind)
  ) {
    const actual = fileInfo({ path, content: createDocument(kind, name, path) }).kind;
    if (actual !== kind && !(kind === 'guide' && actual === 'checklist'))
      problem = 'Choose a path for this type or change Type.';
  }
  if (companion && !path.startsWith(companion + '/')) problem = 'Keep supporting files inside this skill.';
  const nameInput = useRef(null);
  useEffect(() => nameInput.current.focus(), []);
  function submit(event) {
    event.preventDefault();
    setAttempted(true);
    if (problem) return;
    onCreate(path, createDocument(kind, name.trim(), path, description), placeId);
  }
  return (
    <Dialog title={companion ? 'Add supporting file' : 'New harness file'} onClose={onClose}>
      <form className="wb-create wb-fields" onSubmit={submit}>
        {places && (
          <label className="wb-field">
            <span>Add to</span>
            <select
              value={placeId}
              onChange={(e) => {
                setPlaceId(e.target.value);
                setCustomPath(null);
                setAttempted(false);
              }}
            >
              {places.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.title}
                </option>
              ))}
            </select>
          </label>
        )}
        {!companion && (
          <label className="wb-field">
            <span>Type</span>
            <select
              value={kind}
              onChange={(e) => {
                setKind(e.target.value);
                setCustomPath(null);
                setAttempted(false);
              }}
            >
              {kinds.map((id) => (
                <option key={id} value={id}>
                  {place && id === 'instructions' ? 'Rules' : fileKinds[id][0]}
                </option>
              ))}
            </select>
          </label>
        )}
        <TextField label="Name" value={name} onChange={setName} ref={nameInput} required maxLength={140} />
        {kind === 'skill' && (
          <TextField label="When to use" value={description} onChange={setDescription} lines={2} required />
        )}
        <TextField
          label="File path"
          value={path}
          onChange={setCustomPath}
          readOnly={kind === 'skill' || kind === 'role' || (Boolean(place) && kind === 'instructions')}
          spellCheck={false}
          required
        />
        {attempted && problem && (
          <p role="alert" className="wb-error">
            {problem}
          </p>
        )}
        <div className="form-actions">
          <button type="button" onClick={onClose}>
            Cancel
          </button>
          <button className="primary" type="submit">
            Create file
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function SkillFields({ file, onChange }) {
  const header = frontmatter(file.content);
  if (!header)
    return <p className="wb-error">The skill needs YAML frontmatter. Open Source to restore its fields.</p>;
  const parsed = structuredFields(header.yaml);
  if (parsed.error)
    return <p className="wb-error">Open Source to correct the skill metadata. {parsed.error}</p>;
  const fields = ['name', 'description'].map((key) => [
    key,
    parsed.fields.find((f) => f.parts.length === 1 && f.parts[0] === key),
  ]);
  return (
    <div className="wb-fields">
      {fields.map(([key, field]) => (
        <TextField
          key={key}
          label={key === 'name' ? 'Skill name' : 'When to use'}
          value={field ? String(field.value ?? '') : ''}
          lines={key === 'name' ? 1 : 2}
          onChange={(value) => {
            if (field) onChange(writeScalar(file.content, field, value, false, header.offset));
            else if (!parsed.root || (isMap(parsed.root) && !parsed.root.has(key))) {
              const eol = file.content.match(/\r\n?|\n/)?.[0] || '\n';
              onChange(
                file.content.slice(0, header.offset) +
                  key +
                  ': ' +
                  JSON.stringify(value) +
                  eol +
                  file.content.slice(header.offset)
              );
            }
          }}
          readOnly={!field && parsed.root && (!isMap(parsed.root) || parsed.root.has(key))}
        />
      ))}
    </div>
  );
}

/** The words that make an agent pick up a skill. */
function WhenToUse({ content }) {
  const header = frontmatter(content);
  const fields = header ? structuredFields(header.yaml).fields : [];
  const text = fields.find((field) => field.parts.length === 1 && field.parts[0] === 'description')?.value;
  if (typeof text !== 'string' || !text.trim()) return null;
  return (
    <div className="wb-when">
      <h3>When to use</h3>
      <p>{text}</p>
    </div>
  );
}

function ScalarField({ field, content, json, onChange }) {
  const [invalid, setInvalid] = useState(null);
  const label =
    field.parts
      .map((part, i) => (typeof part === 'number' ? '[' + part + ']' : (i ? '.' : '') + part))
      .join('') || 'Value';
  const shown = field.value === null ? 'null' : String(field.value);
  function write(value) {
    let next = value;
    if (typeof field.value !== 'string') {
      try {
        next = JSON.parse(value);
      } catch {
        setInvalid(value);
        return;
      }
      if (next !== null && !['boolean', 'number', 'string'].includes(typeof next)) {
        setInvalid(value);
        return;
      }
    }
    setInvalid(null);
    onChange(writeScalar(content, field, next, json));
  }
  return (
    <div>
      <TextField
        label={label}
        named
        value={invalid ?? shown}
        onChange={write}
        lines={shown.includes('\n') ? 3 : 1}
        aria-invalid={invalid !== null}
      />
      {invalid !== null && (
        <p className="wb-error" role="status">
          Enter a JSON scalar value, or use Source.
        </p>
      )}
    </div>
  );
}

function ConfigFields({ file, onChange }) {
  const json = /\.json$/i.test(file.path);
  const parsed = useMemo(() => structuredFields(file.content, json), [file.content, json]);
  const [limit, setLimit] = useState(50);
  const [adding, setAdding] = useState(false);
  const [key, setKey] = useState('');
  function add(event) {
    event.preventDefault();
    if (!key.trim() || parsed.root.has(key.trim())) return;
    const output = file.content;
    const token = JSON.stringify(key.trim()) + ': ""';
    if (parsed.root.flow) {
      const close = output.lastIndexOf('}', parsed.root.range[1] - 1);
      if (close < 0) return;
      const prefix = parsed.root.items.length ? ', ' : '';
      onChange(output.slice(0, close) + prefix + token + output.slice(close));
    } else onChange(appendBlock(output, token));
    setAdding(false);
    setKey('');
  }
  if (parsed.error)
    return (
      <p className="wb-error" role="status">
        Open Source to correct this file. {parsed.error}
      </p>
    );
  return (
    <div className="wb-fields">
      {parsed.fields.slice(0, limit).map((field) => (
        <ScalarField
          key={JSON.stringify(field.parts)}
          field={field}
          content={file.content}
          json={json}
          onChange={onChange}
        />
      ))}
      {parsed.fields.length > limit && (
        <button type="button" onClick={() => setLimit(limit + 50)}>
          Show more fields
        </button>
      )}
      {isMap(parsed.root) &&
        (adding ? (
          <form className="wb-inline" onSubmit={add}>
            <TextField label="New field name" value={key} onChange={setKey} autoFocus />
            <button disabled={!key.trim() || parsed.root.has(key.trim())}>Add field</button>
            <button type="button" onClick={() => setAdding(false)}>
              Cancel
            </button>
          </form>
        ) : (
          <button type="button" className="wb-add" onClick={() => setAdding(true)}>
            <Plus size={14} />
            Add field
          </button>
        ))}
      {!parsed.fields.length && !isMap(parsed.root) && (
        <p className="wb-note">Open Source to add the first value or change the document structure.</p>
      )}
    </div>
  );
}

function removeRow(content, start, end) {
  const following = content.slice(end).match(/^(?:\r\n?|\n)/)?.[0] || '';
  return content.slice(0, start) + content.slice(end + following.length);
}

function reorderRows(content, first, second) {
  return (
    content.slice(0, first.start) +
    content.slice(second.start, second.end) +
    content.slice(first.end, second.start) +
    content.slice(first.start, first.end) +
    content.slice(second.end)
  );
}

function TableFields({ table, content, onChange, index }) {
  const [limit, setLimit] = useState(15);
  const [adding, setAdding] = useState(false);
  const [values, setValues] = useState([]);
  const header = table.rows[0].cells.map(
    (cell, column) => content.slice(cell.start, cell.end).trim() || 'Column ' + (column + 1)
  );
  const eol = content.match(/\r\n?|\n/)?.[0] || '\n';
  const escapePipe = (value) => value.replace(/(?<!\\)\|/g, '\\|');
  return (
    <fieldset className="wb-table-fields">
      <legend className="name">{header.join(' / ') || 'Table ' + (index + 1)}</legend>
      {table.rows.slice(1, limit + 1).map((row, i) => (
        <div className="wb-table-row" key={i}>
          {row.cells.map((cell, c) => (
            <TextField
              key={c}
              label={(header[c] || 'Column ' + (c + 1)) + ' · row ' + (i + 1)}
              named
              value={content.slice(cell.start, cell.end).replace(/\\\|/g, '|')}
              onChange={(value) => onChange(replaceRange(content, cell, escapePipe(value)))}
            />
          ))}
          <button
            className="wb-row-action"
            type="button"
            aria-label={'Remove table row ' + (i + 1)}
            onClick={() => onChange(removeRow(content, row.start, row.end))}
          >
            <Trash2 size={13} />
          </button>
        </div>
      ))}
      {table.rows.length > limit + 1 && (
        <button type="button" onClick={() => setLimit(limit + 15)}>
          Show more rows
        </button>
      )}
      {adding ? (
        <form
          className="wb-fields"
          onSubmit={(event) => {
            event.preventDefault();
            if (!values.some((v) => v.trim())) return;
            onChange(
              content.slice(0, table.end) +
                eol +
                '| ' +
                values.map(escapePipe).join(' | ') +
                ' |' +
                content.slice(table.end)
            );
            setAdding(false);
          }}
        >
          {header.map((title, i) => (
            <TextField
              key={i}
              label={title + ' · new row'}
              named
              value={values[i]}
              autoFocus={!i}
              onChange={(value) => setValues((old) => old.map((v, c) => (c === i ? value : v)))}
            />
          ))}
          <div className="wb-inline">
            <button disabled={!values.some((v) => v.trim())}>Insert row</button>
            <button type="button" onClick={() => setAdding(false)}>
              Cancel
            </button>
          </div>
        </form>
      ) : (
        <button
          type="button"
          className="wb-add"
          onClick={() => {
            setValues(header.map(() => ''));
            setAdding(true);
          }}
        >
          <Plus size={14} />
          Add row
        </button>
      )}
    </fieldset>
  );
}

function StepEditor({ content, onChange, isChecklist }) {
  const groups = useMemo(() => checklistSteps(content, isChecklist), [content, isChecklist]);
  const tables = useMemo(() => markdownTables(content), [content]);
  const [adding, setAdding] = useState(null);
  const [next, setNext] = useState('');
  if (!groups.length && !isChecklist && !tables.length) return null;
  function append(event, index) {
    event.preventDefault();
    if (!next.trim()) return;
    const last = groups[index]?.at(-1);
    const eol = content.match(/\r\n?|\n/)?.[0] || '\n';
    if (last) {
      const prefix = last.marker
        .replace(/\[[xX]\]/, '[ ]')
        .replace(/\d+(?=[.)])/, (n) => String(Number(n) + 1));
      onChange(content.slice(0, last.itemEnd) + eol + prefix + next.trim() + content.slice(last.itemEnd));
    } else onChange(appendBlock(content, '- [ ] ' + next.trim()));
    setAdding(null);
    setNext('');
  }
  return (
    <div className="wb-steps">
      {tables.map((table, index) => (
        <TableFields key={index} table={table} index={index} content={content} onChange={onChange} />
      ))}
      {(groups.length ? groups : tables.length ? [] : [[]]).map((items, index) => (
        <fieldset key={index}>
          <legend>{groups.length > 1 ? 'Checklist ' + (index + 1) : 'Checklist steps'}</legend>
          {items.map((item, i) => {
            const rowFor = (step) => ({ start: step.lineStart, end: step.itemEnd });
            return (
              <div className="wb-step-row" key={i}>
                <TextField
                  label={'Step ' + (i + 1)}
                  value={content.slice(item.start, item.end)}
                  onChange={(value) => onChange(replaceRange(content, item, value))}
                />
                <div className="wb-row-actions">
                  <button
                    className="wb-row-action"
                    type="button"
                    aria-label={'Move step ' + (i + 1) + ' up'}
                    disabled={!i}
                    onClick={() => onChange(reorderRows(content, rowFor(items[i - 1]), rowFor(item)))}
                  >
                    <ArrowUp size={13} />
                  </button>
                  <button
                    className="wb-row-action"
                    type="button"
                    aria-label={'Move step ' + (i + 1) + ' down'}
                    disabled={i === items.length - 1}
                    onClick={() => onChange(reorderRows(content, rowFor(item), rowFor(items[i + 1])))}
                  >
                    <ArrowDown size={13} />
                  </button>
                  <button
                    className="wb-row-action"
                    type="button"
                    aria-label={'Remove step ' + (i + 1)}
                    onClick={() => onChange(removeRow(content, item.lineStart, item.itemEnd))}
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>
            );
          })}
          {adding === index ? (
            <form className="wb-inline" onSubmit={(e) => append(e, index)}>
              <TextField label="New step" value={next} onChange={setNext} autoFocus />
              <button disabled={!next.trim()}>Insert step</button>
              <button type="button" onClick={() => setAdding(null)}>
                Cancel
              </button>
            </form>
          ) : (
            <button
              type="button"
              className="wb-add"
              onClick={() => {
                setNext('');
                setAdding(index);
              }}
            >
              <Plus size={14} />
              Add step
            </button>
          )}
        </fieldset>
      ))}
    </div>
  );
}

function MarkdownFields({ file, files, onChange, onOpenFile }) {
  const [section, setSection] = useState(null);
  return (
    <>
      <NotebookPage
        file={file}
        files={files}
        editable
        lead={file.kind === 'skill' && <SkillFields file={file} onChange={onChange} />}
        onChange={onChange}
        onOpenFile={onOpenFile}
      />
      <StepEditor content={file.content} onChange={onChange} isChecklist={file.kind === 'checklist'} />
      {section === null ? (
        <button className="wb-add" onClick={() => setSection('')}>
          <Plus size={14} />
          Add section
        </button>
      ) : (
        <form
          className="wb-inline"
          onSubmit={(e) => {
            e.preventDefault();
            if (section.trim()) {
              onChange(appendBlock(file.content, '## ' + section.trim()));
              setSection(null);
            }
          }}
        >
          <TextField label="Section heading" value={section} onChange={setSection} autoFocus />
          <button disabled={!section.trim()}>Insert section</button>
          <button type="button" onClick={() => setSection(null)}>
            Cancel
          </button>
        </form>
      )}
    </>
  );
}

function SourceTool({ file, onChange }) {
  const interpreter = /^#!([^\r\n]*)(?:\r\n?|\n|$)/.exec(file.content);
  return (
    <>
      {interpreter && (
        <TextField
          label="Interpreter"
          value={interpreter[1]}
          onChange={(value) =>
            onChange(file.content.slice(0, 2) + value + file.content.slice(2 + interpreter[1].length))
          }
        />
      )}
      <NotebookPage file={file} raw editable onChange={onChange} />
    </>
  );
}

function FileBody({ file, files, mode, onChange, onOpenFile }) {
  if (mode === 'source')
    return (
      <NotebookPage
        file={file}
        files={files}
        editable={Boolean(onChange)}
        raw
        onChange={onChange}
        onOpenFile={onOpenFile}
      />
    );
  if (mode === 'edit' && onChange) {
    if (file.kind === 'role') return <ManagedRoleFields content={file.content} onChange={onChange} />;
    if (/\.(?:ya?ml|json)$/i.test(file.path)) return <ConfigFields file={file} onChange={onChange} />;
    if (file.kind === 'tool' || file.kind === 'hook') return <SourceTool file={file} onChange={onChange} />;
    if (/\.md$/i.test(file.path))
      return <MarkdownFields file={file} files={files} onChange={onChange} onOpenFile={onOpenFile} />;
    return (
      <TextField
        label="File contents"
        lines={14}
        spellCheck={false}
        value={file.content}
        onChange={(next) =>
          onChange(editedBlock(file.content, next, file.content.match(/\r\n?|\n/)?.[0] || '\n'))
        }
      />
    );
  }
  return (
    <NotebookPage
      file={file}
      files={files}
      editable={false}
      lead={file.kind === 'skill' && <WhenToUse content={file.content} />}
      onOpenFile={onOpenFile}
    />
  );
}

function useWorkbenchFiles(release, changes, loadFile, path, describe) {
  const [loaded, setLoaded] = useState(new Map());
  const [retry, setRetry] = useState(0);
  const [failure, setFailure] = useState(null);
  const loadRef = useRef(loadFile);
  loadRef.current = loadFile;
  const records = release?.files || [];
  const scope = release?.id || release?.digest || release?.name || '';
  const version = release?.version || '';
  const keyFor = (file) => JSON.stringify([scope, version, file.path, file.source, file.revision]);
  const base = records.find((f) => f.path === path);
  const loadKey = base && keyFor(base);
  const cached = loaded.get(loadKey);
  const needsLoad = base && typeof base.content !== 'string' && !cached && !changes.has(path);
  useEffect(() => {
    if (!needsLoad) return;
    let active = true;
    const loader = loadRef.current;
    setFailure(null);
    Promise.resolve()
      .then(() => {
        if (!loader) throw new Error('A file reader is unavailable.');
        return loader(path);
      })
      .then((value) => {
        if (!active) return;
        if (typeof value?.content !== 'string')
          throw new Error('The file reader did not return its contents.');
        setLoaded((previous) => new Map(previous).set(loadKey, value));
      })
      .catch((error) => {
        if (active) setFailure({ key: loadKey, message: error.message });
      });
    return () => {
      active = false;
    };
  }, [Boolean(needsLoad), loadKey, path, retry]);
  const entries = useMemo(() => {
    const files = new Map(
      records.map((item) => {
        const original = { ...item, ...loaded.get(keyFor(item)) };
        return [
          item.path,
          describe(changes.has(item.path) ? { ...original, content: changes.get(item.path) } : original),
        ];
      })
    );
    for (const [draftPath, content] of changes)
      if (!files.has(draftPath)) files.set(draftPath, describe({ path: draftPath, content }));
    // vbear keeps this file itself, and the page about the skill shows what it says.
    return [...files.values()].filter((file) => !isSkillSource(file.path));
  }, [records, changes, loaded, scope, version, describe]);
  return {
    entries,
    original: base ? { ...base, ...cached } : undefined,
    loading: Boolean(needsLoad),
    error: failure && failure.key === loadKey ? failure.message : '',
    retry: () => setRetry((n) => n + 1),
  };
}

/** Moves to the open file. In a short window the whole page scrolls, so its top can be far above. */
export function showReader(reader) {
  if (!reader) return;
  reader.focus({ preventScroll: true });
  reader.querySelector('.wb-page')?.scrollTo?.(0, 0);
  if (reader.getBoundingClientRect().top < 0) reader.scrollIntoView?.();
}

export function WorkbenchFiles({
  release,
  editable = false,
  canEditFile,
  changes = emptyChanges,
  onChange,
  initialPath,
  initialMode = 'page',
  onSelectFile,
  readOnlyNote,
  loadFile,
  // A page with its own pads shows only the reader. `linkFiles` are files
  // outside this release that its links can open.
  contents = true,
  onFind,
  onBack,
  onNew,
  onCreateFile = onSelectFile,
  describeFile = fileInfo,
  linkFiles,
  // Topics by path and the text to search, for a release that lists its files without text.
  about,
  // The changes under review, if any. Only their pads stay lit and the review
  // takes the reader's place. Opening a pad leaves the review.
  reviewing,
  onLeaveReview,
  busy = false,
  reach,
  actions,
  banner,
}) {
  const defaultPath = () =>
    initialPath ||
    (release?.files.some((f) => f.path === 'AGENTS.md') ? 'AGENTS.md' : release?.files[0]?.path) ||
    '';
  const [path, setPath] = useState(defaultPath);
  const [mode, setMode] = useState(initialMode);
  // A phone has room for the pads or for one file.
  const [showing, setShowing] = useState(Boolean(initialPath));
  const [create, setCreate] = useState(null);
  const filters = usePadFilters();
  const reader = useRef(null),
    finder = useRef(null);
  const draft = changes || emptyChanges;
  const { entries, original, loading, error, retry } = useWorkbenchFiles(
    release,
    draft,
    loadFile,
    path,
    describeFile
  );
  const records = release?.files || noFiles;
  const file = entries.find((f) => f.path === path);
  const permission = editable && (!original || !canEditFile || canEditFile(path));
  const ready = file && typeof file.content === 'string';
  const kind = file && fileKinds[file.kind][0];
  // Titles and colors come from the saved files, so an edit never moves a pad.
  const saved = useMemo(
    () => (contents ? records.filter((item) => !isSkillSource(item.path)).map(describeFile) : noFiles),
    [contents, records, describeFile]
  );
  const pads = useMemo(() => {
    const known = new Set(saved.map((item) => item.path));
    const added = contents ? [...draft].filter(([item]) => !known.has(item)) : [];
    return padList([
      ...saved,
      ...added.map(([item, content]) => ({ ...describeFile({ path: item, content }), sortTitle: newFileName(item) })),
    ]);
  }, [contents, saved, draft, describeFile]);
  const topics = useMemo(() => about?.topics || topicsFor(saved), [about, saved]);
  const matches = useMemo(() => {
    if (!filters.active) return null;
    const texts = new Map(entries.map((item) => [item.path, item.content]));
    const found = pads.map((pad) => [pad, matchPad(pad, filters, topics, (item) => texts.get(item.path) ?? about?.textOf(item))]);
    return new Map(found.filter(([, match]) => match));
  }, [pads, topics, about, entries, filters.query, filters.topic, filters.type]);
  const best = matches && filters.query.trim() ? bestMatch(pads, matches) : undefined;
  function padState(pad) {
    if (reviewing) {
      const own = reviewing.has(pad.file.path);
      const part = own ? undefined : pad.parts.find((item) => reviewing.has(item.path));
      return { lit: own || Boolean(part), skip: !own && !part, part };
    }
    const match = matches?.get(pad);
    return {
      lit: !matches || Boolean(match),
      skip: Boolean(matches) && !match,
      best: pad === best,
      part: match?.part,
    };
  }
  const owner = useMemo(() => {
    const pad = pads.find((item) => item.parts.some((part) => part.path === path));
    if (pad) return pad.file;
    // A page with its own pads still leads back from a supporting file.
    const folders = new Map(
      entries.filter((item) => item.kind === 'skill').map((item) => [item.path.slice(0, -'/SKILL.md'.length), item])
    );
    return file?.kind === 'skill' ? undefined : folders.get(owningSkill(path, folders));
  }, [pads, entries, path, file?.kind]);
  useEffect(() => {
    if (!path && entries.length)
      setPath(entries.find((item) => item.path === 'AGENTS.md')?.path || entries[0].path);
  }, [path, entries]);
  // Back and Forward change the address, and with it the open file.
  const address = useRef(initialPath || '');
  useEffect(() => {
    const next = initialPath || '';
    if (next === address.current) return;
    address.current = next;
    setShowing(Boolean(next));
    setCreate(null);
    const shown = next || defaultPath();
    if (shown !== path) {
      setPath(shown);
      setMode('page');
    }
  }, [initialPath, path]);
  const focusReader = () => requestAnimationFrame(() => showReader(reader.current));
  function open(next, nextMode = 'page', select = onSelectFile) {
    // The file that is open already is not a new place.
    const again = next === path && (showing || !oneColumn());
    setPath(next);
    setMode(nextMode);
    setShowing(true);
    if (reviewing) onLeaveReview?.();
    if (again) select?.(next, { replace: true });
    else select?.(next);
    focusReader();
  }
  const inReview = Boolean(reviewing);
  const wasInReview = useRef(inReview);
  useEffect(() => {
    if (wasInReview.current && !inReview)
      requestAnimationFrame(() => {
        reader.current?.focus({ preventScroll: true });
        // On a phone the pads may have the screen instead.
        if (document.activeElement !== reader.current) document.querySelector('.pad[aria-current]')?.focus();
      });
    wasInReview.current = inReview;
  }, [inReview]);
  // On a phone the pads are a place of their own. The file just left stays the current one.
  function showPads() {
    setShowing(false);
    if (!oneColumn() || !address.current) return;
    address.current = '';
    onSelectFile?.('');
  }
  function find() {
    if (onFind) return onFind();
    showPads();
    requestAnimationFrame(() => finder.current?.focus());
  }
  const latestFind = useRef(find);
  latestFind.current = inReview ? null : find;
  useEffect(() => {
    function keys(e) {
      if (document.querySelector('dialog[open]')) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        latestFind.current?.();
      }
    }
    window.addEventListener('keydown', keys);
    return () => window.removeEventListener('keydown', keys);
  }, []);
  function openFirst() {
    if (best) open((matches.get(best).part || best.file).path);
  }
  const change = permission && onChange ? (text) => onChange(path, text, original) : undefined;
  const note = typeof readOnlyNote === 'function' ? readOnlyNote(path) : readOnlyNote;
  const inherited =
    original?.source && ['primary', 'pinned'].includes(original.source) && canEditFile && !permission;
  const validation =
    ready && draft.has(path) ? validateWorkbenchFile(path, file.content, original?.content) : '';
  const runnable = ready && (file.kind === 'tool' || file.kind === 'hook') && file.executable;
  const newFile = create && (
    <NewFile
      files={entries}
      companion={create.companion}
      onClose={() => setCreate(null)}
      onCreate={(newPath, content) => {
        onChange?.(newPath, content, undefined);
        setCreate(null);
        open(newPath, 'edit', onCreateFile);
      }}
    />
  );
  const readerView = (
    <section
      ref={reader}
      className="wb-screen wb-reader"
      aria-label="File editor"
      tabIndex={-1}
      hidden={inReview}
    >
      <div className="wb-bar">
        <button
          type="button"
          className="wb-back"
          onClick={() => {
            if (onBack) return onBack();
            showPads();
            requestAnimationFrame(() => document.querySelector('.pad[aria-current]')?.focus());
          }}
        >
          <ChevronLeft size={16} />
          Back to files
        </button>
        {file && <code>{file.path}</code>}
        {ready && (
          <div className="wb-modes" role="group" aria-label="File view">
            <button type="button" aria-pressed={mode !== 'source'} onClick={() => setMode('page')}>
              Page
            </button>
            <button type="button" aria-pressed={mode === 'source'} onClick={() => setMode('source')}>
              Source
            </button>
          </div>
        )}
      </div>
      <div className="wb-page" tabIndex={-1}>
        {!file ? (
          <div className="wb-empty">
            <File size={23} />
            <h2>{path ? 'File unavailable' : 'No files yet'}</h2>
            <p>{path ? 'Choose another file.' : 'Create the first file in this scope.'}</p>
            {editable && (
              <button type="button" className="wb-key" onClick={() => (onNew ? onNew() : setCreate({}))}>
                <Plus size={16} />
                New file
              </button>
            )}
          </div>
        ) : error ? (
          <p role="alert" className="wb-error">
            {error} <button onClick={retry}>Retry file</button>
          </p>
        ) : loading ? (
          <p role="status">Opening file…</p>
        ) : (
          ready && (
            <>
              {owner && (
                <p className="wb-owner">
                  Part of{' '}
                  <button type="button" onClick={() => open(owner.path)}>
                    <span className="name">{owner.title}</span>
                  </button>
                </p>
              )}
              {(note || inherited) && (
                <p className="wb-note">
                  {note ||
                    (original.source === 'pinned'
                      ? 'Inherited from the pinned release.'
                      : 'Inherited from your primary harness.')}
                </p>
              )}
              {validation && (
                <p className="wb-error" role="status">
                  {validation}
                </p>
              )}
              {file.kind === 'skill' && banner?.(file.path)}
              <div className="wb-body">
                <FileBody
                  key={file.path}
                  file={file}
                  files={linkFiles ? [...entries, ...linkFiles] : entries}
                  mode={permission ? mode : mode === 'source' ? 'source' : 'page'}
                  onChange={change}
                  onOpenFile={(p) => open(p)}
                />
              </div>
              {file.kind === 'skill' && (
                <div className="wb-companions">
                  <h3>Supporting files</h3>
                  {entries
                    .filter((f) => f.path !== path && f.path.startsWith(path.slice(0, -'SKILL.md'.length)))
                    .map((f) => (
                      <button key={f.path} type="button" onClick={() => open(f.path)}>
                        <span className="name">{f.path.slice(path.lastIndexOf('/') + 1)}</span>
                        {draft.has(f.path) && <small>Edited</small>}
                      </button>
                    ))}
                  {permission && (
                    <button
                      type="button"
                      onClick={() => setCreate({ companion: path.slice(0, -'/SKILL.md'.length) })}
                    >
                      <Plus size={14} />
                      Add supporting file
                    </button>
                  )}
                </div>
              )}
            </>
          )
        )}
      </div>
      {ready && !loading && !error && (permission || reach || actions || runnable) && (
        <div className="wb-foot">
          {permission && mode !== 'source' && (
            <button
              type="button"
              className="wb-key"
              onClick={() => {
                setMode(mode === 'edit' ? 'page' : 'edit');
                // The next Tab goes to the first field, not past all of them.
                if (mode !== 'edit') reader.current.querySelector('.wb-page').focus({ preventScroll: true });
              }}
            >
              {mode === 'edit' ? 'Done editing' : 'Edit ' + kind.toLowerCase()}
            </button>
          )}
          {(reach || runnable) && (
            <span className="wb-reach">{[kind, runnable && 'Executable', reach].filter(Boolean).join(' · ')}</span>
          )}
          {actions}
        </div>
      )}
    </section>
  );
  if (!contents)
    return (
      <>
        {readerView}
        {newFile}
      </>
    );
  const count = matches?.size ?? 0;
  return (
    <div className={'wb-files' + (showing ? ' wb-files-open' : '')}>
      <FileTools
        label="Find a file"
        filters={filters}
        finder={finder}
        onFirst={openFirst}
        onNew={editable ? () => setCreate({}) : undefined}
        hidden={inReview}
        reading={showing}
      />
      <aside className="wb-side" aria-label="Harness contents">
        <h2 className="sr">Contents</h2>
        <button type="button" className="wb-skip" onClick={focusReader}>
          Skip to the open file
        </button>
        <PadBoard
          filters={filters}
          types={new Set(pads.map((pad) => pad.file.group))}
          status={foundFiles(count, matches && !count, about?.reading)}
          current={path}
          quiet={inReview}
        >
          <Pads
            pads={pads}
            about={topics}
            stateOf={padState}
            isChanged={(item) => draft.has(item)}
            isNew={(item) => !records.some((record) => record.path === item)}
            selected={inReview ? '' : path}
            disabled={busy}
            onSelect={(next) => open(next)}
          />
        </PadBoard>
      </aside>
      {readerView}
      {newFile}
    </div>
  );
}
