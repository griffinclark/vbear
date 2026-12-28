import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlignLeft,
  ArrowDown,
  ArrowUp,
  BookOpen,
  Bot,
  Box,
  Braces,
  ChevronDown,
  ChevronRight,
  Code2,
  File,
  Files,
  Folder,
  Layers,
  Pencil,
  Plus,
  ScrollText,
  Search,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import { isMap } from 'yaml';
import { Dialog } from './Dialog';
import { NotebookPage } from './NotebookPage';
import { editedBlock, normalizedText } from './lib/notebookText';
import {
  appendBlock,
  checklistSteps,
  createDocument,
  creationPath,
  fileInfo,
  fileKinds,
  frontmatter,
  groupOrder,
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
import { isSkillSource } from './lib/skills';
import './workbench-files.css';

const icons = {
  Instructions: ScrollText,
  Context: Layers,
  Skills: Box,
  Guides: BookOpen,
  Tools: Terminal,
  'Managed subagents': Bot,
  Configuration: Braces,
  'Other files': Files,
};
const emptyChanges = new Map();
const labels = { Assignment: 'When to delegate', Handoff: 'Expected handoff' };

function TextField({ label, value, onChange, lines = 1, ...props }) {
  const shared = { value: normalizedText(value), onChange: (e) => onChange(e.target.value), ...props };
  return (
    <label className="wb-field">
      <span>{label}</span>
      {lines === 1 ? <input {...shared} /> : <textarea {...shared} rows={lines} />}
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
        <TextField label="Name" value={name} onChange={setName} autoFocus required maxLength={140} />
        {kind === 'skill' && (
          <TextField label="Description" value={description} onChange={setDescription} lines={2} required />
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
          label={key === 'name' ? 'Skill name' : 'Description'}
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
      <legend>{header.join(' / ') || 'Table ' + (index + 1)}</legend>
      {table.rows.slice(1, limit + 1).map((row, i) => (
        <div className="wb-table-row" key={i}>
          {row.cells.map((cell, c) => (
            <TextField
              key={c}
              label={(header[c] || 'Column ' + (c + 1)) + ' · row ' + (i + 1)}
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
      {file.kind === 'skill' && <SkillFields file={file} onChange={onChange} />}
      <NotebookPage file={file} files={files} editable onChange={onChange} onOpenFile={onOpenFile} />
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
  return <NotebookPage file={file} files={files} editable={false} onOpenFile={onOpenFile} />;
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

function LeafTitle({ children, replacedBy, origin }) {
  if (!replacedBy)
    return (
      <span>
        {children}
        {origin && <small className="skill-host">From {origin}</small>}
      </span>
    );
  return (
    <span>
      <s>{children}</s>
      <small>Replaced by {replacedBy}</small>
    </span>
  );
}

// `flat` lists files without type headings, for a source that has only a few.
export function FileSelector({
  flat = false,
  entries,
  selected,
  onSelect,
  changes,
  query,
  openGroups,
  toggleGroup,
  openPackages,
  togglePackage,
  editable,
  onNew,
}) {
  const { packages, groups } = useMemo(() => {
    const packages = new Map(
      entries.filter((f) => f.kind === 'skill').map((f) => [f.path.slice(0, -'/SKILL.md'.length), []])
    );
    const groups = new Map(groupOrder.map((g) => [g, []]));
    for (const f of entries) {
      let parent = f.path;
      do {
        const at = parent.lastIndexOf('/');
        if (at < 0) {
          parent = '';
          break;
        }
        parent = parent.slice(0, at);
      } while (!packages.has(parent));
      if (parent && f.kind !== 'skill') packages.get(parent).push(f);
      else groups.get(f.group).push(f);
    }
    for (const list of [...groups.values(), ...packages.values()])
      list.sort((a, b) => a.title.localeCompare(b.title) || a.path.localeCompare(b.path));
    return { packages, groups };
  }, [entries]);
  function leaf(file) {
    return (
      <button
        type="button"
        key={file.path}
        className={'wb-leaf' + (file.path === selected ? ' selected' : '')}
        aria-current={file.path === selected ? 'page' : undefined}
        title={file.path}
        onClick={() => onSelect(file.path)}
      >
        <LeafTitle replacedBy={file.replaced_by} origin={file.origin}>
          {file.title}
        </LeafTitle>
        {changes.has(file.path) && <span className="wb-dot" aria-label="Unpublished change" />}
      </button>
    );
  }
  function items(files) {
    return (
      <ul className="wb-items">
        {files.map((file) => {
          if (file.kind !== 'skill') return <li key={file.path}>{leaf(file)}</li>;
          const root = file.path.slice(0, -'/SKILL.md'.length);
          const children = packages.get(root),
            show = openPackages.has(root);
          return (
            <li key={file.path}>
              <div className="wb-package">
                {leaf(file)}
                {children.length > 0 && (
                  <button
                    type="button"
                    className="wb-disclosure"
                    aria-label={'Supporting files for ' + file.title}
                    aria-expanded={show}
                    onClick={() => togglePackage(root)}
                  >
                    {show ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                  </button>
                )}
              </div>
              {show && children.length > 0 && (
                <ul className="wb-children">
                  {children.map((f) => (
                    <li key={f.path}>
                      <button
                        type="button"
                        className="wb-leaf"
                        aria-current={f.path === selected ? 'page' : undefined}
                        title={f.path}
                        onClick={() => onSelect(f.path)}
                      >
                        <LeafTitle replacedBy={f.replaced_by}>{f.path.slice(root.length + 1)}</LeafTitle>
                        {changes.has(f.path) && (
                          <span className="wb-dot" aria-label="Unpublished change" />
                        )}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          );
        })}
      </ul>
    );
  }
  if (query.trim()) {
    const term = query.trim().toLowerCase();
    const filtered = entries.filter((file) =>
      [file.path, file.title, file.content].some((text) => text?.toLowerCase().includes(term))
    );
    return (
      <div className="wb-results">
        {filtered.length ? (
          filtered.map((f) => (
            <button
              type="button"
              key={f.path}
              className="wb-result"
              aria-current={f.path === selected ? 'page' : undefined}
              onClick={() => onSelect(f.path)}
            >
              <b>{f.title}</b>
              <small>{f.path}</small>
            </button>
          ))
        ) : (
          <p>No matching files.</p>
        )}
      </div>
    );
  }
  if (flat) return items(groupOrder.flatMap((group) => groups.get(group)));
  return (
    <div className="wb-groups">
      {groupOrder
        .filter((group) => groups.get(group).length)
        .map((group) => {
          const Icon = icons[group],
            expanded = openGroups.has(group);
          return (
            <div key={group}>
              <button
                type="button"
                className="wb-group"
                aria-expanded={expanded}
                onClick={() => toggleGroup(group)}
              >
                <Icon size={16} />
                <b>{group}</b>
                {!expanded && groups.get(group).some((file) => file.replaced_by) && (
                  <small>{groups.get(group).filter((file) => file.replaced_by).length} replaced</small>
                )}
                {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
              </button>
              {expanded && items(groups.get(group))}
            </div>
          );
        })}
      {editable && !entries.length && (
        <button type="button" className="wb-add" onClick={onNew}>
          <Plus size={14} />
          Create the first file
        </button>
      )}
    </div>
  );
}

export function WorkbenchFiles({
  release,
  editable = false,
  canEditFile,
  changes = emptyChanges,
  onChange,
  initialPath,
  onSelectFile,
  readOnlyNote,
  loadFile,
  // A page with its own file list shows only the reader. `linkFiles` are files
  // outside this release that its links can open.
  contents = true,
  onFind,
  onNew,
  onCreateFile = onSelectFile,
  describeFile = fileInfo,
  linkFiles,
  reach,
  actions,
  banner,
}) {
  const defaultPath = () =>
    initialPath ||
    (release?.files.some((f) => f.path === 'AGENTS.md') ? 'AGENTS.md' : release?.files[0]?.path) ||
    '';
  const [path, setPath] = useState(defaultPath);
  const [query, setQuery] = useState('');
  const [mode, setMode] = useState('page');
  const [mobileFiles, setMobileFiles] = useState(false);
  const [create, setCreate] = useState(null);
  const [openGroups, setOpenGroups] = useState(() => new Set(['Instructions']));
  const [openPackages, setOpenPackages] = useState(new Set());
  const reader = useRef(null),
    finder = useRef(null);
  const { entries, original, loading, error, retry } = useWorkbenchFiles(
    release,
    changes || emptyChanges,
    loadFile,
    path,
    describeFile
  );
  const draft = changes || emptyChanges;
  const file = entries.find((f) => f.path === path);
  const permission = editable && (!original || !canEditFile || canEditFile(path));
  const ready = file && typeof file.content === 'string';
  const kind = file && fileKinds[file.kind][0];
  const selectedGroup = file?.group,
    selectedPath = file?.path;
  const owner = useMemo(() => {
    if (!selectedPath?.startsWith('skills/')) return '';
    const owners = entries.filter(
      (f) => f.kind === 'skill' && selectedPath.startsWith(f.path.slice(0, -'SKILL.md'.length))
    );
    return owners.sort((a, b) => b.path.length - a.path.length)[0]?.path.slice(0, -'/SKILL.md'.length) || '';
  }, [selectedPath, entries]);
  useEffect(() => {
    if (!selectedGroup) return;
    setOpenGroups((old) => new Set(old).add(owner ? 'Skills' : selectedGroup));
    if (owner) setOpenPackages((old) => new Set(old).add(owner));
  }, [owner, selectedGroup, selectedPath]);
  useEffect(() => {
    if (!path && entries.length)
      setPath(entries.find((item) => item.path === 'AGENTS.md')?.path || entries[0].path);
  }, [path, entries]);
  const previousInitial = useRef(initialPath);
  useEffect(() => {
    if (initialPath === previousInitial.current) return;
    previousInitial.current = initialPath;
    if (initialPath && initialPath !== path) {
      setPath(initialPath);
      setMode('page');
      setMobileFiles(false);
    }
  }, [initialPath, path]);
  function open(next, nextMode = 'page', select = onSelectFile) {
    setPath(next);
    setMode(nextMode);
    setMobileFiles(false);
    setQuery('');
    select?.(next);
    requestAnimationFrame(() => {
      reader.current?.focus({ preventScroll: true });
      reader.current?.scrollTo?.(0, 0);
    });
  }
  function find() {
    if (onFind) return onFind();
    setMobileFiles(true);
    requestAnimationFrame(() => finder.current?.focus());
  }
  useEffect(() => {
    function keys(e) {
      if (document.querySelector('dialog[open]')) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        find();
      }
    }
    window.addEventListener('keydown', keys);
    return () => window.removeEventListener('keydown', keys);
  }, []);
  function toggle(set, key) {
    set((old) => {
      const next = new Set(old);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }
  const change = permission && onChange ? (text) => onChange(path, text, original) : undefined;
  const note = typeof readOnlyNote === 'function' ? readOnlyNote(path) : readOnlyNote;
  const inherited =
    original?.source && ['primary', 'pinned'].includes(original.source) && canEditFile && !permission;
  const validation =
    ready && draft.has(path) ? validateWorkbenchFile(path, file.content, original?.content) : '';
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
    <section ref={reader} className="wb-reader" aria-label="File editor" tabIndex={-1}>
      <button className="wb-mobile-contents" onClick={find}>
        <Folder size={14} />
        Contents
      </button>
      {!file ? (
        <div className="wb-empty">
          <File size={23} />
          <h2>{path ? 'File unavailable' : 'No files yet'}</h2>
          <p>{path ? 'Choose another file from Contents.' : 'Create the first file in this scope.'}</p>
          {editable && (
            <button onClick={() => (onNew ? onNew() : setCreate({}))}>
              <Plus size={14} />
              New file
            </button>
          )}
        </div>
      ) : (
        <div className="wb-sheet">
          <div className="wb-toolbar">
            <code>{file.path}</code>
            {ready && (
              <div className="wb-modes" role="group" aria-label="File view">
                <button type="button" aria-pressed={mode !== 'source'} onClick={() => setMode('page')}>
                  <AlignLeft size={14} />
                  Page
                </button>
                <button type="button" aria-pressed={mode === 'source'} onClick={() => setMode('source')}>
                  <Code2 size={14} />
                  Source
                </button>
              </div>
            )}
          </div>
          {error ? (
            <p role="alert" className="wb-error">
              {error} <button onClick={retry}>Retry file</button>
            </p>
          ) : loading ? (
            <p role="status">Opening file…</p>
          ) : (
            ready && (
              <>
                <div className="wb-kindline">
                  <span>
                    {kind}
                    {(file.kind === 'tool' || file.kind === 'hook') && file.executable
                      ? ' · Executable'
                      : ''}
                    {reach ? ' · ' + reach : ''}
                  </span>
                  {permission && mode === 'page' && (
                    <button type="button" onClick={() => setMode('edit')}>
                      <Pencil size={14} />
                      Edit {kind.toLowerCase()}
                    </button>
                  )}
                  {mode === 'edit' && (
                    <button type="button" onClick={() => setMode('page')}>
                      Done editing
                    </button>
                  )}
                  {actions}
                </div>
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
                      .filter(
                        (f) => f.path !== path && f.path.startsWith(path.slice(0, -'SKILL.md'.length))
                      )
                      .map((f) => (
                        <button key={f.path} type="button" onClick={() => open(f.path)}>
                          <File size={13} />
                          {f.path.slice(path.lastIndexOf('/') + 1)}
                        </button>
                      ))}
                    {permission && (
                      <button
                        type="button"
                        onClick={() => setCreate({ companion: path.slice(0, -'/SKILL.md'.length) })}
                      >
                        <Plus size={13} />
                        Add supporting file
                      </button>
                    )}
                  </div>
                )}
              </>
            )
          )}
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
  return (
    <div className={'wb-files' + (mobileFiles ? ' wb-files-open' : '')}>
      <aside className="wb-sidebar" aria-label="Harness contents">
        <div className="wb-sidehead">
          <h2>Contents</h2>
          {editable && (
            <button type="button" aria-label="New file" title="New file" onClick={() => setCreate({})}>
              <Plus size={16} />
            </button>
          )}
          <button
            type="button"
            className="wb-mobile-close"
            aria-label="Back to document"
            onClick={() => setMobileFiles(false)}
          >
            <X size={16} />
          </button>
        </div>
        <label className="wb-find">
          <Search size={15} />
          <input
            ref={finder}
            aria-label="Find a file"
            placeholder="Find a file"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <FileSelector
          entries={entries}
          selected={path}
          changes={draft}
          query={query}
          openGroups={openGroups}
          toggleGroup={(v) => toggle(setOpenGroups, v)}
          openPackages={openPackages}
          togglePackage={(v) => toggle(setOpenPackages, v)}
          onSelect={(p) => open(p)}
          editable={editable}
          onNew={() => setCreate({})}
        />
      </aside>
      {readerView}
      {newFile}
    </div>
  );
}
