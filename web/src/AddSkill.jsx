import { useEffect, useMemo, useRef, useState } from 'react';
import { Check } from 'lucide-react';
import { FileDiff } from './NotebookReview';
import { NotebookPage } from './NotebookPage';
import { listNames, projectNames } from './lib/layers';
import {
  copyNote,
  hiddenText,
  isFirst,
  planButton,
  planChange,
  planSentence,
  settingsLines,
  skillIntro,
  startingChoice,
  target,
  updateOf,
  visibleParts,
} from './lib/skills';
import { topicsFor } from './lib/topics';
import { fileInfo } from './lib/workbenchFiles';
import { paint } from './Pads';
import './workbench-files.css';
import './project-layers.css';
import './notebook-review.css';
import './add-skill.css';

const maxFile = 2 * 1024 * 1024;
const titles = (places) => listNames(places.map((place) => place.title));

function readFile(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result.slice(reader.result.indexOf(',') + 1));
    reader.onerror = () => reject(new Error('This file couldn’t be read. Nothing was added.'));
    reader.readAsDataURL(file);
  });
}

function Upload({ name, busy, error, onFile }) {
  const [over, setOver] = useState(false);
  useEffect(() => {
    // A file dropped next to the box would replace this page.
    const stop = (event) => event.preventDefault();
    window.addEventListener('dragover', stop);
    window.addEventListener('drop', stop);
    return () => {
      window.removeEventListener('dragover', stop);
      window.removeEventListener('drop', stop);
    };
  }, []);
  return (
    <section className="skill-upload">
      <h2 tabIndex={-1}>{name ? 'Update ' + name : 'Add a skill'}</h2>
      <p>
        {name
          ? 'Choose the new .zip file, usually downloaded from the skill’s page.'
          : 'A skill is a .zip file, usually downloaded from a web page.'}
      </p>
      <label
        className={'skill-drop' + (over ? ' over' : '')}
        onDragOver={() => setOver(true)}
        onDragLeave={() => setOver(false)}
        onDrop={(event) => {
          event.preventDefault();
          setOver(false);
          if (!busy && event.dataTransfer.files[0]) onFile(event.dataTransfer.files[0]);
        }}
      >
        <input
          type="file"
          aria-label="Skill file"
          accept=".zip,.md"
          disabled={busy}
          onChange={(event) => {
            const [file] = event.target.files;
            event.target.value = '';
            if (file) onFile(file);
          }}
        />
        <b>{busy ? 'Reading the file…' : 'Drop the file here'}</b>
        <span className="wb-key skill-pick" aria-hidden="true">
          Choose a file
        </span>
      </label>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <p className="skill-quiet">
        You read it and choose {name ? 'what to do with it' : 'where it goes'} before anything is saved.
      </p>
    </section>
  );
}

/** A file as it is, with its hidden characters named and hidden lines marked. */
function PlainText({ text, marked, line }) {
  const lines = useMemo(() => text.replace(/\r\n?/g, '\n').replace(/\n$/, '').split('\n'), [text]);
  const wanted = useRef(null);
  useEffect(() => {
    if (line) wanted.current?.scrollIntoView?.({ block: 'center' });
  }, [line, text]);
  const blocks = [];
  for (let start = 0; start < lines.length; start += 200) blocks.push(start);
  return (
    <div className="skill-plain" role="region" aria-label="File source" tabIndex={0}>
      {blocks.map((start) => (
        <div className="skill-lines" key={start}>
          {lines.slice(start, start + 200).map((content, i) => {
            const number = start + i + 1;
            return (
              <div
                key={number}
                className={'skill-line' + (marked.has(number) ? ' marked' : '')}
                ref={number === line ? wanted : undefined}
              >
                <span aria-hidden="true">{number}</span>
                <code>
                  {visibleParts(content).map((part, at) => (part.code ? <mark key={at}>{part.code}</mark> : part.text))}
                </code>
              </div>
            );
          })}
        </div>
      ))}
    </div>
  );
}

function SkillReader({ files, view, hidden, onOpen }) {
  const file = files.find((item) => item.path === view.path);
  const markdown = /\.md$/i.test(file.path);
  const source = !markdown || view.source;
  const settings = settingsLines(file);
  const marked = useMemo(
    () => new Set(hidden.filter((item) => item.path === file.inside).map((item) => item.line)),
    [hidden, file],
  );
  const header = file.inside === 'SKILL.md' && file.description;
  return (
    <>
      <div className="wb-bar">
        <code>{file.path}</code>
        {markdown && (
          <div className="wb-modes" role="group" aria-label="File view">
            <button type="button" aria-pressed={!source} onClick={() => onOpen({ path: file.path })}>
              Page
            </button>
            <button type="button" aria-pressed={source} onClick={() => onOpen({ path: file.path, source: true })}>
              Source
            </button>
          </div>
        )}
      </div>
      <div className="wb-page" tabIndex={-1}>
        <div className="skill-about">
          <span>
            {header || (file.script ? 'Script' : 'Text file')}
            {file.executable ? ' · Executable' : ''}
          </span>
          {!source && settings > 0 && (
            <button type="button" className="skill-settings" onClick={() => onOpen({ path: file.path, source: true })}>
              {settings} {settings === 1 ? 'line' : 'lines'} of settings
            </button>
          )}
        </div>
        <div className="wb-body">
          {source ? (
            <PlainText text={file.content} marked={marked} line={view.line} />
          ) : (
            <NotebookPage file={file} files={files} editable={false} onOpenFile={(path) => onOpen({ path })} />
          )}
        </div>
      </div>
    </>
  );
}

function Changes({ update, skill }) {
  return (
    <div className="wb-page skill-changes" tabIndex={-1}>
      <h2>What changes</h2>
      {update.groups.map((group) => (
        <section key={group.key}>
          <h3>
            {titles(group.places)}
            {group.version ? ', version ' + group.version : ''}
          </h3>
          <div className="review-files">
            {group.files.map((file, i) => (
              <details className="review-file" key={file.path} open={i === 0}>
                <summary>
                  <code>{file.path}</code>
                  {(file.edited || file.what) && <span>{file.edited ? 'Your edit is replaced' : file.what}</span>}
                </summary>
                <div className="review-file-body">
                  {file.before === file.after ? (
                    <p>Only whether the file can run changes.</p>
                  ) : (
                    <FileDiff
                      before={file.before}
                      after={file.after}
                      previousLabel="Your copy"
                      nextLabel={'version ' + (skill.version || 'in the file')}
                    />
                  )}
                </div>
              </details>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

/** What someone should know about the file before they let agents follow it. */
function Cautions({ skill, hidden, folder, onOpen }) {
  const shown = hidden.slice(0, 6);
  const { allowed_tools: tools, unclear_tools: unclear, scripts } = skill;
  if (!hidden.length && !tools.length && !unclear && !scripts.length) return null;
  return (
    <div className="skill-cautions">
      {hidden.length > 0 && (
        <div className="layer-clash">
          <span>Page view leaves out text that agents read:</span>
          <ul>
            {shown.map((item) => (
              <li key={item.path + item.line}>
                <button
                  type="button"
                  className="text-button"
                  onClick={() => onOpen({ path: folder + item.path, source: true, line: item.line })}
                >
                  {item.path}, line {item.line}
                </button>{' '}
                {item.what}
              </li>
            ))}
          </ul>
          {hidden.length > shown.length && <span>And {hidden.length - shown.length} more lines, marked in Source.</span>}
        </div>
      )}
      {scripts.length > 0 && (
        <p>Agents get {scripts.length === 1 ? 'the script' : 'the scripts'} as text. vbear doesn’t run {scripts.length === 1 ? 'it' : 'them'}.</p>
      )}
      {(tools.length > 0 || unclear) && (
        <p>
          It asks to use {listNames([...tools, unclear && 'tools that vbear can’t name'].filter(Boolean))} without checking with you. vbear
          doesn’t allow that.
        </p>
      )}
    </div>
  );
}

function Option({ type, name, checked, disabled, onChange, title, notes, warning }) {
  return (
    <label className={'skill-option' + (disabled ? ' off' : '')}>
      <input type={type} name={name} checked={checked} disabled={disabled} onChange={(event) => onChange(event.target.checked)} />
      <b>{title}</b>
      {notes.filter(Boolean).map((note) => (
        <small key={note}>{note}</small>
      ))}
      {warning && <small className="warn">{warning}</small>}
    </label>
  );
}

function PlaceChoice({ review, moving, choice, disabled, onChoice }) {
  const { where, ticked } = choice;
  const { name } = review.skill;
  const primary = review.places.find((place) => place.kind === 'primary');
  const here = review.places.find((place) => place.kind === 'project' && place.id === review.here);
  const others = review.places.filter((place) => place.kind === 'project' && place !== here);
  const shared = review.places.filter((place) => place.kind === 'shared');
  const first = isFirst(review);
  const names = projectNames([...new Set(review.places.flatMap((place) => (place.kind === 'primary' ? [] : place.projects)))]);
  const ids = [...new Set(review.places.flatMap((place) => (place.kind === 'primary' ? [] : place.projects)))];
  const named = (place) => listNames(place.projects.map((id) => names[ids.indexOf(id)]));
  const only = (place) => 'Only ' + named(place) + (place === here ? ', the project you came from' : '');
  const had = (place) => !moving && Boolean(place.copy?.same);
  const row = (place) => (
    <Option
      key={place.id}
      type="checkbox"
      checked={had(place) || (where === 'some' && ticked.has(place.id))}
      disabled={disabled || had(place) || Boolean(place.problem)}
      onChange={(on) => {
        const next = new Set(ticked);
        if (on) next.add(place.id);
        else next.delete(place.id);
        onChoice({ where: 'some', ticked: next });
      }}
      title={place.title}
      notes={[
        place.kind === 'project' ? only(place) : place.projects.length ? named(place) : 'Not on in any project yet',
        had(place) && 'Has it already',
      ]}
      warning={place.problem || (had(place) || place.copy?.same ? '' : copyNote(place, name))}
    />
  );
  const radio = (value, title, notes, warning, off) => (
    <Option
      type="radio"
      name="where"
      checked={where === value}
      disabled={disabled || off}
      onChange={() => onChoice({ where: value, ticked })}
      title={title}
      notes={notes}
      warning={warning}
    />
  );
  const inPrimary = had(primary);
  return (
    <fieldset>
      <legend>Where should agents use it?</legend>
      {radio(
        'all',
        'In every project',
        [inPrimary ? 'Your primary harness has it already' : 'Added to your primary harness'],
        primary.problem || (inPrimary || primary.copy?.same ? '' : copyNote(primary, name)),
        inPrimary || Boolean(primary.problem),
      )}
      {first && here && (
        <Option
          type="radio"
          name="where"
          checked={where === 'some' && ticked.has(here.id)}
          disabled={disabled || had(here) || Boolean(here.problem)}
          onChange={() => onChoice({ where: 'some', ticked: new Set([here.id]) })}
          title={'Only in ' + named(here)}
          notes={[had(here) ? 'Has it already' : 'Added to this project’s own rules']}
          warning={here.problem || (here.copy?.same ? '' : copyNote(here, name))}
        />
      )}
      {!first && (
        <>
          {radio('some', shared.length ? 'Only where these subharnesses are on' : 'Only in these projects', [])}
          <div className="skill-places" role="group" aria-label={shared.length ? 'Subharnesses' : 'Projects'}>
            {shared.map(row)}
            {here && row(here)}
            {others.length > 0 && others.length <= 3 && others.map(row)}
            {others.length > 3 && (
              <details open={others.some((place) => ticked.has(place.id)) || undefined}>
                <summary>Only in another project ({others.length})</summary>
                {others.map(row)}
              </details>
            )}
          </div>
        </>
      )}
    </fieldset>
  );
}

function updateTitle(update, skill) {
  const to = skill.version && 'version ' + skill.version;
  switch (update.kind) {
    case 'same':
      return 'You have this ' + skill.name + ' already';
    case 'older':
      return 'Go back to ' + to + ' of ' + skill.name + '?';
    case 'edited':
      return 'Undo your edits to ' + skill.name + '?';
    case 'changed':
      return 'Replace your ' + skill.name + '?';
    default:
      return 'Update ' + skill.name + (to ? ' to ' + to : '') + '?';
  }
}

function updateText(update, skill) {
  const have = listNames(update.versions);
  const all = update.edited.length === update.places.length;
  switch (update.kind) {
    case 'same':
      return (skill.version ? 'Version ' + skill.version + ' is' : 'It is') + ' in ' + titles(update.places) + ', so there is nothing to update.';
    case 'older':
      return 'This file is older than your version ' + have + '.' + (update.edited.length ? ' Going back also replaces your edits.' : '');
    case 'edited':
      return 'The file has the version you added, ' + skill.version + '. You edited it since, and the file would replace your edits.';
    case 'changed':
      return 'The file has the same version as yours, but its text differs.';
    default:
      return [
        update.kind === 'different' && have && 'You have version ' + have + ', and vbear can’t tell which is newer.',
        update.edited.length &&
          'You edited this skill' + (all ? '' : ' in ' + titles(update.edited)) + ' after you added it, and the update replaces your edit.',
      ]
        .filter(Boolean)
        .join(' ');
  }
}

/** Nothing changes in a place that shares a project with one that keeps its copy. */
function withoutEdits(update) {
  const rest = update.places.filter((place) => !update.edited.includes(place) && place.copy.relation === 'newer');
  return rest.some((place) => place.clashes.some((other) => !rest.some((one) => one.id === other.place))) ? [] : rest;
}

function Added({ saved, updated, busy, error, command, onDone, onSee, onUndo }) {
  const { change } = saved;
  const added = change.saved.filter((item) => !item.removed);
  const removed = change.saved.filter((item) => item.removed);
  const every = added.some((item) => item.place === 'primary');
  const names = (items) => listNames(items.map((item) => (item.place === 'primary' ? 'your primary harness' : item.title)));
  const reach = projectNames([...new Set(added.flatMap((item) => (item.place === 'primary' ? [] : item.projects)))].sort());
  const title = !added.length
    ? 'Removed from ' + names(removed)
    : (updated ? 'Updated in ' : 'Added to ') + names(added) + (removed.length ? ', and removed from ' + names(removed) : '');
  return (
    <div className="skill-added">
      <h2 tabIndex={-1}>
        <Check size={21} aria-hidden="true" />
        <span>{title}</span>
      </h2>
      {added.length > 0 && (
        <p>
          {every
            ? 'Open a new chat in any project to use it.'
            : reach.length
              ? 'Open a new chat in ' + (reach.length > 1 ? reach.slice(0, -1).join(', ') + ' or ' + reach.at(-1) : reach[0]) + ' to use it.'
              : 'No project uses ' + names(added) + ' yet. Switch it on in a project to use the skill there.'}{' '}
          Chats that are already open keep the skills they started with.
        </p>
      )}
      {change.warnings.map((warning) => (
        <p className="error" role="alert" key={warning}>
          {warning}
        </p>
      ))}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="skill-end">
        <div className="skill-buttons">
          {!command && saved.open ? (
            <button type="button" className="wb-key skill-go" disabled={busy} onClick={onSee}>
              <span>See it in the harness</span>
            </button>
          ) : (
            <button type="button" className="wb-key skill-go" disabled={busy} onClick={onDone}>
              <span>Done</span>
            </button>
          )}
          {saved.undo && (
            <button type="button" className="wb-key" disabled={busy} onClick={onUndo}>
              <span>Undo</span>
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

/**
 * Adding a skill from a file. `request` is a review that `vbear skill add`
 * started, a skill to put elsewhere ({name, place}), or a skill to update
 * ({replacing}). `command` says that a terminal is waiting for the answer.
 */
export function AddSkill({ client, request, command, onSaving, onSaved, onUndone, onSee, onClose }) {
  const moving = Boolean(request?.place);
  const [review, setReview] = useState(request?.review || null);
  const [choice, setChoice] = useState(() => request?.review && startingChoice(request.review, false));
  // Someone who named a new place for it wants to see that, not what an update changes.
  const [choosing, setChoosing] = useState(() => (request?.review ? namesNewPlace(request.review) : false));
  const [view, setView] = useState({ path: '' });
  const [saved, setSaved] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [said, setSaid] = useState('');
  const locked = useRef(false);
  const page = useRef(null);
  const skill = review?.skill;
  const update = useMemo(() => (review && !moving ? updateOf(review) : null), [review, moving]);
  const updating = Boolean(update) && !choosing;
  const folder = skill ? 'skills/' + skill.name + '/' : '';
  const hidden = useMemo(() => (skill ? hiddenText(skill) : []), [skill]);
  const files = useMemo(
    () =>
      (skill?.files || []).map((file) => ({
        ...fileInfo({ ...file, path: folder + file.path }),
        inside: file.path,
        script: skill.scripts.includes(file.path),
        description: file.path === 'SKILL.md' ? skill.description : '',
      })),
    [skill, folder],
  );
  const topics = useMemo(() => topicsFor(files), [files]);
  const main = files.find((file) => file.inside === 'SKILL.md') || files[0];
  const comparing = updating && update.groups.length > 0;
  const open = files.some((file) => file.path === view.path) ? view : comparing ? null : { path: main?.path };
  const stage = saved ? 'saved' : !review ? 'file' : updating ? 'update' : 'choose';

  useEffect(() => {
    if (!moving) return;
    let active = true;
    client.skills.preview({ name: request.name, place: request.place, checkout: request.checkout }).then(
      (next) => {
        if (!active) return;
        setReview(next);
        setChoice(startingChoice(next, true));
      },
      (cause) => active && setError(cause.message),
    );
    return () => {
      active = false;
    };
  }, [client, moving, request?.name, request?.place, request?.checkout]);
  useEffect(() => {
    page.current?.querySelector('.skill-side h2, .skill-upload h2')?.focus({ preventScroll: true });
  }, [stage]);

  async function run(action) {
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError('');
    setSaid('');
    try {
      await action();
    } catch (cause) {
      setError(cause.message);
    } finally {
      locked.current = false;
      setBusy(false);
    }
  }
  const read = (file) =>
    run(async () => {
      if (file.size > maxFile) throw new Error('This file is larger than 2 MB. Nothing was added.');
      const next = await client.skills.preview({ file: file.name, data: await readFile(file), checkout: request?.checkout });
      setReview(next);
      setChoice(startingChoice(next, false));
      setChoosing(false);
      setView({ path: '' });
    });
  const reread = async () =>
    setReview(await client.skills.preview({ digest: skill.digest, selected: [...choice.ticked], checkout: request?.checkout }));
  const save = (adding, removing, replace) =>
    run(async () => {
      onSaving(true);
      try {
        const result = await client.skills.add({
          digest: skill.digest,
          targets: adding.map(target),
          remove: removing.map(target),
          replace,
        });
        setSaved(result);
        onSaved(result);
      } catch (cause) {
        if (cause.status !== 409) throw cause;
        await reread().catch(() => {});
        throw new Error(cause.message + '. Nothing was saved. Check the choices and try again.');
      } finally {
        onSaving(false);
      }
    });
  const undo = () =>
    run(async () => {
      onSaving(true);
      await client.skills.undo(saved.undo).finally(() => onSaving(false));
      onUndone();
      await reread().catch(() => {});
      setSaved(null);
      setSaid('Undone. Everything is as it was before.');
    });
  const show = (next) => {
    setView(next);
    if (!next.line) page.current?.querySelector('.wb-reader')?.scrollIntoView?.({ block: 'nearest' });
  };

  if (!review)
    return (
      <div ref={page}>
        {moving ? (
          <div className="bench-empty">
            {error ? <p role="alert">{error}</p> : <p role="status">Opening {request.name}…</p>}
          </div>
        ) : (
          <Upload name={request?.replacing} busy={busy} error={error} onFile={read} />
        )}
      </div>
    );

  const plan = choice && planChange(review, choice, moving);
  const rest = updating ? withoutEdits(update) : [];
  const spoken = [
    error && (
      <p className="error" role="alert" key="error">
        {error}
      </p>
    ),
    <p className="skill-said" role="status" key="said">
      {said}
    </p>,
  ];
  const cautions = <Cautions skill={skill} hidden={hidden} folder={folder} onOpen={show} />;
  const intro = <p className="skill-from">{skillIntro(skill)}</p>;
  return (
    <div className="wb-files wb-files-open skill-page" ref={page}>
      <aside className="skill-files" aria-label="Files in this skill">
        <div className="skill-filehead">
          <h2>{moving ? 'What it has' : updating ? 'The new file' : 'What you are adding'}</h2>
          <button
            type="button"
            className="skill-jump"
            onClick={() => {
              const side = page.current.querySelector('.skill-side');
              side.scrollIntoView?.({ block: 'start' });
              side.querySelector('h2')?.focus({ preventScroll: true });
            }}
          >
            {saved ? 'See the result' : updating ? 'Go to the decision' : 'Choose where it goes'}
          </button>
        </div>
        <ul className="pads">
          {comparing && (
            <li>
              <button
                type="button"
                className="pad skill-compare"
                aria-current={open ? undefined : 'page'}
                onClick={() => show({ path: '' })}
              >
                <span className="pad-title">What changes</span>
              </button>
            </li>
          )}
          {files.map((file) => (
            <li key={file.path}>
              <button
                type="button"
                className="pad"
                style={paint(file.path, topics.get(file.path))}
                title={file.path}
                aria-current={open?.path === file.path ? 'page' : undefined}
                onClick={() => show({ path: file.path })}
              >
                <span className="pad-title">{file === main ? file.title : file.inside}</span>
              </button>
            </li>
          ))}
        </ul>
      </aside>
      <section className="wb-screen wb-reader" aria-label="Skill">
        {open ? <SkillReader files={files} view={open} hidden={hidden} onOpen={show} /> : <Changes update={update} skill={skill} />}
      </section>
      <aside className="skill-side" aria-label="Your decision">
        {saved ? (
          <Added
            saved={saved}
            updated={updating}
            busy={busy}
            error={error}
            command={command}
            onUndo={undo}
            onSee={() => onSee(saved)}
            onDone={() => onClose('done')}
          />
        ) : updating ? (
          <div className="skill-decision">
            <h2 tabIndex={-1}>{updateTitle(update, skill)}</h2>
            {intro}
            {update.kind !== 'same' && (
              <p>
                This changes <strong>{titles(update.places)}</strong>
                {reached(update.places)}.
              </p>
            )}
            <p>{updateText(update, skill)}</p>
            {cautions}
            <div className="skill-end">
              {spoken}
              <div className="skill-buttons stacked">
                {update.kind !== 'same' && (
                  <button
                    type="button"
                    className="wb-key wb-go skill-go"
                    disabled={busy}
                    onClick={() =>
                      save(
                        update.places,
                        [],
                        update.places.some((place) => place.copy.edited.length > 0 || place.copy.relation !== 'newer'),
                      )
                    }
                  >
                    <span>
                      {busy
                        ? 'Saving…'
                        : update.kind === 'older'
                          ? 'Go back to version ' + skill.version
                          : update.kind === 'edited'
                            ? 'Replace my edits'
                            : update.kind === 'changed'
                              ? 'Replace it'
                              : update.edited.length
                                ? 'Replace my edit and update'
                                : 'Update'}
                    </span>
                  </button>
                )}
                {update.edited.length > 0 && rest.length > 0 && (
                  <button type="button" className="wb-key" disabled={busy} onClick={() => save(rest, [], false)}>
                    <span>Update only {titles(rest)}</span>
                  </button>
                )}
                <button type="button" className={'wb-key' + (update.kind === 'same' ? ' skill-go' : '')} disabled={busy} onClick={() => onClose('cancel')}>
                  <span>{update.kind === 'same' ? 'Done' : 'Keep my version'}</span>
                </button>
                <button type="button" className="text-button" disabled={busy} onClick={() => setChoosing(true)}>
                  <span>Add it somewhere else</span>
                </button>
              </div>
            </div>
          </div>
        ) : (
          <form
            className="skill-decision"
            onSubmit={(event) => {
              event.preventDefault();
              if (plan.ready) save(plan.adding, plan.removing, plan.replace);
            }}
          >
            <h2 tabIndex={-1}>{moving ? 'Change where ' + skill.name + ' applies' : 'Add ' + skill.name}</h2>
            {intro}
            {cautions}
            <PlaceChoice
              review={review}
              moving={moving}
              choice={choice}
              disabled={busy}
              onChoice={(next) => {
                setChoice(next);
                setError('');
                setSaid('');
              }}
            />
            <div className="skill-end">
              {spoken}
              <div aria-live="polite">
                {plan.clash ? (
                  <div className="layer-clash">
                    <span>
                      {plan.clash.other.title} has a different {skill.name}, and {projectNames([plan.clash.other.project])[0]} uses both. Add
                      it to both, or switch one off there.
                    </span>
                    <button
                      type="button"
                      onClick={() => setChoice({ where: 'some', ticked: new Set(choice.ticked).add(plan.clash.other.place) })}
                    >
                      <span>Add it to {plan.clash.other.title} too</span>
                    </button>
                  </div>
                ) : (
                  <p className="skill-result">{planSentence(review, plan, choice.where, moving)}</p>
                )}
              </div>
              <div className="skill-buttons">
                <button className="wb-key wb-go skill-go" disabled={busy || !plan.ready}>
                  <span>{busy ? 'Saving…' : planButton(plan, moving)}</span>
                </button>
                <button type="button" className="wb-key" disabled={busy} onClick={() => (update ? setChoosing(false) : onClose('cancel'))}>
                  <span>{update ? 'Back' : 'Cancel'}</span>
                </button>
              </div>
            </div>
          </form>
        )}
      </aside>
    </div>
  );
}

function namesNewPlace(review) {
  const mine = updateOf(review)?.places || [];
  return review.selected.some((id) => !mine.some((place) => place.id === id));
}

function reached(places) {
  if (places.some((place) => place.kind === 'primary')) return ', which every project uses';
  const names = projectNames([...new Set(places.flatMap((place) => place.projects))].sort());
  return names.length ? ', on in ' + listNames(names) : '';
}
